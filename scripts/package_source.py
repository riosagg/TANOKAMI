"""Build a clean, history-free source archive from reviewed paths only."""
import argparse
import hashlib
import io
from pathlib import Path
import re
import sys
import zipfile

if __package__:
    from .check_release import SECRET
    from .package_release import SOURCE_ROOT, checked_file
else:
    from check_release import SECRET
    from package_release import SOURCE_ROOT, checked_file

MANIFEST = "scripts/source_files.txt"
REQUIRED = {
    MANIFEST, "LICENSE", "README.md", "go/go.mod", "go/go.sum", "go/internal/web/static/.gitkeep",
    "webflash/package-lock.json", "mockup/pdf-licenses.txt", "firmware/redistribution/notice-header.txt",
    "firmware/redistribution/README.txt",
}
PRIVATE = re.compile(
    r"(^|/)(\.git|\.agents|\.codex-attachments|\.acl-recovery|\.env[^/]*|\.venv|__pycache__|"
    r"node_modules|SNS|logs|dist|data|backups|Saved-[^/]+|(?:config|wifi)_local\.h|"
    r"admin\.key|device-hashes\.json|receiver\.json|usb-session|windows-admin\.sid)(/|$)"
    r"|^go/internal/api/(radio/|ota/release\.)|^mockup/(xiao-|firmware-(source|notices)\.)"
    r"|^go/internal/web/static/(?!\.gitkeep$)"
    r"|\.(db|sqlite3?)(?:[-.].*)?$|\.(log|tmp|exe|dll|bin|pem|key|pfx|p12|dpapi|tanokami|"
    r"zip|tar|gz|pdf|docx?|xlsx?|png|jpe?g|mp[34]|mov|wav|gguf)$", re.I)
# Do not report matched contents or include local absolute paths in the archive.
LOCAL = re.compile(rb"(?i)(?:[a-z]:[\\/]+users[\\/]+[a-z0-9_.-]+[\\/]|"
                   rb"-----BEGIN (?:RSA |EC |OPENSSH )?PRIVATE KEY-----|"
                   rb"(?:TANOKAMI_(?:ADMIN|API)_KEY|WIFI_PASSWORD)\s*[:=]\s*['\"][^$\s<][^'\"\r\n]{7,}['\"])")
MAX_FILE = 4 * 1024 * 1024
# Only reviewed screenshots with synthetic data and site artwork may bypass the blanket PNG exclusion.
GUIDE_IMAGES = {
    "public-site/images/alerts.png": "331443c50cc8f5f7b7c934c394cb7b597a32df6dfb42a478e490dcd77b5d1564",
    "public-site/images/consult.png": "b20b2e1ed65c91e2880b22cfe4b3686b99a2275342313cb6fd8cc1bd9a3e4688",
    "public-site/images/dashboard.png": "ec933fe7fbf4a570c239eb3bd34bcc5f1875c77dff2968b3dc3922dec915520f",
    "public-site/images/devices.png": "b978ff78c4008812229532556ab7cf79abc1fadbdd54f6d78c1b2075c233e0fa",
    "public-site/images/empty.png": "294f7c27e8598befe4f7aa7545f5112313f376cfc9277b50585d9356df5b9189",
    "public-site/images/garden.png": "87fd65a96e3da6221e96b51a398756cd52d1e861dfbb446d7b3f1b058474d0bf",
    "public-site/images/history.png": "f356a53c5fae3f59f8197e68ee92b946096a276fe89f9c54d47e30871ab8e62a",
    "public-site/images/install.png": "ceb1354372348d185884c91c97defaf9bb50120ef5272529f793ccfdf53a1556",
    "public-site/images/lan.png": "58d45632eaad991c074e1ef7ef80450833a931a04cc9d0eb9bfb972173415ee1",
    "public-site/images/llm.png": "151767494384b02ecff54b841a048933cd0345158ab5c897268f90248ab10f8e",
    "public-site/images/received.png": "804b5c9006337c9c3affe397c3bd99d760266f06fc817dc3c309a12628e525d5",
    "public-site/images/review.png": "3eeae48963807ec1ece193d2614633b7f864fafe365b3fc3966b35485392012c",
    "public-site/images/sensor-setup.png": "90d6f792689979594f8e71bf16d77bd6ceaf39ed1d8891e2708259827868e05a",
    "public-site/images/sensor.png": "15341c85b78e23ba4064ae3fa03adeb5276c71ba77d3a0dac495b38c2d60166a",
    "public-site/images/sensors.png": "893e51a8bebf4433af5a2e4ddec0fb72651d142c54cca2e87bb58dd111826697",
    "public-site/images/settings.png": "299d429bfd1e6dec7c96e33de5fd6ebcf71c68df8089e4cb4d4898ed25d23fa3",
    "public-site/images/tanokami.png": "0937190799ed311cbcfafc7f7d69fbba290b04622832a94944c691be7324f7ec",
    "public-site/images/usb-setup.png": "56b0331893e65a6a5bc2554c3e4aeff12f709019ce9fca3fd77a4c194377a3a0",
    "public-site/images/usb.png": "236ae3abaff400f63a30a5bb89f0627b885f42b794fdb79ba5dfdc1aff1186ee",
    "public-site/images/wifi.png": "90f8a26ec6c4101f74085a5dd339e1966ef0a73ca430e12b8fa832a4a19d2638",
}


