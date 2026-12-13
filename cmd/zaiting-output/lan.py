"""Optional LAN audio bridge. Private targets never leave the paired computer."""

import asyncio
import base64
import hashlib
import io
import ipaddress
import json
import logging
import os
import sys
import threading
import time
from contextlib import AsyncExitStack

import ifaddr
import miniaudio
from pyatv.conf import ManualService
from pyatv.const import Protocol
from pyatv.exceptions import HttpError
from pyatv.protocols.airplay.auth import extract_credentials
from pyatv.protocols.airplay.utils import AirPlayMajorVersion, get_protocol_version, pct_to_dbfs
from pyatv.protocols.raop.audio_source import open_source
from pyatv.protocols.raop.protocols import StreamContext, airplayv1, airplayv2
from pyatv.protocols.raop.stream_client import StreamClient
from pyatv.settings import Settings
from pyatv.support.http import http_connect
from pyatv.support.rtsp import FRAMES_PER_PACKET, RtspSession
from zeroconf import IPVersion, ServiceBrowser, ServiceStateChange, Zeroconf

import dlna

RAOP = "_raop._tcp.local."
MIPLAY = "_mi-connect._udp.local."
RESOLVE_GRACE = 5  # seconds after a missed lookup of a still-advertised service


def emit(payload):
    print(json.dumps(payload, separators=(",", ":"), sort_keys=True), flush=True)


def digest(data):
    return hashlib.sha256(data.encode()).hexdigest()


def mirror(data):
    # Use the same opaque room key as the MiPlay sender. Never transmit TXT records.
    try:
        raw = base64.b64decode(data, validate=True)
    except (ValueError, TypeError):
        return ""
    for i, ch in enumerate(raw):
        if ch != ord("{"):
            continue
        try:
            item, _ = json.JSONDecoder().raw_decode(raw[i:].decode("utf8", errors="ignore"))
            uid = item["mico"]["device_id"]
            if isinstance(uid, str) and uid:
                return digest(uid)[:16]
        except (ValueError, TypeError, KeyError):
            continue
    return ""


def destination(kind, uid, name, target, twins):
    label = "".join(c if c.isprintable() else " " for c in name)
    return {"key": digest(kind + "/" + uid)[:32], "name": " ".join(label.split())[:64],
            "bus": kind, "mirror": twins.get(target["ip"], ""),
            "fixedVolume": kind == "dlna" and "RenderingControl" not in target,
            "target": json.dumps(target, separators=(",", ":"), sort_keys=True)}


def airplay(info, ip, twins):
    full = info.name[:-(len(RAOP)+1)]
    uid, _, name = full.partition("@")
    props = {k.decode("ascii", "ignore").lower(): (v or b"").decode("utf8", "ignore")
             for k, v in info.properties.items() if k}
    if props.get("pw", "").lower() in ("1", "true"):
        return None
    if not name:
        name = uid
        uid = props.get("deviceid") or props.get("pk") or uid
    if not uid or not name or not info.port:
        return None
    target = {"ip": ip, "port": info.port, "id": uid, "props": {
        key: props[key] for key in ("am", "cn", "et", "ft", "md", "tp", "vn", "vs", "vv", "pk") if key in props}}
    return destination("airplay", uid, name, target, twins)


