"""Shared parsing for the library-adoption audit gates.

A report is `docs/review/libs/<lib>.md` (README.md and METHOD.md are not
reports). Its header fact table carries the stamps every gate reads:

    | Local checkout    | `/home/lars/projects/<lib>` @ `<sha>` (<date>)              |
    | Latest local tags | root `vX.Y.Z` · <train> `vX.Y.Z` · ... (fetched <date>)       |
    | Consumer          | GoReleaser-Wizard @ `<sha>` (<date>)                          |

A citation is a statement about those two commits, not about whatever HEAD a
checkout is on later. `<train>` is a submodule tag prefix (`system/v4` for the
tag `system/v4/v4.19.0`); `root` is the bare `vX.Y.Z` tag.
"""

from __future__ import annotations

import re
import subprocess
from dataclasses import dataclass
from pathlib import Path

NON_REPORTS = frozenset({"README.md", "METHOD.md"})
_SHA = r"[0-9a-f]{7,40}"
CHECKOUT_RE = re.compile(
    r"\|\s*Local checkout\s*\|\s*`([^`]+)`\s*@\s*`(" + _SHA + r")`\s*(?:\(([^)]*)\))?"
)
CONSUMER_RE = re.compile(
    r"\|\s*Consumer\s*\|[^|\n]*?@\s*`(" + _SHA + r")`\s*(?:\(([^)]*)\))?"
)
TAGS_ROW_RE = re.compile(
    r"^\|\s*Latest local tags?\s*\|\s*(.+?)\s*\|?\s*$", re.MULTILINE
)
FETCHED_RE = re.compile(r"\(\s*fetched\s+(\d{4}-\d{2}-\d{2})\s*\)")
TAG_ITEM_RE = re.compile(
    r"^(?:(root|[A-Za-z0-9_][A-Za-z0-9_./-]*)\s+)?`(v\d+(?:\.\d+)*(?:-[0-9A-Za-z.-]+)?)`$"
)
ITEM_SPLIT_RE = re.compile(r"\s*[·;]\s*")
ROOT = "root"


@dataclass(frozen=True)
class TagStamp:
    """One stamped tag: the bare root tag or one submodule train."""

    train: str
    version: str


@dataclass(frozen=True)
class Stamps:
    """Everything the header of one report pins down."""

    lib: str
    checkout: Path
    lib_sha: str | None
    lib_date: str | None
    consumer_sha: str | None
    consumer_date: str | None
    tags: tuple[TagStamp, ...]
    fetched_on: str | None


def report_libs(reports_dir: Path) -> list[str]:
    """Library names that have a report, sorted (= report file stems)."""

    if not reports_dir.is_dir():
        return []
    return sorted(p.stem for p in reports_dir.glob("*.md") if p.name not in NON_REPORTS)


def load_report(reports_dir: Path, lib: str) -> str:
    return (reports_dir / f"{lib}.md").read_text(encoding="utf-8")


def parse_tag_cell(cell: str) -> tuple[tuple[TagStamp, ...], str | None, list[str]]:
    """Parse the value cell of the `Latest local tags` row.

    Returns the stamps, the `fetched <date>` annotation and a list of problems
    (unparsable items). Parenthetical annotations are ignored.
    """

    fetched = FETCHED_RE.search(cell)
    problems: list[str] = []
    stamps: list[TagStamp] = []
    for raw in ITEM_SPLIT_RE.split(cell):
        item = raw.strip()
        item = FETCHED_RE.sub("", item).strip()
        if not item or (item.startswith("(") and item.endswith(")")):
            continue
        match = TAG_ITEM_RE.match(item)
        if match is None:
            problems.append(f"unparsable tag item {item!r}")
            continue
        stamps.append(TagStamp(match.group(1) or ROOT, match.group(2)))
    return tuple(stamps), (fetched.group(1) if fetched else None), problems


