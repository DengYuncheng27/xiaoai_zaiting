"""Small UPnP AV renderer client. Only the selected renderer can GET a clip."""

import concurrent.futures
import http.client
import http.server
import ipaddress
import re
import secrets
import socket
import threading
import time
import urllib.parse
import xml.etree.ElementTree as ET
from xml.sax.saxutils import escape

SERVICE = "urn:schemas-upnp-org:service:"
RENDERER = "urn:schemas-upnp-org:device:MediaRenderer:"
NETWORKS = [ipaddress.ip_network(s) for s in ("10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16")]


def private(ip):
    return any(ipaddress.ip_address(ip) in block for block in NETWORKS)


def address(url, peer):
    """Reject cross-host redirects, userinfo, DNS, and non-LAN URLs."""
    p = urllib.parse.urlsplit(url)
    if (len(url) > 1024 or p.scheme != "http" or not private(peer)
            or p.hostname != peer or p.username is not None or p.fragment or p.port == 0):
        raise ValueError("invalid UPnP address")
    return p


def request(url, peer, body=None, action=None):
    p = address(url, peer)
    conn = http.client.HTTPConnection(peer, p.port or 80, timeout=1.25)
    try:
        headers = {"Connection": "close"}
        if action:
            headers.update({"Content-Type": 'text/xml; charset="utf-8"', "SOAPACTION": f'"{action}"'})
        path = urllib.parse.urlunsplit(("", "", p.path or "/", p.query, ""))
        conn.request("POST" if action else "GET", path, body, headers)
        res = conn.getresponse()
        if res.status != 200:
            raise OSError("UPnP request failed")
        data = res.read(262145)
        if len(data) > 262144 or b"<!DOCTYPE" in data.upper() or b"\0" in data:
            raise ValueError("invalid UPnP document")
        return ET.fromstring(data)
    finally:
        conn.close()


def describe(location, ip):
    doc = request(location, ip)
    base = doc.findtext("{*}URLBase") or location
    address(base, ip)
    for device in doc.iterfind(".//{*}device"):
        if not (device.findtext("{*}deviceType") or "").startswith(RENDERER):
            continue
        name = (device.findtext("{*}friendlyName") or "").strip()
        uid = (device.findtext("{*}UDN") or "").strip()
        if not name or not uid:
            continue
        target = {"ip": ip}
        for service in device.findall("{*}serviceList/{*}service"):
            kind = service.findtext("{*}serviceType") or ""
            control = service.findtext("{*}controlURL")
            if not control or not re.fullmatch(SERVICE + r"(AVTransport|RenderingControl):[1-9]\d?", kind):
                continue
            url = urllib.parse.urljoin(base, control)
            address(url, ip)
            target[kind.split(":")[-2]] = [kind, url]
        if "AVTransport" in target:
            return uid, name, target


def discover(local):
    # Standard, link-local SSDP searches only. Never try a subnet or guessed ports.
    dest = ("239.255.255.250", 1900)
    pending = set()
    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as sock:
        sock.setsockopt(socket.IPPROTO_IP, socket.IP_MULTICAST_TTL, 1)
        for kind in (RENDERER + "1", SERVICE + "AVTransport:1"):
            msg = ("M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\n"
                   'MAN: "ssdp:discover"\r\nMX: 2\r\nST: ' + kind + "\r\n\r\n")
            sock.sendto(msg.encode(), dest)
        end = time.monotonic() + 2.3
        while len(pending) < 24:
            now = time.monotonic()
            if now >= end:
                break
            sock.settimeout(end - now)
            try:
                payload, (ip, _) = sock.recvfrom(8192)
            except socket.timeout:
                break
            if ip in local or not private(ip) or not payload.startswith(b"HTTP/1.1 200 "):
                continue
            fields = {}
            for line in payload.decode("latin-1").splitlines()[1:]:
                key, _, value = line.partition(":")
                fields[key.lower()] = value.strip()
            if fields.get("st", "").startswith((RENDERER, SERVICE + "AVTransport:")) and "location" in fields:
                pending.add((fields["location"], ip))
    results = []
    with concurrent.futures.ThreadPoolExecutor(max_workers=6) as pool:
        futures = [pool.submit(describe, url, ip) for url, ip in pending]
        for job in futures:
            try:
                item = job.result()
                if item:
                    results.append(item)
            except (ValueError, OSError, ET.ParseError, http.client.HTTPException):
                continue
    return results