def validate_name(name):
    if (not name or any(c in name for c in "\\:\r\n\x00") or
            any(p in ("", ".", "..") or p.endswith((" ", ".")) for p in name.split("/"))
            or (PRIVATE.search(name) and name not in GUIDE_IMAGES)):
        raise ValueError("Invalid or private entry in source manifest")


def source_files(root):
    manifest = checked_file(root, MANIFEST).read_bytes()
    names = manifest.decode("utf-8").splitlines()
    if len(set(n.casefold() for n in names)) != len(names):
        raise ValueError("Duplicate or case-conflicting source path")
    if not REQUIRED.issubset(names):
        raise ValueError("Source manifest lacks required files or notices")
    # Fail closed on new receiver code. Never add an unreviewed file to a release.
    missing = {p.relative_to(root).as_posix() for tree in ("go/cmd", "go/internal")
               for p in (root / tree).rglob("*.go") if p.is_file()}.difference(names)
    if missing:
        raise ValueError(f"Review {len(missing)} Go source file(s) missing from {MANIFEST}")
    for name in sorted(names):
        validate_name(name)
        path = checked_file(root, name)
        if path.stat().st_size > MAX_FILE:
            raise ValueError(f"Review large file: {name}")
        data = manifest if name == MANIFEST else path.read_bytes()
        if name in GUIDE_IMAGES:
            if hashlib.sha256(data).hexdigest() != GUIDE_IMAGES[name]:
                raise ValueError(f"Review changed screenshot: {name}")
        elif name != "mockup/favicon.ico":
            if b"\0" in data:
                raise ValueError(f"Unexpected binary: {name}")
            data.decode("utf-8")
        if SECRET.search(data) or LOCAL.search(data):
            raise ValueError(f"Review possible private input: {name}")
        yield name, data


def make_archive(root):
    # Check the same bytes we write. Do not recurse into the working tree or .git.
    buf = io.BytesIO()
    with zipfile.ZipFile(buf, "w") as archive:
        for name, data in source_files(root):
            info = zipfile.ZipInfo(name)
            info.create_system = 3
            info.external_attr = (0o100755 if name.endswith((".sh", ".command")) else 0o100644) << 16
            archive.writestr(info, data, compress_type=zipfile.ZIP_DEFLATED)
    return buf.getvalue()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=Path, help="new ZIP file; omit for validation only")
    args = parser.parse_args()
    payload = make_archive(SOURCE_ROOT)
    with zipfile.ZipFile(io.BytesIO(payload)) as archive:
        if archive.testzip() is not None:
            raise ValueError("Source ZIP verification failed")
        print(f"Source check OK: {len(archive.namelist())} files")
    if args.output:
        if args.output.suffix.lower() != ".zip":
            raise ValueError("Expected .zip")
        args.output.parent.mkdir(parents=True, exist_ok=True)
        with args.output.open("xb") as stream:
            stream.write(payload)
    print("SHA256", hashlib.sha256(payload).hexdigest())


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError) as exc:
        sys.exit(str(exc))
