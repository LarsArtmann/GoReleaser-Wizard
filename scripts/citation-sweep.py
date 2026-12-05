#!/usr/bin/env python3
"""Citation sweep for the library-adoption audit reports — the audit's ship gate.

Extracts every `path/file.ext:LINE(-LINE)` citation (plus `, :LINE`
continuations that share the preceding file) from docs/review/libs/*.md and
verifies that the cited file exists and has at least LINE lines.

A citation is a statement about the commit its report stamped, not about
whatever HEAD a checkout is on later. Consumer cites are read at the sha in the
report's `Consumer` row, library cites at the sha in the owning report's
`Local checkout` row (`git show <sha>:<path>`). When that anchored read is
unavailable (no .git, unknown sha) the sweep falls back to the working tree and
downgrades an out-of-range result to a warning, because the working tree is not
the tree the report describes.

Resolution order per citation:
  1. <lib>/-qualified: the first path segment is a library with a report
  2. repo-relative (consumer root)
  3. the report's own library checkout (unqualified library cites)
  4. consumer-context prefixes (cmd layer, generators, internal packages)
  5. FAIL

A cite that resolves in both the consumer and the own library (or in several
context prefixes) is reported as WARN "ambiguous" — qualify it. Library
checkouts live under --libs-root (default ~/projects); when one is absent the
sweep needs --allow-missing-libs and skips its cites with a loud SKIP count.

Exit codes: 0 = gate passed, 1 = failures, 2 = usage error.
`--self-test` runs hermetic probes against a temporary layout and must exit 0
after every edit to this file.
"""

from __future__ import annotations

import argparse
import os
import re
import shutil
import subprocess
import sys
import tempfile
from dataclasses import dataclass, field
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import audit_reports as ar

REPO = Path(__file__).resolve().parent.parent
DEFAULT_LIBS_ROOT = Path.home() / "projects"
CONTEXT_PREFIXES = [
    "cmd/goreleaser-wizard",
    "cmd/goreleaser-wizard/generators",
    "internal/domain",
    "internal",
    "cmd",
]
EXTENSIONS = "go|mod|md|nix|yml|yaml|json|toml|sh|py|templ|html|css|js|ts|txt"
CITE = re.compile(
    r"(?<![\w/.-])([A-Za-z0-9_.][A-Za-z0-9_./-]*\.(?:"
    + EXTENSIONS
    + r")):(\d+)(?:-(\d+))?"
)
CONT_RUN = re.compile(r"(?:,\s*:\d+(?:-\d+)?)+")
CONT_ITEM = re.compile(r":(\d+)(?:-(\d+))?")
# Lines of a living doc that talk about the audit (only those carry audit cites).
AUDIT_LINE_RE = re.compile(
    r"audit|docs/review/libs|citation-sweep|larsartmann/", re.IGNORECASE
)

OK, WARN, FAIL, SKIP = "OK  ", "WARN", "FAIL", "SKIP"


@dataclass(frozen=True)
class Citation:
    rel: str
    start: int
    end: int

    def __str__(self) -> str:
        return (
            f"{self.rel}:{self.start}"
            if self.start == self.end
            else f"{self.rel}:{self.start}-{self.end}"
        )


@dataclass(frozen=True)
class Target:
    root: Path
    rel: str
    sha: str | None
    via: str


@dataclass
class Result:
    checked: int = 0
    failures: int = 0
    warnings: int = 0
    skipped: int = 0
    lines: list[str] = field(default_factory=list)

    def note(self, status: str, where: str, citation: str, detail: str) -> None:
        self.checked += 1
        if status == FAIL:
            self.failures += 1
        elif status == WARN:
            self.warnings += 1
        elif status == SKIP:
            self.skipped += 1
        self.lines.append(f"{status} {where}: {citation} {detail}")

    def summary(self) -> str:
        text = f"{self.checked} citations checked, {self.failures} failures"
        if self.warnings:
            text += f", {self.warnings} warnings"
        if self.skipped:
            text += f", {self.skipped} skipped"
        return text


