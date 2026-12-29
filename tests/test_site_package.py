"""The public site ZIP must never contain receiver files or unpublished pages."""
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest
import xml.etree.ElementTree as ET
import zipfile

from scripts import package_site as site


def urls(files):
    root = ET.fromstring(files["sitemap.xml"])
    return [loc.text for loc in root.findall(".//{http://www.sitemaps.org/schemas/sitemap/0.9}loc")]


class SiteTests(unittest.TestCase):
    def test_release(self):
        files = site.production()
        with TemporaryDirectory() as tmp:
            path = Path(tmp) / "site.zip"
            site.write_zip(files, path)
            with zipfile.ZipFile(path) as z:
                self.assertCountEqual(z.namelist(), list(files))
                self.assertEqual(files, {name: z.read(name) for name in z.namelist()})
        self.assertEqual(set(files), {"index.html", "robots.txt", "sitemap.xml", "_headers",
                                      "llms.txt", "index.md", "404.html", "guide/index.html",
                                      "sensors/index.html", "data/index.html"} |
                         {name.removeprefix("public-site/") for name in site.GUIDE_IMAGES})
        self.assertEqual(urls(files), [site.SITE + path for path in ("", "data/", "guide/", "sensors/")])
        for path in ("data/", "guide/", "sensors/"):
            self.assertIn(f'href="{site.SITE}{path}"', files[path+"index.html"].decode())
            for name in ("llms.txt", "index.md"):
                self.assertIn(site.SITE + path, files[name].decode())
        self.assertIn("USBで子機に書き込む", files["guide/index.html"].decode())
        self.assertNotIn(b"navigator.serial", b"".join(files.values()))
        self.assertIn(f'rel="canonical" href="{site.SITE}"', files["index.html"].decode())
        self.assertEqual(files["robots.txt"].decode().splitlines(), [
            "User-agent: *", "Allow: /", "Content-Signal: search=yes, ai-input=yes, ai-train=yes",
            "", f"Sitemap: {site.SITE}sitemap.xml"])

    def test_routes(self):
        page = b"<head></head>"
        base = [("public-site/index.html", page), ("mockup/index.html", page),
                ("public-site/hidden.html", b'<meta name="robots" content="NOINDEX, follow">'),
                ("public-site/old.html", b'<meta http-equiv="refresh" content="0">')]
        base += [("public-site/" + name, page) for name in
                 ("404.html", "preview/index.html", "private/test.html", "a?x.html", "a#b.html", "dev.db")]
        for name, suffix in (("a b.html", "a%20b"), ("new/index.html", "new/"), ("", "")):
            entries = base + ([("public-site/" + name, page)] if name else [])
            files = site.build(entries)
            self.assertEqual(urls(files), sorted({site.SITE, site.SITE + suffix}))
            self.assertEqual({k for k in files if k.endswith(".html")}, {"index.html", name} - {""})
