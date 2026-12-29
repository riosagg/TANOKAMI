"""Create the platform ZIP from its distribution manifest and preserve Unix modes."""

import base64
import hashlib
import json
import os
import re
import shutil
import stat
import struct
import subprocess
import sys
import tempfile
import zipfile
from pathlib import Path

if __package__:
    from . import package_radio
    from .check_esp32_sdk import check_application
else:
    import package_radio
    from check_esp32_sdk import check_application


PLATFORMS = {
    "windows": (
        "tanokami.exe", "install-service.ps1", "uninstall-service.ps1",
        "Windows-Admin.ps1", "Windows-Admin.cmd",
    ),
    "darwin": ("tanokami", "install.sh", "dashboard.icns", "Install.command", "com.tanokami.agent.plist", "install-service.command", "uninstall-service.command"),
    "linux": ("tanokami", "install.sh", "dashboard.png", "tanokami.service", "install-service.sh", "uninstall-service.sh"),
}

SOURCE_ROOT = Path(__file__).resolve().parents[1]
GUIDE = "はじめに.txt"
NOTICES = "THIRD_PARTY_NOTICES.txt"
FIRMWARE_DOCS = ("firmware-notices.txt", "firmware-source.zip")
WINDOWS_USB_SETUP = (
    "Setup-ESP32.cmd",
    "Setup-LoRa.cmd",
    "scripts/setup_esp32.ps1",
    "scripts/usb_dashboard.ps1",
    "scripts/register_esp32_links.ps1",
    "scripts/receive_lora.ps1",
    "firmware/soil_node/soil_node.ino",
    "firmware/soil_node/config.h",
    "firmware/soil_node/config_lora.example.h",
    "firmware/soil_node/model_catalog.h",
    "firmware/soil_node/model_reader.cpp",
    "firmware/soil_node/model_reader.h",
    "firmware/soil_node/model_signals.h",
    "firmware/soil_node/measurement_log.h",
    "firmware/soil_node/usb_wifi_setup.h",
    "firmware/soil_node/wifi_ota.h",
    "firmware/soil_node/ota_public_key.h",
    "firmware/soil_node/sensor_pins.h",
    "firmware/lora_gateway/lora_gateway.ino",
    "firmware/lora_gateway/config_local.example.h",
    "firmware/libraries/TanokamiLoRa/library.properties",
    "firmware/libraries/TanokamiLoRa/src/LoRaPacket.cpp",
    "firmware/libraries/TanokamiLoRa/src/LoRaPacket.h",
    "firmware/libraries/TanokamiLoRa/src/TanokamiLoRa.cpp",
    "firmware/libraries/TanokamiLoRa/src/TanokamiLoRa.h",
)


def checked_file(root, name):
    # This helper is also used by source packaging on Windows and Unix.
    name = str(name)
    if (not name or any(ch in name for ch in "\\:\x00\r\n") or
            any(part in ("", ".", "..") for part in name.split("/"))):
        raise ValueError("Invalid distribution path")
    path = root
    for part in Path(name).parts:
        path = path / part
        info = path.lstat()
        if stat.S_ISLNK(info.st_mode) or getattr(info, "st_file_attributes", 0) & stat.FILE_ATTRIBUTE_REPARSE_POINT:
            raise ValueError(f"Linked distribution entry: {path}")
    if not stat.S_ISREG(info.st_mode):
        raise ValueError(f"Distribution entry is not a file: {path}")
    return path


def go_output(*args):
    env = dict(os.environ, GOPROXY="off")
    return subprocess.check_output(["go", *args], cwd=SOURCE_ROOT / "go", env=env, encoding="utf-8").strip()