class Discovery:
    def __init__(self, zc):
        self.zc = zc
        self.lock = threading.Lock()
        self.services = {}
        self.changed = threading.Event()
        self.dlna = {}
        self.loopback = set()
        self.airplay = {}
        self.missing_since = {}

    def changed_service(self, zeroconf, service_type, name, state_change):
        with self.lock:
            if state_change == ServiceStateChange.Removed:
                self.services.pop(name, None)
            elif len(self.services) < 128:
                self.services[name] = service_type
        self.changed.set()

    def addresses(self):
        self.loopback = {ip.ip for a in ifaddr.get_adapters() for ip in a.ips if ip.is_IPv4}

    def snapshot(self):
        twins, data = {}, {}
        unresolved = set()
        with self.lock:
            names = list(self.services.items())
        for name, kind in names:
            info = self.zc.get_service_info(kind, name, timeout=550)
            addresses = info.parsed_addresses(IPVersion.V4Only) if info else []
            if not addresses:
                if kind == RAOP:
                    unresolved.add(name)
                continue
            for ip in addresses:
                if ip in self.loopback or not dlna.private(ip):
                    continue
                if kind == MIPLAY:
                    key = mirror(info.properties.get(b"appsData"))
                    if key:
                        twins[ip] = key
                elif kind == RAOP:
                    data[ip] = info
        items = self.airplay_snapshot(data, twins, unresolved)
        for uid, (name, target, _) in self.dlna.items():
            items.append(destination("dlna", uid, name, target, twins))
        return sorted((item for item in items if item and item["name"]), key=lambda d: d["key"])

    def airplay_snapshot(self, data, twins, unresolved):
        # Each published change tears down the corresponding renderer. An
        # independently expiring MiPlay record must not interrupt AirPlay.
        current = {}
        for ip, info in data.items():
            item = airplay(info, ip, twins)
            if not item:
                continue
            key = (info.name, ip)
            old = self.airplay.get(key)
            if old and old["key"] == item["key"] and not item["mirror"]:
                item["mirror"] = old["mirror"]
            current[key] = item

        # A single 550 ms SRV/TXT/address timeout during mDNS renewal is
        # inconclusive. Retry promptly, without extending the original deadline.
        # Explicit withdrawals, new owners of an IP and password changes bypass
        # this grace period.
        now = time.monotonic()
        missing = {}
        for key, old in self.airplay.items():
            name, ip = key
            if name not in unresolved or ip in data or ip in self.loopback:
                continue
            if ip in twins and old["mirror"] and twins[ip] != old["mirror"]:
                continue
            since = self.missing_since.get(key, now)
            if now - since < RESOLVE_GRACE:
                current[key] = old
                missing[key] = since
        self.airplay, self.missing_since = current, missing
        return list(current.values())

    def refresh(self):
        self.addresses()
        now = time.monotonic()
        try:
            nearby = dlna.discover(self.loopback)
        except OSError:
            nearby = []
        for uid, name, target in nearby:
            self.dlna[uid] = (name, target, now)
        self.dlna = {u: row for u, row in self.dlna.items() if now - row[2] < 65}

    def run(self):
        browser = ServiceBrowser(self.zc, [RAOP, MIPLAY], handlers=[self.changed_service])
        try:
            due = 0
            while True:
                if time.monotonic() >= due:
                    self.refresh()
                    due = time.monotonic() + 25
                self.changed.clear()
                emit(self.snapshot())
                wait = max(0.1, due - time.monotonic())
                if self.missing_since:
                    wait = min(wait, 1)
                if self.changed.wait(timeout=wait):
                    time.sleep(0.5)
        finally:
            browser.cancel()


def watch():
    with Zeroconf(ip_version=IPVersion.V4Only) as zc:
        Discovery(zc).run()


def alac_frame(pcm):
    """Wrap one pyatv packet of big-endian stereo s16 in a verbatim ALAC frame."""
    if len(pcm) != 4 * FRAMES_PER_PACKET:
        raise ValueError("invalid stereo packet")
    # Channel pair (001), tag and reserved bits (16 zeros), explicit sample
    # count, no discarded bytes, verbatim (1001), then the 32-bit count.
    header = ((1 << 20 | 0b1001) << 32) | FRAMES_PER_PACKET
    samples = (header << (8 * len(pcm))) | int.from_bytes(pcm, "big")
    # End element (111) and six zero bits to finish the byte.
    return ((samples << 9) | (0b111 << 6)).to_bytes(len(pcm) + 8, "big")


class AlacSession(RtspSession):
    async def setup(self, headers=None, body=None):
        # AirPlay 2 uses separate SETUPs for the session and the audio stream.
        if isinstance(body, dict):
            for stream in body.get("streams", []):
                if stream["type"] == 0x60:
                    stream.update(ct=2, audioFormat=0x40000)  # ALAC 44.1 kHz, 16-bit stereo
        return await super().setup(headers=headers, body=body)


class AlacAirPlayV2(airplayv2.AirPlayV2):
    async def send_audio_packet(self, transport, rtp_header, audio):
        # Keep pyatv's encryption, packet numbering and retransmit cache.
        return await super().send_audio_packet(transport, rtp_header, alac_frame(audio))


def raop_client(connection, service):
    settings = Settings()
    version = get_protocol_version(service, settings.protocols.raop.protocol_version)
    props = service.properties
    # Xiaomi Smart Speaker 2 Pro accepts PCM SETUP but can play silence.
    # Select the codec per session, without patching pyatv or other receivers.
    session, protocol = RtspSession, airplayv1.AirPlayV1
    if version == AirPlayMajorVersion.AirPlayV2:
        protocol = airplayv2.AirPlayV2
        if props.get("am") == "QH2P" and "1" in props.get("cn", "").split(","):
            session, protocol = AlacSession, AlacAirPlayV2
    context = StreamContext()
    context.credentials = extract_credentials(service)
    rtsp = session(connection)
    return StreamClient(rtsp, context, protocol(context, rtsp), settings)


