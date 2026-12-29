"""Check local USB setup on Windows using synthetic receiver files and a fake compiler."""

import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest


PWSH = shutil.which("pwsh")
SCRIPT = Path(__file__).resolve().parents[1] / "scripts" / "setup_esp32.ps1"
DEVICE = "soil-test-lora"
KEY = "local-wizard-fixture-credential"
COMPILER = r"""
if ($args[0] -cne 'compile' -or '--port' -in $args) { exit 91 }
$sketch = $args[-1]
$role = Split-Path -Leaf $sketch
$run = Split-Path -Parent $sketch
$output = $args[[Array]::IndexOf($args, '--build-path') + 1]
if ((Split-Path -Parent $output) -ne $run -or $env:TEMP -ne (Join-Path $run 'temp') -or
    $env:TMP -ne $env:TEMP -or $env:TMPDIR -ne $env:TEMP) { exit 96 }
[IO.File]::WriteAllText((Join-Path $env:TEMP "$role.tmp"), 'compiler temporary file')
[IO.File]::WriteAllText((Join-Path $output 'libraries.cache'),
    '["packages/esp32/hardware/esp32/3.3.13/cores/esp32","variant"]')
$header = Get-Content -LiteralPath (Join-Path $sketch 'config_local.h') -Raw
if ($header.Contains($env:TANOKAMI_SETUP_TEST_KEY) -or
    !$header.Contains('"' + $env:TANOKAMI_SETUP_TEST_DEVICE + '"')) { exit 92 }
if ($env:TANOKAMI_SETUP_TEST_TRANSPORT -eq 'WiFi') {
    if ($role -ne 'soil_node' -or
        $header -notmatch '#define TANOKAMI_TRANSPORT TANOKAMI_WIFI\b' -or
        $header -notmatch '#define TANOKAMI_USB_WIFI_SETUP 1\b' -or
        $header -notmatch '#define SERVER_HOST "127\.0\.0\.1"' -or
        $header -notmatch '#define SERVER_PORT 8443\b' -or
        $header -notmatch '#define TANOKAMI_WIFI_OTA 1\b' -or
        $header -notmatch '#define FIRMWARE_VERSION "0\.5\.7"' -or
        $header -notmatch 'BEGIN CERTIFICATE' -or
        $header -match '#define (API_KEY|WIFI_SSID|WIFI_PASS)\b') { exit 93 }
} else {
    if ($role -eq 'soil_node' -and $header -notmatch '#define TANOKAMI_TRANSPORT TANOKAMI_LORA') { exit 94 }
    if ($header -notmatch '"([0-9a-f]{64})"') { exit 95 }
    $hash = [Convert]::ToHexString([Security.Cryptography.SHA256]::HashData([Text.Encoding]::UTF8.GetBytes($Matches[1])))
}
$board = $args[[Array]::IndexOf($args, '--fqbn') + 1]
@{role=$role; hash=$hash; board=$board} | ConvertTo-Json -Compress |
    Add-Content -LiteralPath $env:TANOKAMI_SETUP_TEST_LOG
Write-Host $header  # Simulate a compiler quoting a private source line.
exit 0
"""


