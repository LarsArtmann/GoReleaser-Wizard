# GoReleaser-Wizard Agent Guide

**Project**: GoReleaser-Wizard — interactive GoReleaser configuration wizard
**Repository**: https://github.com/LarsArtmann/GoReleaser-Wizard

Only non-obvious, session-critical context lives here. Full history in git; details in README.md / FEATURES.md / TODO_LIST.md / ROADMAP.md / CHANGELOG.md / docs/. Historical status reports live in `docs/status/archived/` (closed — do not mine them for backlog; `TODO_LIST.md` owns open work; docs-health annotated+archived the 2026-01…08 corpus on 2026-11-07).

## Overview

Interactive CLI that generates production-ready GoReleaser configurations with CI workflows (github/forgejo/dual targets). Clean Architecture + DDD:

1. **Domain** (`internal/domain/`): pure business logic, zero external deps. Core: `SafeProjectConfig`, typed enums, `DomainError` system (`internal/domain/errors.go`, `New*Error()` constructors — migrated out of the removed `internal/errors/` in `dde1081`)
2. **Application** (`cmd/goreleaser-wizard/`): Cobra CLI, workflow/job execution system, typed generators (`generators/`)
3. **Infrastructure** (`internal/git/`, `internal/utils/`): git wrappers, utilities
4. **Templates** (`cmd/goreleaser-wizard/templates/`, embedded in `templates/embedded.go`): THE single source of truth for generated files; rendered only by generators. `types/template_data.go` holds typed template data + owner/repo resolution (flag > git remote > placeholder)

**Stack**: Go 1.27, Cobra, Koanf (replaced Viper in `50c0feb`, 2026-03), Charm (lipgloss/log), golangci-lint, go-arch-lint, GoReleaser v2.17 as the generation target.

**First-party lib verdicts (fleet audit 2026-11-22, `docs/review/libs/`)**: NONE of the 20 LarsArtmann libraries audited was in use at audit time (only dep: go-branded-id). 18 STAY-OUT (structural mismatch: no HTTP/UI/daemon/CQRS in a single-shot CLI — Web UI is a roadmap non-goal). go-atomic-write: **ADOPT** (owner decision 2026-12-01, not yet merged — plan M3/M4 in `docs/planning/2026-12-01_14-22_SUPERB-green-master-atomic-writes-audit-integrity-pareto-plan.md`). cmdguard: CONSIDER (adopt cmdguard/lint now; full migration deferred — fang v1/v2 duplication). Versions live only in the per-library reports (they drift within days; re-derive with `git tag --sort=-v:refname`). Audit surfaced: failed generate/init exits 0, double error rendering — routed to TODO_LIST. Re-audit trigger: any ROADMAP change adding a server/UI/daemon, or fang v2 migration. Citation gate: `python3 scripts/citation-sweep.py` must stay exit 0 after editing reports.

## Essential Commands

Export these prefixes for every Go command while `/mnt/buildcache` is broken (gotcha 12):

```bash
export GOCACHE=/tmp/gw-cache GOMODCACHE=/tmp/gw-modcache GOLANGCI_LINT_CACHE=/tmp/gw-lint-cache

go build ./...
go test ./...                            # includes E2E + golden tests
go test ./cmd/goreleaser-wizard -update-golden   # regenerate goldens (see gotcha 14b)
golangci-lint run ./...
go-arch-lint check
```

Verify the product (generated configs) in a fresh Go module with git init:

```bash
go build -o /tmp/gw-bin ./cmd/goreleaser-wizard
/tmp/gw-bin generate --config <cfg.yaml> --github-owner <owner> --github-repo <repo>
goreleaser check                        # must exit 0 with zero deprecations
```

The E2E test `TestGeneratedConfigPassesGoReleaserCheck` automates this; skips gracefully when `goreleaser` is not in PATH.

- `nix flake check`, `nix build`, `nix run .#test`, `nix run .#lint` — never Makefile/justfile
- BuildFlow pre-commit hook: ~60 tools, auto-fixes files — check `git status` after every commit

## Architecture Enforcement (go-arch-lint)

- Domain cannot import application/infrastructure; deep AST scanning enabled
- `*_test.go` excluded from architecture validation — don't rely on this for production code
- Cycles are caught by arch-lint and compilation; break them with DI

## Important Gotchas

**1. Domain layer purity** — domain MUST NOT import application/infrastructure; test it in isolation.

**2. Always use typed domain errors** — never `errors.New`/`fmt.Errorf` directly; use the `errors.New*Error()` constructors. Propagate `context.Context` through async ops.

**3. Template escaping** — Go template delimiters need `{{"{{"}}` escapes; see `internal/validation/template_escaping.go`. Forgejo templates use `[[ ]]` delims so `${{ secrets.* }}` literals need no escaping.