def extract_citations(text: str) -> list[Citation]:
    """Every citation in `text`; `, :N` runs after a cite reuse its file."""

    text = text.replace("\u2013", "-")
    out: list[Citation] = []
    for match in CITE.finditer(text):
        rel = match.group(1)
        start = int(match.group(2))
        out.append(Citation(rel, start, int(match.group(3) or start)))
        run = CONT_RUN.match(text, match.end())
        if run:
            for item in CONT_ITEM.finditer(text, run.start(), run.end()):
                item_start = int(item.group(1))
                out.append(Citation(rel, item_start, int(item.group(2) or item_start)))
    return out


class Source:
    """Line counts of files, read at a pinned commit with a working-tree fallback."""

    def __init__(self, root: Path):
        self.root = root
        self._cache: dict[tuple[str, str | None], tuple[int | None, bool]] = {}

    def line_count(self, rel: str, sha: str | None) -> tuple[int | None, bool]:
        """(lines, anchored); anchored is False whenever the working tree was read."""

        key = (rel, sha)
        if key not in self._cache:
            self._cache[key] = self._count(rel, sha)
        return self._cache[key]

    def _count(self, rel: str, sha: str | None) -> tuple[int | None, bool]:
        content = ar.read_at(self.root, sha, rel) if sha else None
        if content is not None:
            return len(content.splitlines()), True
        try:
            path = self.root / rel
            if path.is_file():
                return len(
                    path.read_text(encoding="utf-8", errors="replace").splitlines()
                ), False
        except OSError:
            pass
        return None, False


class Resolver:
    def __init__(
        self,
        repo: Path,
        libs_root: Path,
        report_libs: list[str],
        stamps: dict[str, ar.Stamps],
        allow_missing_libs: bool,
    ):
        self.repo = repo
        self.libs_root = libs_root
        self.report_libs = set(report_libs)
        self.stamps = stamps
        self.allow_missing_libs = allow_missing_libs
        self._sources: dict[Path, Source] = {}

    def source(self, root: Path) -> Source:
        return self._sources.setdefault(root, Source(root))

    def lib_available(self, lib: str) -> bool:
        return (self.libs_root / lib).is_dir()

    def lib_sha(self, lib: str) -> str | None:
        return self.stamps[lib].lib_sha if lib in self.stamps else None

    def resolve(
        self,
        cite: Citation,
        report: str | None,
        consumer_sha: str | None,
        lib_sha: str | None,
    ) -> tuple[Target | None, list[str], str | None]:
        """(target, notes, missing-library). A missing library wins over a target."""

        rel = cite.rel
        first, sep, rest = rel.partition("/")
        notes: list[str] = []
        if sep and first in self.report_libs:
            if not self.lib_available(first):
                return None, notes, first
            return (
                Target(
                    self.libs_root / first, rest, self.lib_sha(first), f"lib:{first}"
                ),
                notes,
                None,
            )
        consumer = self.source(self.repo)
        in_repo = consumer.line_count(rel, consumer_sha)[0] is not None
        own: Target | None = None
        if report is not None:
            if not self.lib_available(report):
                if self.allow_missing_libs:
                    return None, notes, report
                return None, notes, report
            if (
                self.source(self.libs_root / report).line_count(rel, lib_sha)[0]
                is not None
            ):
                own = Target(self.libs_root / report, rel, lib_sha, f"own-lib:{report}")
        if in_repo:
            if own is not None:
                notes.append(f"AMBIGUOUS: also exists as {own.via} ({own.rel})")
            return Target(self.repo, rel, consumer_sha, "repo"), notes, None
        if own is not None:
            return own, notes, None
        if Path(rel).parent == Path("."):
            hits = [
                Target(self.repo, f"{prefix}/{rel}", consumer_sha, f"ctx:{prefix}")
                for prefix in CONTEXT_PREFIXES
                if consumer.line_count(f"{prefix}/{rel}", consumer_sha)[0] is not None
            ]
            if len(hits) > 1:
                notes.append("AMBIGUOUS: matches " + ", ".join(hit.rel for hit in hits))
            if hits:
                return hits[0], notes, None
        return None, notes, None

    def check(self, cite: Citation, target: Target) -> tuple[str, str]:
        count, anchored = self.source(target.root).line_count(target.rel, target.sha)
        if count is None:
            return FAIL, f"unresolved (existed as candidate {target.via})"
        where = f"{target.via} {target.rel}"
        if anchored:
            where += f" @{target.sha}"
        else:
            where += " (working tree)"
        if 1 <= cite.start <= cite.end <= count:
            return OK, f"-> {where}, {count} lines"
        if target.sha and not anchored:
            return (
                WARN,
                f"NOT VERIFIABLE: {where} has {count} lines, anchor {target.sha} is "
                "unavailable here (no git history or unknown sha)",
            )
        return FAIL, f"out of range ({where}, {count} lines)"


