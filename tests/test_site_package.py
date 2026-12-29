"""The public site ZIP must never contain receiver files or unpublished pages."""
from html.parser import HTMLParser
from pathlib import Path
import struct
from tempfile import TemporaryDirectory
from urllib.parse import urljoin, urlsplit
import unittest
import xml.etree.ElementTree as ET
import zipfile

from scripts import package_site as site


def urls(files):
    root = ET.fromstring(files["sitemap.xml"])
    return [loc.text for loc in root.findall(".//{http://www.sitemaps.org/schemas/sitemap/0.9}loc")]


class Links(HTMLParser):
    def __init__(self, content):
        super().__init__()
        self.ids = []
        self.links = []
        self.feed(content.decode())
        self.close()

    def handle_starttag(self, tag, attrs):
        values = dict(attrs)
        if "id" in values:
            self.ids.append(values["id"])
        self.links.extend(values[k] for k in ("href", "src") if k in values)


class SiteTests(unittest.TestCase):
    def test_site_links_and_catalog(self):
        files = site.production()
        pages = {key: Links(data) for key, data in files.items() if key.endswith(".html")}
        for key, page in pages.items():
            self.assertEqual(len(page.ids), len(set(page.ids)), key)
            for link in page.links:
                target = urlsplit(urljoin(site.SITE + key, link))
                if target.netloc != urlsplit(site.SITE).netloc:
                    continue
                name = target.path.lstrip("/") + ("index.html" if target.path.endswith("/") else "")
                self.assertIn(name, files, (key, link))
                if target.fragment:
                    self.assertIn(target.fragment, pages[name].ids, (key, link))
        self.assertIn("query", pages["sensors/index.html"].ids)
        for section in ("types", "models"):
            start = f"<!-- catalog:{section} -->".encode()
            end = f"<!-- /catalog:{section} -->".encode()
            rows = files["index.html"].split(start)[1].split(end)[0]
            self.assertIn(start + rows + end, files["sensors/index.html"])

    def test_dashboard_tour(self):
        files = site.production()
        guide = Links(files["guide/index.html"])
        self.assertIn("#screens", guide.links)
        self.assertNotIn("screens", Links(files["index.html"]).ids)
        self.assertEqual(guide.ids.count("screens"), 1)
        for screen in ("dashboard", "history", "devices", "sensors", "alerts",
                       "llm", "settings", "consult", "sensor-setup", "usb-setup"):
            with self.subTest(screen=screen):
                self.assertIn("#screen-" + screen, guide.links)
                self.assertIn("screen-" + screen, guide.ids)
                # Each screenshot doubles as a link to the full-size PNG.
                self.assertEqual(guide.links.count(f"/images/{screen}.png"), 2)

    def test_image_viewer_is_shared(self):
        files = site.production()
        standalone = (site.SOURCE_ROOT / "public-site/index.html").read_bytes()
        viewer = standalone.split(b'<dialog id="image-viewer"', 1)[1].split(b'</script>', 1)[0]
        for path in ("index.html", "guide/index.html", "data/index.html", "sensors/index.html"):
            with self.subTest(page=path):
                page = files[path]
                self.assertIn(viewer, page)
                ids = Links(page).ids
                self.assertEqual(ids.count("image-viewer"), 1)
                self.assertIn("image-zoom", ids)

    def test_shared_icon(self):
        # macOS and Linux use PNG frames from the same ICO as the dashboard.
        files = site.production()
        logo = files["images/tanokami.png"]
        ico = (site.SOURCE_ROOT / "mockup/favicon.ico").read_bytes()
        frames = {}
        for i in range(struct.unpack_from("<H", ico, 4)[0]):
            width, size, offset = struct.unpack_from("<B7xII", ico, 6 + 16 * i)
            frames[width or 256] = ico[offset:offset + size]
        self.assertTrue({16, 32, 64, 128, 256} <= frames.keys())
        self.assertEqual(frames[256], logo)
        for route in ("", "guide/", "sensors/", "data/"):
            self.assertGreaterEqual(files[route + "index.html"].count(b'images/tanokami.png"'), 2)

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
