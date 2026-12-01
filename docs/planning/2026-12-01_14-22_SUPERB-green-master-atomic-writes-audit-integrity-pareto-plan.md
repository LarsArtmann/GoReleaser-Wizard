# SUPERB: Green Master, Atomic Writes, Audit Integrity — Pareto Execution Plan

**Created**: 2026-12-01 14:22 (CLI `date`)
**Author**: Crush session (pareto-planning skill)
**Input backlog**: `docs/status/2026-12-01_09-00_fleet-library-adoption-audit-status-and-self-review.md` §b (9 partials) + §d (14 fucked-up) + §f (46 next things) · `TODO_LIST.md` (High 1 / Medium 10 / Blocked 6 / Sweep debts 1) · owner decision 2026-12-01: **"Adopt go-atomic-write now!"**
**Repo HEAD at planning time**: `af70673` (master, in sync with origin)
**Execution**: not started — this file is the plan. Execution begins on your "go" (skill: Full Execution Mode).

---

## 0. State of the world (verified 2026-12-01 14:22, HEAD `af70673`)

| Fact                                                                                                                                                                                                                                                                                                                                                                                                                                                             | Evidence (fresh command)                                                          | Consequence for this plan                                                                                                                                                                                                                                                                                                                             |
| ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **master is RED** — `cmd/goreleaser-wizard/releasecheck` (6 tests: `TestCollectBuildsState`, `TestAreaOfAndSizeBucket`, `TestCollectTruncatesAndNotes`, `TestCollectPicksNewestSemanticVersionTag`, `TestChangelogSectionRules`×3) and `internal/validation` (`EscapeShell`/`EscapeJSON` Empty-string)                                                                                                                                                           | `go test ./...` locally at `8188b58`; CI run `46620979456` (test job ✗)           | Nothing can be verified on this baseline. **M1 is the gate for every other task.**                                                                                                                                                                                                                                                                    |
| **CI lint job ✗** — `exhaustruct_v5` at `internal/domain/releasecheck/verdict.go:84` (`Version{}`), `wsl_v5: 144`                                                                                                                                                                                                                                                                                                                                                | CI annotations of run `46620979456`                                               | Part of M1                                                                                                                                                                                                                                                                                                                                            |
| The red work is **foreign in-flight**: a new `releasecheck` feature (`internal/domain/releasecheck/`, `cmd/goreleaser-wizard/releasecheck/`) landed today 09:02–09:53 in 14 heuristic auto-commits; more commits at 14:17/14:20                                                                                                                                                                                                                                  | `git log --since="2026-12-01 00:00"`                                              | Collision doctrine: those files are another session's lease. Coordinate before touching (§6).                                                                                                                                                                                                                                                         |
| CI jobs that ARE green: `docs`, 5× `goreleaser-check` (none/dual/github/forgejo/flake-go-pin)                                                                                                                                                                                                                                                                                                                                                                    | run `46620979456`                                                                 | The product's core (generated configs) is unaffected by the red.                                                                                                                                                                                                                                                                                      |
| Build compiles at HEAD                                                                                                                                                                                                                                                                                                                                                                                                                                           | `go test ./...` compiled every package before failing in 2                        | Baseline for M2/M3 work.                                                                                                                                                                                                                                                                                                                              |
| **Audit ship gate is RED**: `scripts/citation-sweep.py` → 328 checked, **1 FAIL** (`cmdguard/pkg/cmdguard/v5/errors.go:246`; file now 240 lines)                                                                                                                                                                                                                                                                                                                 | sweep re-run 2026-12-01 09:00                                                     | M5.                                                                                                                                                                                                                                                                                                                                                   |
| **7 of 20 library tags stale** in the reports (fleet moved 20/20 in 9 days)                                                                                                                                                                                                                                                                                                                                                                                      | tag loop over 20 checkouts                                                        | M5; drift script M6.                                                                                                                                                                                                                                                                                                                                  |
| **18 of 20 verify blocks self-refuting** (unscoped `rg … .` matches the report itself)                                                                                                                                                                                                                                                                                                                                                                           | `rg -c 'larsartmann/go-error-family' .` → `docs/review/libs/go-error-family.md:3` | M5.                                                                                                                                                                                                                                                                                                                                                   |
| Owner decision in force: **adopt go-atomic-write**                                                                                                                                                                                                                                                                                                                                                                                                               | your message 2026-12-01                                                           | M3 + M4. Target version **v0.7.0** (latest local tag; checkout HEAD `d10e96e`). API for our use is unchanged from the audited sketch: `WriteWithPerm(path string, data []byte, perm fs.FileMode) error`; v0.7.0 additionally runs `MkdirAll` on the parent before staging. Deps: `cespare/xxhash/v2 v2.3.0`, `gofrs/flock v0.13.1`, `x/sys` indirect. |
| Production write topology (re-verified): choke point `generators.WriteFile` (`generators/template_utils.go:23-30`); `createBackup` renames the target away (`generators/goreleaser.go:81-94`, `os.Rename` at :85) before writing; `--fix` path writes directly (`validation_fixes.go:39`); `SimpleFileSystemRepository.WriteFile` (`simple_filesystem.go:29`) has no production writer caller (validate only assigns the repo at `validate.go:64`)               | `rg -n 'os\.WriteFile\|os\.Rename\|os\.MkdirAll'`                                 | M3 scope = choke point + backup + `--fix` straggler. Leave `simple_filesystem.go` and `test_helpers.go` alone.                                                                                                                                                                                                                                        |
| Exit-code topology (re-verified): `runGenerate` (`generate.go:12-72`) and `runInitWizard` (`init.go:17-…`) are void `Run:` handlers that `displayError(err); return`; `ExecuteWorkflow` returns `bool` and calls `displayError` itself (`workflow.go:459`); `Execute()` (`main.go:134`) calls `displayError` **after** `fang.Execute` already rendered (`main.go:145`) = double print; `init_test.go:69` codifies the wrong behavior ("the command returns nil") | file reads                                                                        | M2 must keep the rich `DomainError` rendering (What/Why/Fix) — strategy spike first.                                                                                                                                                                                                                                                                  |
| Ghost code confirmed: `ConfigBackupJob`, `ConfigMigrationJob`, `MigrationValidationJob` (`workflow.go:301-440`) have **zero references** outside their own file; `DomainError.IsRetryable()` zero callers (now `errors.go:435`); `Retryable` JSON field (`types/template_data.go:248`) unconsumed; auth interfaces (`internal/domain/interfaces.go:116`, `:118`, `:141`, `:143`) have no production implementation                                               | `rg` at HEAD                                                                      | M9 (new findings since the status report).                                                                                                                                                                                                                                                                                                            |
| Open owner questions: **Q2** fleet-policy exemption (testify / fang v1 / yaml.v3 — all three still in `go.mod` at `:20`, `:9`, `:21`), **Q3** retitle of the 3 audit commits                                                                                                                                                                                                                                                                                     | `go.mod`                                                                          | Owner-gated table below; not scheduled.                                                                                                                                                                                                                                                                                                               |

