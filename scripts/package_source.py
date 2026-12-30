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
    "public-site/images/empty.png": "a393461ccad01efdff622d1086580e987d3ffca8bd0627d26dee06824005dd6b",
    "public-site/images/en/alerts.png": "d1c536d53a72d2524295dcf0f1c82b7711ad9108a458417be2005805366ebe03",
    "public-site/images/en/consult.png": "bf890af8b9f441fce2cfc71ac17a17eddcabd6bb09ef556de89c5372e36864a7",
    "public-site/images/en/dashboard.png": "0253ce0c3af23c39cc1b1f33f9a7e800ccbf63417e311127a03e75787f46250d",
    "public-site/images/en/devices.png": "de3b43f54efa683a00de405dfccf9dcd340c9b8254dce9ff3250d382979ba9cf",
    "public-site/images/en/empty.png": "26991b8e5e69495d9802ae346ed7b013ac758bbb96010829e6d6a455999be181",
    "public-site/images/en/history.png": "42bb0f099eadcf5383aae46e0c4d8efec09931c37f82894b8d1a3538438fb206",
    "public-site/images/en/install.png": "7d76d42b2c2010f14a1fd236262488bb80fcf4748b3150776fae29905bfe7e1e",
    "public-site/images/en/lan.png": "7f5f5b5872dbf2eb71538123b461b2c3434471cb2f3f874703d810158aed2582",
    "public-site/images/en/llm.png": "9645575e87ebbf172e5ac55fea86a6917dbb87dfbd89cd695d34f2ee6b425503",
    "public-site/images/en/received.png": "d2037aa17abd8914ed267349651deac6a38f59d9324ae5b993016c5f49a092c1",
    "public-site/images/en/review.png": "176d1e3757a8072b4bb277a5d131b86ce352af68166730f291edb4dda5427c9e",
    "public-site/images/en/sensor-setup.png": "08e084f9751168a2d5171ad9844b910509e6336e45b6430a43c51da797ae6c37",
    "public-site/images/en/sensor.png": "c03a0a4c20a7a7ccc2699aafab79787f2a1b1702481206a2a6053778d82df584",
    "public-site/images/en/sensors.png": "82921fb3aef44a9647f399d2d3a33ec56276af42148d93144602ca4bccbcbc82",
    "public-site/images/en/settings.png": "176404e5592c1bb22a3ac4637df97656d63a949332e49a7810486bb2e7313cd6",
    "public-site/images/en/usb-setup.png": "62dfb5788efc26825eda0c4831d54fbcc838b6fe0ec3c76225b7487f21af8915",
    "public-site/images/en/usb.png": "3042b69409471e3764ed249e6339337e0e2b555e6b08e5776b8e81f83337650b",
    "public-site/images/en/wifi.png": "6639459a228d358c4afacff686c05769f03c72be3485fdaf4a3b751411322c22",
    "public-site/images/garden.png": "87fd65a96e3da6221e96b51a398756cd52d1e861dfbb446d7b3f1b058474d0bf",
    "public-site/images/history.png": "f356a53c5fae3f59f8197e68ee92b946096a276fe89f9c54d47e30871ab8e62a",
    "public-site/images/install.png": "d333e9dbb0772fefd2d7283b8d3f3cf5994aca6fcffd415db7090dfd252bfbe9",
    "public-site/images/lan.png": "fe23401ad97cc6f586f47fd08062f78336639ee78be00d5943afa1e99f201261",
    "public-site/images/llm.png": "151767494384b02ecff54b841a048933cd0345158ab5c897268f90248ab10f8e",
    "public-site/images/received.png": "804b5c9006337c9c3affe397c3bd99d760266f06fc817dc3c309a12628e525d5",
    "public-site/images/review.png": "3eeae48963807ec1ece193d2614633b7f864fafe365b3fc3966b35485392012c",
    "public-site/images/sensor-setup.png": "90d6f792689979594f8e71bf16d77bd6ceaf39ed1d8891e2708259827868e05a",
    "public-site/images/sensor.png": "15341c85b78e23ba4064ae3fa03adeb5276c71ba77d3a0dac495b38c2d60166a",
    "public-site/images/sensors.png": "893e51a8bebf4433af5a2e4ddec0fb72651d142c54cca2e87bb58dd111826697",
    "public-site/images/settings.png": "29120ba8f3553413e081d2cb766dd4d04ae7ff217cbac86e4a8f8404ab7b13e7",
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
