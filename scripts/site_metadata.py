"""Build JSON-LD from the final localized pages, including only the visible FAQ."""
from html.parser import HTMLParser
import json


class PageText(HTMLParser):
    def __init__(self):
        super().__init__()
        self.lang = self.title = self.description = self.heading = ""
        self.questions = []
        self.in_help = False
        self.field = self.anchor = None
        self.parts = []

    def handle_starttag(self, tag, attrs):
        values = dict(attrs)
        if tag == "html":
            self.lang = values["lang"]
        elif tag == "meta" and values.get("name") == "description":
            self.description = values["content"]
        elif tag == "section" and values.get("id") == "help":
            self.in_help = True
        elif self.in_help and tag == "details":
            self.anchor = values["id"]
            self.question = ""
            self.paragraphs = []
        elif tag == "title" or (self.in_help and tag == "h2") or (
                self.anchor and tag in ("summary", "p")):
            self.field = tag
            self.parts = []

    def handle_data(self, data):
        if self.field:
            self.parts.append(data)

    def handle_endtag(self, tag):
        if tag == self.field:
            text = " ".join("".join(self.parts).split())
            self.field = None
            if tag == "title":
                self.title = text
            elif tag == "h2":
                self.heading = text
            elif tag == "summary":
                self.question = text
            elif tag == "p":
                self.paragraphs.append(text)
        elif self.in_help and tag == "details":
            answer = "\n\n".join(self.paragraphs)
            if not self.anchor or not self.question or not answer:
                raise ValueError("Incomplete FAQ entry")
            self.questions.append((self.anchor, self.question, answer))
            self.anchor = None
        elif tag == "section":
            self.in_help = False


def with_metadata(route, html, site, repo):
    content = PageText()
    content.feed(html)
    content.close()
    if content.lang not in ("ja", "en") or not content.title or not content.description:
        raise ValueError(f"Incomplete page metadata: {route}")
    url = site + route.removesuffix("index.html")
    website = {"@type": "WebSite", "@id": site + "#website", "url": site,
               "name": "TANOKAMI", "inLanguage": ["ja", "en"]}
    software_id = site + "#software"
    page = {
        "@type": "CollectionPage" if route.endswith("sensors/index.html") else "WebPage",
        "@id": url, "url": url, "inLanguage": content.lang,
        "name": content.title, "description": content.description,
        "isPartOf": {"@id": website["@id"]}, "about": {"@id": software_id},
    }
    graph = [website, page]
    if route in ("index.html", "en/index.html"):
        if not content.heading or not content.questions:
            raise ValueError(f"Missing FAQ: {route}")
        license_url = repo + "/blob/main/LICENSE"
        page["mainEntity"] = {"@id": software_id}
        page["hasPart"] = {"@id": url + "#help"}
        graph.append({
            "@type": "SoftwareApplication", "@id": software_id, "name": "TANOKAMI",
            "url": site, "image": site + "images/tanokami.png", "description": content.description,
            "applicationCategory": "UtilitiesApplication", "inLanguage": ["ja", "en"],
            "operatingSystem": ["Windows 11 (x64)", "Linux", "macOS"],
            "license": license_url, "isAccessibleForFree": True,
            "offers": {"@type": "Offer", "price": 0, "priceCurrency": "JPY"},
        })
        graph.append({
            "@type": "SoftwareSourceCode", "name": "TANOKAMI", "codeRepository": repo,
            "targetProduct": {"@id": software_id}, "license": license_url,
        })
        graph.append({
            "@type": "FAQPage", "@id": url + "#help", "url": url + "#help",
            "inLanguage": content.lang, "name": content.heading,
            "mainEntity": [
                {"@type": "Question", "@id": url + "#" + anchor, "name": question,
                 "acceptedAnswer": {"@type": "Answer", "text": answer}}
                for anchor, question, answer in content.questions
            ],
        })
    data = json.dumps({"@context": "https://schema.org", "@graph": graph},
                      ensure_ascii=False, separators=(",", ":"))
    # HTML character references are already decoded. Never allow text to end the script.
    data = data.replace("<", r"\u003c")
    return html.replace("</head>", f'<script type="application/ld+json">{data}</script>\n</head>', 1)
