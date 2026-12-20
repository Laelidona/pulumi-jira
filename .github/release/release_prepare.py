#!/usr/bin/env python3
"""Prepare a release by computing the next version and rewriting ``CHANGELOG.md``.

Shared by every Velmios repo via ``Laelidona/github-actions/actions/release-prepare``.

Workflow:

* Read the ``[Unreleased]`` section of ``CHANGELOG.md`` at the repo root.
* Always inspect Conventional Commits since the latest ``v[0-9]*.[0-9]*.[0-9]*``
  tag (excluding ``chore(release)`` commits) to decide the SemVer bump:

  - ``BREAKING CHANGE`` / ``!`` in subject  -> major
  - ``feat`` (anywhere since last tag)      -> minor
  - otherwise                                -> patch

* Choose the release body in this order:

  1. Curated ``[Unreleased]`` bullets, when present.
  2. Otherwise, notes generated from commit subjects (``feat`` -> Added,
     ``fix`` -> Fixed, ``refactor``/``perf``/``revert``/non-conventional ->
     Changed; ``chore``/``ci``/``docs``/``test``/``style``/``build`` omitted).
  3. Otherwise, when ``on_empty=refresh``: a generic dependency-refresh body
     with a forced minor bump. When ``on_empty=skip``: emit ``released=false``.

* Rewrite ``CHANGELOG.md``:

  - Keep the ``## [Unreleased]`` heading (empty body) at the top.
  - Insert ``## [X.Y.Z]`` or ``## [vX.Y.Z]`` (style detected from the file)
    directly below it, followed by the chosen body.
  - Update or append the ``[Unreleased]:`` compare link.

* Optionally bump version fields in ``version_files`` (``package.json`` or
  ``pyproject.toml`` paths, newline-separated).
* Emit ``released``, ``version``, ``tag``, ``bump`` (and optionally
  ``major_tag``) to ``$GITHUB_OUTPUT``.

Local-only ``--backfill`` rewrites past dependency-refresh sections whose
git range actually contains user-facing commits.
"""

from __future__ import annotations

import argparse
import json
import os
import re
import subprocess
import sys
from collections import OrderedDict
from datetime import UTC, datetime
from pathlib import Path

CHANGELOG = Path("CHANGELOG.md")

TAG_RE = re.compile(r"^v?(\d+)\.(\d+)\.(\d+)$")
FEAT_RE = re.compile(r"^feat(\([^)]+\))?:")
BREAKING_SUBJECT_RE = re.compile(r"^[a-zA-Z]+(\([^)]+\))?!:")
CONVENTIONAL_RE = re.compile(
    r"^(?P<type>[a-zA-Z]+)(?:\((?P<scope>[^)]+)\))?!?:\s*(?P<summary>.+)$"
)
CHORE_RELEASE_RE = re.compile(r"^chore\(release\)")
UNRELEASED_BODY_RE = re.compile(
    r"^## \[Unreleased\][^\n]*\n(.*?)(?=^## \[|^\[Unreleased\]:|\Z)",
    flags=re.MULTILINE | re.DOTALL,
)
UNRELEASED_LINK_RE = re.compile(r"^\[Unreleased\]: [^\n]+\n", flags=re.MULTILINE)
BULLET_RE = re.compile(r"^\s*[-*]\s+\S", flags=re.MULTILINE)
VERSIONED_HEADER_RE = re.compile(
    r"^## \[(?P<link>v?)(?P<ver>\d+\.\d+\.\d+)\]",
    flags=re.MULTILINE,
)
PYPROJECT_VERSION_RE = re.compile(
    r"^(version\s*=\s*)\"[^\"]+\"",
    flags=re.MULTILINE,
)
DEPENDENCY_REFRESH_MARKER = "Dependency refresh: rebuild with the latest compatible libraries"

EXCLUDE_TYPES = frozenset({"chore", "ci", "docs", "test", "style", "build"})
CHANGED_TYPES = frozenset({"refactor", "perf", "revert"})

DEPENDENCY_REFRESH_BODY = (
    "### Changed\n"
    "\n"
    "- Dependency refresh: rebuild with the latest compatible libraries "
    "(lockfile refresh, no functional changes).\n"
)


def run(*args: str) -> str:
    """Run a command and return stdout. Raise CalledProcessError on failure."""
    return subprocess.run(args, check=True, capture_output=True, text=True).stdout


