"""Linux host: python3 tests/cli_unix_smoke.py <unpacked linux-amd64 directory>.

Use a temporary home and simulated service managers. The receiver is real.
The Darwin branch checks the generated plist, not a Darwin executable.
"""
import hashlib
import secrets
import shlex
import sqlite3
import time
import json
import os
import plistlib
import shutil
import re
import socket
import ssl
import subprocess
import sys
import tempfile
from pathlib import Path
from urllib.error import HTTPError
from urllib.request import Request, build_opener, ProxyHandler, HTTPSHandler

ROOT = Path(__file__).resolve().parents[1]

MANAGER = """#!/bin/bash
set -eu
case "$1" in
  --user) shift ;;
  print)
    if [[ $2 == gui/$EUID ]]; then exit 0; fi
    [[ -f $HOME/pid ]] || exit 1
    echo 'state = running'; exit 0 ;;
esac
case "$1" in
  show|daemon-reload) exit 0 ;;
  cat) exit 1 ;;
  enable|start|bootstrap|kickstart)
    [[ ! -e $HOME/fail ]] || exit 1
    "$TEST_ROOT/start.sh" </dev/null >"$HOME/server.log" 2>&1 &
    echo $! > "$HOME/pid" ;;
  disable|bootout)
    if [[ -f $HOME/pid ]]; then kill "$(cat "$HOME/pid")"; rm "$HOME/pid"; fi ;;
  is-active) test -f "$HOME/pid" ;;
  *) exit 2 ;;
esac
"""

PLUTIL = """#!/usr/bin/env python3
import sys, plistlib
path=sys.argv[-1]
with open(path,'rb') as f: plist=plistlib.load(f)
if sys.argv[1]=='-replace':
    obj=plist
    parts=sys.argv[2].split('.')
    for k in parts[:-1]: obj=obj[k]
    key=parts[-1]
    obj[int(key) if key.isnumeric() else key]=sys.argv[4]
    with open(path,'wb') as f: plistlib.dump(plist,f)
"""


