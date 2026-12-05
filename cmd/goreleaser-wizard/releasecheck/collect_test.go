package releasecheck

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/LarsArtmann/GoReleaser-Wizard/internal/domain"
	"github.com/LarsArtmann/GoReleaser-Wizard/internal/domain/releasecheck"
)

// fakeRunner answers git calls by their exact argument list.
type fakeRunner struct {
	responses map[string]string
	calls     []string
}

func (f *fakeRunner) Run(_ context.Context, args ...string) (string, error) {
	key := strings.Join(args, " ")
	f.calls = append(f.calls, key)

	response, ok := f.responses[key]
	if !ok {
		return "", errors.New("unexpected git call: " + key)
	}

	return response, nil
}

// fakeFiles answers file reads by path suffix.
type fakeFiles map[string]string

func (f fakeFiles) Read(path string) ([]byte, error) {
	for suffix, content := range f {
		if strings.HasSuffix(path, suffix) {
			return []byte(content), nil
		}
	}

	return nil, errors.New("no such file: " + path)
}

const sampleLog = "@@aaaa111\t2026-11-07\tfeat(validate): detect deprecated keys\n" +
	"cmd/goreleaser-wizard/validate.go\n" +
	"cmd/goreleaser-wizard/README.md\n" +
	"internal/domain/errors.go\n" +
	"\n" +
	"@@bbbb222\t2026-11-06\tchore: auto-commit 3 changed file(s) (heuristic)\n" +
	"internal/x.go\n" +
	"\n" +
	"@@cccc333\t2026-11-05\tdocs: fix citations\n" +
	"docs/DOMAIN_LANGUAGE.md\n" +
	"\n" +
	"@@dddd444\t2026-11-04\tfix: many places\n" +
	"a/1\nb/1\nc/1\nd/1\ne/1\nf/1\ng/1\nh/1\ni/1\ni/2\n" +
	"\n"

const sampleChangelog = "# Changelog\n\n## Changelog policy\n\nKeep a Changelog format.\n\n## [Unreleased]\n\n### Added\n\n- Nothing yet.\n\n" +
	"- `validate` detects deprecated GoReleaser keys\n  with line numbers\n- scripts/docs-gates.sh: dprint composition\n\n" +
	"### Fixed\n\n- Explicit `--config` files had no effect\n- Nothing yet\n\n## [0.3.0] - 2026-11-03\n\n### Added\n\n- old feature\n"

func sampleRunner() *fakeRunner {
	return &fakeRunner{responses: map[string]string{
		"tag --merged HEAD --sort=-v:refname":                                 "v0.3.0\nv0.2.0\nlint/v0.6.1\nnightly\n",
		"rev-list --count v0.3.0..HEAD":                                       "82",
		"log -1 --format=%cs v0.3.0":                                          "2026-11-03",
		"log --no-merges --format=@@%h%x09%cs%x09%s --name-only v0.3.0..HEAD": sampleLog,
	}}
}

func sampleFiles() fakeFiles {
	return fakeFiles{
		"go.mod":       "module github.com/LarsArtmann/GoReleaser-Wizard\n\ngo 1.27\n",
		"README.md":    "# Wizard\n\n[![License](https://img.shields.io/x)](https://x)\n\n**Stop copy-pasting GoReleaser configs.**\n\nMore text.\n",
		"CHANGELOG.md": sampleChangelog,
	}
}