**4. `os.WriteFile` with explicit perms** (`0o644`); always create backups before overwriting existing files (generators' `createBackup()`).

**5. Nix first** — no justfiles, no Makefile.

**11. (obsolete, kept for history)** — `GOEXPERIMENT=jsonv2` mattered only pre-Go-1.27; obsolete since the 1.27 bump (2026-10-28).

**12. `/mnt/buildcache` may be broken** — symptom: `failed to initialize build cache at /mnt/buildcache/...`. Fix: the GOCACHE/GOMODCACHE/GOLANGCI_LINT_CACHE exports above.

**13. BuildFlow pre-commit can hang on telemetry** — PostHog TLS timeouts block the commit after the pipeline went green. Recovery: kill buildflow/git-commit, verify log shows `0 failed`, commit with `--no-verify` and note why.

**14. E2E testing gotcha** — `go run github.com/LarsArtmann/GoReleaser-Wizard/cmd/goreleaser-wizard` resolves the PUBLISHED module from the proxy, not local code. Always `go build -o /tmp/gw-bin` first.

**14b. Golden regeneration flag leak — FIXED (2026-11-04)** — TestInitCommand now calls `cmd.SetArgs([]string{})` before `Execute()`, so `-update-golden` can no longer leak into the CLI as an unknown flag; update mode is proven green end-to-end with byte-identical goldens (`git status testdata/` stays clean).

**15. Domain validation rejects windows+arm64** — test configs must not combine them (`architecture_compat.go`).

**16. `--ci-provider {github,forgejo,dual,none}` selects workflow + release targets** (2026-10-28)

- Default github = byte-identical legacy output; unset CIProvider behaves as github everywhere
- Forgejo templates: `ForgejoCITemplate`/`ForgejoReleaseTemplate` in `templates/embedded.go`; generator `generators/forgejo_workflows.go` writes both files
- Forgejo releases: GoReleaser config renders `gitea_urls` + `changelog.use: git`; inside Forgejo Actions `secrets.GITHUB_TOKEN` IS the Forgejo API token (`GITEA_TOKEN`)
- Release shadow: `forgejo-release-shadow` (SystemNix) copies assets to GitHub; skips when `RELEASE_SHADOW_GITHUB_TOKEN` is absent
- Pins live in `types/template_data.go`: BuildFlow flake rev + nixpkgs goreleaser v2.17.1 — bump deliberately, never float
- Goldens: `forgejo-workflows.yml`, `goreleaser-forgejo.yaml`, `goreleaser-dual.yaml` (dual = both workflow sets, goreleaser still targets Forgejo)

**17. actionlint + self-hosted runner labels** — generated workflows use `runs-on: native`; the wizard now also generates `.forgejo/actionlint.yaml` declaring the label (2026-11-07, `ForgejoActionlintTemplate`), so `actionlint -config-file .forgejo/actionlint.yaml ...` works out of the box (the E2E test uses exactly that; the old `<(...)` process-substitution hack is retired)

**18. CLI defaults are applied twice (quirk, not a bug to chase)** — `runGenerate` applies `ApplyDefaults()` after flag overrides; `ConfigGenerationJob` re-applies harmlessly. The docker dependency check still consults pre-override DockerSupport on the CLI path — pass a `docker` shim on hosts without docker when smoke-testing.

**19. Dogfood proof** — dnsblockd's `.forgejo/workflows` + `.goreleaser.yaml` were generated by this binary (`--ci-provider forgejo --project-type library`) and validated with goreleaser check + actionlint before push.

**20. Flake Go pin: use `buildGoModule.override`, not a `go` attr (2026-10-28)**

- go.mod requires 1.27; nixpkgs default `go` trails (1.26) and buildGoModule sets `GOTOOLCHAIN=local` → `go: go.mod requires go >= 1.27`
- A `go = pkgs.go_1_27;` attr INSIDE the buildGoModule set is silently swallowed by mkDerivation (callPackage-level arg); working form: `pkgs.buildGoModule.override { go = pkgs.go_1_27; } { ... }`
- Current nixpkgs buildGoModule defaults `doCheck = true` on the package: plain `nix build .#goreleaser-wizard` RUNS tests and fails in the sandbox (`git` not on PATH). Flake sets `doCheck = false` on the package; tests live in `checks.test` with `git`/`goreleaser`/`actionlint` as `nativeCheckInputs` (E2E proof runs fully there instead of skipping)
- Symptom when these drift: `nix flake check` fails on `packages...` (not `checks.test`) with `git init failed: exec: "git": executable file not found in $PATH`
- Companion: the nix build source EXCLUDES flake.nix itself — tests reading `../../flake.nix` fail sandboxed `checks.test` with `no such file or directory`; guard with `errors.Is(err, fs.ErrNotExist)` → `t.Skip` (pattern: `flake_guard_test.go`)

**21. Root-anchor binary patterns in .gitignore** — the bare `goreleaser-wizard` entry (added for a stray build binary) also matched `cmd/goreleaser-wizard/`, making `git add` refuse tracked files under the source dir; binary ignores must be `/name` at root. Also a daemon trap: it auto-stages files mid-flight, so a single-file commit may carry co-staged neighbors — read `git show --stat` before assuming.

**22. Throwaway `exec.Cmd` ran git in the source tree (fixed 2026-11-26)** — `exec.Command(...).Dir = dir` followed by a separate `exec.Command(...).Run()` runs in the test's cwd; this created `cmd/goreleaser-wizard/.git` (81 `init` commits, `test@example.com` identity) and left a tracked `cmd/goreleaser-wizard/.goreleaser.yaml` (`project_name: concurrent-test-1`) behind. Use `initGitRepository(t, dir)` in `test_helpers.go`, and set `Dir` on a variable you actually run. Guards: `test_hygiene_test.go` rejects the throwaway-assignment pattern and fails if `.git` exists in the package dir.

> This file was auto-trimmed. Full history in git.
