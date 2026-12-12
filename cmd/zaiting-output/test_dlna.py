"""A loopback AVTransport/RenderingControl receiver. No network search."""

import http.client
import http.server
import threading
import unittest
from unittest.mock import patch
from urllib.parse import urlsplit
import xml.etree.ElementTree as ET

import dlna


class MockSpeaker(http.server.BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_GET(self):
        self.reply(b"""<root xmlns="urn:schemas-upnp-org:device-1-0"><device>
        <friendlyName>Study &amp; Home</friendlyName><UDN>uuid:local-test</UDN>
        <deviceType>urn:schemas-upnp-org:device:MediaRenderer:1</deviceType>
        <serviceList>
        <service><serviceType>urn:schemas-upnp-org:service:AVTransport:1</serviceType>
        <controlURL>/av</controlURL></service>
        <service><serviceType>urn:schemas-upnp-org:service:RenderingControl:1</serviceType>
        <controlURL>/levels</controlURL></service>
        </serviceList></device></root>""")

    def reply(self, body):
        self.send_response(200)
        self.send_header("Content-Type", "text/xml")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_POST(self):
        data = ET.fromstring(self.rfile.read(int(self.headers["Content-Length"])))
        service, command = self.headers["SOAPACTION"].strip('"').split("#")
        self.server.events.append((self.path, command))
        if command == "SetAVTransportURI":
            self.server.uri = urlsplit(data.findtext(".//CurrentURI"))
            ET.fromstring(data.findtext(".//CurrentURIMetaData"))
        if command == "Play":
            self.server.sample = self.server.fetch("GET", {"Range": "bytes=2-8"})
        if command == "SetVolume":
            self.server.level = int(data.findtext(".//DesiredVolume"))
        self.reply(f'<s:Body xmlns:s="test"><u:{command}Response xmlns:u="{service}"/></s:Body>'.encode())


class Loopback(http.server.ThreadingHTTPServer):
    def fetch(self, method, headers=None, bad=False):
        conn = http.client.HTTPConnection(self.uri.hostname, self.uri.port, timeout=2)
        try:
            conn.request(method, "/not-the-token" if bad else self.uri.path, headers=headers or {})
            reply = conn.getresponse()
            return reply.status, reply.getheader("Content-Length"), reply.read()
        finally:
            conn.close()


class DLNATest(unittest.TestCase):
    def test_origin(self):
        for url in ("file:///secret", "https://10.1.1.2/control", "http://10.1.1.3/",
                    "http://host.test/", "http://user@10.1.1.2/", "http://127.0.0.1/"):
            with self.assertRaises(ValueError):
                dlna.address(url, "10.1.1.2")
        self.assertFalse(dlna.private("127.0.0.1"))
        self.assertFalse(dlna.private("169.254.1.1"))
        self.assertTrue(dlna.private("192.168.1.2"))

    @patch("dlna.private", lambda ip: ip == "127.0.0.1")
    def test_handoff(self):
        with Loopback(("127.0.0.1", 0), MockSpeaker) as speaker:
            speaker.events = []
            threading.Thread(target=speaker.serve_forever, daemon=True).start()
            ip, port = speaker.server_address
            uid, name, target = dlna.describe(f"http://{ip}:{port}/desc", ip)
            self.assertEqual((uid, name), ("uuid:local-test", "Study & Home"))
            player = dlna.Renderer(target)
            data = bytes(range(100))
            try:
                player.start(data, 12)
                self.assertEqual(speaker.level, 12)
                self.assertEqual(speaker.sample, (206, "7", data[2:9]))
                self.assertEqual(speaker.fetch("HEAD"), (200, "100", b""))
                self.assertEqual(speaker.fetch("GET"), (200, "100", data))
                self.assertEqual(speaker.fetch("GET", {"Range": "bytes=-5"})[2], data[-5:])
                self.assertEqual(speaker.fetch("GET", {"Range": "bytes=50-"})[2], data[50:])
                self.assertEqual(speaker.fetch("GET", {"Range": "bytes=98-101"})[2], data[98:])
                self.assertEqual(speaker.fetch("GET", {"Range": "bytes=100-101"})[0], 416)
                self.assertEqual(speaker.fetch("GET", bad=True)[0], 404)
                player.volume(15)
                self.assertEqual(speaker.level, 15)
            finally:
                player.close()
                speaker.shutdown()
            self.assertEqual(speaker.events, [
                ("/av", "SetAVTransportURI"), ("/levels", "SetVolume"), ("/av", "Play"),
                ("/levels", "SetVolume"), ("/av", "Stop")])
            with self.assertRaises(OSError):
                speaker.fetch("GET")


if __name__ == "__main__":
    unittest.main()