def notices(binary):
    """Use linked modules only. Never copy the module cache or its local paths."""
    info = json.loads(go_output("version", "-m", "-json", str(binary.resolve())))
    env = json.loads(go_output("env", "-json", "GOROOT", "GOMODCACHE", "GOVERSION"))
    if info["GoVersion"] != env["GOVERSION"]:
        raise ValueError("Use the same Go toolchain for compilation and notices")
    sections = ["Go and USB web flasher notices / Go・USB書き込み用JavaScript",
                "共通Wi-FiファームのArduino-ESP32（LGPL-2.1ほか）の利用条件は firmware-notices.txt、"
                "対応ソースと再リンク手順は firmware-source.zip にあります。"]

    def append(label, root, name):
        body = checked_file(root, name).read_text(encoding="utf-8-sig")
        if not body.strip():
            raise ValueError(f"Empty notice: {label}")
        sections.append(f"=== {label} ===\n{body}")

    append(info["GoVersion"], Path(env["GOROOT"]), "LICENSE")
    for dep in info["Deps"]:
        name, version = dep["Path"], dep["Version"]
        if "Replace" in dep or not re.fullmatch(r"[a-z0-9_.-]+(?:/[a-z0-9_.-]+)*", name) or ".." in name or not re.fullmatch(r"v[\w.+-]+", version):
            raise ValueError("Review new module source before packaging")
        module = f"{name}@{version}"
        cache = Path(env["GOMODCACHE"])
        files = sorted(p.name for p in (cache / module).iterdir()
                       if p.is_file() and p.name.upper().startswith(("LICENSE", "NOTICE", "COPYING")))
        if not files:
            raise ValueError(f"Missing license: {module}")
        for filename in files:
            append(f"{module} / {filename}", cache, f"{module}/{filename}")
    append("Mozilla PDF.js and Adobe CMaps", SOURCE_ROOT, "mockup/pdf-licenses.txt")
    append("USB web flasher", SOURCE_ROOT, "mockup/xiao-licenses.txt")
    return "\n\n".join(sections)


def windows_guide():
    text = checked_file(SOURCE_ROOT, "WINDOWS_SETUP.md").read_text(encoding="utf-8")
    return offline_guide(text)


def offline_guide(text):
    # The text edition stands alone. Keep the labels of references to other
    # chapters, and spell out web addresses so readers can open them.
    text = re.sub(r"\[([^\]\r\n]+)\]\((?:firmware/SENSOR_MODELS|P6_RELEASE)\.md(?:#[^()\s]+)?\)", r"\1", text)
    text = re.sub(r"\[([^\]\r\n]+)\]\((https://[^()\s]+)\)", r"\1（\2）", text)
    if "](" in text:
        raise ValueError("The offline Windows guide must not depend on repository links")
    text = re.sub(r"^### (.+)$", r"■ \1", text, flags=re.MULTILINE)
    text = re.sub(r"^## (.+)$", r"【\1】", text, flags=re.MULTILINE)
    return text.removeprefix("# ").replace("`", "").replace("**", "").replace("\n", "\r\n")


def verify_firmware(root):
    if __package__:
        from .firmware_distribution import compose, DOCS
    else:
        from firmware_distribution import compose, DOCS
    # Reject stale source kits if only the JS image was replaced during release.
    js = checked_file(root, "xiao-wifi.js").read_text(encoding="utf-8")
    images, _ = json.JSONDecoder().raw_decode(js.split("const PUBLIC_IMAGES=", 1)[1])
    for key, part in images["parts"].items():
        data = base64.b64decode(part["encoded"], validate=True)
        if key != part["sha256"] or key != hashlib.sha256(data).hexdigest():
            raise ValueError("Firmware image checksum mismatch")
        if part["address"] == 0x10000:
            check_application(data)
    segments = {k: [[images["parts"][key]["address"], key] for key in keys]
                for k, keys in images["profiles"].items()}
    catalog = json.loads(checked_file(SOURCE_ROOT, "go/internal/api/ota/release.json").read_bytes())
    for profile, keys in images["profiles"].items():
        entry = catalog.get(profile.rsplit("-", 1)[0], {})
        if entry.get("App") != images["parts"][keys[-1]]["encoded"] or profile not in entry.get("Signatures", {}):
            raise ValueError("OTA and USB images differ. Sign the reviewed webflash build before packaging.")
    with zipfile.ZipFile(checked_file(root, "firmware-source.zip")) as kit:
        pins = json.loads((DOCS / "inputs.json").read_text(encoding="utf-8"))
        expected = compose({name: kit.read(name) for name in pins}, segments)
        if (sorted(kit.namelist()) != sorted(expected) or any(kit.read(k) != v for k, v in expected.items())
                or expected["firmware-notices.txt"] != checked_file(root, "firmware-notices.txt").read_bytes()):
            raise ValueError("Firmware/source mismatch. Rebuild webflash.")


