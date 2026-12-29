"""Exercise the local pipe and encrypted credential reuse. No board or receiver is used."""
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

SCRIPTS = Path(__file__).resolve().parents[1] / "scripts"


@unittest.skipUnless(os.name == "nt" and shutil.which("pwsh"), "PowerShell 7.6+ on Windows required")
class DashboardUSB(unittest.TestCase):
    def test_common_board_identity(self):
        """Use the actual response parser with synthetic serial I/O."""
        source = (SCRIPTS / 'usb_dashboard.ps1').read_text(encoding="utf-8")
        parser = source[source.index('function Invoke-CommonBoard'):source.index('function Send-Network')]
        ctor = '[IO.Ports.SerialPort]::new($Board.Port,115200)'
        self.assertEqual(parser.count(ctor), 1)
        parser = parser.replace(ctor, '[FakePort]::new()')
        with tempfile.TemporaryDirectory() as tmp:
            test = Path(tmp) / 'check.ps1'
            test.write_text(r"""
$ErrorActionPreference='Stop'
$ReceiverDirectory=$PSScriptRoot
class FakePort {
    [bool]$DtrEnable
    [int]$ReadTimeout
    [int]$WriteTimeout
    [void]Open(){}
    [void]Dispose(){}
    [void]WriteLine([string]$msg){}
    [string]ReadLine(){return $script:reply}
}
""" + parser + r"""
foreach($profileId in 'S3-uart-16','C3-usb-8','S3-usb-4','C3-uart-4','legacy') {
    $identity=if ($profileId -like '*uart*') {'USB\VID_10C4&PID_EA60\test'} else {'USB\VID_303A&PID_1001\test'}
    $board=@{Identity=$identity;Port='FAKE'}
    $reply="TANOKAMI_BOARD_READY 00:11:22:33:44:55 new $profileId"
    $expected=$profileId
    if ($profileId -eq 'legacy') {
        $reply='TANOKAMI_C3_READY 00:11:22:33:44:55 new'
        $expected='C3-usb-4'
    }
    Invoke-CommonBoard $board
    if ($board.Profile -cne $expected -or $board.Fingerprint.Length -ne 64 -or !$board.Common) {throw 'identity'}
    $reply=$reply.Replace('44:55','44:66')
    try {Invoke-CommonBoard $board;throw 'accepted changed MAC'} catch {if($_.Exception.Message -ne 'changed'){throw}}
}
""", encoding='utf-8')
            result = subprocess.run(['pwsh', '-NoProfile', '-File', str(test)], capture_output=True, timeout=35)
            self.assertEqual(result.returncode, 0, result.stderr)

    def test_private_pipe_and_reuse(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            receiver = root / "Receiver"
            receiver.mkdir()
            (root / "packages/esp32/tools/esptool_py").mkdir(parents=True)
            (receiver / "receiver.json").write_text('{"address":"127.0.0.1","port":8443}')
            shutil.copy(SCRIPTS / "setup_esp32.ps1", root)
            script = root / "usb_dashboard.ps1"
            # Replace only I/O boundaries in this private copy. A dummy CLI and COM
            # port prevent physical access even if the mock unexpectedly fails.
            code = (SCRIPTS / script.name).read_text(encoding="utf-8")
            marker = "$failure='tool_error'\n$stage=$null"
            self.assertEqual(code.count(marker), 1)
            code = code.replace(marker, r"""
function Get-Boards { @{Port='COM_FAKE';Identity='fixture'} }
function Get-Cli { if ($plan.Child.Common) { throw 'compiler called' }; return 'fake' }
function Get-WifiReceiverFields($Receiver){
    return @{DEVICE_ID=$Receiver.DeviceId; SERVER_HOST='fixture.host'; SERVER_CA_PEM='fixture-ca'}
}
function Invoke-CommonBoard($Board,[byte[]]$Record){
    if (!$Record) {
        $Board.Fingerprint='B'*64
        $Board.Chip='C3'
        $Board.Common=$true
        return
    }
    $u=[Text.Encoding]::UTF8
    if ($Record.Length -ne 3456 -or $u.GetString($Record,0,6) -cne '試験' -or
        $u.GetString($Record,33,12) -cne 'fixture-only' -or $u.GetString($Record,98,64) -cne ('a'*64) -or
        $u.GetString($Record,355,20) -cne $id -or $u.GetString($Record,376,12) -cne 'fixture.host' -or
        $u.GetString($Record,632,4) -cne '8443' -or $u.GetString($Record,638,10) -cne 'fixture-ca' -or
        $u.GetString($Record,2687,$plan.Manifest.Length) -cne $plan.Manifest) {throw 'USB v2 record'}
}
function Get-WifiBuildHeader($Receiver) {return 'fixture'}
function Build-Sketch($Name,$Board,$Header) {
    if (!$Header.Contains('TANOKAMI_INITIAL_MANIFEST')) { throw 'manifest' }
    return @{Board=$Board}
}
function Write-Board($Board,$Build) {if($Board.Port -ne 'COM_FAKE'){throw 'board'}}
function Set-WifiOnBoard($Port,$DeviceId,$Network,$Key){
    if ($Network.Password -cne 'fixture-only') {throw 'password'}
    $record=New-WifiSettingsRecord $Network $Key
    if ($record.Length -ne 355) {throw 'record'}
}
""" + marker)
            script.write_text(code.replace("if (!$esp) { throw 'tool' }", "$esp='fake'"), encoding="utf-8")
            registry = {}

            def run(packet):
                proc = subprocess.run(
                    ["pwsh", "-NoProfile", "-NonInteractive", "-File", str(script)],
                    cwd=receiver, text=True, encoding="utf-8", capture_output=True,
                    input=json.dumps(packet) + "\nok\n", timeout=25,
                    env={**os.environ, "TEMP": tmp, "TMP": tmp, "ARDUINO_DIRECTORIES_DATA": tmp},
                )
                self.assertNotIn("fixture-only", proc.stdout + proc.stderr)
                self.assertNotIn("a" * 64, proc.stdout + proc.stderr)
                self.assertEqual(proc.returncode, 0, proc.stdout)
                return proc.stdout.splitlines()

            network = {"Ssid": "試験", "Password": "fixture-only"}
            for index in [1, 2]:
                device = f"soil-node-{index:010d}"
                plan = {"ID": device, "Child": {"Identity": "fixture", "Chip": "C3",
                        "Port": "COM_FAKE", "Fingerprint": str(index)}, "Transport": "wifi",
                        "Manifest": "v2|0|soil-kit,0@0123456789abcdef"}
                packet = {"Action": "write", "Plan": plan, "Key": "a" * 64, "Network": network}
                self.assertEqual(run(packet), ["building", "writing", "bind", "connecting", "done"])
                registry[device] = hashlib.sha256(b"a" * 64).hexdigest()
                (receiver / "device-hashes.json").write_text(json.dumps(registry))
                profile = json.loads(run({"Action": "inventory"})[0])["Profiles"]
                self.assertEqual(profile[device], "試験")
                network = {"Profile": device, "Expected": "試験"}
                self.assertNotIn(b"fixture-only", (root / "WiFiSetup" / f"wifi-{device}.dpapi").read_bytes())
            self.assertEqual(run({"Action": "reconnect", "Plan": plan,
                                  "Network": {"Ssid": "試験", "Password": "fixture-only"}}),
                             ["connecting", "done"])

            board = json.loads(run({"Action": "common", "Occupied": []})[0])["Board"]
            self.assertTrue(board["Common"])
            plan.update(ID="soil-node-0000000003", Child=board)
            self.assertEqual(run({"Action": "write", "Plan": plan, "Network": network, "Key": "a" * 64}),
                             ["bind", "connecting", "done"])
            registry[plan["ID"]] = hashlib.sha256(b"a" * 64).hexdigest()
            (receiver / "device-hashes.json").write_text(json.dumps(registry))
            self.assertEqual(run({"Action": "reconnect", "Plan": plan,
                                  "Network": {"Ssid": "試験", "Password": "fixture-only"}}),
                             ["connecting", "done"])
