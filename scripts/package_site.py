"""Build the static tanokami.tooluu.co.uk site for Cloudflare Pages Direct Upload."""
import argparse
import struct
from html.parser import HTMLParser
from pathlib import Path
from urllib.parse import quote
import xml.etree.ElementTree as ET
import zipfile

if __package__:
    from .site_pages import REPO, edition, references
    from .site_english import english_references, languages
    from .site_metadata import with_metadata
    from .package_source import GUIDE_IMAGES, SOURCE_ROOT, source_files
else:
    from site_pages import REPO, edition, references
    from site_english import english_references, languages
    from site_metadata import with_metadata
    from package_source import GUIDE_IMAGES, SOURCE_ROOT, source_files

SITE = "https://tanokami.tooluu.co.uk/"
HEADERS = b"""/*
  X-Content-Type-Options: nosniff
  Permissions-Policy: serial=()
  Referrer-Policy: strict-origin-when-cross-origin
  Content-Security-Policy: frame-ancestors 'none'; object-src 'none'; base-uri 'none'
"""


class Page(HTMLParser):
    excluded = False
    canonical = None

    def handle_starttag(self, tag, attrs):
        a = {k: v or "" for k, v in attrs}
        if tag == "meta":
            if (a.get("http-equiv", "").lower() == "refresh" or
                    (a.get("name", "").lower() in ("robots", "googlebot") and
                     {"noindex", "none"}.intersection(a.get("content", "").lower().replace(",", " ").split()))):
                self.excluded = True
        if tag == "link" and "canonical" in a.get("rel", "").lower().split():
            self.canonical = a.get("href", "")


def public_pages(entries):
    # Only hash-checked artwork from the source manifest can replace a screenshot.
    entries = [(path, data) for path, data in entries if path.startswith("public-site/")]
    screenshots = {
        "/images/" + path.rsplit("/", 1)[1]: struct.unpack(">II", data[16:24])
        for path, data in entries if path in GUIDE_IMAGES and path.startswith("public-site/images/en/")
    }
    for path, data in entries:
        if path == "public-site/index.html":
            for name, html in edition(data.decode()):
                for route, version in languages(name, html, SITE, screenshots):
                    yield "public-site/" + route, with_metadata(route, version, SITE, REPO).encode()
        else:
            yield path, data


def build(entries):
    """Only the reviewed public-site subtree may supply pages and artwork."""
    files = {}
    urls = set()
    for path, data in entries:
        if not path.startswith("public-site/"):
            continue
        name = path.removeprefix("public-site/")
        if path in GUIDE_IMAGES:
            files[name] = data
            continue
        parts = name.lower().split("/")
        if (not name.endswith(".html") or parts[-1] == "404.html" or
                set(parts) & {"private", "preview", "draft", "admin"} or
                any(c in name for c in "?#")):
            continue
        html = data.decode("utf-8")
        page = Page()
        page.feed(html)
        page.close()
        if page.excluded:
            continue
        route = name.removesuffix("index.html") if parts[-1] == "index.html" else name[:-5]
        url = SITE + quote(route)
        if page.canonical is None:
            if "</head>" not in html:
                raise ValueError(f"Missing head: {name}")
            html = html.replace("</head>", f'<link rel="canonical" href="{url}">\n</head>', 1)
        elif page.canonical != url:
            raise ValueError(f"Unexpected canonical URL: {name}")
        if url in urls:
            raise ValueError(f"Duplicate URL: {name}")
        urls.add(url)
        files[name] = html.encode()
    if "index.html" not in files:
        raise ValueError("Missing public home page")
    sitemap = ET.Element("urlset", xmlns="http://www.sitemaps.org/schemas/sitemap/0.9")
    for url in sorted(urls):
        ET.SubElement(ET.SubElement(sitemap, "url"), "loc").text = url
    files["sitemap.xml"] = ET.tostring(sitemap, encoding="utf-8", xml_declaration=True)
    files["robots.txt"] = ("User-agent: *\nAllow: /\n"
                           "Content-Signal: search=yes, ai-input=yes, ai-train=yes\n\n"
                           f"Sitemap: {SITE}sitemap.xml\n").encode()
    files["_headers"] = HEADERS
    return files


def write_zip(files, output):
    with zipfile.ZipFile(output, "x") as archive:
        for name, data in sorted(files.items()):
            archive.writestr(zipfile.ZipInfo(name), data, compress_type=zipfile.ZIP_DEFLATED)


def production():
    files = build(public_pages(source_files(SOURCE_ROOT)))
    for name, text in references(SITE):
        files[name] = (text + f"- [English]({SITE}en/)\n").encode()
    for name, text in english_references(SITE, REPO):
        files[name] = text.encode()
    # Prevent Pages from treating unknown paths such as /writer/ as SPA routes.
    files["404.html"] = ('<!doctype html><html lang="ja"><meta charset="utf-8">'
                         '<meta name="viewport" content="width=device-width,initial-scale=1">'
                         '<meta name="robots" content="noindex"><title>ページが見つかりません｜TANOKAMI</title>'
                         '<h1>ページが見つかりません</h1><p><a href="/">TANOKAMIのトップに戻る</a></p></html>').encode()
    files["en/404.html"] = ('<!doctype html><html lang="en"><meta charset="utf-8">'
                            '<meta name="viewport" content="width=device-width,initial-scale=1">'
                            '<meta name="robots" content="noindex"><title>Page not found | TANOKAMI</title>'
                            '<h1>Page not found</h1><p><a href="/en/">Return to TANOKAMI</a></p></html>').encode()
    return files


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=Path, required=True, help="new ZIP path")
    args = parser.parse_args()
    files = production()
    write_zip(files, args.output)
    print(f"{len(files)} files for {SITE} -> {args.output}")