def dashboard_icon(platform):
    """Reuse the PNG streams in the dashboard favicon without re-encoding."""
    data = checked_file(SOURCE_ROOT / "mockup", "favicon.ico").read_bytes()
    images = {}
    for i in range(struct.unpack_from("<H", data, 4)[0]):
        width, height, size, offset = struct.unpack_from("<BB6xII", data, 6 + i * 16)
        png = data[offset:offset + size]
        if width == height and png.startswith(b"\x89PNG\r\n\x1a\n"):
            images[width or 256] = png
    if platform == "linux":
        return "dashboard.png", images[256]
    if platform != "darwin":
        raise ValueError(platform)
    parts = b"".join(struct.pack(">4sI", tag, len(images[n]) + 8) + images[n]
                     for tag, n in ((b"icp4", 16), (b"icp5", 32), (b"icp6", 64),
                                    (b"ic07", 128), (b"ic08", 256)))
    return "dashboard.icns", struct.pack(">4sI", b"icns", len(parts) + 8) + parts


def payload_names(platform):
    names = (*PLATFORMS[platform], "README.txt", package_radio.SOURCE, *FIRMWARE_DOCS, "LICENSE", NOTICES)
    return names + (GUIDE, *WINDOWS_USB_SETUP) if platform == "windows" else names


def package(directory, platform, archive):
    verify_firmware(SOURCE_ROOT / "mockup")
    files = [(directory, name) for name in (*PLATFORMS[platform], "README.txt")]
    files.extend((SOURCE_ROOT / "mockup", name) for name in FIRMWARE_DOCS)
    files.append((SOURCE_ROOT, "LICENSE"))
    docs = {NOTICES: notices(checked_file(directory, PLATFORMS[platform][0]))}
    if platform == "windows":
        docs[GUIDE] = windows_guide()
        files.extend((SOURCE_ROOT, name) for name in WINDOWS_USB_SETUP)
    package_radio.verify()
    docs[NOTICES] += ("\nLoRa版で共有するArduino-ESP32・ライブラリの利用条件も firmware-notices.txt を参照してください。"
                      "LoRaのソースと再リンク手順は radio-source.zip の firmware/radio_usb/README.txt にあります。\n")
    docs[package_radio.SOURCE] = package_radio.source_zip()
    with tempfile.NamedTemporaryFile(dir=archive.parent, delete=False) as temporary:
        staging = Path(temporary.name)
    try:
        with zipfile.ZipFile(staging, "w") as bundle:
            for name, content in docs.items():
                bundle.writestr(name, content if isinstance(content, bytes) else content.encode("utf-8-sig"), compress_type=zipfile.ZIP_DEFLATED)
            for root, name in files:
                path = checked_file(root, name)
                entry = zipfile.ZipInfo.from_file(path, name)
                entry.create_system = 3
                executable = name == "tanokami" or path.suffix in (".sh", ".command")
                entry.external_attr = (0o100755 if executable else 0o100644) << 16
                entry.compress_type = zipfile.ZIP_DEFLATED
                with path.open("rb") as source, bundle.open(entry, "w") as dest:
                    shutil.copyfileobj(source, dest)
        os.replace(staging, archive)
    finally:
        staging.unlink(missing_ok=True)


if __name__ == "__main__":
    if sys.argv[1] == "--dashboard-icon":
        name, data = dashboard_icon(sys.argv[2])
        (Path(sys.argv[3]) / name).write_bytes(data)
    elif sys.argv[1:] == ["--windows-usb-inputs"]:
        # The receiver embeds both radio roles, and ships the matching source kit.
        radio = ["go/internal/api/radio/" + name + ".json" for name in ("child", "gateway", "manifest")]
        print(*sorted(set(WINDOWS_USB_SETUP).union(package_radio.FILES, radio)), sep="\n")
    else:
        package(Path(sys.argv[1]), sys.argv[2], Path(sys.argv[3]))