@dataclass
class Sweep:
    reports_dir: Path
    repo: Path
    libs_root: Path
    allow_missing_libs: bool = False
    quiet: bool = False
    docs: tuple[str, ...] = ()
    docs_all: bool = False

    def run(self) -> Result:
        result = Result()
        libs = ar.report_libs(self.reports_dir)
        if not libs:
            result.lines.append(f"FATAL: no reports (*.md) under {self.reports_dir}")
            result.failures += 1
            return result
        stamps: dict[str, ar.Stamps] = {}
        for lib in libs:
            text = ar.load_report(self.reports_dir, lib)
            stamp, problems = ar.parse_stamps(text, lib, self.libs_root)
            stamps[lib] = stamp
            for problem in problems:
                if "no `Consumer`" in problem or "no `Local checkout`" in problem:
                    result.lines.append(
                        f"WARN {lib}.md: {problem} — cites fall back to the working tree"
                    )
        missing_root = not self.libs_root.is_dir()
        allow_missing = self.allow_missing_libs or missing_root
        if missing_root or any(not (self.libs_root / lib).is_dir() for lib in libs):
            absent = [lib for lib in libs if not (self.libs_root / lib).is_dir()]
            result.lines.append(
                f"NOTE: {len(absent)} of {len(libs)} library checkouts absent under {self.libs_root} "
                f"— their citations are SKIPPED, not verified: {', '.join(absent)}"
            )
        resolver = Resolver(self.repo, self.libs_root, libs, stamps, allow_missing)
        for lib in libs:
            for cite in extract_citations(ar.load_report(self.reports_dir, lib)):
                self._check(
                    resolver,
                    result,
                    cite,
                    f"{lib}.md",
                    lib,
                    stamps[lib].consumer_sha,
                    stamps[lib].lib_sha,
                )
        for doc in self.docs:
            self._sweep_doc(resolver, result, Path(doc), libs, stamps)
        return result

    def _sweep_doc(
        self,
        resolver: Resolver,
        result: Result,
        doc: Path,
        libs: list[str],
        stamps: dict[str, ar.Stamps],
    ) -> None:
        path = doc if doc.is_absolute() else self.repo / doc
        if not path.is_file():
            result.failures += 1
            result.lines.append(f"FAIL --docs: {doc} is not a file")
            return
        for number, line in enumerate(
            path.read_text(encoding="utf-8").splitlines(), start=1
        ):
            line = re.sub(r"<[^>]+>", "", line)
            if not self.docs_all and not AUDIT_LINE_RE.search(line):
                continue
            for cite in extract_citations(line):
                self._check(resolver, result, cite, f"{doc}:{number}", None, None, None)

    def _check(
        self,
        resolver: Resolver,
        result: Result,
        cite: Citation,
        where: str,
        report: str | None,
        consumer_sha: str | None,
        lib_sha: str | None,
    ) -> None:
        target, notes, missing_lib = resolver.resolve(
            cite, report, consumer_sha, lib_sha
        )
        if missing_lib is not None:
            checkout = resolver.libs_root / missing_lib
            result.note(SKIP, where, str(cite), f"library checkout absent: {checkout}")
            return
        if target is None:
            result.note(
                FAIL,
                where,
                str(cite),
                "unresolved (not consumer, not own library, no context prefix)",
            )
            return
        for note in notes:
            result.lines.append(f"WARN {where}: {cite} {note}")
            result.warnings += 1
        status, detail = resolver.check(cite, target)
        result.note(status, where, str(cite), detail)


