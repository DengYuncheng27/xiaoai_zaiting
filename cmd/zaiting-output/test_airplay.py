"""Exercise the installed pyatv packet path without discovering or playing on a device."""

import asyncio
import base64
import hashlib
import json
import plistlib
import unittest
from types import SimpleNamespace
from unittest.mock import AsyncMock, Mock, patch

from pyatv.support.chacha20 import Chacha20Cipher8byteNonce

import lan


class DiscoveryTest(unittest.TestCase):
    def setUp(self):
        self.ip = "192.168.10.5"
        self.raop = Mock(port=7000, properties={b"am": b"QH2P", b"cn": b"0,1"})
        self.raop.name = "AABBCCDDEEFF@Music." + lan.RAOP
        self.raop.parsed_addresses.return_value = [self.ip]
        self.mi = Mock(properties={b"appsData": base64.b64encode(b'{"mico":{"device_id":"one"}}')})
        self.mi.parsed_addresses.return_value = [self.ip]
        self.zc = Mock()
        self.zc.get_service_info.side_effect = lambda kind, name, timeout: self.records.get(name)
        self.d = lan.Discovery(self.zc)
        self.records = {self.raop.name: self.raop, "mi": self.mi}
        self.d.services = {self.raop.name: lan.RAOP, "mi": lan.MIPLAY}
        self.first = self.d.snapshot()
        self.assertTrue(self.first[0]["mirror"])

    def test_cache_renewal_does_not_withdraw_playing_speaker(self):
        # A DNS-SD browse still lists the service but one resolve times out.
        for service in (self.raop.name, "mi"):
            saved = self.records.pop(service)
            self.assertEqual(self.d.snapshot(), self.first)
            self.records[service] = saved
            self.assertEqual(self.d.snapshot(), self.first)

    def test_persistent_loss_expires_even_with_repeated_misses(self):
        del self.records[self.raop.name]
        with patch.object(lan.time, "monotonic", return_value=100) as now:
            self.assertEqual(self.d.snapshot(), self.first)
            now.return_value = 101
            self.assertEqual(self.d.snapshot(), self.first)
            now.return_value = 110
            self.assertEqual(self.d.snapshot(), [])

    def test_later_miss_gets_its_own_deadline(self):
        with patch.object(lan.time, "monotonic", return_value=100) as now:
            self.raop.parsed_addresses.return_value = []
            self.assertEqual(self.d.snapshot(), self.first)
            self.raop.parsed_addresses.return_value = [self.ip]
            self.assertEqual(self.d.snapshot(), self.first)
            now.return_value = 236
            self.raop.parsed_addresses.return_value = []
            self.assertEqual(self.d.snapshot(), self.first)
            self.d.changed_service(self.zc, lan.RAOP, self.raop.name, lan.ServiceStateChange.Removed)
            self.assertEqual(self.d.snapshot(), [])

    def test_different_speaker_at_old_address(self):
        del self.records[self.raop.name]
        self.mi.properties[b"appsData"] = base64.b64encode(b'{"mico":{"device_id":"two"}}')
        self.assertEqual(self.d.snapshot(), [])
        self.records[self.raop.name] = self.raop
        new, = self.d.snapshot()
        self.assertEqual(new["mirror"], lan.digest("two")[:16])

    def test_refresh_retries_before_normal_scan(self):
        del self.records[self.raop.name]
        self.d.changed = Mock()
        self.d.changed.wait.side_effect = StopIteration
        with (patch.object(lan, "ServiceBrowser"), patch.object(lan, "emit") as publish,
              patch.object(self.d, "refresh"), self.assertRaises(StopIteration)):
            self.d.run()
        publish.assert_called_once_with(self.first)
        self.d.changed.wait.assert_called_once_with(timeout=1)

    def test_changed_target_and_password_are_not_hidden_by_cache(self):
        self.raop.parsed_addresses.return_value = ["192.168.10.6"]
        new, = self.d.snapshot()
        self.assertEqual(json.loads(new["target"])["ip"], "192.168.10.6")
        self.assertFalse(new["mirror"])
        self.raop.properties[b"pw"] = b"true"
        self.assertEqual(self.d.snapshot(), [])


def client(model="QH2P", codecs="0,1", features="0xC05F8A00,0x801C340"):
    service = lan.ManualService("test", lan.Protocol.RAOP, 7000,
                                {"am": model, "cn": codecs, "ft": features})
    return lan.raop_client(Mock(), service)


