"""Make a source/relink kit for the exact Web Serial images. No private headers or build logs."""
import hashlib
import json
from pathlib import Path
import re
import sys
import zipfile

if __package__:
    from .check_esp32_sdk import CORE, check_link
    from .package_release import SOURCE_ROOT as ROOT, checked_file
else:
    from check_esp32_sdk import CORE, check_link
    from package_release import SOURCE_ROOT as ROOT, checked_file

DOCS = ROOT / "firmware/redistribution"
TARGETS = ("c3-usb", "s3-usb", "c3-uart", "s3-uart")
ARDUINO_LIBS = "Preferences WiFi Network NetworkClientSecure HTTPClient Wire LittleFS FS".split()
SKETCH = "soil_node.ino config.h measurement_log.h model_catalog.h model_reader.cpp model_reader.h model_signals.h sensor_pins.h usb_wifi_setup.h wifi_ota.h ota_public_key.h".split()
CONFIG = """#define TANOKAMI_TRANSPORT TANOKAMI_WIFI
#define TANOKAMI_USB_WIFI_SETUP 1
#define TANOKAMI_COMMON_WIFI 1
#define LED_PIN -1
#define TANOKAMI_WIFI_OTA 1
#define FIRMWARE_VERSION "0.8.4"
"""


def require(value, message):
    if not value:
        raise ValueError(message)


def digest(data):
    return hashlib.sha256(data).hexdigest()


def source_inputs(stage):
    paths = [Path(p) for p in json.loads((stage / "c3-usb/libraries.cache").read_text())]
    core = paths[0].parents[1]
    tools = core.parents[2] / "tools"
    require(core.name == CORE, "Review the Arduino core version and licenses")
    libraries = next(p.parent for p in paths if p.name == "OneWire")
    archives = json.loads((DOCS / "archives.json").read_text(encoding="utf-8"))
    for target in TARGETS:
        link_map = (stage / target / "soil_node.ino.map").read_text(encoding="utf-8", errors="replace")
        linked = sorted(set(re.findall(r"[/\\]([^/\\\s]+\.a)\(", link_map)))
        require(linked == archives[target[:2]], "Review changed linker inputs: " + target)
        cache = set(map(Path, json.loads((stage / target / "libraries.cache").read_text())))
        chip = "esp32" + target[:2]
        expected = {core / "cores/esp32", core / "variants" / chip,
                    libraries / "OneWire", libraries / "SDI-12/src"}
        expected.update(core / "libraries" / lib / "src" for lib in ARDUINO_LIBS)
        require(cache == expected, "Review changed dependencies: " + target)
        sdk = tools / (chip + "-libs") / core.name
        check_link(stage / target, target[:2], "soil_node.ino")
        if target.endswith("-usb"):
            yield sdk, "versions.txt", "sdk/" + chip + "-versions.txt"
            if chip == "esp32s3":
                require(digest(checked_file(sdk, "lib/libxt_hal.a").read_bytes()) ==
                        "4823e6c657199a6726f3163f15e1222edb85a8a33eeaafd2aad0cc06150cc4ec",
                        "Review changed Xtensa HAL")
    for name in ("boards.txt", "platform.txt", "programmers.txt", "package.json", "tools/partitions/default.csv",
                 "tools/gen_esp32part.py", "cores/esp32/libb64/LICENSE", "cores/esp32/libb64/AUTHORS",
                 "variants/esp32c3/pins_arduino.h", "variants/esp32s3/pins_arduino.h"):
        yield core, name, "platform/" + name
    for lib in ARDUINO_LIBS:
        name = "libraries/" + lib + "/library.properties"
        yield core, name, "platform/" + name
    for name in ("OneWire/library.properties", "SDI-12/library.properties", "SDI-12/LICENSE.md"):
        yield libraries, name, "libraries/" + name
    for root, rel, prefix in [(core, "cores/esp32", "platform/"),
                              (libraries, "SDI-12/src", "libraries/"),
                              (libraries, "OneWire", "libraries/"),
                              *((core, "libraries/" + lib + "/src", "platform/") for lib in ARDUINO_LIBS)]:
        for path in sorted((root / rel).rglob("*")):
            if path.suffix in (".h", ".hpp", ".cpp", ".c", ".S", ".inc") and "examples" not in path.parts:
                name = path.relative_to(root).as_posix()
                yield root, name, prefix + name
    for arch in ("esp-rv32", "esp-x32"):
        base = tools / arch / "2610/share/licenses"
        for name in ("gcc/COPYING3", "gcc/COPYING.RUNTIME", "newlib/COPYING.NEWLIB"):
            yield base, name, "toolchain/" + arch + "/" + name


