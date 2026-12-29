"""Build the signed OTA catalog from locally compiled, public Wi-Fi images only."""
import base64
import hashlib
import json
from pathlib import Path
import re
import subprocess
import sys

from check_esp32_sdk import check_link
from firmware_distribution import SKETCH, ROOT, DOCS, require
from package_radio import wifi_images

OUTPUT = ROOT / "go/internal/api/ota"
PORTABLE = """#define TANOKAMI_TRANSPORT TANOKAMI_WIFI
#define TANOKAMI_USB_WIFI_SETUP 1
#define TANOKAMI_WIFI_OTA 1
#define TANOKAMI_OTA_PORTABLE 1
#define FIRMWARE_VERSION "0.5.7"
"""


def package(stage):
    public = (OUTPUT / "public.txt").read_bytes()
    require(public in (ROOT / "firmware/soil_node/ota_public_key.h").read_bytes(), "Wrong public key")
    sketch = stage / "portable/soil_node"
    for name in SKETCH:
        require((sketch / name).read_bytes() == (ROOT / "firmware/soil_node" / name).read_bytes(), name)
    require((sketch / "config_local.h").read_text().strip() == PORTABLE.strip(), "Unexpected OTA recipe")
    wifi = wifi_images()
    releases, hashes = {}, []
    for profile, keys in sorted(wifi["profiles"].items()):
        name = profile.rsplit("-", 1)[0]
        entry = releases.setdefault(name, dict(Version="0.8.4", App=wifi["parts"][keys[-1]]["encoded"], Signatures={}))
        require(entry["App"] == wifi["parts"][keys[-1]]["encoded"], "Inconsistent Wi-Fi app")
        entry["Signatures"][profile] = ""
    for chip in ("c3", "s3"):
        build = stage / (chip+"-legacy")
        check_link(build, chip, "soil_node.ino")
        linked = set(re.findall(r"[/\\]([^/\\\s]+\.a)\(", (build / "soil_node.ino.map").read_text(errors="replace")))
        require(linked <= set(json.loads((DOCS / "archives.json").read_bytes())[chip]), "Review legacy dependencies")
        data = (build / "soil_node.ino.bin").read_bytes()
        require(b"usbWifi1" in data and b"otaHost" in data, "Missing portable receiver configuration")
        releases[chip.upper()+"-legacy"] = dict(Version="0.5.7", App=base64.b64encode(data).decode(),
                                               Signatures={chip.upper()+"-usb-4": ""})
    require(len(releases) == 6, "Missing Wi-Fi image")
    for name, entry in releases.items():
        data = base64.b64decode(entry["App"], validate=True)
        require(1024 < len(data) <= 0x140000 and public in data and b"/api/v1/ota/poll" in data
                and entry["Version"].encode() in data and data[12:14] == (b"\x05\0" if name.startswith("C3") else b"\x09\0"),
                "Invalid OTA image " + name)
        require(not re.search(rb"-----BEGIN (?:CERTIFICATE|.*PRIVATE KEY)-----[\r\n]+[A-Za-z0-9+/]{32}|soil-node-[0-9a-f]{10}|[A-Z]:\\Users\\", data), "Private input")
        family = "legacy" if name.endswith("-legacy") else "common"
        for profile in entry["Signatures"]:
            prefix = f"TANOKAMI-OTA-1\n{family}\n{profile}\n{entry['Version']}\n".encode()
            hashes.append(hashlib.sha256(prefix + data).hexdigest())
    require(len(hashes) == 12, "Wrong profile count")
    signatures = subprocess.check_output(["pwsh", "-NoProfile", "-NonInteractive", "-File",
                                          str(ROOT / "scripts/ota_key.ps1")],
                                         input=("\n".join(hashes)+"\n").encode()).decode().splitlines()
    require(len(signatures) == len(hashes), "Incomplete signature set")
    for entry in releases.values():
        for profile in entry["Signatures"]:
            signature = signatures.pop(0)
            require(re.fullmatch("[0-9a-f]{136,144}", signature), "Invalid signature")
            entry["Signatures"][profile] = signature
    temp = OUTPUT / "release.json.new"
    temp.write_bytes(json.dumps(releases, separators=(",", ":")).encode())
    temp.replace(OUTPUT / "release.json")
    print("Signed", len(hashes), "OTA profiles")


if __name__ == "__main__":
    package(Path(sys.argv[1]).resolve())
