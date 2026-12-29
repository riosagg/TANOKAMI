"""Offline checks for the SDK and linked code reviewed for the USB releases."""
import json
import os
from pathlib import Path
import re
import subprocess

CORE = "3.3.13"
IDF = b"v5.5.6-436-ga45de8ccca1"


def check_application(app):
    # esp_app_desc_t starts after the image header and first segment header.
    if app[32:36] != b"\x32\x54\xcd\xab" or app[144:176].split(b"\0", 1)[0] != IDF:
        raise ValueError("Unexpected ESP-IDF in application image")


def check_link(build, chip, sketch):
    core = Path(json.loads((build / "libraries.cache").read_bytes())[0]).parents[1]
    if core.name != CORE or json.loads((core / "package.json").read_bytes())["version"] != CORE:
        raise ValueError("Review Arduino-ESP32 version")
    tools = core.parents[2] / "tools"
    sdk = tools / ("esp32" + chip + "-libs") / CORE
    if "esp-idf: release/v5.5 a45de8ccca1" not in (sdk / "versions.txt").read_text().splitlines():
        raise ValueError("Review ESP-IDF revision")
    if "CONFIG_LWIP_DNS_MAX_HOST_IP=1" not in (build / "sdkconfig").read_text().splitlines():
        raise ValueError("Review lwIP DNS configuration")
    check_application((build / (sketch + ".bin")).read_bytes())
    arch, prefix = {"c3": ("esp-rv32", "riscv32"), "s3": ("esp-x32", "xtensa")}[chip]
    nm = tools / arch / "2610/bin" / (prefix + "-esp-elf-nm" + (".exe" if os.name == "nt" else ""))
    output = subprocess.check_output([nm, "--defined-only", build / (sketch + ".elf")])
    # Revisit the cJSON and NimBLE advisories before enabling more of these libraries.
    symbols = {line.split()[-1] for line in output.splitlines() if line.strip()}
    if b"app_main" not in symbols or any(
        re.match(rb"(?:cJSON|print_string_ptr|apply_patch|nimble_|ble_(?:hs|gap|gatt|l2cap|sm|att|smp|svc_bass)_)", name)
        and name != b"cJSON_Delete" for name in symbols
    ):
        raise ValueError("Review ESP-IDF linked symbols: " + build.name)