---

## 1. Pareto breakdown

### 1% — ~51% of the result

**A green, trustworthy master that fails loudly.** Two tasks: **M1** restore green CI (the foreign in-flight `releasecheck` + `template_escaping` + lint fallout) and **M2** the exit-code contract (`generate`/`init` must exit non-zero, errors printed once). M1 because nothing else can be verified while the baseline is red — every later change would be merging into noise. M2 because it is the only Critical, customer-facing defect in the whole backlog: a CI script running `goreleaser-wizard generate` cannot tell success from failure today.

### 4% — ~64% of the result

1% **plus** three tasks that execute your decision and stop the audit from rotting: **M3** adopt go-atomic-write v0.7.0 at the write choke point with a copy-based `.backup` (no missing-target window), **M4** its nix `vendorHash` + docs + report flip to ADOPTED, **M5** re-stamp the 7 stale tags / re-anchor the red citation / scope the 18 self-refuting verify blocks / de-duplicate version strings, **M6** wire the citation sweep + a new tag-drift script into a real check so the gate cannot go red silently again.

### 20% — ~80% of the result

4% **plus** trust and hygiene: **M7** the runbook-mandated independent QC pass over all 328 citations, **M8** a real `cmdguard/lint` trial (prove or drop the "adopt the linter" recommendation), **M9** delete the confirmed ghost code (three dead job types, dead retry vocabulary, ghost auth surface), **M10** make the audit + plan reachable (docs index, harvest into TODO_LIST, trim AGENTS.md), **M11** the full quality gate at HEAD (`golangci-lint`, `go-arch-lint`, `nix flake check`).

### Remaining 80% → 100%

Index visual verification (**M12**), METHOD.md + cmdguard migration checklists (**M13**), upstream go-etag README (**M14**), the pre-existing file splits with re-verified line counts (**M15**, **M16**) and coverage lifts (**M17**, **M18**), then the carried-over and owner-gated items (policy alignment pack Q2, commit retitle Q3, Forgejo-blocked rows, 2025 corpus sweep). None of these block a green master or a correct `generate`.

---

## 2. Comprehensive plan — medium tasks (30–100 min each, ALL todos, sorted by impact)

18 tasks, **1465 min ≈ 24.4 h**. Tiers: 1% = M1–M2 (200 min) · +4% = M3–M6 (525 min cumulative) · +20% = M7–M11 (900 min) · rest = M12–M18 (565 min).
Owner: **agent** = this session can do it alone · **agent+owner** = needs a decision/answer first · **foreign** = another session's in-flight files.

