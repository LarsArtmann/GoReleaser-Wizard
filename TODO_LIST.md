# TODO List

> Short-term, actionable, bounded work items, verified against the actual code on 2026-11-07.
> Long-term vision lives in [ROADMAP.md](ROADMAP.md). Completed items are removed and logged in [CHANGELOG.md](CHANGELOG.md).
> Primary sources: the Wave-6 remainder of `docs/planning/2026-08-16_18-45_SUPERB-WIZARD-MODERNIZATION.md` (M17-M27), the Forgejo cutover plan (`docs/planning/2026-11-03_17-05_SUPERB-forgejo-fleet-cutover-pareto-plan.md`), and the 2026-10/11 status reports.

## Status legend

<!-- check-rows:ledger -->

| Status           | Meaning                                                 |
| ---------------- | ------------------------------------------------------- |
| 🔴 `TODO`        | Not started. Needs doing.                               |
| 🟡 `IN_PROGRESS` | Actively being worked on.                               |
| 🔵 `BLOCKED`     | Cannot proceed, external dependency or decision needed. |

## High Impact

<!-- check-rows:ledger -->

| Task                                                                                                                                                                                                                                                                                                                                                                        | Status    | Impact | Effort | Evidence                                                                                                                                  |
| --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------- | ------ | ------ | ----------------------------------------------------------------------------------------------------------------------------------------- |
| Failed `generate`/`init` exits 0: handlers are void `Run:` funcs that swallow errors via `displayError`; only `validate` sets exit codes — CI scripts cannot detect failure. Convert handlers to `RunE`, propagate, exit non-zero                                                                                                                                           | 🔴 `TODO` | High   | 1h     | `cmd/goreleaser-wizard/generate.go:26-30`, `main.go:332-337` (fleet libs audit 2026-11-22, `docs/review/libs/cmdguard.md`; plan M2)       |
| **master is RED** (CI run 46620979456, 2026-12-01 09:53): foreign in-flight `releasecheck` work — 6 failing tests in `cmd/goreleaser-wizard/releasecheck`, 2 in `internal/validation` (`Escape*` empty-string), lint `exhaustruct_v5` at `internal/domain/releasecheck/verdict.go:84` + `wsl_v5` ×144. Confirm the owner of that work, then fix; nothing merges until green | 🔴 `TODO` | High   | 2h     | `go test ./...` at `af70673`; plan M1 (`docs/planning/2026-12-01_14-22_SUPERB-green-master-atomic-writes-audit-integrity-pareto-plan.md`) |
| **ADOPT go-atomic-write v0.7.0** (owner decision 2026-12-01): `generators.WriteFile` → `atomicwrite.WriteWithPerm`, copy-based `.backup` instead of rename-away, migrate `validation_fixes.go:39`, bump nix `vendorHash`; tests: no tmp residue, 0o644, goldens byte-identical                                                                                              | 🔴 `TODO` | High   | 2h     | `docs/review/libs/go-atomic-write.md`; plan M3/M4                                                                                         |

## Medium Impact

<!-- check-rows:ledger -->