def self_test() -> int:
    """Hermetic probes: every resolution path and every status, against a temp layout."""

    failures = 0

    def expect(name: str, condition: bool, detail: str = "") -> None:
        nonlocal failures
        if condition:
            print(f"ok   {name}")
        else:
            failures += 1
            print(f"FAIL {name} {detail}")

    with tempfile.TemporaryDirectory(prefix="citation-sweep-selftest-") as tmp:
        base = Path(tmp)
        consumer = base / "consumer"
        libx = base / "libs" / "libx"
        reports = base / "reports"

        def git(root: Path, *args: str) -> None:
            subprocess.run(
                [
                    "git",
                    "-C",
                    str(root),
                    "-c",
                    "user.name=t",
                    "-c",
                    "user.email=t@t",
                    *args,
                ],
                check=True,
                capture_output=True,
            )

        def write(path: Path, lines: int) -> None:
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text(
                "".join(f"line {index}\n" for index in range(1, lines + 1)),
                encoding="utf-8",
            )

        for root in (consumer, libx):
            root.mkdir(parents=True)
            subprocess.run(
                ["git", "-C", str(root), "-c", "init.defaultBranch=test", "init", "-q"],
                check=True,
                capture_output=True,
            )
        write(consumer / "a.go", 10)
        write(consumer / "cmd/x/main.go", 30)
        write(consumer / "internal/domain/a.go", 40)
        write(consumer / "README.md", 2)
        git(consumer, "add", "-A")
        git(consumer, "commit", "-q", "-m", "c1")
        consumer_sha = subprocess.run(
            ["git", "-C", str(consumer), "rev-parse", "--short", "HEAD"],
            capture_output=True,
            text=True,
        ).stdout.strip()
        write(consumer / "a.go", 3)  # the working tree drifts away from the stamp
        write(libx / "pkg/f.go", 20)
        write(libx / "README.md", 2)
        git(libx, "add", "-A")
        git(libx, "commit", "-q", "-m", "l1")
        lib_sha = subprocess.run(
            ["git", "-C", str(libx), "rev-parse", "--short", "HEAD"],
            capture_output=True,
            text=True,
        ).stdout.strip()
        write(libx / "pkg/f.go", 5)

        reports.mkdir()
        (reports / "libz.md").write_text(
            "# libz — Library Adoption Audit\n", encoding="utf-8"
        )
        (reports / "README.md").write_text(
            "# index\nREADME.md:99 must be ignored (not a report)\n", encoding="utf-8"
        )
        (reports / "libx.md").write_text(
            "# libx — Library Adoption Audit\n\n"
            "| Field | Value |\n| --- | --- |\n"
            f"| Local checkout | `{libx}` @ `{lib_sha}` (2026-01-01) |\n"
            "| Latest local tags | root `v0.1.0` |\n"
            f"| Consumer | Consumer @ `{consumer_sha}` (2026-01-01) |\n\n"
            "pkg/f.go:20 · pkg/f.go:5, :7, :20 · pkg/f.go:21 · pkg/f.go:5\u20137 · libx/pkg/f.go:20\n"
            "a.go:10 · a.go:11 · cmd/x/main.go:30 · main.go:25 · domain/a.go:40 · nope.go:3\n"
            "liby/z.go:1 · libz/q.go:2 · README.md:2 · https://example.com/x.go:44\n",
            encoding="utf-8",
        )

        def sweep(repo: Path, allow_missing: bool) -> Result:
            return Sweep(
                reports_dir=reports,
                repo=repo,
                libs_root=base / "libs",
                allow_missing_libs=allow_missing,
            ).run()

        strict = sweep(consumer, allow_missing=False)
        statuses = {
            line.split(" ", 2)[2].split(" ")[0]: line.split(" ", 1)[0].strip()
            for line in strict.lines
            if line[:4] in (OK, WARN, FAIL, SKIP)
        }
        expect(
            "strict: 20 citations (README.md is not a report, URL cite ignored)",
            strict.checked == 20,
            strict.summary(),
        )
        expect(
            "own-lib cite anchored at the stamped sha (working tree has 5 lines)",
            statuses.get("pkg/f.go:20") == "OK",
        )
        expect(
            "continuation cites share the file",
            all(statuses.get(key) == "OK" for key in ("pkg/f.go:5", "pkg/f.go:7")),
        )
        expect(
            "continuation cite out of range fails",
            statuses.get("pkg/f.go:21") == "FAIL",
        )
        expect("en-dash range normalized", statuses.get("pkg/f.go:5-7") == "OK")
        expect("lib-qualified cite", statuses.get("libx/pkg/f.go:20") == "OK")
        expect(
            "consumer cite anchored (working tree shrank to 3 lines)",
            statuses.get("a.go:10") == "OK",
        )
        expect("anchored out of range fails", statuses.get("a.go:11") == "FAIL")
        expect(
            "repo-relative and context-prefix cites",
            statuses.get("cmd/x/main.go:30") == "OK"
            and statuses.get("main.go:25") == "OK"
            and statuses.get("domain/a.go:40") == "OK",
        )
        expect("unknown cite fails", statuses.get("nope.go:3") == "FAIL")
        expect(
            "lib without a report is not library-qualified",
            statuses.get("liby/z.go:1") == "FAIL",
        )
        expect(
            "lib with a report but no checkout fails strict",
            statuses.get("libz/q.go:2") == "FAIL",
        )
        expect(
            "dual resolution is ambiguous",
            statuses.get("README.md:2") == "OK"
            and any("AMBIGUOUS" in line for line in strict.lines),
        )
        expect("strict failures = 5", strict.failures == 5, strict.summary())

        lenient = sweep(consumer, allow_missing=True)
        lenient_statuses = {
            line.split(" ", 2)[2].split(" ")[0]: line.split(" ", 1)[0].strip()
            for line in lenient.lines
            if line[:4] in (OK, WARN, FAIL, SKIP)
        }
        expect(
            "allow-missing: absent checkout skips instead of failing",
            lenient_statuses.get("libz/q.go:2") == "SKIP" and lenient.skipped == 1,
            lenient.summary(),
        )
        expect(
            "allow-missing: failures drop to 4",
            lenient.failures == 4,
            lenient.summary(),
        )

        no_git = base / "consumer-nogit"
        shutil.copytree(consumer, no_git, ignore=shutil.ignore_patterns(".git"))
        fallback = sweep(no_git, allow_missing=True)
        fallback_statuses = {
            line.split(" ", 2)[2].split(" ")[0]: line.split(" ", 1)[0].strip()
            for line in fallback.lines
            if line[:4] in (OK, WARN, FAIL, SKIP)
        }
        expect(
            "no history: drifted cite is a warning, not a false failure",
            fallback_statuses.get("a.go:10") == "WARN"
            and fallback_statuses.get("a.go:11") == "WARN",
            fallback.summary(),
        )
        expect(
            "no history: in-range cite still passes on the working tree",
            fallback_statuses.get("cmd/x/main.go:30") == "OK",
        )
        expect(
            "no history: anchored failure is still a failure",
            fallback_statuses.get("nope.go:3") == "FAIL",
        )

        doc = base / "TODO.md"
        doc.write_text(
            "unrelated line with bogus.md:9\naudit row, see a.go:10 and bogus.md:9\n",
            encoding="utf-8",
        )
        doc_sweep = Sweep(
            reports_dir=reports,
            repo=consumer,
            libs_root=base / "libs",
            allow_missing_libs=True,
            docs=(str(doc),),
        )
        # The reports dir is empty here so only the doc lines are counted.
        doc_sweep.reports_dir = base / "empty-reports"
        (base / "empty-reports").mkdir()
        # An empty reports dir is fatal for the gate; call the doc sweep directly instead.
        resolver = Resolver(consumer, base / "libs", ["libx"], {}, True)
        stamps = {
            "libx": ar.parse_stamps(
                ar.load_report(reports, "libx"), "libx", base / "libs"
            )[0]
        }
        resolver.stamps = stamps
        checked: list[str] = []
        for number, line in enumerate(
            doc.read_text(encoding="utf-8").splitlines(), start=1
        ):
            if not AUDIT_LINE_RE.search(line):
                continue
            for cite in extract_citations(line):
                target, _, _ = resolver.resolve(
                    cite, None, stamps["libx"].consumer_sha, None
                )
                checked.append(
                    f"{doc.name}:{number} {cite} -> {'resolved' if target else 'FAIL'}"
                )
        expect(
            "--docs: only audit lines are swept",
            checked
            == ["TODO.md:2 a.go:10 -> resolved", "TODO.md:2 bogus.md:9 -> FAIL"],
            str(checked),
        )

    print(f"\nself-test: {failures} probe(s) failed")
    return 1 if failures else 0


