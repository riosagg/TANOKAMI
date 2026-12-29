"""Check local build outputs without extracting or executing archive contents."""
import argparse
import hashlib
import io
import re
import stat
import sys
import zipfile
from pathlib import Path

if __package__:
    from . import package_release as pkg
else:
    import package_release as pkg

SUMS = "SHA256SUMS.txt"
INSTALLER = "TANOKAMI-Setup-x64-beta.zip"
PAGES = "xiao-pages.zip"
PUBLIC = {"_headers", "index.html", "install.css", "install.js", "usb-ports.js",
          "xiao-wifi.js", "xiao-licenses.txt", *pkg.FIRMWARE_DOCS}
SETUP = {"TANOKAMI-Setup-x64.exe", "TANOKAMI-Uninstall-x64.exe", SUMS,
         pkg.GUIDE, "LICENSE", pkg.NOTICES, pkg.package_radio.SOURCE, *pkg.FIRMWARE_DOCS}
# Evidence of a literal credential, not a reference to an environment variable.
SECRET = re.compile(rb"-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY-----|"
                    rb"\bAKIA[A-Z0-9]{16}\b|\bsk-[a-zA-Z0-9_-]{24,}|"
                    rb"\bgh[pousr]_[a-zA-Z0-9]{36,}")


def read_sums(raw, expected):
    sums = {}
    for line in raw.decode("utf-8-sig").splitlines():
        match = re.fullmatch(r"([0-9a-fA-F]{64})  (.+)", line)
        if not match or match[2] not in expected or match[2] in sums:
            raise ValueError("invalid or duplicate checksum entry")
        sums[match[2]] = match[1].lower()
    if sums.keys() != set(expected):
        raise ValueError("incomplete checksum list")
    return sums


def check_source_kit(data, name):
    # Only inspect the known, flat archive layer. Never extract or echo matches.
    with zipfile.ZipFile(io.BytesIO(data)) as kit:
        entries = kit.infolist()
        if len(entries) > 1024 or sum(entry.file_size for entry in entries) > 32 * 1024 * 1024:
            raise ValueError(f"unexpected source kit size: {name}")
        for entry in entries:
            if SECRET.search(kit.read(entry)):
                raise ValueError(f"possible key material in {name}")


def check_archive(path, expected, *, inner=False, copies=None, embedded=None):
    expected = set(expected)
    with zipfile.ZipFile(path) as arc:
        if len(arc.infolist()) != len(expected) or set(arc.namelist()) != expected:
            raise ValueError("archive contains missing, extra or duplicate entries")
        for item in arc.infolist():
            mode = stat.S_IFMT(item.external_attr >> 16)
            if (mode not in (0, stat.S_IFREG) or item.orig_filename != item.filename
                    or not 0 < item.file_size <= 128 * 1024 * 1024):
                raise ValueError(f"unexpected file type or size: {item.filename}")
        sums = read_sums(arc.read(SUMS), expected - {SUMS}) if inner else {}
        for name in sorted(expected):
            data = arc.read(name)
            if name in sums and hashlib.sha256(data).hexdigest() != sums[name]:
                raise ValueError(f"embedded checksum mismatch: {name}")
            if copies and name in copies and data != copies[name]:
                raise ValueError(f"release input mismatch: {name}")
            if name in ("firmware-source.zip", pkg.package_radio.SOURCE):
                check_source_kit(data, name)
            if embedded and name in ("tanokami", "tanokami.exe"):
                for asset, content in embedded.items():
                    if content not in data:
                        raise ValueError(f"receiver embedded input mismatch: {asset}")
            if SECRET.search(data):
                raise ValueError(f"possible key material in {name}")


def check_file(folder, name, digest, entries, **options):
    path = pkg.checked_file(folder, name)
    if hashlib.sha256(path.read_bytes()).hexdigest() != digest:
        raise ValueError(f"checksum mismatch: {name}")
    check_archive(path, entries, **options)
    print(f"OK  {name}  ({len(entries)} files)")