def parse_stamps(text: str, lib: str, libs_root: Path) -> tuple[Stamps, list[str]]:
    """Read the three stamp rows of one report; missing rows become None + a problem."""

    problems: list[str] = []
    checkout_match = CHECKOUT_RE.search(text)
    lib_sha = lib_date = None
    if checkout_match is None:
        problems.append("no `Local checkout` row")
        checkout = libs_root / lib
    else:
        checkout = Path(checkout_match.group(1))
        lib_sha, lib_date = checkout_match.group(2), checkout_match.group(3)
    consumer_match = CONSUMER_RE.search(text)
    consumer_sha = consumer_date = None
    if consumer_match is None:
        problems.append("no `Consumer` row with a sha")
    else:
        consumer_sha, consumer_date = consumer_match.group(1), consumer_match.group(2)
    tags: tuple[TagStamp, ...] = ()
    fetched_on = None
    tags_match = TAGS_ROW_RE.search(text)
    if tags_match is None:
        problems.append("no `Latest local tags` row")
    else:
        tags, fetched_on, tag_problems = parse_tag_cell(tags_match.group(1))
        problems.extend(tag_problems)
        if not tags:
            problems.append("`Latest local tags` row carries no tag")
    stamps = Stamps(
        lib=lib,
        checkout=checkout,
        lib_sha=lib_sha,
        lib_date=lib_date,
        consumer_sha=consumer_sha,
        consumer_date=consumer_date,
        tags=tags,
        fetched_on=fetched_on,
    )
    return stamps, problems


def format_tag_cell(stamps: tuple[TagStamp, ...], fetched_on: str | None) -> str:
    """Canonical form of the tags row cell (the inverse of parse_tag_cell)."""

    parts = []
    for stamp in stamps:
        prefix = "" if stamp.train == ROOT else f"{stamp.train} "
        parts.append(f"{prefix}`{stamp.version}`")
    cell = " · ".join(parts)
    if fetched_on:
        cell += f" (fetched {fetched_on})"
    return cell


def git(root: Path, *args: str) -> list[str] | None:
    """Run git in `root`; None when git or the repo is unavailable."""

    if not (root / ".git").exists():
        return None
    try:
        proc = subprocess.run(
            ["git", "-C", str(root), *args],
            capture_output=True,
            text=True,
            errors="replace",
        )
    except OSError:
        return None
    if proc.returncode != 0:
        return None
    return proc.stdout.splitlines()


def read_at(root: Path, sha: str | None, rel: str) -> str | None:
    """File content at `sha` (`git show <sha>:<rel>`); None when unavailable."""

    if not sha:
        return None
    if not (root / ".git").exists():
        return None
    try:
        proc = subprocess.run(
            ["git", "-C", str(root), "show", f"{sha}:{rel}"],
            capture_output=True,
            text=True,
            errors="replace",
        )
    except OSError:
        return None
    return proc.stdout if proc.returncode == 0 else None


def latest_tag(checkout: Path, train: str = ROOT) -> str | None:
    """Highest semver tag of `train` in `checkout` (never `git tag | tail`: lexicographic)."""

    pattern = "v*" if train == ROOT else f"{train}/v*"
    lines = git(checkout, "tag", "--list", pattern, "--sort=-v:refname")
    if not lines:
        return None
    return lines[0] if train == ROOT else lines[0][len(train) + 1 :]


def trains(checkout: Path) -> list[str]:
    """Every submodule tag prefix that carries at least one `v*` tag."""

    lines = git(checkout, "tag", "--list", "*/v*") or []
    return sorted({line.rsplit("/", 1)[0] for line in lines if "/" in line})


def head(checkout: Path) -> tuple[str, str] | None:
    """(short sha, commit date) of the checkout's HEAD."""

    lines = git(checkout, "log", "-1", "--format=%h%x09%cs")
    if not lines or "\t" not in lines[0]:
        return None
    sha, date = lines[0].split("\t", 1)
    return sha, date


def branch(checkout: Path) -> str | None:
    lines = git(checkout, "rev-parse", "--abbrev-ref", "HEAD")
    return lines[0] if lines else None