def owner_repo() -> str:
    """Return ``owner/repo`` from ``GITHUB_REPOSITORY`` or the origin remote."""
    env = os.environ.get("GITHUB_REPOSITORY", "").strip()
    if env:
        return env
    try:
        url = run("git", "config", "--get", "remote.origin.url").strip()
    except subprocess.CalledProcessError:
        sys.exit("GITHUB_REPOSITORY unset and no origin remote")
    # git@github.com:Owner/repo.git or https://github.com/Owner/repo.git
    match = re.search(r"[:/]([^/]+/[^/]+?)(?:\.git)?$", url)
    if not match:
        sys.exit(f"could not parse owner/repo from origin: {url!r}")
    return match.group(1)


def last_tag() -> str | None:
    """Return the latest semver tag in the form ``vX.Y.Z``, or ``None``."""
    try:
        return run(
            "git",
            "describe",
            "--tags",
            "--abbrev=0",
            "--match",
            "v[0-9]*.[0-9]*.[0-9]*",
        ).strip()
    except subprocess.CalledProcessError:
        return None


def commits_since(tag: str | None, until: str | None = None) -> list[tuple[str, str]]:
    """Return ``(subject, body)`` tuples for commits in ``tag..until`` (or HEAD).

    Omits ``chore(release)`` commits so release bumps do not feed into the next
    bump/notes calculation.
    """
    end = until or "HEAD"
    rev_range = f"{tag}..{end}" if tag else end
    separator = "<<<COMMIT>>>"
    out = run("git", "log", f"--pretty=format:{separator}%s%n%b", rev_range)
    commits: list[tuple[str, str]] = []
    for chunk in out.split(separator):
        chunk = chunk.strip("\n")
        if not chunk:
            continue
        subject, _, body = chunk.partition("\n")
        if CHORE_RELEASE_RE.match(subject):
            continue
        commits.append((subject, body))
    return commits


def bump_kind(commits: list[tuple[str, str]]) -> str:
    """Decide the SemVer bump kind from Conventional Commits since last tag."""
    bump = "patch"
    for subject, body in commits:
        if (
            BREAKING_SUBJECT_RE.match(subject)
            or "BREAKING CHANGE" in body
            or "BREAKING-CHANGE" in body
        ):
            return "major"
        if FEAT_RE.match(subject):
            bump = "minor"
    return bump


def next_version(prev: str, bump: str) -> str:
    """Bump ``prev`` (``vX.Y.Z`` or ``X.Y.Z``) according to ``bump``."""
    match = TAG_RE.match(prev)
    if not match:
        sys.exit(f"unexpected previous tag format: {prev!r}")
    major, minor, patch = (int(part) for part in match.groups())
    if bump == "major":
        major, minor, patch = major + 1, 0, 0
    elif bump == "minor":
        minor, patch = minor + 1, 0
    else:
        patch += 1
    return f"{major}.{minor}.{patch}"


def major_tag_from(version: str) -> str:
    """Return floating major tag ``vN`` from ``vX.Y.Z`` / ``X.Y.Z``."""
    match = TAG_RE.match(version)
    if not match:
        sys.exit(f"unexpected version format for major tag: {version!r}")
    return f"v{match.group(1)}"


def unreleased_body(text: str) -> str:
    """Return the body between ``## [Unreleased]`` and the next section/EOF."""
    match = UNRELEASED_BODY_RE.search(text)
    return match.group(1).strip("\n") if match else ""


def has_curated_entries(body: str) -> bool:
    """Return ``True`` when the [Unreleased] body has at least one bullet."""
    return BULLET_RE.search(body) is not None


def detect_link_prefix(text: str, version_files: list[str]) -> str:
    """Return ``'v'`` or ``''`` for ``## [vX.Y.Z]`` vs ``## [X.Y.Z]`` headings.

    Prefers an existing versioned heading. When the changelog has none yet,
    defaults to ``v`` when any ``version_files`` entry is a ``pyproject.toml``.
    """
    match = VERSIONED_HEADER_RE.search(text)
    if match:
        return match.group("link")
    if any(Path(path).name == "pyproject.toml" for path in version_files):
        return "v"
    return ""


def commit_notes(commits: list[tuple[str, str]]) -> str:
    """Turn commit subjects into Keep a Changelog sections.

    - ``feat`` -> Added
    - ``fix`` -> Fixed
    - ``refactor`` / ``perf`` / ``revert`` / non-conventional -> Changed
    - ``chore`` / ``ci`` / ``docs`` / ``test`` / ``style`` / ``build`` omitted

    Each bullet keeps the scope: ``fix(users): x (#21)`` -> ``- users: x (#21)``.
    """
    sections: dict[str, list[str]] = {
        "Added": [],
        "Fixed": [],
        "Changed": [],
    }
    for subject, _body in commits:
        match = CONVENTIONAL_RE.match(subject)
        if not match:
            sections["Changed"].append(f"- {subject}")
            continue
        ctype = match.group("type").lower()
        if ctype in EXCLUDE_TYPES:
            continue
        scope = match.group("scope")
        summary = match.group("summary").strip()
        bullet = f"- {scope}: {summary}" if scope else f"- {summary}"
        if ctype == "feat":
            sections["Added"].append(bullet)
        elif ctype == "fix":
            sections["Fixed"].append(bullet)
        elif ctype in CHANGED_TYPES:
            sections["Changed"].append(bullet)
        else:
            sections["Changed"].append(bullet)

    parts: list[str] = []
    for heading in ("Added", "Fixed", "Changed"):
        bullets = sections[heading]
        if not bullets:
            continue
        parts.append(f"### {heading}\n\n" + "\n".join(bullets))
    return "\n\n".join(parts)


