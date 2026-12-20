#!/usr/bin/env python3
"""Print the CHANGELOG.md section of one version, for the GitHub release body.

Usage: release_notes.py 1.2.3 > notes.md
"""

from __future__ import annotations

import re
import sys
from pathlib import Path


def section(text: str, version: str) -> str:
    heading = re.compile(rf"^## \[v?{re.escape(version)}\].*$", re.MULTILINE)
    match = heading.search(text)
    if not match:
        raise SystemExit(f"no CHANGELOG section for {version}")
    rest = text[match.end():]
    end = re.search(r"^## \[|^\[[^\]]+\]: ", rest, re.MULTILINE)
    return (rest[: end.start()] if end else rest).strip() + "\n"


if __name__ == "__main__":
    print(section(Path("CHANGELOG.md").read_text(encoding="utf-8"), sys.argv[1]), end="")
