#!/usr/bin/env python3
"""Offline checks for local Markdown links, GitHub-style heading anchors and fences.

Supports ATX/setext headings, duplicate headings, HTML id/name anchors, inline
links/images and single-line reference definitions. Code is ignored. External
URLs are not fetched. Templates, HTML-generated headings, MDX and other renderer
extensions need their own checks; this is not a complete Markdown parser.
"""
from __future__ import annotations

import argparse
import html
import os
import re
import unicodedata
from dataclasses import dataclass
from pathlib import Path
from urllib.parse import unquote, urlsplit


@dataclass(frozen=True)
class Issue:
    path: Path
    line: int
    message: str


def _visible_lines(text: str) -> tuple[list[tuple[int, str]], list[tuple[int, str]]]:
    visible: list[tuple[int, str]] = []
    errors: list[tuple[int, str]] = []
    fence: tuple[str, int, int] | None = None
    for number, line in enumerate(text.splitlines(), 1):
        match = re.match(r"^ {0,3}(`{3,}|~{3,})(.*)$", line)
        if fence:
            if match and match[1][0] == fence[0] and len(match[1]) >= fence[1] and not match[2].strip():
                fence = None
            continue
        if match and not (match[1][0] == "`" and "`" in match[2]):
            fence = (match[1][0], len(match[1]), number)
            continue
        visible.append((number, line))
    if fence:
        errors.append((fence[2], "unclosed code fence"))
    return visible, errors


def heading_anchors(text: str) -> set[str]:
    lines, _ = _visible_lines(text)
    anchors: set[str] = set()
    for index, (_, line) in enumerate(lines):
        anchors.update(html.unescape(value) for value in re.findall(
            r"<(?:[A-Za-z][\w:-]*)\b[^>]*?\b(?:id|name)=[\"']([^\"']+)[\"']", line))
        match = re.match(r"^ {0,3}#{1,6}[ \t]+(.+?)\s*#*\s*$", line)
        heading = match[1] if match else None
        if heading is None and index + 1 < len(lines):
            next_number, next_line = lines[index + 1]
            if next_number == lines[index][0] + 1 and line.strip() and re.fullmatch(r" {0,3}(?:=+|-+)\s*", next_line):
                heading = line.strip()
        if heading is None:
            continue
        heading = re.sub(r"<[^>]+>", "", heading)
        heading = re.sub(r"!?\[([^\]]+)\]\([^)]*\)", r"\1", heading)
        heading = re.sub(r"\\([!\"#$%&'()*+,\-./:;<=>?@\[\]^_`{|}~])", r"\1", heading)
        heading = html.unescape(heading).lower()
        slug = "".join("-" if char.isspace() else char for char in heading
                       if char.isspace() or char in "_-" or unicodedata.category(char)[0] in "LNM")
        candidate, suffix = slug, 0
        while candidate in anchors:
            suffix += 1
            candidate = f"{slug}-{suffix}"
        anchors.add(candidate)
    return anchors


def _destination(raw: str) -> str:
    raw = raw.strip()
    if raw.startswith("<"):
        end = raw.find(">")
        return raw[1:end] if end >= 0 else raw
    match = re.match(r"(?:\\.|[^\s])+", raw)
    return re.sub(r"\\([ ()\\])", r"\1", match[0]) if match else ""


def local_links(text: str) -> list[tuple[int, str]]:
    lines, _ = _visible_lines(text)
    definitions: dict[str, str] = {}
    result: list[tuple[int, str]] = []
    def reference(value: str) -> str:
        return " ".join(value.split()).casefold()
    for _, line in lines:
        match = re.match(r"^ {0,3}\[([^\]]+)\]:\s*(.+)$", line)
        if match:
            definitions.setdefault(reference(match[1]), _destination(match[2]))
    for number, original in lines:
        if re.match(r"^ {0,3}\[[^\]]+\]:", original):
            continue
        # Inline code may contain examples that are not links.
        line = re.sub(r"(`+).*?(?<!`)\1(?!`)", "", original)
        for match in re.finditer(r"!?\[[^\]\n]*\]\(", line):
            cursor, start, depth = match.end(), match.end(), 1
            angled = False
            while cursor < len(line):
                char = line[cursor]
                if char == "\\":
                    cursor += 2
                    continue
                if char == "<":
                    angled = True
                elif char == ">":
                    angled = False
                elif not angled and char == "(":
                    depth += 1
                elif not angled and char == ")":
                    depth -= 1
                    if depth == 0:
                        result.append((number, _destination(line[start:cursor])))
                        break
                cursor += 1
        for match in re.finditer(r"!?\[([^\]\n]+)\](?!\()(?:(\[)([^\]\n]*)\])?", line):
            label = match[3] or match[1]
            key = reference(label)
            if key in definitions:
                result.append((number, definitions[key]))
            elif match[2]:
                result.append((number, "undefined-reference:" + label))
    return result


