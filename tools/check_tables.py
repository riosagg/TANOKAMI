"""Markdown の GFM テーブル列数を検査する（エスケープされたパイプを考慮）."""

import pathlib
import re

TARGETS = ("MIGRATION_GO.md", "DECISIONS.md", "README.md", "AGENTS.md", "API_CONTRACT.md")
FENCE = chr(96) * 3


def columns(line: str) -> int:
    protected = line.replace("\\|", "\x00")
    return len(protected.split("|")[1:-1])


for name in TARGETS:
    path = pathlib.Path(name)
    if not path.exists():
        print(f"{name}: 無し")
        continue
    text = path.read_text(encoding="utf-8")
    in_fence = False
    head = None
    bad = []
    for index, line in enumerate(text.splitlines(), 1):
        stripped = line.strip()
        if stripped.startswith(FENCE):
            in_fence = not in_fence
            head = None
            continue
        if in_fence:
            continue
        if stripped.startswith("|") and stripped.endswith("|"):
            if re.match(r"^\|[-:\s|]+\|$", stripped.replace("\\|", "\x00")):
                continue
            count = columns(stripped)
            if head is None:
                head = count
            elif count != head:
                bad.append((index, head, count))
        else:
            head = None
    print(f"{name}: {'OK' if not bad else bad}")