| #   | Task                                                                                                                                                                                                                                                                                                                                                         | Min | Owner       | Impact | Effort | Covers (fine IDs) |
| --- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | --: | ----------- | ------ | ------ | ----------------- |
| M1  | **Restore green CI** — foreign in-flight: `releasecheck` tests ×6, `internal/validation` `Escape*` empty-string ×2, `exhaustruct_v5` `verdict.go:84`, `wsl_v5` ×144. Confirm the owner of that work first; fix only if assigned; verify locally, push, watch the run                                                                                         | 100 | agent+owner | ★★★    | med    | F1–F13            |
| M2  | **Exit-code contract** — spike the render strategy (fang vs `displayError`, print once, keep What/Why/Fix), then `runGenerate`/`runInitWizard` → `RunE`, `ExecuteWorkflow` → `error`, `Execute() error` + `main` exits 1, remove the double print, fix `init_test.go:69`, new tests, empirical `$?` proof, CHANGELOG                                         | 100 | agent       | ★★★    | med    | F14–F25           |
| M3  | **Adopt go-atomic-write v0.7.0 (code)** — `go get` + tidy; `generators.WriteFile` → `atomicwrite.WriteWithPerm`; `createBackup` rename → atomic copy (`.backup` kept); route `validation_fixes.go:39` through `WriteFile`; tests: no tmp residue on failure, 0o644 preserved, backup holds original, goldens byte-identical                                  |  90 | agent       | ★★★    | low    | F26–F33           |
| M4  | **Adoption: nix + docs + report** — `vendorHash` bump via `nix build`; `nix flake check`; AGENTS.md gotcha 4; CHANGELOG + FEATURES; `go-atomic-write.md` → ADOPTED (v0.7.0, real effort), index row badge                                                                                                                                                    |  45 | agent       | ★★★    | low    | F34–F38           |
| M5  | **Audit integrity re-stamp** — fetch tags ×20, re-stamp 7, re-anchor `errors.go:246`, scope 18 verify commands, consumer label ×20, cmdguard denominator, index as-of label + variant note + `.dep-tree` → code block, strip version strings from AGENTS.md/TODO_LIST, replay all 20 verify blocks                                                           |  90 | agent       | ★★★    | low    | F39–F49           |
| M6  | **Gate wiring** — `scripts/libs-drift.sh`; sweep scans `index.html` + TODO/AGENTS audit lines; drop the cross-lib `scan:` fallback; flake `checks.audit-gates`; CI step; negative test                                                                                                                                                                       | 100 | agent       | ★★★    | med    | F50–F56           |
| M7  | **Independent QC pass** — read-only QC subagents (`zai/glm-5.3-flash`), ≥10 content-verified citations per report + score recount; fix findings; content-QC the 5 inherited numeric claims                                                                                                                                                                   |  90 | agent       | ★★     | med    | F57–F62           |
| M8  | **cmdguard/lint trial** — run `cmdguard-lint lint --dir .` from the lint checkout; triage (does CG001/CG006 fire? false positives?); adopt into CI as its own step or record a drop verdict                                                                                                                                                                  |  45 | agent       | ★★     | low    | F63–F65           |
| M9  | **Ghost-code deletion** — `ConfigBackupJob`/`ConfigMigrationJob`/`MigrationValidationJob` (~140 lines, zero refs), `IsRetryable`, `Retryable` field, unused auth interface methods (+`DockerCredentials` if orphaned), aspirational comment, stale `workflow.go:3`/`:11`, `homebrew.go:82` warning; one deletion per commit, build+test+arch-lint after each |  90 | agent       | ★★     | low    | F66–F76           |
| M10 | **Docs reachability + harvest** — `docs/README.md` index, README pointer, TODO_LIST header date + pointer row, harvest new tasks, trim AGENTS.md verdict paragraph, annotate `ROADMAP.md:67`, resolve `scripts/README.md` (it is a bash script)                                                                                                              |  90 | agent       | ★★     | low    | F77–F83           |
| M11 | **Full quality gate at HEAD** — `golangci-lint run ./...` (fix only in files we touched), `go-arch-lint check`, `nix flake check`; fix fallout until green                                                                                                                                                                                                   |  60 | agent       | ★★     | med    | F84–F87           |
| M12 | **Index visual verification** — headless screenshot via `nix run nixpkgs#chromium`; inspect tables/badges/token spans after prettier's reformat; store trace in-repo and link it                                                                                                                                                                             |  45 | agent       | ★      | low    | F88–F89           |
| M13 | **METHOD.md + checklists** — repeatable audit method (briefs, group split, QC protocol, stamp rules, drift protocol); cmdguard.md migration checklist + test matrix                                                                                                                                                                                          |  90 | agent       | ★      | low    | F90–F93           |
| M14 | **Upstream go-etag README** — README says v0.7.0, tag is v0.7.1; verify-before-filing, fix in the owner's checkout, commit, push                                                                                                                                                                                                                             |  30 | agent+owner | ★      | low    | F94–F95           |
| M15 | **Split `internal/types/validation.go`** (896 lines; pre-existing TODO, number re-verified) by concern; build + test after each move                                                                                                                                                                                                                         | 100 | agent       | ★      | med    | F96–F100          |
| M16 | **Split `internal/validation/basic.go` (617) + `business_rules.go` (650)** (pre-existing; numbers re-verified)                                                                                                                                                                                                                                               | 100 | agent       | ★      | med    | F101–F104         |
| M17 | **Coverage lifts** `internal/git`, `internal/config`, `internal/utils`, `generators`, `templates`/`types` (pre-existing M19-M21 row; percentages not re-verified)                                                                                                                                                                                            | 100 | agent       | ★      | med    | F105–F110         |
| M18 | **Domain coverage 10% → 60%+** — `Validate()`, `ApplyDefaults()`, enum `IsValid` table tests (pre-existing M21 row)                                                                                                                                                                                                                                          | 100 | agent       | ★      | med    | F111–F114         |

