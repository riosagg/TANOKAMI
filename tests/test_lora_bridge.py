"""Verify the USB adapter's line and HTTPS-request contract using a loopback fixture."""

import http.server
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile
import threading
import unittest


PWSH = shutil.which("pwsh")
SCRIPT = Path(__file__).resolve().parents[1] / "scripts" / "receive_lora.ps1"
DEVICE = "soil-node-02"
KEY = "local-bridge-test-credential"


@unittest.skipUnless(PWSH, "PowerShell 7.6 LTS以上が必要です")
class TestLoraBridge(unittest.TestCase):
    def run_bridge(self, rows, responses, reveal_status=False):
        requests = []
        requested_configs = []
        responses = iter(responses)

        class Handler(http.server.BaseHTTPRequestHandler):
            def do_POST(self):
                body = self.rfile.read(int(self.headers["Content-Length"]))
                requests.append((self.path, self.headers.get("X-Api-Key"), body))
                requested_configs.append(self.headers.get("X-Tanokami-Sensor-Config"))
                status, content, *manifest = next(responses, (500, {}))
                response = json.dumps(content).encode()
                self.send_response(status)
                if status == 307:
                    self.send_header("Location", "/unexpected")
                if manifest:
                    self.send_header("X-Tanokami-Sensor-Config", manifest[0])
                if len(manifest) > 1:
                    self.send_header("X-Tanokami-Replay", manifest[1])
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(response)))
                self.end_headers()
                self.wfile.write(response)

            def log_message(self, *_args):
                pass

        with http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler) as server:
            thread = threading.Thread(target=server.serve_forever, daemon=True)
            thread.start()
            try:
                with tempfile.TemporaryDirectory() as directory:
                    source = Path(directory, "readings.ndjson")
                    source.write_text("\n".join(rows) + "\n", encoding="utf-8")
                    env = {**os.environ, "TANOKAMI_LORA_DEVICE_KEYS": json.dumps({DEVICE: KEY})}
                    origin = f"http://127.0.0.1:{server.server_port}"
                    command = [PWSH, "-NoProfile", "-NonInteractive"]
                    if reveal_status:
                        env.update(TANOKAMI_LORA_DEVICE_KEYS="{}", BRIDGE_SETUP_KEY=KEY, BRIDGE_SCRIPT=str(SCRIPT),
                                   BRIDGE_ORIGIN=origin, BRIDGE_NODE=DEVICE, BRIDGE_SAMPLE=str(source))
                        command += ["-Command", "& $env:BRIDGE_SCRIPT -Receiver $env:BRIDGE_ORIGIN "
                                    "-DeviceId $env:BRIDGE_NODE -InputFile $env:BRIDGE_SAMPLE "
                                    "-DeviceKey (ConvertTo-SecureString $env:BRIDGE_SETUP_KEY -AsPlainText) -ShowMeasurementStatus"]
                    else:
                        command += ["-File", str(SCRIPT), "-Receiver", origin, "-DeviceId", DEVICE, "-InputFile", str(source)]
                    result = subprocess.run(
                        command,
                        env=env, capture_output=True, text=True, encoding="utf-8",
                        errors="replace", timeout=15,
                    )
            finally:
                server.shutdown()
                thread.join()
        self.assertNotIn(KEY, result.stdout + result.stderr)
        self.requested_configs = requested_configs
        return result, requests

    @staticmethod
    def reading(**changes):
        reading = {"device_id": DEVICE, "boot_id": "b-test", "sequence": 42,
                   "site_id": "東の畝", "soil_temperature_c": 18.6, "soil_ph": None, "sensor_ok": True}
        return json.dumps({**reading, **changes}, ensure_ascii=False)

    def test_preserves_payload_and_retries_same_reading(self):
        row = self.reading()
        result, requests = self.run_bridge([row], [(503, {}), (200, {"ok": True, "duplicate": True})])
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertEqual(requests, [("/api/v1/readings", KEY, row.encode())] * 2)

    def test_rejects_unknown_node_and_archive_and_keeps_reading(self):
        row = self.reading(sequence=43)
        invalid = [self.reading(device_id="soil-node-03"), self.reading(received_at="2026-12-01"),
                   self.reading(sequence=None), json.dumps({"readings": []}), "[" + row + "]"]
        result, requests = self.run_bridge(invalid + [row], [(200, {"ok": True, "accepted": 1})])
        self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
        self.assertEqual(requests, [("/api/v1/readings", KEY, row.encode())])

    def test_does_not_follow_redirect_or_expose_response(self):
        result, requests = self.run_bridge([self.reading()], [(307, {"detail": KEY})])
        self.assertEqual(result.returncode, 1)
        self.assertTrue(requests)
        self.assertTrue(all(path == "/api/v1/readings" for path, _, _ in requests))

    def test_gateway_receipt_carries_v2_config_for_a_committed_duplicate(self):
        row = self.reading()
        manifest = "v2|8|sht3x,0@0123456789abcdef"
        exchange = "DATA\t0002\t0123456789abcdef\t"
        result, requests = self.run_bridge([exchange + DEVICE + "\t" + row],
                                           [(200, {"ok": True, "duplicate": True}, manifest)])
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertEqual(requests, [("/api/v1/readings", KEY, row.encode())])
        self.assertEqual(self.requested_configs, ["2"])
        self.assertRegex(result.stdout, r"ACK\t0002\t0123456789abcdef\tA\t[0-9]{10}\t" + re.escape(manifest))

    def test_replay_needs_positive_storage_confirmation(self):
        row = self.reading(schema_version=2, timestamp="2026-12-18T08:00:00+09:00")
        lines = [f"DATA\t0002\t{i:016x}\t{DEVICE}\t{row}" for i in range(1, 4)]
        ok = {"ok": True, "accepted": 1}
        result, requests = self.run_bridge(lines, [(200, ok), (422, {}), (200, ok, "v2|0", "stored")])
        self.assertEqual(len(requests), 3)
        acks = [line for line in result.stdout.splitlines() if line.startswith("ACK\t")]
        self.assertEqual(len(acks), 1)
        self.assertTrue(acks[0].startswith("ACK\t0002\t0000000000000003\tA\t"))

    def test_gateway_scope_and_terminal_vs_transient_failure(self):
        row = self.reading()
        wrong_peer = "DATA\t0003\t0123456789abcdef\tsoil-node-03\t" + row
        bad_reading = "DATA\t0002\t1123456789abcdef\t" + DEVICE + "\t" + row
        temporary = "DATA\t0002\t2123456789abcdef\t" + DEVICE + "\t" + row
        result, requests = self.run_bridge([wrong_peer, bad_reading, temporary], [(422, {}), (503, {}), (503, {})])
        self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
        self.assertEqual(requests, [("/api/v1/readings", KEY, row.encode())] * 3)
        self.assertEqual([line for line in result.stdout.splitlines() if line.startswith("ACK\t")],
                         ["ACK\t0002\t1123456789abcdef\tR"])

    def test_setup_passes_a_secure_key_and_shows_measurement_status(self):
        missing = self.reading(soil_temperature_c=None)
        zero = self.reading(sequence=43, soil_temperature_c=None, sensor_values={"illuminance": 0})
        accepted = (200, {"ok": True, "accepted": 1})
        result, requests = self.run_bridge([missing, zero], [accepted, accepted], reveal_status=True)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertEqual(requests, [("/api/v1/readings", KEY, row.encode()) for row in (missing, zero)])
        self.assertIn("受付完了（計測値は欠測）", result.stdout)
        self.assertIn("受付完了（計測値あり）", result.stdout)