def check_release(folder, pages=None, installer=None):
    root = pkg.SOURCE_ROOT
    mockup = root / "mockup"
    pkg.verify_firmware(mockup)
    copies = {name: pkg.checked_file(mockup, name).read_bytes() for name in pkg.FIRMWARE_DOCS}
    if b"xtensa-s3-libhal.txt" not in copies["firmware-notices.txt"]:
        raise ValueError("missing S3 HAL notice")
    copies["LICENSE"] = pkg.checked_file(root, "LICENSE").read_bytes()
    copies[pkg.GUIDE] = pkg.windows_guide().encode("utf-8-sig")
    for name in pkg.WINDOWS_USB_SETUP:
        copies[name] = pkg.checked_file(root, name).read_bytes()

    targets = {f"tanokami-{os}-{cpu}.zip": os for os in pkg.PLATFORMS for cpu in ("amd64", "arm64")}
    sums = read_sums(pkg.checked_file(folder, SUMS).read_bytes(), targets)
    pkg.package_radio.verify()
    copies[pkg.package_radio.SOURCE] = pkg.package_radio.source_zip()
    embedded = {role: pkg.checked_file(pkg.package_radio.OUTPUT, role + ".json").read_bytes()
                for role in ("gateway", "child")}
    for name in ("release.json", "public.txt"):
        embedded["ota/"+name] = pkg.checked_file(root, "go/internal/api/ota/"+name).read_bytes()
    embedded["xiao-wifi.js"] = pkg.checked_file(mockup, "xiao-wifi.js").read_bytes()
    for name, platform in targets.items():
        local = {key: pkg.checked_file(folder, Path(name).stem + "/" + key).read_bytes()
                 for key in (*pkg.PLATFORMS[platform], "README.txt")}
        if platform in ("linux", "darwin"):
            script = pkg.checked_file(root, "scripts/service/user/install.sh").read_bytes()
            if b"\r" in script:
                raise ValueError("install.sh requires LF line endings")
            local["install.sh"] = script
            icon, image = pkg.dashboard_icon(platform)
            local[icon] = image
            if platform == "darwin":
                local["Install.command"] = script
        check_file(folder, name, sums[name], pkg.payload_names(platform), copies={**copies, **local}, embedded=embedded)
        if installer and name == "tanokami-windows-amd64.zip":
            with zipfile.ZipFile(folder / name) as archive:
                copies[pkg.NOTICES] = archive.read(pkg.NOTICES)
    if pages:
        digest = read_sums(pkg.checked_file(pages, "xiao-pages.sha256").read_bytes(), {PAGES})
        for name in ("xiao-wifi.js", "xiao-licenses.txt", "usb-ports.js"):
            copies[name] = pkg.checked_file(mockup, name).read_bytes()
        for name in ("_headers", "index.html", "install.css", "install.js"):
            copies[name] = pkg.checked_file(root / "webflash", name).read_bytes()
        check_file(pages, PAGES, digest[PAGES], PUBLIC, copies=copies)
    if installer:
        digest = read_sums(pkg.checked_file(installer, INSTALLER + ".sha256").read_bytes(), {INSTALLER})
        check_file(installer, INSTALLER, digest[INSTALLER], SETUP, inner=True, copies=copies)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("payload", type=Path, help="build_release.ps1 output folder")
    parser.add_argument("--pages", type=Path, help="folder with xiao-pages.zip and its checksum")
    parser.add_argument("--installer", type=Path, help="folder with installer ZIP and its checksum")
    args = parser.parse_args()
    try:
        check_release(args.payload, args.pages, args.installer)
    except (ValueError, OSError, zipfile.BadZipFile, RuntimeError) as exc:
        sys.exit(f"Release check failed: {exc}")


if __name__ == "__main__":
    main()