def rewrite_changelog(
    text: str,
    version: str,
    date: str,
    body: str,
    prev_tag: str,
    link_prefix: str,
    repo: str,
) -> str:
    """Return ``text`` with the ``[Unreleased]`` section finalized as a release."""
    heading = f"{link_prefix}{version}"
    replacement = f"## [Unreleased]\n\n## [{heading}] - {date}\n\n{body.strip()}\n\n"
    new_text, count = UNRELEASED_BODY_RE.subn(replacement, text, count=1)
    if count != 1:
        sys.exit("could not locate [Unreleased] section to rewrite")

    new_link = (
        f"[Unreleased]: https://github.com/{repo}/compare/v{version}...HEAD\n"
        f"[{heading}]: https://github.com/{repo}/compare/{prev_tag}...v{version}\n"
    )
    new_text, count = UNRELEASED_LINK_RE.subn(new_link, new_text, count=1)
    if count == 0:
        if not new_text.endswith("\n"):
            new_text += "\n"
        new_text += "\n" + new_link
    elif count != 1:
        sys.exit("could not locate [Unreleased] compare link")

    return new_text


def bump_package_json(path: Path, version: str) -> None:
    """Update the ``version`` field of a ``package.json`` in place."""
    if not path.exists():
        sys.exit(f"{path} not found")
    text = path.read_text(encoding="utf-8")
    data = json.loads(text, object_pairs_hook=OrderedDict)
    if "version" not in data:
        sys.exit(f"{path} has no version field")
    data["version"] = version
    path.write_text(
        json.dumps(data, indent=2, ensure_ascii=False) + "\n",
        encoding="utf-8",
    )


def bump_pyproject(path: Path, version: str) -> None:
    """Update the first ``version = "..."`` field in a ``pyproject.toml``."""
    if not path.exists():
        sys.exit(f"{path} not found")
    text = path.read_text(encoding="utf-8")
    new_text, count = PYPROJECT_VERSION_RE.subn(rf'\1"{version}"', text, count=1)
    if count != 1:
        sys.exit(f"could not locate version field in {path}")
    path.write_text(new_text, encoding="utf-8")


def bump_version_files(version_files: list[str], version: str) -> None:
    """Bump each path in ``version_files`` according to its basename."""
    for raw in version_files:
        path = Path(raw)
        name = path.name
        if name == "package.json":
            bump_package_json(path, version)
        elif name == "pyproject.toml":
            bump_pyproject(path, version)
        else:
            sys.exit(f"unsupported version file: {raw!r} (want package.json or pyproject.toml)")


def parse_version_files(raw: str) -> list[str]:
    """Split a newline/comma-separated ``version_files`` input into paths."""
    files: list[str] = []
    for part in re.split(r"[\n,]+", raw):
        part = part.strip()
        if part:
            files.append(part)
    return files


def emit_outputs(**kwargs: str) -> None:
    """Write key=value pairs to ``$GITHUB_OUTPUT`` (or stdout when unset)."""
    path = os.environ.get("GITHUB_OUTPUT")
    if not path:
        for key, value in kwargs.items():
            print(f"{key}={value}")
        return
    with Path(path).open("a", encoding="utf-8") as handle:
        for key, value in kwargs.items():
            handle.write(f"{key}={value}\n")


def choose_body(
    curated: str,
    commits: list[tuple[str, str]],
    on_empty: str,
) -> tuple[str | None, str, bool]:
    """Return ``(body, bump, force_minor_refresh)``.

    ``body`` is ``None`` when the release should be skipped.
    """
    if has_curated_entries(curated):
        return curated, bump_kind(commits), False

    notes = commit_notes(commits)
    if notes:
        print(
            "::warning::[Unreleased] has no curated entries; "
            "auto-generating release notes from commits since last tag."
        )
        return notes, bump_kind(commits), False

    if on_empty == "skip":
        return None, "patch", False

    print(
        "[Unreleased] has no curated entries and no user-facing commits; "
        "cutting a 'dependency refresh' minor release."
    )
    return DEPENDENCY_REFRESH_BODY, "minor", True