func TestCollectBuildsState(t *testing.T) {
	t.Parallel()

	runner, files := sampleRunner(), sampleFiles()

	state, facts, err := Collect(context.Background(), CollectOptions{
		RepoDir: "/repos/GoReleaser-Wizard", Runner: runner, ReadFile: files.Read,
		Today: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}

	if facts.Repo != "GoReleaser-Wizard" || facts.Tag != "v0.3.0" || facts.TagDate != "2026-11-03" ||
		facts.DaysSinceTag != 28 {
		t.Errorf("facts = %+v", facts)
	}

	if facts.TotalCommits != 82 || facts.NoiseCommits != 1 || facts.InformativeCommits != 3 ||
		facts.ListedChanges != 3 ||
		facts.TruncatedChanges {
		t.Errorf("commit facts = %+v", facts)
	}

	if state.Project != "GoReleaser-Wizard" || state.CurrentVersion != "v0.3.0" {
		t.Errorf("state header = %+v", state)
	}

	if state.Description != "**Stop copy-pasting GoReleaser configs.**" {
		t.Errorf("description = %q", state.Description)
	}

	if len(state.Changes) != 3 {
		t.Fatalf("changes = %+v, want 3 (the auto-commit noise dropped)", state.Changes)
	}

	first := state.Changes[0]
	if first.ID != "aaaa111" || first.Date != "2026-11-07" ||
		first.Subject != "feat(validate): detect deprecated keys" {
		t.Errorf("first change = %+v", first)
	}

	if strings.Join(first.Areas, ",") != "cmd/goreleaser-wizard,internal/domain" || first.Size != "small" {
		t.Errorf("first areas = %v size %s", first.Areas, first.Size)
	}

	if last := state.Changes[2]; last.Size != "medium" || len(last.Areas) != 6 || last.Areas[0] != "a" {
		t.Errorf("last areas = %v size %s, want six sorted areas and medium", last.Areas, last.Size)
	}

	if state.ChangesNote != "" {
		t.Errorf("ChangesNote = %q, want empty", state.ChangesNote)
	}

	if facts.ChangelogSource != "## [Unreleased]" || facts.ListedEntries != 3 {
		t.Fatalf("changelog facts = %+v", facts)
	}

	wantEntries := []releasecheck.ChangelogEntry{
		{ID: "entry1", Section: "Added", Text: "`validate` detects deprecated GoReleaser keys with line numbers"},
		{ID: "entry2", Section: "Added", Text: "scripts/docs-gates.sh: dprint composition"},
		{ID: "entry3", Section: "Fixed", Text: "Explicit `--config` files had no effect"},
	}
	for index, want := range wantEntries {
		if got := state.ChangelogEntries[index]; got != want {
			t.Errorf("entry %d = %+v, want %+v", index, got, want)
		}
	}
}

func TestCollectTruncatesAndNotes(t *testing.T) {
	t.Parallel()

	runner, files := sampleRunner(), sampleFiles()

	state, facts, err := Collect(
		context.Background(),
		CollectOptions{RepoDir: "/r", Runner: runner, ReadFile: files.Read, MaxChanges: 2, MaxEntries: 1},
	)
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}

	if len(state.Changes) != 2 || !facts.TruncatedChanges || facts.InformativeCommits != 3 {
		t.Errorf("changes = %d facts = %+v", len(state.Changes), facts)
	}

	if state.ChangesNote != "changes lists the 2 most recent of 3 changes since v0.3.0" {
		t.Errorf("ChangesNote = %q", state.ChangesNote)
	}

	if len(state.ChangelogEntries) != 1 || facts.ListedEntries != 1 {
		t.Errorf("entries = %+v", state.ChangelogEntries)
	}
}

func TestCollectPicksNewestSemanticVersionTag(t *testing.T) {
	t.Parallel()

	runner := &fakeRunner{responses: map[string]string{
		"tag --merged HEAD --sort=-v:refname":                                  "v2.0.0-rc.1\nv1.10.0\nv1.9.0\nlint/v0.6.1\ncharts/echarts/v1.28.0\nnightly\n",
		"rev-list --count v1.10.0..HEAD":                                       "3",
		"log -1 --format=%cs v1.10.0":                                          "2026-11-30",
		"log --no-merges --format=@@%h%x09%cs%x09%s --name-only v1.10.0..HEAD": "",
	}}

	state, facts, err := Collect(
		context.Background(),
		CollectOptions{RepoDir: "/r", Runner: runner, ReadFile: fakeFiles{}.Read},
	)
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}

	if facts.Tag != "v1.10.0" || state.CurrentVersion != "v1.10.0" {
		t.Errorf(
			"tag = %q, want the newest stable semantic version; pre-releases are not a release baseline",
			facts.Tag,
		)
	}
}

func TestCollectWithoutAnyTag(t *testing.T) {
	t.Parallel()

	runner := &fakeRunner{responses: map[string]string{
		"tag --merged HEAD --sort=-v:refname":                         "",
		"rev-list --count HEAD":                                       "4",
		"log --no-merges --format=@@%h%x09%cs%x09%s --name-only HEAD": "@@a1\t2026-11-01\tfirst cut\ncmd/main.go\n",
	}}

	state, facts, err := Collect(
		context.Background(),
		CollectOptions{RepoDir: "/r", Runner: runner, ReadFile: fakeFiles{}.Read},
	)
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}

	if facts.Tag != "" || facts.DaysSinceTag != 0 || facts.TotalCommits != 4 || len(state.Changes) != 1 ||
		state.CurrentVersion != "" {
		t.Errorf("facts = %+v state = %+v", facts, state)
	}
}

func TestCollectSinceFlagSkipsTagLookup(t *testing.T) {
	t.Parallel()

	runner := sampleRunner()
	delete(runner.responses, "tag --merged HEAD --sort=-v:refname")
	runner.responses["rev-list --count v0.2.0..HEAD"] = "9"
	runner.responses["log -1 --format=%cs v0.2.0"] = "2026-10-01"
	runner.responses["log --no-merges --format=@@%h%x09%cs%x09%s --name-only v0.2.0..HEAD"] = ""

	_, facts, err := Collect(
		context.Background(),
		CollectOptions{RepoDir: "/r", Since: "v0.2.0", Runner: runner, ReadFile: fakeFiles{}.Read},
	)
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}

	if facts.Tag != "v0.2.0" || facts.TotalCommits != 9 {
		t.Errorf("facts = %+v", facts)
	}
}