class AirPlay:
    def __init__(self, target):
        self.target = target
        self.client = None
        self.task = None

    async def stream(self, data, volume):
        t = self.target
        service = ManualService(t["id"], Protocol.RAOP, t["port"], t["props"])
        async with AsyncExitStack() as cleanup:
            connection = await http_connect(str(ipaddress.IPv4Address(t["ip"])), t["port"])
            cleanup.callback(connection.close)
            self.client = raop_client(connection, service)
            cleanup.callback(self.client.close)
            await self.client.initialize(service.properties)
            ctx = self.client.context
            source = await open_source(io.BytesIO(data), ctx.sample_rate, ctx.channels, ctx.bytes_per_channel)
            cleanup.push_async_callback(source.close)
            # Some receivers only accept a volume change after RECORD. pyatv
            # ignores a deferred zero, so never start if mute was rejected.
            deferred = None
            try:
                await self.client.set_volume(pct_to_dbfs(volume))
            except HttpError:
                if not volume:
                    raise
                deferred = volume
            await self.client.send_audio(source, await source.get_metadata(), volume=deferred)
            # pyatv also returns normally when its UDP transport closes.
            # Only a completed stream has drained the receiver's latency.
            if ctx.padding_sent < ctx.latency:
                raise OSError("AirPlay transport closed early")

    async def start(self, data, volume):
        self.task = asyncio.create_task(self.stream(data, volume))
        while not self.task.done():
            # pyatv announces Playing before RECORD and FLUSH. Wait for the
            # first audio packet, excluding silence padded at end-of-stream.
            if self.client:
                ctx = self.client.context
                if ctx.head_ts - ctx.start_ts > ctx.padding_sent:
                    return
            await asyncio.sleep(0.05)
        await self.task
        raise OSError("AirPlay did not start")

    async def check(self, volume):
        if self.task.done():
            await self.task
        elif volume is not None:
            await self.client.set_volume(pct_to_dbfs(volume))

    async def close(self):
        if self.task:
            self.task.cancel()
            await asyncio.gather(self.task, return_exceptions=True)


def feed(loop, queue):
    # The parent closes the pipe on stop, cancellation, or loss of its lease.
    while True:
        line = sys.stdin.buffer.readline(128)
        loop.call_soon_threadsafe(queue.put_nowait, line)
        if not line:
            break


async def play():
    header = json.loads(sys.stdin.buffer.readline(16384))
    device = header["device"]
    target = json.loads(device["target"])
    size, volume = header["length"], header["volume"]
    if not (dlna.private(target["ip"]) and 0 < size <= 32 << 20 and 0 <= volume <= 100):
        raise ValueError("invalid destination or audio")
    audio = sys.stdin.buffer.read(size)
    frames = round(miniaudio.mp3_get_info(audio).duration * 48000)
    if len(audio) != size or not 1024 < frames <= 1800 * 48000:
        raise ValueError("invalid clip")
    air = device["bus"] == "airplay"
    player = AirPlay(target) if air else dlna.Renderer(target)
    try:
        if air:
            await asyncio.wait_for(player.start(audio, volume), 10)
        else:
            await asyncio.to_thread(player.start, audio, volume)
        emit({"ready": True, "frames": frames})
        queue = asyncio.Queue()
        threading.Thread(target=feed, args=(asyncio.get_running_loop(), queue), daemon=True).start()
        while line := await asyncio.wait_for(queue.get(), timeout=6):
            level = json.loads(line).get("volume")
            if level is not None and not 0 <= level <= 100:
                raise ValueError("invalid gain")
            if air:
                await player.check(level)
            elif level is not None:
                await asyncio.to_thread(player.volume, level)
            emit({"armed": True})
    finally:
        if air:
            await player.close()
        else:
            await asyncio.to_thread(player.close)


if __name__ == "__main__":
    logging.disable(logging.CRITICAL)
    try:
        if sys.argv[1:] == ["watch"]:
            watch()
        elif sys.argv[1:] == ["play"]:
            asyncio.run(play())
        else:
            sys.exit(2)
    except Exception:
        # Never log user-controlled service names, URLs, addresses or identifiers.
        os._exit(1)