| Task                                                                                                                                                                                                                                                                                    | Status    | Impact  | Effort | Evidence                                                                                                                                                |
| --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------- | ------- | ------ | ------------------------------------------------------------------------------------------------------------------------------------------------------- |
| M19-M21 coverage lifts: `internal/git`, `internal/config`, `internal/utils`, `generators`, `templates`, `types` (0-5% → solid)                                                                                                                                                          | 🔴 `TODO` | Med     | 6h     | `go test -cover ./...`; goldens cover `generators` partially (plan M19/M20, 2026-08-17 01-15 c)                                                         |
| M21: domain coverage 10% → 60%+ (`Validate()`, `ApplyDefaults()`, enum `IsValid` table tests)                                                                                                                                                                                           | 🔴 `TODO` | Med     | 3h     | `internal/domain/` (plan M21 / F74-F76; open since the 2026-06-30 report)                                                                               |
| Split oversized files (>600 lines): `internal/types/validation.go` (898), `internal/validation/basic.go` (767), `cmd/goreleaser-wizard/jobs.go` (685), `internal/validation/business_rules.go` (650)                                                                                    | 🔴 `TODO` | Med     | 4h     | `wc -l` 2026-11-07; open since the 2026-03-25 report, revisit scope before starting                                                                     |
| M12: wave-1 preflight generator for the 7 Phase-F repos + preflight checklists (starred/pending-verdict gates)                                                                                                                                                                          | 🔴 `TODO` | Med     | 2h     | builds on the M3 `forgejo-post-flip-verify` harness, fixture-green but never run live (2026-11-04 f.17/f.42)                                            |
| Fix `git log` failures on stoptube/papdashboard/autocart/buildflow (safe.directory/worktree) — unblocks wave-3 preflights                                                                                                                                                               | 🔴 `TODO` | Med     | 30min  | (repo: machine/fleet) 2026-11-04 f.18                                                                                                                   |
| Consolidate root-level doc sprawl: 17 root `.md` files (2025-era: `BDD_TESTS_REVIEW.md`, `COMPREHENSIVE_REFACTORING_TODO.md`, `EXECUTION_PLAN.md`, …) → archive to `docs/` or delete; root keeps only living docs                                                                       | 🔴 `TODO` | Low-Med | 1h     | `ls *.md` (2026-06-30 report §06 item 6; root keeps README/FEATURES/TODO_LIST/ROADMAP/CHANGELOG/AGENTS/SECURITY/CONTRIBUTING)                           |
| Fix double error rendering: `fang.Execute` renders the error, then `displayError` re-renders it (cmdguard CG006 pattern) — drop one of the two paths                                                                                                                                    | 🔴 `TODO` | Med     | 30min  | `cmd/goreleaser-wizard/main.go:138-148` (fleet libs audit 2026-11-22)                                                                                   |
| Execute the audit-integrity half of the 2026-12-01 plan: re-stamp 7 stale library tags, re-anchor the red citation gate, scope 18 self-refuting verify blocks, wire sweep + drift script into a check, independent QC pass, ghost-code deletion, docs index, quality gate (plan M5–M14) | 🔴 `TODO` | Med     | ~14h   | `docs/planning/2026-12-01_14-22_SUPERB-green-master-atomic-writes-audit-integrity-pareto-plan.md` §2; status report `docs/status/2026-12-01_09-00_*` §f |
| Adopt `cmdguard/lint` (CG001-CG008) standalone into the lint pipeline; full cmdguard v5 migration deferred until the command layer changes shape (fang v1→v2 duplication today)                                                                                                         | 🔴 `TODO` | Med     | 1h     | `docs/review/libs/cmdguard.md` (fleet libs audit 2026-11-22)                                                                                            |
| Resolve stale `// TODO: Add workflow persistence and recovery` + "SPLIT IMMEDIATELY" self-flag when splitting `workflow.go` (not open backlog — delete or convert to a real item)                                                                                                       | 🔴 `TODO` | Low     | 15min  | `cmd/goreleaser-wizard/workflow.go:3, :11` (fleet libs audit 2026-11-22)                                                                                |

## Blocked (external decision or owner action needed)

<!-- check-rows:ledger -->

| Task                                                                                                                                       | Status       | Blocker                                                                                                               |
| ------------------------------------------------------------------------------------------------------------------------------------------ | ------------ | --------------------------------------------------------------------------------------------------------------------- |
| M18: personal defaults — `--forgejo-owner`/`--runner` flags, tap repo pattern, commit author, homebrew casks wiring                        | 🔵 `BLOCKED` | Needs Lars's answers: tap pattern, author email, runner default (2026-08-17 00-04 §e)                                 |
| M28: wizard v2 release prep (CHANGELOG cut, version) — tag only on approval                                                                | 🔵 `BLOCKED` | Owner approval for the tag (2026-11-04 f.26)                                                                          |
| Forgejo cutover owner-gated phases: A (deploy), B (dnsblockd flip), C (secret), E (token handoff); then M5/M6 live proofs + M7 retro       | 🔵 `BLOCKED` | No FORGEJO_TOKEN agent-side by design; see `docs/planning/forgejo-migration-privileged-batch.md` (2026-11-04 line 54) |
| T20: decommission `.github/workflows` per repo                                                                                             | 🔵 `BLOCKED` | Post-flip, after the 2-week green-shadow window (2026-10-28 00-28 line 115)                                           |
| M10: authenticated mirror sweep (`has_actions` on private mirrors)                                                                         | 🔵 `BLOCKED` | Needs the Forgejo API token (2026-11-04 line 55)                                                                      |
| Answer-gated: M17-fleet docker-missing CLI behavior (g3), branch-protection strictness (g1), `RELEASE_SHADOW_GITHUB_TOKEN` PAT policy (g2) | 🔵 `BLOCKED` | Questions for Lars in `docs/status/2026-10-28_02-35_forgejo-migration-full-status-a-g.md` lines 146-148               |

## Sweep debts (2026-11-07 docs-health audit follow-ups)

<!-- check-rows:ledger -->

| Task                                                                                                                                                                                                                                                    | Status    | Impact | Effort | Evidence                                                             |
| ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------- | ------ | ------ | -------------------------------------------------------------------- |
| 2025 pre-canon corpus sweep: annotate (pre-canon files get routing banners, not fake verdicts) + archive the 29 unarchived 2025 status reports so docs-gates cadence/routing go green (`docs-gates run .` is wired advisory in `scripts/docs-gates.sh`) | 🔴 `TODO` | Med    | 3h     | `docs-gates run .` 5-gate FAIL matrix 2026-11-07; oldest report 508d |

---

<!-- Harvested 2026-11-07 via docs-health AUDIT: HARVEST from docs/status/2026-08-17_*, docs/status/2026-10-*, docs/status/2026-11-04, docs/planning/2026-08-16 (Wave 6), verified against code. Superseded/done items from the 2026-01..08 corpus were annotated in place and archived to docs/status/archived/. Sweep debts added from docs/planning/2026-11-07_08-51_SUPERB-wave6-hardening-and-proof-plan.md. -->
