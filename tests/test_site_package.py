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

    def test_english_pages(self):
        files = site.production()
        for path in ("", "guide/", "sensors/", "data/"):
            ja = files[path + "index.html"].decode()
            en = files["en/" + path + "index.html"].decode()
            self.assertIn('<html lang="en">', en)
            self.assertIn(f'lang="en" href="/en/{path}">English</a>', ja)
            self.assertIn(f'lang="ja" href="/{path}">日本語</a>', en)
            for page in (ja, en):
                for lang, prefix in (("en", "en/"), ("ja", ""), ("x-default", "")):
                    self.assertIn(f'hreflang="{lang}" href="{site.SITE}{prefix}{path}"', page)
            self.assertIn(f'rel="canonical" href="{site.SITE}en/{path}"', en)
            self.assertEqual(Links(ja.encode()).ids, Links(en.encode()).ids)
            self.assertEqual(en.count("<img "), ja.count("<img "))
            self.assertIn('id="image-viewer"', en)
            self.assertNotIn('href="/guide/', en.replace('lang="ja" href="/guide/"', ''))
        self.assertIn('data-image-width="832"', files["en/guide/index.html"].decode())
        self.assertIn("Connect your first node", files["en/guide/index.html"].decode())
        self.assertIn("Soil moisture", files["en/sensors/index.html"].decode())
        self.assertIn("percentage points", files["en/data/index.html"].decode())
        self.assertNotIn("ダッシュボードの使い方", files["en/guide/index.html"].decode())

    def test_beta2_guide_uses_localized_images_and_controls(self):
        files = site.production()
        guide = files["en/guide/index.html"].decode()
        self.assertIn('id="language"', guide)
        self.assertIn("Sampling &amp; display", guide)
        self.assertIn("v1.0.0-beta.2-source", guide)
        for path in ("index.html", "guide/index.html", "data/index.html"):
            ja = files[path].decode()
            en = files["en/" + path].decode()
            self.assertNotIn('/images/en/', ja)
            self.assertNotIn("in Japanese, so", en)
            for link in Links(files[path]).links:
                if not link.startswith("/images/") or link.split("/")[-1] in (
                        "tanokami.png", "garden.png"):
                    continue
                self.assertNotIn(f'"{link}"', en)
                translated = link.replace("/images/", "/images/en/")
                self.assertEqual(en.count(f'"{translated}"'), ja.count(f'"{link}"'))
                png = files[translated.lstrip("/")]
                width, height = struct.unpack(">II", png[16:24])
                if f'src="{link}"' in ja:
                    self.assertIn(f'src="{translated}" width="{width}" height="{height}"', en)
                self.assertNotEqual(png, files[link.lstrip("/")])
        for name in ("install", "empty", "lan"):
            self.assertIn(f'href="/images/en/{name}.png"', guide)
            self.assertIn(f'src="/images/en/{name}.png"', guide)
        self.assertIn('id="install"', guide)
        self.assertNotIn("previews are in Japanese", guide)
        for label in ("Agree and install", "Open dashboard", "TANOKAMI Dashboard",
                      "TANOKAMI Node Setup", "Agree and enable LAN", "Set up a node"):
            self.assertIn(label, guide)
        for old in ("同意してインストール", "同意して受信を有効にする", "TANOKAMI 子機の接続設定"):
            self.assertNotIn(old, guide)
        self.assertNotIn("Japanese dashboard", files["en/index.md"].decode())

    def test_untranslated_copy_stops_publication(self):
        from scripts.site_english import languages
        with self.assertRaisesRegex(ValueError, "Missing English site copy"):
            list(languages("index.html", "<p>翻訳されていない見出し</p>", site.SITE))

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
                         {"en/" + path for path in ("index.html", "guide/index.html", "sensors/index.html",
                                                    "data/index.html", "index.md", "llms.txt", "404.html")} |
                         {name.removeprefix("public-site/") for name in site.GUIDE_IMAGES})
        routes = ("", "data/", "guide/", "sensors/")
        self.assertEqual(urls(files), sorted(site.SITE + lang + path
                                             for lang in ("", "en/") for path in routes))
        for path in routes[1:]:
            for name in ("en/llms.txt", "en/index.md"):
                self.assertIn(site.SITE + "en/" + path, files[name].decode())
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