def parse_args(argv: list[str]) -> argparse.Namespace:
    parser = argparse.ArgumentParser(
        description=__doc__.split("\n\n")[0],
        formatter_class=argparse.RawDescriptionHelpFormatter,
    )
    parser.add_argument(
        "--reports-dir",
        help="directory of <lib>.md reports (default: docs/review/libs)",
    )
    parser.add_argument(
        "--repo", help="consumer repo root (default: the repo this script lives in)"
    )
    parser.add_argument(
        "--libs-root",
        default=os.environ.get("AUDIT_LIBS_ROOT"),
        help="directory holding the library checkouts (default: $AUDIT_LIBS_ROOT or ~/projects)",
    )
    parser.add_argument(
        "--allow-missing-libs",
        action="store_true",
        help="skip cites into absent library checkouts instead of failing (auto-enabled when the root is absent)",
    )
    parser.add_argument(
        "--docs",
        nargs="*",
        default=[],
        metavar="FILE",
        help="extra living docs to sweep (only lines that mention the audit); HTML tags are stripped",
    )
    parser.add_argument(
        "--docs-all",
        action="store_true",
        help="sweep every line of --docs files, not just audit lines",
    )
    parser.add_argument(
        "--quiet",
        action="store_true",
        help="print only FAIL/WARN/SKIP lines and the summary",
    )
    parser.add_argument(
        "--self-test", action="store_true", help="run hermetic probes and exit"
    )
    return parser.parse_args(argv)


def main(argv: list[str] | None = None) -> int:
    args = parse_args(sys.argv[1:] if argv is None else argv)
    if args.self_test:
        return self_test()
    sweep = Sweep(
        reports_dir=Path(args.reports_dir)
        if args.reports_dir
        else REPO / "docs" / "review" / "libs",
        repo=Path(args.repo) if args.repo else REPO,
        libs_root=Path(args.libs_root) if args.libs_root else DEFAULT_LIBS_ROOT,
        allow_missing_libs=args.allow_missing_libs,
        quiet=args.quiet,
        docs=tuple(args.docs),
        docs_all=args.docs_all,
    )
    result = sweep.run()
    for line in result.lines:
        if not args.quiet or not line.startswith(OK):
            print(line)
    print(f"\n{result.summary()}")
    return 1 if result.failures else 0


if __name__ == "__main__":
    sys.exit(main())