class AirPlayTest(unittest.IsolatedAsyncioTestCase):
    async def test_codec_selection(self):
        self.assertIs(type(client()._protocol), lan.AlacAirPlayV2)
        for other in (client(model="other"), client(codecs="0,11"), client(codecs="")):
            self.assertIs(type(other._protocol), lan.airplayv2.AirPlayV2)
            self.assertIs(type(other.rtsp), lan.RtspSession)
        self.assertIs(type(client(features="0x0")._protocol), lan.airplayv1.AirPlayV1)

    async def test_setup_and_encrypted_packet(self):
        sender = client()
        protocol = sender._protocol
        key = bytes(range(32))
        protocol._verifier = Mock()
        protocol._verifier.encryption_keys.return_value = (key, key)
        response = {"streams": [{"controlPort": 1234, "dataPort": 1235}]}
        with patch.object(lan.RtspSession, "setup") as setup:
            setup.return_value.body = plistlib.dumps(response, fmt=plistlib.FMT_BINARY)
            await sender.rtsp.setup(body={"timingProtocol": "NTP"})
            self.assertEqual(setup.call_args.kwargs["body"], {"timingProtocol": "NTP"})
            await protocol.setup_audio_stream(1236)
            stream, = setup.call_args.kwargs["body"]["streams"]
            self.assertEqual((stream["ct"], stream["audioFormat"], stream["sr"], stream["spf"]),
                             (2, 0x40000, 44100, 352))
        header = bytes(range(12))
        pcm = hashlib.shake_256(b"ALAC stereo").digest(1408)
        transport = Mock()
        _, packet = await protocol.send_audio_packet(transport, header, pcm)
        transport.sendto.assert_called_once_with(packet)
        self.assertEqual(packet[:12], header)
        frame = Chacha20Cipher8byteNonce(key, key).decrypt(packet[12:-8], packet[-8:], header[4:])
        # FFmpeg's ALAC encoder, one 352-frame s16be stereo input, CAF data payload.
        self.assertEqual(hashlib.sha256(frame).hexdigest(),
                         "03928a2be9bd61f8ab988880ab3c18a9e39949b84461f3acb9f291551a9061a1")
        with self.assertRaises(ValueError):
            lan.alac_frame(pcm[:-1])

    async def asyncSetUp(self):
        self.player = lan.AirPlay({"ip": "127.0.0.1", "port": 7000, "id": "test", "props": {}})
        self.addAsyncCleanup(self.player.close)

    async def test_ready_requires_non_padding_packet(self):
        entered = asyncio.Event()
        ctx = SimpleNamespace(head_ts=452, start_ts=100, padding_sent=352)

        async def stream(data, volume):
            self.player.client = SimpleNamespace(context=ctx, set_volume=AsyncMock())
            entered.set()
            await asyncio.Future()

        self.player.stream = stream
        start = asyncio.create_task(self.player.start(b"", 8))
        await asyncio.wait_for(entered.wait(), 1)
        await asyncio.sleep(0.1)
        self.assertFalse(start.done())
        ctx.head_ts += 352
        await asyncio.wait_for(start, 1)
        await self.player.check(0)
        self.player.client.set_volume.assert_awaited_once_with(-144.0)
        await self.player.close()
        self.assertTrue(self.player.task.cancelled())

    async def test_early_disconnect(self):
        sender = Mock(context=lan.StreamContext(), initialize=AsyncMock(),
                      set_volume=AsyncMock(), send_audio=AsyncMock())
        with (patch.object(lan, "http_connect") as connect,
              patch.object(lan, "open_source") as source,
              patch.object(lan, "raop_client", return_value=sender)):
            connect.return_value = Mock()
            with self.assertRaisesRegex(OSError, "closed early"):
                await self.player.start(b"", 8)
            sender.close.assert_called_once()
            source.return_value.close.assert_awaited_once()
            connect.return_value.close.assert_called_once()

    async def test_rejected_mute_does_not_start_audible_stream(self):
        sender = Mock(context=lan.StreamContext(), initialize=AsyncMock(),
                      set_volume=AsyncMock(side_effect=lan.HttpError("too early", 455)),
                      send_audio=AsyncMock())
        with (patch.object(lan, "http_connect", return_value=Mock()),
              patch.object(lan, "open_source"),
              patch.object(lan, "raop_client", return_value=sender)):
            with self.assertRaises(lan.HttpError):
                await self.player.start(b"", 0)
            sender.send_audio.assert_not_awaited()
