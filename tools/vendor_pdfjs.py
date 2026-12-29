"""Vendor PDF.js assets from the pinned npm pack archive, without install scripts."""
import base64
import hashlib
import json
import sys
import tarfile
from pathlib import Path

VERSION = "6.5.438"
INTEGRITY = "vg8Pw1x+AFKy4AMDvhuWl5cOYV8d698UoEANoFFhc79hqXDnZQqnOXoxw3HG907WHOg1JYOvLhP756boddFxpA=="
ROOT = Path(__file__).resolve().parents[1] / "mockup"


def vendor(path):
    if hashlib.sha512(path.read_bytes()).digest() != base64.b64decode(INTEGRITY):
        raise ValueError("unexpected pdfjs-dist npm archive")
    with tarfile.open(path) as package:
        def read(member):
            return package.extractfile("package/" + member).read()

        for name in ["pdf", "pdf.worker"]:
            (ROOT / f"{name}.min.js").write_bytes(read(f"build/{name}.min.mjs"))
        maps = {Path(m.name).name: base64.b64encode(package.extractfile(m).read()).decode()
                for m in package if m.name.startswith("package/cmaps/") and m.name.endswith(".bcmap")}
        (ROOT / "pdf-cmaps.json").write_bytes(json.dumps(maps, sort_keys=True, separators=(",", ":")).encode())
        notice = f"Mozilla PDF.js, pdfjs-dist {VERSION} — https://github.com/mozilla/pdf.js\n"
        notice += "ES modules renamed from .mjs to .js. Adobe CMaps repackaged as JSON.\n\n"
        (ROOT / "pdf-licenses.txt").write_bytes(notice.encode() + read("LICENSE") + b"\n" + read("cmaps/LICENSE"))


if __name__ == "__main__":
    vendor(Path(sys.argv[1]))