### Carried-over backlog (unchanged, scheduled after M18; not re-scoped here)

| Item                                                               | Source row            | Impact  | Effort | Note                                                      |
| ------------------------------------------------------------------ | --------------------- | ------- | ------ | --------------------------------------------------------- |
| M12 wave-1 preflight generator for the 7 Phase-F repos             | TODO_LIST Medium      | Med     | 2h     | Forgejo-cutover fleet work; fixture-green, never run live |
| Fix `git log` failures on stoptube/papdashboard/autocart/buildflow | TODO_LIST Medium      | Med     | 30min  | machine/fleet level, not this repo                        |
| Consolidate root-level doc sprawl (17 root `.md`)                  | TODO_LIST Medium      | Low-Med | 1h     |                                                           |
| 2025 pre-canon corpus sweep (annotate + archive 29 reports)        | TODO_LIST Sweep debts | Med     | 3h     | `docs-gates run .` 5-gate FAIL matrix                     |

### Owner-gated / blocked (not scheduled until answered)

| Item                                                                                                                                | Gate                                     | Impact           | Effort                         |
| ----------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------- | ---------------- | ------------------------------ |
| Fleet-policy alignment: `testify` → ginkgo/gomega; `charmbracelet/fang v1` → `charm.land/fang/v2`; drop direct `go.yaml.in/yaml/v3` | **Q2** (exempt or wanted?)               | High / Med / Low | L / M / M                      |
| Retitle/squash the 3 audit commits (`fa53b10`, `726c233`, `a7e8a2e`)                                                                | **Q3**                                   | Low              | S (history rewrite — approval) |
| M18 personal defaults, M28 release prep, Forgejo phases A/B/C/E, T20 decommission, M10 mirror sweep, answer-gated M17/g1/g2         | TODO_LIST Blocked (owner answers/tokens) | —                | —                              |
| Separate brutal-self-review HTML (`docs/reviews/`)                                                                                  | optional                                 | Low              | S                              |

---

## 3. Detailed breakdown — fine tasks (≤12 min each, ALL todos, sorted by impact)

114 fine tasks. "min" is the budget; anything that outgrows it gets split, not stretched.

