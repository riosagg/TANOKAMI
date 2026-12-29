#!/usr/bin/env python3
from __future__ import annotations

import re
import sys
from pathlib import Path

FRONTMATTER_RE = re.compile(r"^---\n(.*?)\n---\n", re.DOTALL)

BOOTSTRAP_ENTRY_TEMPLATES = {
    "AGENTS.md": "AGENTS.template.md",
    "README.md": "README.template.md",
}


def parse_frontmatter(text: str) -> dict[str, str]:
    m = FRONTMATTER_RE.match(text)
    if not m:
        return {}
    data: dict[str, str] = {}
    for line in m.group(1).splitlines():
        if ":" not in line:
            continue
        k, v = line.split(":", 1)
        data[k.strip()] = v.strip()
    return data

def check_project_bootstrap_contract(skill_dir: Path, text: str, errors: list[str]) -> None:
    if skill_dir.name != "project-bootstrap":
        return

    if "## Artifact Contract" not in text:
        errors.append(f"{skill_dir / 'SKILL.md'}: missing ## Artifact Contract")

    # Validate distributed entry resources, not a generated project's file count.
    # Other templates remain optional; the initial workflow does not promise them.
    for artifact, template_name in BOOTSTRAP_ENTRY_TEMPLATES.items():
        if artifact not in text:
            errors.append(f"{skill_dir / 'SKILL.md'}: missing entry guidance: {artifact}")
        template_path = skill_dir / "templates" / template_name
        if not template_path.is_file():
            errors.append(f"{skill_dir}: missing entry template: templates/{template_name}")


def main() -> int:
    root = Path(sys.argv[1]) if len(sys.argv) > 1 else Path(".agents/skills")
    if not root.exists():
        print(f"ERROR: skills root not found: {root}")
        return 1

    errors: list[str] = []
    skill_dirs = sorted([p for p in root.iterdir() if p.is_dir()])

    if not skill_dirs:
        errors.append(f"No skill directories found under {root}")

    for d in skill_dirs:
        if not re.fullmatch(r"[a-z0-9]+(?:-[a-z0-9]+)*", d.name):
            errors.append(f"{d}: directory name should be lowercase kebab-case")

        skill_file = d / "SKILL.md"
        if not skill_file.exists():
            errors.append(f"{d}: missing SKILL.md")
            continue

        text = skill_file.read_text(encoding="utf-8")
        fm = parse_frontmatter(text)

        if fm.get("name") != d.name:
            errors.append(f"{skill_file}: frontmatter name must equal directory name ({d.name})")

        desc = fm.get("description", "")
        if not desc:
            errors.append(f"{skill_file}: missing description")
        elif len(desc) < 80:
            errors.append(f"{skill_file}: description is too short for reliable triggering")

        if "## Purpose" not in text:
            errors.append(f"{skill_file}: missing ## Purpose")
        if "## Output" not in text:
            errors.append(f"{skill_file}: missing ## Output")

        check_project_bootstrap_contract(d, text, errors)

    if errors:
        print("Skill validation failed:")
        for e in errors:
            print(f"- {e}")
        return 1

    print(f"Validated {len(skill_dirs)} skills under {root}")
    return 0

if __name__ == "__main__":
    raise SystemExit(main())