@unittest.skipUnless(sys.platform == "win32" and PWSH, "Windows と PowerShell 7.6 LTS以上が必要です")
class TestLoraSetup(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.base = Path(temp.name)
        self.receiver = self.base / "receiver"
        self.state = self.base / "state"
        self.calls = self.base / "calls.jsonl"
        self.cli = self.base / "compile_fixture.ps1"
        self.cli.write_text(COMPILER, encoding="utf-8")
        profile = self.receiver / "firmware" / "soil_node"
        profile.mkdir(parents=True)
        (self.receiver / "receiver.json").write_text(json.dumps({
            "address": "127.0.0.1", "port": 8443, "device_id": DEVICE,
        }), encoding="utf-8")
        (profile / "config_local.h").write_text(
            f'#define DEVICE_ID "{DEVICE}"\n#define API_KEY "{KEY}"\n', encoding="utf-8")
        self.hash_file = self.receiver / "device-hashes.json"
        self.hash_file.write_text(json.dumps({DEVICE: hashlib.sha256(KEY.encode()).hexdigest()}), encoding="utf-8")

    def build(self, transport="LoRa"):
        env = {**os.environ, "TANOKAMI_SETUP_TEST_LOG": str(self.calls),
               "TANOKAMI_SETUP_TEST_KEY": KEY, "TANOKAMI_SETUP_TEST_DEVICE": DEVICE,
               "TANOKAMI_SETUP_TEST_TRANSPORT": transport}
        result = subprocess.run([PWSH, "-NoProfile", "-NonInteractive", "-File", str(SCRIPT),
                                 "-Action", "BuildOnly", "-Transport", transport, "-NodeBoard", "S3",
                                 *(["-GatewayBoard", "XIAO"] if transport == "LoRa" else []),
                                 "-ReceiverDirectory", str(self.receiver), "-StateDirectory", str(self.state),
                                 "-ArduinoCli", str(self.cli)], env=env, capture_output=True, encoding="utf-8",
                                errors="replace", timeout=25)
        self.assertNotIn(KEY, result.stdout + result.stderr)
        self.assertNotIn("#define LORA_KEY_HEX", result.stdout + result.stderr)
        return result

    def test_unreviewed_arduino_core_is_rejected(self):
        self.cli.write_text(COMPILER.replace("3.3.13", "3.3.12"), encoding="utf-8")
        result = self.build()
        self.assertEqual(result.returncode, 1)
        self.assertIn("Arduino-ESP32 3.3.13", result.stdout + result.stderr)

    def test_pair_has_same_radio_key_and_keeps_it_for_a_retry(self):
        result = self.build()
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        files = list(self.state.iterdir())
        self.assertEqual([item.name for item in files], [DEVICE + ".dpapi"])
        stored = files[0].read_bytes()
        result = self.build()
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertEqual(stored, files[0].read_bytes())
        rows = [json.loads(line) for line in self.calls.read_text(encoding="utf-8").splitlines()]
        self.assertEqual([row["role"] for row in rows], ["soil_node", "lora_gateway"] * 2)
        self.assertEqual(len({row["hash"] for row in rows}), 1)
        self.assertEqual(rows[0]["board"], "esp32:esp32:esp32s3:CDCOnBoot=cdc,EraseFlash=none")
        self.assertEqual(rows[1]["board"], "esp32:esp32:XIAO_ESP32C3:EraseFlash=none")

    def test_mismatched_local_api_key_stops_before_creating_or_writing(self):
        self.hash_file.write_text(json.dumps({DEVICE: "0" * 64}), encoding="utf-8")
        result = self.build()
        self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
        self.assertIn("送信用キーが受信機の登録内容と一致しません", result.stdout)
        self.assertFalse(self.state.exists())
        self.assertFalse(self.calls.exists())

    def test_wifi_builds_only_the_child_with_a_public_ca_and_no_credentials(self):
        tls = self.receiver / "tls"
        tls.mkdir()
        subprocess.run([PWSH, "-NoProfile", "-NonInteractive", "-Command", r"""
            $key = [Security.Cryptography.ECDsa]::Create()
            $request = [Security.Cryptography.X509Certificates.CertificateRequest]::new(
                'CN=127.0.0.1', $key, [Security.Cryptography.HashAlgorithmName]::SHA256)
            $cert = $request.CreateSelfSigned([DateTimeOffset]::Now.AddMinutes(-1), [DateTimeOffset]::Now.AddHours(1))
            [IO.File]::WriteAllText($env:TANOKAMI_SETUP_TEST_CERT, $cert.ExportCertificatePem())
            """], env={**os.environ, "TANOKAMI_SETUP_TEST_CERT": str(tls / "receiver-ca.pem")},
            check=True, capture_output=True, timeout=15)
        result = self.build("WiFi")
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertEqual(list(self.state.iterdir()), [])
        rows = [json.loads(line) for line in self.calls.read_text(encoding="utf-8").splitlines()]
        self.assertEqual([row["role"] for row in rows], ["soil_node"])

    def test_wifi_settings_use_utf8_and_fixed_nul_terminated_usb_fields(self):
        result = subprocess.run([PWSH, "-NoProfile", "-NonInteractive", "-Command", r"""
            $ErrorActionPreference = 'Stop'
            $tokens = $errors = $null
            $ast = [Management.Automation.Language.Parser]::ParseFile(
                $env:TANOKAMI_SETUP_TEST_SCRIPT, [ref]$tokens, [ref]$errors)
            if ($errors) { throw 'invalid script' }
            foreach ($name in 'Test-WifiSettings', 'New-WifiSettingsRecord') {
                $function = $ast.Find({
                    $args[0] -is [Management.Automation.Language.FunctionDefinitionAst] -and
                    $args[0].Name -eq $name
                }, $false)
                . ([scriptblock]::Create($function.Extent.Text))
            }
            function Read-Field($Bytes, $Offset, $Width) {
                return [Text.Encoding]::UTF8.GetString($Bytes, $Offset, $Width).TrimEnd([char]0)
            }
            $network = @{ Ssid = ('畑' * 10 + '01'); Password = 'pass"\word' }
            $key = ConvertTo-SecureString ('k' * 256) -AsPlainText -Force
            try {
                if (!(Test-WifiSettings $network)) { throw 'valid Wi-Fi profile refused' }
                $record = New-WifiSettingsRecord $network $key
                if ($record -isnot [byte[]] -or $record.Length -ne 355 -or
                    $record[32] -ne 0 -or $record[97] -ne 0 -or $record[354] -ne 0 -or
                    (Read-Field $record 0 33) -cne $network.Ssid -or
                    (Read-Field $record 33 65) -cne $network.Password -or
                    (Read-Field $record 98 257) -cne ('k' * 256)) {
                    throw 'invalid USB settings record'
                }
                $network.Ssid += 'A'
                if (Test-WifiSettings $network) { throw 'SSID over 32 bytes accepted' }
            } finally {
                $key.Dispose()
            }
            """], env={**os.environ, "TANOKAMI_SETUP_TEST_SCRIPT": str(SCRIPT)},
            capture_output=True, encoding="utf-8", errors="replace", timeout=15)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_local_menu_chooses_the_requested_registered_device(self):
        digest = hashlib.sha256(KEY.encode()).hexdigest()
        self.hash_file.write_text(json.dumps({DEVICE: digest, "soil-test-second": "f" * 64}), encoding="utf-8")
        result = subprocess.run([PWSH, "-NoProfile", "-NonInteractive", "-Command", r"""
            $ErrorActionPreference = 'Stop'
            $tokens = $errors = $null
            $ast = [Management.Automation.Language.Parser]::ParseFile(
                $env:TANOKAMI_SETUP_TEST_SCRIPT, [ref]$tokens, [ref]$errors)
            if ($errors) { throw 'invalid script' }
            foreach ($name in 'Read-Receiver', 'Read-Menu') {
                $function = $ast.Find({
                    $args[0] -is [Management.Automation.Language.FunctionDefinitionAst] -and
                    $args[0].Name -eq $name
                }, $false)
                . ([scriptblock]::Create($function.Extent.Text))
            }
            function Read-Host { return '2' }
            $ReceiverDirectory = $env:TANOKAMI_SETUP_TEST_RECEIVER
            $Action = 'Setup'
            $receiver = Read-Receiver
            if ($receiver.DeviceId -ne 'soil-test-second' -or $receiver.Digest -ne ('f' * 64)) {
                throw 'wrong registered child'
            }
            $Action = 'BuildOnly'
            if ((Read-Receiver).DeviceId -ne $env:TANOKAMI_SETUP_TEST_DEVICE) { throw 'wrong default child' }
            """], env={**os.environ, "TANOKAMI_SETUP_TEST_SCRIPT": str(SCRIPT),
                       "TANOKAMI_SETUP_TEST_RECEIVER": str(self.receiver), "TANOKAMI_SETUP_TEST_DEVICE": DEVICE},
            capture_output=True, encoding="utf-8", errors="replace", timeout=15)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