class Stream(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *args):
        pass

    def do_HEAD(self):
        self.serve(False)

    def do_GET(self):
        self.serve(True)

    def serve(self, send):
        self.close_connection = True
        if self.path != self.server.path:
            return self.send_error(404)
        data = self.server.audio
        n = len(data)
        start, end = 0, n - 1
        partial = self.headers.get("Range")
        if partial:
            match = re.fullmatch(r"bytes=(\d{0,12})-(\d{0,12})", partial.strip())
            if match and any(match.groups()):
                a, b = match.groups()
                if a:
                    start = int(a)
                    if b:
                        end = min(end, int(b))
                else:
                    start = max(0, n - int(b))
            else:
                start = n
            if not 0 <= start <= end < n:
                self.send_response(416)
                self.send_header("Content-Range", f"bytes */{n}")
                self.send_header("Content-Length", "0")
                self.end_headers()
                return
        self.send_response(206 if partial else 200)
        if partial:
            self.send_header("Content-Range", f"bytes {start}-{end}/{n}")
        self.send_header("Content-Length", str(end - start + 1))
        self.send_header("Content-Type", "audio/mpeg")
        self.send_header("Accept-Ranges", "bytes")
        self.send_header("Cache-Control", "no-store")
        self.send_header("Connection", "close")
        self.send_header("transferMode.dlna.org", "Streaming")
        self.send_header("contentFeatures.dlna.org", "DLNA.ORG_PN=MP3;DLNA.ORG_OP=01;DLNA.ORG_CI=0")
        self.end_headers()
        if send:
            # A renderer may consume a song at playback speed. A successful
            # first block, not a full download, acknowledges the handoff.
            for offset in range(start, end+1, 16384):
                self.wfile.write(memoryview(data)[offset:min(end+1, offset+16384)])
                self.server.fetched.set()


class ClipServer(http.server.ThreadingHTTPServer):
    def __init__(self, ip, audio):
        with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as route:
            route.connect((ip, 1900))
            local = route.getsockname()[0]
        super().__init__((local, 0), Stream)
        self.path = "/" + secrets.token_urlsafe(24) + ".mp3"
        self.peer, self.audio = ip, audio
        self.fetched = threading.Event()
        self.url = f"http://{local}:{self.server_port}{self.path}"
        threading.Thread(target=self.serve_forever, args=(0.05,), daemon=True).start()

    def verify_request(self, client, address):
        client.settimeout(6)
        return address[0] == self.peer

    def handle_error(self, *args):
        pass


class Renderer:
    def __init__(self, target):
        self.target = target
        self.server = None
        self.started = False

    def call(self, command, **args):
        service = "RenderingControl" if command == "SetVolume" else "AVTransport"
        kind, url = self.target[service]
        params = "<InstanceID>0</InstanceID>" + "".join(
            f"<{key}>{escape(str(value))}</{key}>" for key, value in args.items())
        envelope = ('<?xml version="1.0" encoding="utf-8"?>'
                    '<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" '
                    's:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/">'
                    f'<s:Body><u:{command} xmlns:u="{kind}">{params}</u:{command}></s:Body></s:Envelope>')
        result = request(url, self.target["ip"], envelope.encode(), kind + "#" + command)
        if result.find(".//{*}Fault") is not None:
            raise OSError("renderer refused command")
        return result

    def volume(self, level):
        if "RenderingControl" in self.target:
            self.call("SetVolume", Channel="Master", DesiredVolume=level)

    def start(self, audio, level):
        self.server = ClipServer(self.target["ip"], audio)
        url = self.server.url
        metadata = ('<DIDL-Lite xmlns="urn:schemas-upnp-org:metadata-1-0/DIDL-Lite/" '
                    'xmlns:dc="http://purl.org/dc/elements/1.1/" '
                    'xmlns:upnp="urn:schemas-upnp-org:metadata-1-0/upnp/">'
                    '<item id="1" parentID="0" restricted="1"><dc:title>在听</dc:title>'
                    '<upnp:class>object.item.audioItem.musicTrack</upnp:class>'
                    f'<res protocolInfo="http-get:*:audio/mpeg:*">{url}</res></item></DIDL-Lite>')
        self.call("SetAVTransportURI", CurrentURI=url, CurrentURIMetaData=metadata)
        self.volume(level)
        self.call("Play", Speed=1)
        self.started = True
        # Some renderers prefetch only a small range while buffering.
        if not self.server.fetched.wait(5):
            raise OSError("renderer did not request audio")

    def close(self):
        try:
            if self.started:
                self.call("Stop")
        finally:
            if self.server:
                self.server.shutdown()
                self.server.server_close()