func TestCollectGitFailureIsATypedError(t *testing.T) {
	t.Parallel()

	runner := &fakeRunner{responses: map[string]string{}}

	_, _, err := Collect(
		context.Background(),
		CollectOptions{RepoDir: "/r", Runner: runner, ReadFile: fakeFiles{}.Read},
	)
	if err == nil {
		t.Fatal("want an error for a failing git call")
	}

	domainErr, ok := errors.AsType[*domain.DomainError](err)
	if !ok || domainErr.Code != domain.ErrGitCommand {
		t.Errorf("err = %v (%T), want a %s domain error", err, err, domain.ErrGitCommand)
	}
}

func TestChangelogSectionRules(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		changelog  string
		tag        string
		wantCount  int
		wantSource string
	}{
		{
			name:       "unreleased with bullets",
			changelog:  "## [Unreleased]\n\n### Added\n\n- a\n",
			tag:        "v1.0.0",
			wantCount:  1,
			wantSource: "## [Unreleased]",
		},
		{
			name:      "unreleased with placeholders only",
			changelog: "## [Unreleased]\n\n### Added\n\n- Nothing yet.\n\n### Fixed\n\n- nothing yet\n",
			tag:       "v1.0.0",
			wantCount: 0,
		},
		{
			name:      "newest section is the tagged release",
			changelog: "## [1.0.0] - 2026-11-03\n\n### Added\n\n- a\n",
			tag:       "v1.0.0",
			wantCount: 0,
		},
		{
			name:       "newest section is newer than the tag",
			changelog:  "## [1.1.0] - 2026-11-20\n\n### Added\n\n- a\n",
			tag:        "v1.0.0",
			wantCount:  1,
			wantSource: "## [1.1.0] - 2026-11-20",
		},
		{
			name:       "no tag yet includes the newest section",
			changelog:  "## [0.1.0] - 2026-11-20\n\n### Added\n\n- a\n",
			tag:        "",
			wantCount:  1,
			wantSource: "## [0.1.0] - 2026-11-20",
		},
		{
			name:       "intro sections are skipped",
			changelog:  "## Changelog policy\n\nKeep a Changelog.\n\n## [Unreleased]\n\n### Fixed\n\n- b\n",
			tag:        "v1.0.0",
			wantCount:  1,
			wantSource: "## [Unreleased]",
		},
		{
			name:       "prefixed tag compares by numbers",
			changelog:  "## [4.6.0] - 2026-11-20\n\n- a\n",
			tag:        "otel/v4.5.5",
			wantCount:  1,
			wantSource: "## [4.6.0] - 2026-11-20",
		},
		{
			name:      "prose without bullets yields nothing",
			changelog: "## [Unreleased]\n\nSome paragraph.\n",
			tag:       "v1.0.0",
			wantCount: 0,
		},
		{name: "no release section at all", changelog: "# Notes\n\nfree text\n", tag: "v1.0.0", wantCount: 0},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			files := fakeFiles{"CHANGELOG.md": test.changelog}

			entries, source := changelogEntries(files.Read, "/r", test.tag, 40)
			if len(entries) != test.wantCount || source != test.wantSource {
				t.Errorf(
					"got %d entries from %q, want %d from %q (%+v)",
					len(entries),
					source,
					test.wantCount,
					test.wantSource,
					entries,
				)
			}
		})
	}
}

func TestAreaOfAndSizeBucket(t *testing.T) {
	t.Parallel()

	tests := map[string]string{
		"cmd/goreleaser-wizard/main.go": "cmd/goreleaser-wizard",
		"internal/domain/x.go":          "internal/domain",
		"internal/x.go":                 "internal",
		"go.mod":                        "go.mod",
		"docs/a/b.md":                   "docs",
		"pkg/x/y.go":                    "pkg/x",
	}
	for path, want := range tests {
		if got := areaOf(path); got != want {
			t.Errorf("areaOf(%q) = %q, want %q", path, got, want)
		}
	}

	areas := summarizeAreas([]string{"b", "a", "a", "c", "d", "e", "f", "g", "h"})
	if strings.Join(areas, ",") != "a,b,c,d,e,f" {
		t.Errorf("summarizeAreas keeps the most-touched: %v", areas)
	}

	if summarizeAreas(nil) != nil {
		t.Error("summarizeAreas(nil) should stay nil so the field is omitted")
	}

	if sizeBucket(nil) != "small" || sizeBucket(make([]string, 8)) != "medium" ||
		sizeBucket(make([]string, 9)) != "large" {
		t.Error("sizeBucket bounds changed")
	}
}

func TestParseLogIgnoresMalformedHeaders(t *testing.T) {
	t.Parallel()

	changes := parseLog("@@onlyonefield\n@@a1\t2026-01-01\tok\n\n")
	if len(changes) != 1 || changes[0].Subject != "ok" {
		t.Errorf("changes = %+v", changes)
	}
}