| #    | Fine task                                                                                                                                                   | min | M   |
| ---- | ----------------------------------------------------------------------------------------------------------------------------------------------------------- | --: | --- |
| F1   | Owner names the owner of the `releasecheck` + `template_escaping` work; agree who fixes (lease rule §6)                                                     |   3 | M1  |
| F2   | Reproduce at HEAD: `go test ./cmd/goreleaser-wizard/releasecheck/ ./internal/validation/` + `golangci-lint run ./...`; capture exact failures               |  10 | M1  |
| F3   | `internal/validation`: decide the `EscapeShell`/`EscapeJSON` empty-string contract from the template-escaping spec; fix code or test                        |  12 | M1  |
| F4   | `releasecheck/collect.go`: `## [Unreleased]` + bullets must yield 1 entry (`unreleased_with_bullets`)                                                       |  12 | M1  |
| F5   | `releasecheck`: `no_tag_yet_includes_the_newest_section` — section attribution off by one                                                                   |  12 | M1  |
| F6   | `releasecheck`: `intro_sections_are_skipped`                                                                                                                |  12 | M1  |
| F7   | `releasecheck`: `TestCollectBuildsState` + `TestAreaOfAndSizeBucket`                                                                                        |  12 | M1  |
| F8   | `releasecheck`: `TestCollectTruncatesAndNotes` + `TestCollectPicksNewestSemanticVersionTag`                                                                 |  12 | M1  |
| F9   | `verdict.go:84` exhaustruct: initialize all `Version` fields (or `var current Version`)                                                                     |   5 | M1  |
| F10  | `wsl_v5` batch 1 (≈50 findings): `golangci-lint run --fix` or manual                                                                                        |  12 | M1  |
| F11  | `wsl_v5` batch 2                                                                                                                                            |  12 | M1  |
| F12  | `wsl_v5` batch 3                                                                                                                                            |  12 | M1  |
| F13  | Verify locally (`go test ./...`, `golangci-lint run ./...`), commit, push, watch the CI run go green                                                        |  12 | M1  |
| F14  | Spike: render a `*DomainError` through fang vs `displayError`; test `SilenceErrors`; pick the path that prints once, keeps What/Why/Fix, exits ≠0           |  12 | M2  |
| F15  | Failing test first: `runGenerate`/`ExecuteWorkflow` on invalid input returns a non-nil error                                                                |  12 | M2  |
| F16  | `generate.go`: `runGenerate` returns `error`; drop `displayError(err); return` (`:26-30`)                                                                   |  10 | M2  |
| F17  | `init.go`: `runInitWizard` returns `error`; convert the `displayError … return` sites (`:34`, `:44`, `:56`, …)                                              |  12 | M2  |
| F18  | `workflow.go`: `ExecuteWorkflow` returns `error` (drop its own `displayError` at `:459`); update both callers                                               |  12 | M2  |
| F19  | `main.go`: `Execute() error`; `main()` exits 1 on error; delete the `displayError(err)` after `fang.Execute` (`:145`)                                       |  12 | M2  |
| F20  | `main.go:236-246`: config-load `displayError` in the root pre-run → return the error                                                                        |  10 | M2  |
| F21  | Wire `RunE:` for the generate/init commands in `configure*Command`                                                                                          |   8 | M2  |
| F22  | `init_test.go:69`: expectation "command returns nil" → returns error; adjust the harness                                                                    |  12 | M2  |
| F23  | New tests: `Execute()` returns an error on an unknown flag; `generate` in a non-Go dir returns an error                                                     |  12 | M2  |
| F24  | Empirical proof: build `/tmp/gw-bin`; `generate` in an empty dir → `$?`≠0; `--bogus` → ≠0; `validate` keeps 1/2                                             |  10 | M2  |
| F25  | CHANGELOG "Fixed" entry; close the exit-code + double-render TODO rows                                                                                      |   6 | M2  |
| F26  | `go get github.com/larsartmann/go-atomic-write@v0.7.0 && go mod tidy`; confirm xxhash v2.3.0 + flock v0.13.1                                                |   6 | M3  |
| F27  | `template_utils.go`: `os.WriteFile` → `atomicwrite.WriteWithPerm(path, data, perm)`; keep `WrapFileError`                                                   |   6 | M3  |
| F28  | `goreleaser.go` `createBackup`: read original → `atomicwrite.WriteWithPerm(backupPath, original, filePermission)` (copy; no rename-away); keep the log line |  12 | M3  |
| F29  | `validation_fixes.go:39` → `generators.WriteFile(...)`                                                                                                      |   6 | M3  |
| F30  | Test: write into an unwritable dir → error, no `*.tmp*` residue, original intact                                                                            |  12 | M3  |
| F31  | Test: 0o644 preserved on new + overwritten file; `.backup` holds the original content                                                                       |  12 | M3  |
| F32  | Goldens byte-identical (`git status testdata/` clean) + E2E green                                                                                           |  10 | M3  |
| F33  | `go vet ./...` + `go-arch-lint check` (domain untouched; generators → external lib is fine)                                                                 |   5 | M3  |
| F34  | `nix build .#goreleaser-wizard` → copy the `got:` hash → `flake.nix:44` → rebuild green                                                                     |  12 | M4  |
| F35  | `nix flake check` (format/build/test) green                                                                                                                 |  12 | M4  |
| F36  | AGENTS.md gotcha 4: atomic writes + copy-based `.backup`; note the vendorHash bump rule                                                                     |   8 | M4  |
| F37  | CHANGELOG "Changed" entry; FEATURES.md line                                                                                                                 |   8 | M4  |
| F38  | `go-atomic-write.md` → ADOPTED (v0.7.0, date, real effort); index row 4 badge; close the TODO row                                                           |  12 | M4  |
| F39  | `git fetch --tags` ×20 checkouts; table stamped-vs-latest                                                                                                   |  10 | M5  |
| F40  | Re-stamp the 7 stale tags across reports + index; sweep exit 0                                                                                              |  12 | M5  |
| F41  | Re-anchor `cmdguard/pkg/cmdguard/v5/errors.go:246`; note `errors.go:434→435` content drift; sweep green                                                     |  10 | M5  |
| F42  | Scope verify commands batch 1 (10 reports): `rg -c 'larsartmann/<lib>' .` → `--glob '*.go' go.mod`                                                          |  12 | M5  |
| F43  | Scope verify commands batch 2 (8 reports, incl. go-daemon `-i`)                                                                                             |  10 | M5  |
| F44  | Consumer label ×20: `a493950 (2026-11-22)` → `(commit 2026-11-20, audited 2026-11-22)`                                                                      |   6 | M5  |
| F45  | `cmdguard.md` denominator 8 → 9                                                                                                                             |   3 | M5  |
| F46  | Index: "as of 2026-11-22" stat label, variant-deviation note, `.dep-tree` → `<pre>`                                                                         |  10 | M5  |
| F47  | Strip version strings from the AGENTS.md paragraph + TODO_LIST rows (point at the reports)                                                                  |   8 | M5  |
| F48  | Replay verify blocks 1–10 literally; fix what fails                                                                                                         |  12 | M5  |
| F49  | Replay verify blocks 11–20; fix                                                                                                                             |  12 | M5  |
| F50  | `scripts/libs-drift.sh`: per lib, stamped tag (from the report) vs latest `git tag` + HEAD date                                                             |  12 | M6  |
| F51  | Sweep: `--html` mode scanning `index.html` citations                                                                                                        |  12 | M6  |
| F52  | Sweep: `--docs` list for the audit lines in `TODO_LIST.md` / `AGENTS.md`                                                                                    |  12 | M6  |
| F53  | Sweep: remove the cross-lib `scan:` fallback; require `<lib>/`-qualified library cites                                                                      |   8 | M6  |
| F54  | `flake.nix` `checks.audit-gates` (python3 + git): runs sweep + drift                                                                                        |  12 | M6  |
| F55  | CI workflow: add the audit-gates step (or rely on the flake-check job)                                                                                      |  10 | M6  |
| F56  | Negative test: a bad cite + a stale tag make both scripts non-zero; revert                                                                                  |  10 | M6  |
| F57  | Dispatch read-only QC subagents (`zai/glm-5.3-flash`), 4 reports each: ≥10 content-verified cites per report + score recount                                |   6 | M7  |
| F58  | Fix QC findings, batch 1                                                                                                                                    |  12 | M7  |
| F59  | Fix QC findings, batch 2                                                                                                                                    |  12 | M7  |
| F60  | Fix QC findings, batch 3                                                                                                                                    |  12 | M7  |
| F61  | Content-QC the 5 inherited numeric claims; correct the reports                                                                                              |  12 | M7  |
| F62  | Re-run the sweep; refresh the index stat                                                                                                                    |   5 | M7  |
| F63  | `cd ~/projects/cmdguard/lint && go run ./cmd/cmdguard-lint lint --dir ~/projects/GoReleaser-Wizard`                                                         |  10 | M8  |
| F64  | Triage: does CG001/CG006 fire here? false positives?                                                                                                        |  10 | M8  |
| F65  | If valuable: add as its own CI step + docs; else record the drop verdict in `cmdguard.md`                                                                   |  12 | M8  |
| F66  | Verify zero refs (code + tests) for `ConfigBackupJob` / `ConfigMigrationJob` / `MigrationValidationJob`                                                     |   5 | M9  |
| F67  | Delete the three job types (`workflow.go:301-440`)                                                                                                          |  12 | M9  |
| F68  | Build + test after the deletion                                                                                                                             |   5 | M9  |
| F69  | Delete `IsRetryable` (+ its test, if any)                                                                                                                   |   5 | M9  |
| F70  | Delete the `Retryable` JSON field (check template/JSON consumers)                                                                                           |   8 | M9  |
| F71  | Check which test doubles implement the auth interfaces                                                                                                      |   5 | M9  |
| F72  | Delete the unused auth interface methods/types (`ValidateToken`, token-`CheckPermissions`, `Login`, `ValidateCredentials`, `DockerCredentials` if orphaned) |  12 | M9  |
| F73  | Remove the "could be extended to update a UI or event system" comment (`job_manager.go:229-232`)                                                            |   3 | M9  |
| F74  | `workflow.go:3` line-count comment fix; `:11` TODO resolved or deleted                                                                                      |   4 | M9  |
| F75  | `homebrew.go:82` `WriteString` concatenation → single write                                                                                                 |   5 | M9  |
| F76  | Build + test + `go-arch-lint check`                                                                                                                         |  10 | M9  |
| F77  | `docs/README.md`: index of `status/`, `planning/`, `review/` with one-liners                                                                                |  12 | M10 |
| F78  | `README.md`: "Docs" pointer line                                                                                                                            |   5 | M10 |
| F79  | TODO_LIST header date + pointer row to this plan                                                                                                            |   8 | M10 |
| F80  | Harvest: add the new rows (CI restore, gate wiring, QC pass, ghost deletion, docs index, lint trial)                                                        |  12 | M10 |
| F81  | Trim the AGENTS.md verdict paragraph (drop facts duplicated in the reports)                                                                                 |   8 | M10 |
| F82  | `ROADMAP.md:67`: annotate that the non-goal anchors the library verdicts                                                                                    |   5 | M10 |
| F83  | `scripts/README.md` is a bash script: `git mv` to `organize_github_workflow.sh`, or delete if obsolete                                                      |  10 | M10 |
| F84  | `golangci-lint run ./...` at HEAD; fix only in files we touched                                                                                             |  12 | M11 |
| F85  | `go-arch-lint check`                                                                                                                                        |   5 | M11 |
| F86  | `nix flake check`                                                                                                                                           |  12 | M11 |
| F87  | Fix fallout; re-run until green                                                                                                                             |  12 | M11 |
| F88  | `nix run nixpkgs#chromium -- --headless --screenshot=/tmp/index.png --window-size=1440,4000 file://$PWD/docs/review/libs/index.html`                        |  12 | M12 |
| F89  | Inspect the screenshot (tables, badges, token spans); save to `docs/review/libs/index-screenshot.png`; link from the index                                  |  10 | M12 |
| F90  | `METHOD.md`: brief template, group split, QC protocol, stamp rules                                                                                          |  12 | M13 |
| F91  | `METHOD.md`: drift / re-audit protocol + verify-block rules                                                                                                 |  12 | M13 |
| F92  | `cmdguard.md`: step-by-step migration checklist                                                                                                             |  12 | M13 |
| F93  | `cmdguard.md`: test matrix + the fang v2 prerequisite                                                                                                       |  12 | M13 |
| F94  | Verify go-etag README (v0.7.0) vs tag (v0.7.1)                                                                                                              |   5 | M14 |
| F95  | Fix the README in `~/projects/go-etag`; commit; push (owner's repo)                                                                                         |  10 | M14 |
| F96  | `internal/types/validation.go` (896): map functions → concern groups                                                                                        |  12 | M15 |
| F97  | Move group 1 → new file; build                                                                                                                              |  12 | M15 |
| F98  | Move group 2                                                                                                                                                |  12 | M15 |
| F99  | Move group 3                                                                                                                                                |  12 | M15 |
| F100 | Update imports / arch-lint; `go test ./...`                                                                                                                 |  12 | M15 |
| F101 | `basic.go` (617): map + move part 1                                                                                                                         |  12 | M16 |
| F102 | `basic.go`: move part 2                                                                                                                                     |  12 | M16 |
| F103 | `business_rules.go` (650): map + move part 1                                                                                                                |  12 | M16 |
| F104 | `business_rules.go`: move part 2; build + test                                                                                                              |  12 | M16 |
| F105 | `internal/git`: remote-parsing edge-case tests                                                                                                              |  12 | M17 |
| F106 | `internal/config`: koanf ladder tests                                                                                                                       |  12 | M17 |
| F107 | `internal/utils`: table tests                                                                                                                               |  12 | M17 |
| F108 | `generators`: non-golden template-render tests                                                                                                              |  12 | M17 |
| F109 | `templates` / `types`: pin-field + template-data tests                                                                                                      |  12 | M17 |
| F110 | `go test -cover ./...`; record before/after                                                                                                                 |   5 | M17 |
| F111 | Domain: `Validate()` table tests                                                                                                                            |  12 | M18 |
| F112 | Domain: `ApplyDefaults()` table tests                                                                                                                       |  12 | M18 |
| F113 | Domain: enum `IsValid` table tests                                                                                                                          |  12 | M18 |
| F114 | Coverage ≥60% check                                                                                                                                         |   5 | M18 |

---

## 4. Execution graph

Three lanes after the gate. **Lane A (code)**: M2 → M3 → M4 → M9 → M11. **Lane B (audit docs)**: M5 → M6 → M7 → M12 → M13 → M14. **Lane C (process)**: M8 anytime after M1; M10 after M11; M15–M18 last.

```mermaid
flowchart TD
    subgraph T1["1% → 51%"]
        M1["M1 Restore green CI<br/>foreign in-flight · coordinate first"]
        M2["M2 Exit-code contract<br/>RunE + exit 1 + single render"]
    end
    subgraph T2["4% → 64% (adds)"]
        M3["M3 Adopt go-atomic-write v0.7.0"]
        M4["M4 vendorHash + docs + report"]
        M5["M5 Audit re-stamp<br/>7 tags · 1 cite · 18 verify blocks"]
        M6["M6 Gate wiring<br/>sweep + drift script"]
    end
    subgraph T3["20% → 80% (adds)"]
        M7["M7 Independent QC pass"]
        M8["M8 cmdguard/lint trial"]
        M9["M9 Ghost-code deletion"]
        M10["M10 Docs reachability + harvest"]
        M11["M11 Full quality gate at HEAD"]
    end
    subgraph T4["Remaining 80% → 100%"]
        M12["M12 Index visual verification"]
        M13["M13 METHOD.md + checklists"]
        M14["M14 go-etag README upstream"]
        M15["M15 Split validation.go"]
        M16["M16 Split basic.go + business_rules.go"]
        M17["M17 Coverage lifts"]
        M18["M18 Domain coverage"]
    end
    G["Owner-gated: policy pack (Q2) · commit retitle (Q3)"]
    C["Carried-over backlog + blocked Forgejo items"]

    M1 --> M2
    M1 --> M3
    M1 --> M5
    M1 --> M9
    M1 --> M8
    M3 --> M4
    M5 --> M6
    M6 --> M7
    M2 --> M11
    M4 --> M11
    M9 --> M11
    M7 --> M11
    M8 --> M11
    M5 --> M12
    M4 --> M13
    M6 --> M14
    M11 --> M10
    M11 --> M15
    M11 --> M16
    M11 --> M17
    M11 --> M18
    M10 --> G
    M10 --> C
```

---

## 5. Errata (corrections vs the status report and TODO_LIST, verified 2026-12-01)

| Was claimed                                                   | Reality at HEAD `af70673`                                                                                     | Effect                                                            |
| ------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------- |
| Status report: "11 packages ok at HEAD 6860f7c"               | true then; at `af70673` two packages FAIL (`releasecheck`, `internal/validation`) from foreign in-flight work | M1 is new and first                                               |
| TODO_LIST: `jobs.go` (685) is oversized                       | 582 lines now; `basic.go` 767 → 617; `validation.go` 898 → 896                                                | `jobs.go` drops out of the split row; M15/M16 use the new numbers |
| Status report f38: "mention the sweep in `scripts/README.md`" | `scripts/README.md` is a bash script with a shebang, not a README                                             | Replaced by F83                                                   |
| `workflow.go:3` says "415 lines"                              | 508 lines                                                                                                     | F74                                                               |
| `internal/domain/errors.go:434` (`IsRetryable`)               | now `:435` — a content drift the range-only sweep cannot see                                                  | M6/M7 justification; F41                                          |
| `generate_extended_test.go` names a `SafeFileWrite()`         | no such function exists (log strings only)                                                                    | no third write path; M3 scope confirmed                           |
| Status report §f had no CI item                               | CI red since 09:53 (`46620979456`)                                                                            | M1 added                                                          |
| Ghost-code list had 4 entries                                 | + `ConfigBackupJob` / `ConfigMigrationJob` / `MigrationValidationJob` (zero refs)                             | M9 extended                                                       |
| Reports stamped go-atomic-write v0.6.2                        | v0.7.0 is latest; owner decision = adopt                                                                      | M3 targets v0.7.0; F40/F38                                        |

---

## 6. Verschlimmbesser guards

1. **Lease rule.** `internal/domain/releasecheck/`, `cmd/goreleaser-wizard/releasecheck/`, `internal/validation/template_escaping*` belong to the live foreign session until you say otherwise (M1/F1). Never edit, never revert, never `git add` them.
2. **Isolation while that session is live.** Do code work (lanes A/C) in a separate worktree + branch (`git worktree add ../GoReleaser-Wizard-plan -b plan/2026-12-01-audit-followup`), rebase onto a green master, fast-forward merge, never force-push. Docs-only lane B may work in the main tree.
3. **Green before merge.** Nothing merges while `go test ./...` or CI is red for reasons inside the diff. A red baseline is fixed first (M1) or explicitly waived by you.
4. **go-atomic-write scope.** Only `generators.WriteFile`, `createBackup` (copy instead of rename), and `validation_fixes.go:39`. Keep the `.backup` name and the explicit `MkdirAll` calls; do not adopt `WriteVerified`/`WriteIfChanged` now; do not touch `simple_filesystem.go` or `test_helpers.go`.
5. **Exit-code fix must not degrade error UX.** The `DomainError` What/Why/Fix rendering stays (F14 decides how). No `os.Exit` inside testable functions (keep the `performValidation` pattern). Print exactly once.
6. **Deletions are proven before performed.** Each M9 deletion: zero references in code and tests, build + test + arch-lint green, one deletion per commit.
7. **Reports stay write-once.** Re-stamps are scripted replacements (F40, F44), not prose rewrites; `python3 scripts/citation-sweep.py` exits 0 after every report edit.
8. **No dependency churn.** go-atomic-write is the only new module; dependabot owns version bumps; the policy alignment pack (testify/fang v2/yaml) waits for Q2.
9. **TODO_LIST gets pointers, not copies.** New rows reference this plan's M-IDs; the 46 status-report items are not duplicated as 46 rows.
10. **Commit hygiene.** `git add` explicit paths only; read `git show --stat` after every commit (the auto-commit daemon co-stages neighbours, AGENTS.md gotcha 21).
