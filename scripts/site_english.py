"""Publish an English copy of each site page, without a client-side translator."""
import json
import re
from html import escape, unescape
from html.parser import HTMLParser
from pathlib import Path

MESSAGES = json.loads(Path(__file__).with_name("site_en.json").read_text(encoding="utf-8"))
JAPANESE = re.compile(r"[\u3001-\u30ff\u3400-\u9fff\uff00-\uffef]")
ATTRIBUTE = re.compile(r'\b(alt|aria-label|content|placeholder|title|href|src|width|height|data-image-width|data-image-height)="([^"]*)"')


def translate(value):
    key = unescape(value.strip())
    if not JAPANESE.search(key):
        return value
    if key not in MESSAGES:
        raise ValueError(f"Missing English site copy in site_en.json: {key[:80]}")
    return value.replace(value.strip(), escape(MESSAGES[key]))


def attribute(match, screenshot=None):
    name, value = match.groups()
    if screenshot and name in ("width", "height", "data-image-width", "data-image-height"):
        value = screenshot[0 if name.endswith("width") else 1]
    elif name in ("href", "src"):
        if value.startswith("images/"):
            value = "/" + value
        elif value.startswith("/") and not value.startswith("/images/"):
            value = "/en" + value
        if screenshot:
            value = value.replace("/images/", "/images/en/", 1)
    else:
        value = translate(value)
    return f'{name}="{value}"'


class EnglishHTML(HTMLParser):
    """Edit text and accessible labels while preserving the shared scripts, SVG and CSS."""

    def __init__(self, screenshots):
        super().__init__(convert_charrefs=False)
        self.screenshots = screenshots
        self.out = []
        self.verbatim = False

    def handle_starttag(self, tag, attrs):
        self.verbatim = tag in ("style", "script")
        image = next((v for k, v in attrs if k in ("src", "href") and v), "")
        size = self.screenshots.get("/" + image.lstrip("/"))
        self.out.append(ATTRIBUTE.sub(lambda match: attribute(match, size), self.get_starttag_text()))

    def handle_startendtag(self, tag, attrs):
        self.handle_starttag(tag, attrs)

    def handle_endtag(self, tag):
        self.verbatim = False
        self.out.append(f"</{tag}>")

    def handle_data(self, data):
        self.out.append(data if self.verbatim else translate(data))

    def handle_decl(self, decl):
        self.out.append(f"<!{decl}>")

    def handle_comment(self, data):
        self.out.append(f"<!--{data}-->")

    def handle_entityref(self, name):
        self.out.append(f"&{name};")

    def handle_charref(self, name):
        self.out.append(f"&#{name};")


def languages(name, japanese, site, screenshots=None):
    """Link the two static documents for a route. Assets remain in /images/."""
    path = name.removesuffix("index.html")
    alternate = "".join(
        f'<link rel="alternate" hreflang="{lang}" href="{site}{prefix}{path}">\n'
        for lang, prefix in (("ja", ""), ("en", "en/"), ("x-default", ""))
    )
    parser = EnglishHTML(screenshots or {})
    parser.feed(japanese)
    parser.close()
    english = "".join(parser.out).replace('<html lang="ja">', '<html lang="en">', 1)
    for prefix, text, other, label, target in (
        ("", japanese, "en", "English", "/en/"),
        ("en/", english, "ja", "日本語", "/"),
    ):
        switch = f'<a class="language" hreflang="{other}" lang="{other}" href="{target}{path}">{label}</a>'
        text = text.replace("</nav>", switch + "</nav>", 1)
        yield prefix + name, text.replace("</head>", alternate + "</head>", 1)


def english_references(site, repo):
    home = site + "en/"
    summary = ("TANOKAMI is free, open-source software for field and greenhouse monitoring. "
               "Keep readings on your own computer and follow changes in English or Japanese.")
    links = f"""- [Getting started]({home}guide/)
- [Dashboard screens]({home}guide/#screens)
- [Sensors and connections]({home}sensors/)
- [Reading the charts]({home}data/)
- [Frequently asked questions]({home}#help)
- [Source code]({repo})
- [Report a security issue]({repo}/blob/main/SECURITY.md)
"""
    heading = f"# TANOKAMI\n\n> {summary}\n\n"
    yield "en/llms.txt", heading + f"- [Overview]({home}index.md)\n" + links
    yield "en/index.md", heading + f"""[English website]({home}) · [日本語]({site})

## Getting started

Source code is available now. The Windows installer is still in preparation.
You can open the dashboard without a sensor. Use Settings → Sampling & display → Language to choose English or Japanese.
The dashboard asks the AI to reply in the selected language. Saved names and previous conversations stay as entered.
Use the dashboard on the receiver computer to flash Wi-Fi nodes over USB.

## Readings and records

A supported node has up to 16 configuration slots. The catalog includes 42 sensor profiles.
TANOKAMI is designed to handle 59 metrics, including calculated values such as dew point. Many have yet to be tested with real sensors. Check the exact model and interface before buying.

Missing readings stay blank. Soil probe N, P, K and salinity are estimates based on electrical conductivity. Treat soil pH as a reference.
Export readings as CSV. AI is optional. Run both the answer model and document search locally to keep readings and documents on your computer.
Decisions about watering and fertilizer remain yours.

## Further reading

{links}"""