def backfill(_version_files: list[str]) -> int:
    """Rewrite past dependency-refresh sections that hid real commits."""
    if not CHANGELOG.exists():
        sys.exit("CHANGELOG.md not found")

    text = CHANGELOG.read_text(encoding="utf-8")
    headers = list(VERSIONED_HEADER_RE.finditer(text))
    if not headers:
        print("No versioned sections to backfill.")
        return 0

    # Collect (body_start, body_end, new_body, ver) then splice newest->oldest
    # so earlier offsets stay valid.
    replacements: list[tuple[int, int, str, str]] = []
    for index, match in enumerate(headers):
        ver = match.group("ver")
        nl = text.find("\n", match.end())
        body_start = nl + 1 if nl != -1 else match.end()
        end = headers[index + 1].start() if index + 1 < len(headers) else len(text)
        footer = re.search(r"^\[", text[body_start:end], flags=re.MULTILINE)
        body_end = body_start + footer.start() if footer else end
        if DEPENDENCY_REFRESH_MARKER not in text[body_start:body_end]:
            continue

        tag = f"v{ver}"
        try:
            prev = run("git", "describe", "--tags", "--abbrev=0", f"{tag}^").strip()
        except subprocess.CalledProcessError:
            prev = None
        notes = commit_notes(commits_since(prev, until=tag))
        if not notes:
            continue
        replacements.append((body_start, body_end, notes.strip() + "\n\n", ver))

    if not replacements:
        print("No dependency-refresh sections needed rewriting.")
        return 0

    for body_start, body_end, new_body, _ver in reversed(replacements):
        text = text[:body_start] + new_body + text[body_end:]

    CHANGELOG.write_text(text, encoding="utf-8")
    rewritten = [ver for *_rest, ver in replacements]
    print(f"Rewrote {len(rewritten)} section(s): {', '.join(rewritten)}")
    print("REWRITTEN=" + ",".join(rewritten))
    return 0


def main(argv: list[str] | None = None) -> int:
    """Compute the next release and rewrite the changelog. Return shell exit code."""
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--version-files",
        default=os.environ.get("INPUT_VERSION_FILES", ""),
        help="Newline/comma-separated package.json / pyproject.toml paths to bump",
    )
    parser.add_argument(
        "--on-empty",
        choices=("refresh", "skip"),
        default=os.environ.get("INPUT_ON_EMPTY", "refresh"),
        help="When no curated bullets and no commit notes: refresh or skip",
    )
    parser.add_argument(
        "--emit-major-tag",
        action=argparse.BooleanOptionalAction,
        default=os.environ.get("INPUT_EMIT_MAJOR_TAG", "false").lower()
        in ("1", "true", "yes"),
        help="Also emit major_tag=vN (for floating major peel)",
    )
    parser.add_argument(
        "--backfill",
        action="store_true",
        help="Rewrite past dependency-refresh sections from git history (local)",
    )
    args = parser.parse_args(argv)
    version_files = parse_version_files(args.version_files)

    if args.backfill:
        return backfill(version_files)

    if not CHANGELOG.exists():
        sys.exit("CHANGELOG.md not found")

    text = CHANGELOG.read_text(encoding="utf-8")
    curated = unreleased_body(text)
    prev_tag = last_tag()
    commits = commits_since(prev_tag)

    body, bump, _force_refresh = choose_body(curated, commits, args.on_empty)
    if body is None:
        print("No curated bullets and no user-facing commits; skipping release.")
        outputs: dict[str, str] = {"released": "false"}
        if args.emit_major_tag and prev_tag is not None:
            outputs["major_tag"] = major_tag_from(prev_tag)
        emit_outputs(**outputs)
        return 0

    prev = prev_tag or "v0.0.0"
    version = next_version(prev, bump)
    date = datetime.now(tz=UTC).strftime("%Y-%m-%d")
    link_prefix = detect_link_prefix(text, version_files)
    repo = owner_repo()

    new_text = rewrite_changelog(text, version, date, body, prev, link_prefix, repo)
    CHANGELOG.write_text(new_text, encoding="utf-8")
    bump_version_files(version_files, version)

    print(f"Cutting release v{version} ({bump} bump from {prev})")
    outputs = {
        "released": "true",
        "version": version,
        "tag": f"v{version}",
        "bump": bump,
    }
    if args.emit_major_tag:
        outputs["major_tag"] = major_tag_from(version)
    emit_outputs(**outputs)
    return 0


if __name__ == "__main__":
    sys.exit(main())