def inputs(stage):
    return {name: checked_file(root, rel).read_bytes() for root, rel, name in source_inputs(stage)}


def make_notices(files):
    parts = [(DOCS / "notice-header.txt").read_text(encoding="utf-8")]

    def include(title, data):
        parts.append("=== " + title + " ===\n" + data.decode("utf-8-sig").replace("\r\n", "\n").strip())

    include("TANOKAMI", files["LICENSE"])
    include("SDI-12 3.1.0", files["libraries/SDI-12/LICENSE.md"])
    for key in ("libraries/OneWire/OneWire.cpp", "platform/cores/esp32/Udp.h",
                "platform/libraries/Network/src/NetworkUdp.h"):
        header = files[key].split(b"*/", 1)[0]
        require(b"Permission is hereby" in header, "Review the copyright header in " + key)
        include(key, header + b"*/")
    for name in ("AUTHORS", "LICENSE"):
        include("libb64 " + name, files["platform/cores/esp32/libb64/" + name])
    included = set()
    for record in json.loads(files["upstream.json"]).values():
        name = record["notice"]
        if name not in included:
            include(name + " / " + record["url"], checked_file(DOCS / "licenses", name).read_bytes())
            included.add(name)
    for key, data in sorted(files.items()):
        if key.startswith("toolchain/") and digest(data) not in included:
            include(key, data)
            included.add(digest(data))
    return ("\n\n".join(parts) + "\n").encode("utf-8")


def compose(files, images):
    pins = json.loads((DOCS / "inputs.json").read_text())
    require({k: digest(v) for k, v in files.items()} == pins, "Source or toolchain changed. Review input hashes and notices.")
    for name in SKETCH:
        original = checked_file(ROOT / "firmware/soil_node", name).read_bytes()
        files["soil_node/" + name] = original
    files["soil_node/config_local.h"] = CONFIG.encode()
    for name in ("README.txt", "rebuild.ps1", "upstream.json", "archives.json"):
        files[name] = checked_file(DOCS, name).read_bytes()
    files["LICENSE"] = checked_file(ROOT, "LICENSE").read_bytes()
    files["portable-config.h"] = (CONFIG.replace("#define TANOKAMI_COMMON_WIFI 1\n#define LED_PIN -1\n", "")
        .replace("#define FIRMWARE_VERSION", "#define TANOKAMI_OTA_PORTABLE 1\n#define FIRMWARE_VERSION")
        .replace("0.8.4", "0.5.7")).encode()
    files["build_webflash.ps1"] = checked_file(ROOT, "scripts/build_webflash.ps1").read_bytes()
    files["manifest.json"] = json.dumps({"version": "0.8.4", "segments": images, "inputs": pins},
                                         indent=2, sort_keys=True).encode()
    files["firmware-notices.txt"] = make_notices(files)
    return files


def generate(stage):
    images = json.loads((stage / "release-images.json").read_text())
    files = compose(inputs(stage), images)
    for name in SKETCH:
        require(checked_file(stage / "soil_node", name).read_bytes() == files["soil_node/" + name],
                "Rebuild changed sketch: " + name)
    # Verify the public recipe, never copy config_local.h from the developer's working tree.
    require(checked_file(stage / "soil_node", "config_local.h").read_text(encoding="ascii").strip() == CONFIG.strip(),
            "Unexpected build configuration")
    for target in TARGETS:
        sha = digest((stage / target / "soil_node.ino.bin").read_bytes())
        for mb in ([4, 8] if target.startswith("c3") else [4, 8, 16]):
            require(images[target[:2].upper() + target[2:] + "-" + str(mb)][-1] == [65536, sha],
                    "Application mismatch: " + target)
    with zipfile.ZipFile(stage / "firmware-source.zip", "w", zipfile.ZIP_DEFLATED) as out:
        for name, data in sorted(files.items()):
            require(not re.search(rb"-----BEGIN (?:[A-Z ]+ )?PRIVATE KEY-----|soil-node-[0-9a-f]{10}\b|[A-Za-z]:\\Users\\|[A-Za-z]:\\TANOKAMI-", data, re.I),
                    "Unexpected local configuration in " + name)
            item = zipfile.ZipInfo(name)
            item.compress_type = zipfile.ZIP_DEFLATED
            item.external_attr = 0o100644 << 16
            out.writestr(item, data)
    (stage / "firmware-notices.txt").write_bytes(files["firmware-notices.txt"])


if __name__ == "__main__":
    generate(Path(sys.argv[1]).resolve())