def exercise(home, source, mac):
    home.mkdir()
    (home/("Desktop" if mac else "机")).mkdir()
    src = home / "展開 先"
    src.mkdir()
    shutil.copyfile(source / "tanokami", src / "tanokami")
    if mac:
        mac_dir = source.parent / "tanokami-darwin-amd64"
        if (mac_dir/"dashboard.icns").exists():
            shutil.copyfile(mac_dir/"dashboard.icns", src/"dashboard.icns")
        else:
            subprocess.run([sys.executable, ROOT/"scripts/package_release.py",
                            "--dashboard-icon","darwin",src],check=True)
    else:
        shutil.copyfile(source/"dashboard.png", src/"dashboard.png")
    (src / "tanokami").chmod(0o700)
    script = (source / "install.sh").read_text()
    bin_dir = home / "bin"
    bin_dir.mkdir()
    tools = {"systemctl": MANAGER, "launchctl": MANAGER}
    tools["security"] = """#!/bin/bash
case "$1" in
  add-trusted-cert) touch "$HOME/user-trust" ;;
  remove-trusted-cert) rm "$HOME/user-trust" ;;
  *) exit 2 ;;
esac
"""
    tools["google-chrome"] = tools["open"] = '#!/bin/bash\nprintf "%s\\n" "${!#}" >> "$HOME/opened"\n'
    tools["xdg-user-dir"] = '#!/bin/bash\necho "$HOME/机"\n'
    tools["gio"] = '#!/bin/bash\nexit 0\n'
    if mac:
        shutil.copy(ROOT / "scripts/service/macos/com.tanokami.agent.plist", src)
        tools.update(uname="#!/bin/bash\necho Darwin\n", plutil=PLUTIL)
        script = script.replace("/usr/bin/plutil", "plutil")
    for name, content in tools.items():
        (bin_dir / name).write_text(content)
        (bin_dir / name).chmod(0o700)
    installer = src / "install.sh"
    installer.write_text(script)
    installer.chmod(0o700)
    root = home / ("Library/Application Support" if mac else ".local/share") / "TANOKAMI/Receiver"
    unit = home / ("Library/LaunchAgents/com.tanokami.local.plist" if mac else ".config/systemd/user/tanokami-local.service")
    env = dict(HOME=str(home), PATH=f"{bin_dir}:/usr/bin:/bin", TEST_ROOT=str(root),
               TANOKAMI_DB=str(home / "wrong.db"), TANOKAMI_SEED_DEMO="1")

    if "TEST_NSS" in os.environ:
        env["PATH"] = os.environ["TEST_NSS"]+"/usr/bin:"+env["PATH"]
        env["LD_LIBRARY_PATH"] = os.environ["TEST_NSS"]+"/usr/lib/x86_64-linux-gnu"

    def run(*args, code=0):
        p = subprocess.run([installer, *args], env=env, capture_output=True, timeout=45)
        assert p.returncode == code, (args, p.returncode, p.stderr.decode())
        return p.stdout + p.stderr

    run("--bad-option", code=2)
    run("install", code=2)
    run("lan", code=2)
    run("uninstall","--accept-local-ca",code=2)
    run("check")
    run("--check")
    assert not root.exists() and not unit.exists()
    (home / "fail").touch()
    run("--install", code=1)
    assert not root.exists() and not unit.exists()
    (home / "fail").unlink()
    bad_probe = script.replace('grep -Fxi "X-Tanokami-Probe: $marker"', 'grep -Fxi "wrong probe"')
    assert bad_probe != script
    try:
        if not mac and "TEST_HTTPS" in os.environ:
            old=Path(os.environ["TEST_HTTPS"])
            subprocess.run(["bash",old/"install.sh","--silent","--no-open"],env=env,check=True,capture_output=True,timeout=40)
            saved={path:path.read_bytes() for path in [root/"admin.key",root/"pc/ca.pem",root/"device-hashes.json"]}
            database = root / "data/tanokami.db"
            assert database.is_file()
            # Test only this temporary, simulated receiver. Exercise a delayed
            # reading and a change to settings before replacing the executable.
            with sqlite3.connect(database) as con:
                con.execute("UPDATE farm_settings SET farm_name='migration-test'")
                con.execute("INSERT INTO devices(device_id,display_id,registered_at) VALUES('beta3','before',1)")
                con.execute("INSERT INTO readings(device_id,measured_at,received_at,soil_moisture_pct,soil_ph) VALUES('beta3',9,12,0,NULL)")
            con.close()
            # A failed maintenance probe must roll back both files.
            current_binary = (root/"tanokami").read_bytes()
            installer.write_text(bad_probe)
            run("upgrade",code=1)
            installer.write_text(script)
            assert (root/"tanokami").read_bytes() == current_binary
            with sqlite3.connect(database) as con:
                assert con.execute("PRAGMA user_version").fetchone()[0] in (0,1)
                assert con.execute("SELECT count(*) FROM readings").fetchone()==(1,)
            con.close()
            output=run("upgrade")
            assert (root/"tanokami").read_bytes()==(src/"tanokami").read_bytes()
            assert not (root/".db-pending").exists()
            with sqlite3.connect(database) as con:
                assert con.execute("PRAGMA user_version").fetchone()==(1,)
                assert con.execute("SELECT count(*) FROM sensor_configs").fetchone()==(0,)
                assert con.execute("SELECT farm_name FROM farm_settings").fetchone()==("migration-test",)
                assert con.execute("SELECT measured_at,received_at,soil_moisture_pct,soil_ph FROM readings").fetchall()==[(9,12,0,None)]
            con.close()
            assert all(path.read_bytes()==data for path,data in saved.items())
            print("PASS maintenance rollback and upgrade of HTTPS receiver preserving readings, settings, CA and registry")
        elif mac or "TEST_NSS" in os.environ or shutil.which("certutil"):
            output = run("install","--accept-local-ca")
        else:
            output = run("--silent", "--no-open")
        assert "PCのみ".encode() in run("status")
        # A previous upgrade may have switched the binary but not committed
        # the DB. Never report an identical binary as a completed upgrade.
        pending = root / ".db-pending"
        pending.write_text("receiver-backup.abcdefgh")
        assert "前回の更新が未確定".encode() in run("--upgrade", code=1)
        assert pending.read_text() == "receiver-backup.abcdefgh"
        pending.unlink()
        run("--upgrade")
        run("update")
        assert not (root/"usb-launch.html").exists()
        key = root / "admin.key"
        secret = key.read_bytes().strip()
        assert len(secret) == 64 and secret not in output and key.stat().st_mode & 0o777 == 0o600
        assert not (home / "wrong.db").exists()
        if mac:
            plist = plistlib.loads(unit.read_bytes())
            assert plist["ProgramArguments"] == [str(root / "start.sh")]
            assert plist["Label"] == "com.tanokami.local" and plist["WorkingDirectory"] == str(root)
        elif shutil.which("systemd-analyze"):
            subprocess.run(["systemd-analyze", "--user", "verify", str(unit)], check=True,
                           env={**os.environ, "HOME": str(home)})
        if mac or "TEST_NSS" in os.environ or shutil.which("certutil"):
            run("--trust", "--accept-local-ca", "--no-open")
            assert (root / "trusted").is_file()
            if mac:
                assert (home / "user-trust").is_file()
        title = "TANOKAMI ダッシュボード"
        if mac:
            entry = home/"Applications"/(title+".app")
            desktop = home/"Desktop"/entry.name
            assert desktop.is_symlink() and desktop.resolve() == entry
            contents = entry/"Contents"
            info = plistlib.loads((contents/"Info.plist").read_bytes())
            assert (contents/"Resources"/info["CFBundleIconFile"]).read_bytes()[:4] == b"icns"
            click = [desktop/"Contents/MacOS"/info["CFBundleExecutable"]]
        else:
            entry = home/".local/share/applications/com.tanokami.dashboard.desktop"
            desktop = home/"机"/entry.name
            assert entry.read_bytes() == desktop.read_bytes() and os.access(desktop, os.X_OK)
            fields = dict(line.split("=",1) for line in entry.read_text().splitlines() if "=" in line)
            assert fields["Name"] == title and fields["Terminal"] == "false"
            assert Path(fields["Icon"]).read_bytes().startswith(b"\x89PNG")
            click = shlex.split(fields["Exec"])
            assert click == ["/bin/bash","-p",str(root/"dashboard/launch.sh"),"open"]
            if shutil.which("desktop-file-validate"):
                subprocess.run(["desktop-file-validate",entry],check=True)
        assert not (home/"opened").exists()
        if (root/"trusted").exists():
            before_ca = (root/"pc/ca.pem").read_bytes()
            def launch_and_check(command):
                log = home/"opened"
                log.unlink(missing_ok=True)
                subprocess.run(command,env=env,cwd=home,timeout=30,check=True)
                for _ in range(300):
                    if log.exists() and log.stat().st_size: break
                    time.sleep(0.05)
                assert log.read_text().strip() == "https://127.0.0.1:8443/"
            # The downloaded files are no longer on the original path.
            moved = home/"moved"
            src.rename(moved)
            try:
                pid = (home/"pid").read_text()
                gio = shutil.which("gio")
                launch_and_check([gio, "launch", desktop] if gio and not mac else click)
                assert (home/"pid").read_text() == pid
                subprocess.run([bin_dir/"systemctl","--user","disable"],env=env,check=True)
                time.sleep(0.7)
                launch_and_check(click)
                assert (home/"pid").read_text() != pid
            finally:
                moved.rename(src)
            launch_and_check([installer, "open"])
            assert (root/"pc/ca.pem").read_bytes() == before_ca
            assert key.read_bytes().strip()==secret and not (root/"usb-session").exists()
            print("PASS click while running and stopped without ZIP, same CA and credentials")
        desktop.unlink()
        desktop.write_text("foreign")
        run("shortcut")
        assert desktop.read_text()=="foreign"
        desktop.unlink()
        run("shortcut")
        assert desktop.exists()
        if not mac:
            desktop.write_text("edited")
        ca = root / "pc/ca.pem"
        assert (root / "pc/server.key").stat().st_mode & 0o777 == 0o600
        http = build_opener(ProxyHandler({}), HTTPSHandler(context=ssl.create_default_context(cafile=str(ca))))
        run("--pc-only")
        run("--lan","127.0.0.1","--no-open",code=1)
        assert not (root / "lan/enabled").exists()
        with http.open("https://127.0.0.1:8443/api/v1/health",timeout=5) as resp:
            assert resp.headers["X-Tanokami-Setup"]=="unix" and resp.headers["X-Tanokami-Scope"]=="pc"
        health = json.load(http.open("https://127.0.0.1:8443/api/v1/health", timeout=5))
        expected_count = 1 if not mac and "TEST_HTTPS" in os.environ else 0
        assert health["ok"] and health["devices"] == health["readings"] == expected_count
        assert health["db"] == str(root / "data/tanokami.db")
        assert b"TANOKAMI" in http.open("https://127.0.0.1:8443/", timeout=5).read()
        if os.environ.get("TEST_LAN") and (root/"trusted").exists():
            # Only run in a throwaway network namespace with a dummy link.
            ip = os.environ["TEST_LAN"]
            assert ip == "192.168.88.10"
            assert b"dummy" in subprocess.check_output(["ip","-d","link","show","lan0"])
            assert b"default" not in subprocess.check_output(["ip","route"])
            assert ip.encode() in run("networks")
            run("lan",ip,"--accept-local-ca")
            assert ip.encode() in run("status")
            assert not (root/"usb-launch.html").exists()
            run("pc-only")
            assert "PCのみ".encode() in run("--status")
            run("--lan",ip)
            launch = root/"usb-launch.html"
            grant = re.search("#usb=([0-9a-f]{64})",launch.read_text())[1]
            assert launch.stat().st_mode & 0o777 == 0o600
            lan = build_opener(ProxyHandler({}), HTTPSHandler(context=ssl.create_default_context(cafile=str(root/"lan/ca.pem"))))
            remote="https://"+ip+":8443"
            local="https://127.0.0.1:8443"
            headers={"Sec-Fetch-Site":"same-origin","X-Tanokami-UI":"1","Origin":local,"Content-Type":"application/json","X-Tanokami-USB":grant}
            def status(client,origin,path,header=None,method="POST"):
                req=Request(origin+path, data=b"{}" if method=="POST" else None,headers=header or {},method=method)
                try:
                    with client.open(req,timeout=5) as res:
                        return res.status
                except HTTPError as e:
                    return e.code
            usb="/api/v1/usb/begin"
            assert status(lan,remote,"/",method="GET")==404
            assert status(lan,remote,usb,headers)==404
            assert status(lan,remote,"/api/v1/readings")==401
            assert status(http,local,usb,headers)==200
            assert status(http,local,"/api/v1/devices",headers)==401
            assert status(http,local,usb,dict(headers,Origin=remote)) in (401,403)
            assert status(http,local,usb,dict(headers,Forwarded="test"))==401
            run("--usb")
            assert status(http,local,usb,headers)==401
            # Simulate reboot with a provisioned child. Only the digest is persistent.
            synthetic = secrets.token_hex(32)
            registry={"soil-node-0123456789":hashlib.sha256(synthetic.encode()).hexdigest()}
            (root/"device-hashes.json").write_text(json.dumps(registry))
            def manage(cmd):
                subprocess.run([bin_dir/"systemctl","--user",cmd],env=env,check=True)
            manage("disable")
            time.sleep(0.6)
            manage("enable")
            time.sleep(1)
            body=json.dumps(dict(device_id="soil-node-0123456789",sensor_ok=True,moist=28.1)).encode()
            req=Request(remote+"/api/v1/readings",data=body,headers={"Content-Type":"application/json","X-Api-Key":synthetic})
            assert lan.open(req,timeout=5).status==200
            assert json.load(http.open(local+"/api/v1/health",timeout=5))["readings"]==1
            assert synthetic.encode() not in (home/"server.log").read_bytes()
            run("--pc-only")
            assert not launch.exists() and not (root/"lan/enabled").exists()
            run("--lora")
            assert "transport=lora#usb=" in launch.read_text()
            grant = re.search("#usb=([0-9a-f]{64})",launch.read_text())[1]
            headers["X-Tanokami-USB"]=grant
            assert status(http,local,usb,headers)==200
            images=[]
            for role in ("child","gateway"):
                req=Request(local+"/api/v1/usb/radio-images",data=json.dumps({"role":role}).encode(),headers=headers)
                image=json.load(http.open(req,timeout=5))
                assert set(image["profiles"])=={"C3-usb-4","S3-usb-4","S3-usb-8","S3-usb-16"}
                images.append(image["profiles"]["C3-usb-4"][-1])
            assert images[0]!=images[1]
            run("--update")
            assert "sensors.html#usb=" in launch.read_text()
            assert status(http,local,usb,headers)==401
            headers["X-Tanokami-USB"]=re.search("#usb=([0-9a-f]{64})",launch.read_text())[1]
            req=Request(local+"/api/v1/usb/update-info",data=b'{"device":"soil-node-0123456789"}',headers=headers)
            assert json.load(http.open(req,timeout=5))["transport"]=="wifi"
            assert not (root/"lan/enabled").exists()
            print("PASS offline LoRa and registered board update")
            print("PASS private LAN, HTTPS, USB grant, forwarding and revocation")
        run("--install", code=1)
        assert key.read_bytes().strip() == secret
        original = unit.read_bytes()
        unit.write_bytes(b"foreign")
        run("--uninstall", code=1)
        assert unit.read_bytes() == b"foreign"
        unit.write_bytes(original)
        run("uninstall")
        assert not root.exists() and not unit.exists()
        assert not entry.exists()
        if mac:
            assert not desktop.is_symlink()
        else:
            assert desktop.read_text()=="edited"
        assert not (home / "user-trust").exists()
        saved, = root.parent.glob("Saved-*")
        assert (saved / "data/tanokami.db").is_file() and (saved / "admin.key").read_bytes().strip() == secret
        if not mac and "TEST_LAN" in os.environ and "TEST_PREVIOUS" in os.environ:
            previous=Path(os.environ["TEST_PREVIOUS"])
            time.sleep(0.7)
            subprocess.run(["bash", previous/"install.sh"],env=env,check=True,capture_output=True,timeout=40)
            old_key = key.read_bytes()
            db = root/"data/tanokami.db"
            old_start = (root / "start.sh").read_bytes()
            previous_backup = root / "before-https"
            previous_backup.mkdir()
            (previous_backup / "keep").write_bytes(b"previous")
            with sqlite3.connect(db) as conn:
                conn.execute("UPDATE farm_settings SET farm_name='HTTP migration'")
            conn.close()
            installer.write_text(bad_probe)
            assert "元のDBで再開".encode() in run("--lan", "--no-open", code=1)
            installer.write_text(script)
            assert key.read_bytes() == old_key and (root / "start.sh").read_bytes() == old_start
            assert not (root / "pc").exists() and not (root / ".db-pending").exists()
            assert not (root / "device-hashes.json").exists()
            with sqlite3.connect(db) as conn:
                assert conn.execute("PRAGMA user_version").fetchone() == (0,)
            conn.close()
            run("--lan", "--accept-local-ca", "--no-open")
            assert key.read_bytes() == old_key
            assert (previous_backup / "keep").read_bytes() == b"previous"
            archive, = (p.parent for p in root.glob("receiver-backup.*/committed"))
            assert (archive / "start.sh").read_bytes() == old_start
            for path, version in ((db, 1), (archive / "old.db", 0)):
                with sqlite3.connect(path) as conn:
                    assert conn.execute("PRAGMA user_version").fetchone() == (version,)
                    assert conn.execute("SELECT farm_name FROM farm_settings").fetchone() == ("HTTP migration",)
                conn.close()
            run("--uninstall")
            print("PASS upgrade from previous HTTP ZIP")
            time.sleep(0.7)
            run("--lan","--accept-local-ca")
            assert (root/"usb-launch.html").is_file()
            run("--uninstall")
            print("PASS fresh full LAN installation")
            time.sleep(0.7)
            run("--lora","--accept-local-ca")
            assert "transport=lora#usb=" in (root/"usb-launch.html").read_text()
            assert not (root/"lan/enabled").exists()
            run("--uninstall")
            print("PASS fresh LoRa installation")
    finally:
        if (home / "pid").exists():
            subprocess.run([bin_dir / "systemctl", "--user", "disable"], env=env, check=True)
    print("PASS", "Darwin template" if mac else "Linux unit", "install, rollback, health, data retention")


if __name__ == "__main__":
    if sys.platform != "linux" or os.geteuid() == 0:
        sys.exit("Run as a regular Linux user.")
    for target in (False, True):
        with socket.socket() as sock:
            sock.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
            sock.bind(("127.0.0.1", 8443))
        with tempfile.TemporaryDirectory() as d:
            exercise(Path(d) / "test home", Path(sys.argv[1]), target)