def check_documents(paths: list[Path], root: Path) -> list[Issue]:
    root = root.resolve()
    issues: list[Issue] = []
    cache: dict[Path, str] = {}
    def read(path: Path) -> str:
        if path not in cache:
            cache[path] = path.read_text(encoding="utf-8-sig")
        return cache[path]
    for source in dict.fromkeys(path.resolve() for path in paths):
        if not source.is_relative_to(root):
            issues.append(Issue(source, 1, "source is outside --root"))
            continue
        try:
            text = read(source)
        except (OSError, UnicodeError) as exc:
            issues.append(Issue(source, 1, f"cannot read Markdown: {exc}"))
            continue
        _, errors = _visible_lines(text)
        issues.extend(Issue(source, number, message) for number, message in errors)
        for number, link in local_links(text):
            if link.startswith("undefined-reference:"):
                issues.append(Issue(source, number, link))
                continue
            try:
                url = urlsplit(html.unescape(link))
            except ValueError:
                issues.append(Issue(source, number, f"invalid link: {link}"))
                continue
            if url.scheme or url.netloc:
                continue
            target_path = unquote(url.path)
            if not target_path:
                target = source
            else:
                target = ((root / target_path.lstrip("/")) if target_path.startswith("/")
                          else source.parent / target_path).resolve()
            if not target.is_relative_to(root):
                issues.append(Issue(source, number, f"link outside --root: {link}"))
            elif not target.exists():
                issues.append(Issue(source, number, f"missing link target: {link}"))
            elif url.fragment and target.is_file() and target.suffix.lower() == ".md":
                try:
                    if unquote(url.fragment) not in heading_anchors(read(target)):
                        issues.append(Issue(source, number, f"missing anchor: {link}"))
                except (OSError, UnicodeError) as exc:
                    issues.append(Issue(source, number, f"cannot inspect target: {exc}"))
    return issues


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("paths", nargs="*", help="Markdown files or directories (relative to --root)")
    parser.add_argument("--root", type=Path, default=Path.cwd(), help="repository root, default: current directory")
    args = parser.parse_args()
    root = args.root.resolve()
    candidates = [root / value for value in args.paths] if args.paths else [root / name for name in ("README.md", "AGENTS.md", "docs") if (root / name).exists()]
    paths: list[Path] = []
    excluded = {".git", "node_modules", ".venv", "vendor", "dist", "build", "logs"}
    for candidate in candidates:
        if candidate.is_dir():
            # Prune generated files before traversal, especially Go/Arduino build caches.
            found = []
            for folder, dirs, files in os.walk(candidate):
                dirs[:] = [name for name in dirs if name not in excluded]
                found.extend(Path(folder) / name for name in files if Path(name).match("*.md"))
            paths.extend(sorted(found))
        else:
            paths.append(candidate)
    if not paths:
        parser.error("no Markdown files selected")
    issues = check_documents(paths, root)
    for issue in issues:
        name = issue.path.relative_to(root) if issue.path.is_relative_to(root) else issue.path
        print(f"{name}:{issue.line}: {issue.message}")
    print(f"Checked {len(set(path.resolve() for path in paths))} Markdown files: {len(issues)} errors (external URLs and renderer extensions not checked).")
    return 1 if issues else 0


if __name__ == "__main__":
    raise SystemExit(main())
