package releasecheck

import (
	"encoding/json/v2"
	"errors"
	"math/rand/v2"
	"strings"
	"testing"
)

func TestParseVersion(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		raw     string
		want    Version
		wantErr bool
	}{
		{name: "plain with v", raw: "v1.2.3", want: Version{1, 2, 3, ""}},
		{name: "plain without v", raw: "0.10.0", want: Version{0, 10, 0, ""}},
		{name: "prefixed tag keeps the last triple", raw: "charts/echarts/v1.28.0", want: Version{1, 28, 0, ""}},
		{name: "multi-module tag", raw: "otel/v4.5.5", want: Version{4, 5, 5, ""}},
		{name: "pre-release", raw: "v1.0.0-rc.1", want: Version{1, 0, 0, "-rc.1"}},
		{name: "no triple", raw: "nightly", wantErr: true},
		{name: "empty", raw: "", wantErr: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got, err := ParseVersion(test.raw)
			if test.wantErr {
				if err == nil {
					t.Fatalf("ParseVersion(%q) = %v, want an error", test.raw, got)
				}

				return
			}

			if err != nil {
				t.Fatalf("ParseVersion(%q): %v", test.raw, err)
			}

			if got != test.want {
				t.Fatalf("ParseVersion(%q) = %+v, want %+v", test.raw, got, test.want)
			}
		})
	}
}

func TestVersionNext(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		start Version
		bump  Bump
		want  string
	}{
		{name: "patch", start: Version{1, 2, 3, ""}, bump: BumpPatch, want: "v1.2.4"},
		{name: "minor resets patch", start: Version{0, 3, 7, ""}, bump: BumpMinor, want: "v0.4.0"},
		{name: "major resets minor and patch", start: Version{1, 9, 2, ""}, bump: BumpMajor, want: "v2.0.0"},
		{
			name:  "none keeps the numbers and drops a pre-release suffix",
			start: Version{1, 0, 0, "-rc.1"},
			bump:  BumpNone,
			want:  "v1.0.0",
		},
		{name: "unknown bump changes nothing", start: Version{1, 2, 3, ""}, bump: Bump("weekly"), want: "v1.2.3"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			if got := test.start.Next(test.bump).String(); got != test.want {
				t.Fatalf("Next(%s) = %s, want %s", test.bump, got, test.want)
			}
		})
	}
}

func TestBumpFor(t *testing.T) {
	t.Parallel()

	tests := []struct {
		kind       ChangeKind
		preRelease bool
		want       Bump
	}{
		{KindInternal, false, BumpNone},
		{KindDependency, false, BumpPatch},
		{KindFix, false, BumpPatch},
		{KindCapability, false, BumpMinor},
		{KindCapability, true, BumpMinor},
		{KindBreaking, false, BumpMajor},
		{KindBreaking, true, BumpMinor},
	}

	for _, test := range tests {
		if got := BumpFor(test.kind, test.preRelease); got != test.want {
			t.Errorf("BumpFor(%s, preRelease=%t) = %s, want %s", test.kind, test.preRelease, got, test.want)
		}
	}
}

// answers builds the answer map Decide expects for a state, giving every
// change the same kind in both option orders unless overridden.
func answers(
	state State,
	kind ChangeKind,
	reversed map[string]ChangeKind,
	entries map[string]ChangeKind,
) map[string]Answer {
	result := map[string]Answer{}
	for _, change := range state.Changes {
		result[changeKindPrefix+change.ID] = Answer{Type: "choice", Choice: string(kind), Confidence: 0.9}
		result[changeKindReversedPrefix+change.ID] = Answer{Type: "choice", Choice: string(kind), Confidence: 0.9}
	}

	for id, reversedKind := range reversed {
		result[changeKindReversedPrefix+id] = Answer{Type: "choice", Choice: string(reversedKind), Confidence: 0.6}
	}

	for id, entryKind := range entries {
		result[entryKindPrefix+id] = Answer{Type: "choice", Choice: string(entryKind), Confidence: 0.8}
	}

	for _, name := range []string{aggregateBreaks, aggregateCapability, aggregateDefect, aggregateUserVisible, aggregateDependency, unfinishedMigration, unfinishedPartial} {
		result[name] = Answer{Type: "noul", Noul: 0.05}
	}

	return result
}

func TestDecide(t *testing.T) {
	t.Parallel()

	state := func(version string, changes ...Change) State {
		return State{Project: "demo", CurrentVersion: version, Changes: changes}
	}
	one := Change{ID: "a1", Subject: "one"}
	two := Change{ID: "b2", Subject: "two"}

	tests := []struct {
		name        string
		state       State
		answers     map[string]Answer
		wantBump    Bump
		wantVersion string
		wantReview  bool
		wantIn      string // substring that must appear in reasons or notes
	}{
		{
			name:        "empty state needs nothing",
			state:       State{Project: "demo"},
			answers:     answers(State{}, KindInternal, nil, nil),
			wantBump:    BumpNone,
			wantVersion: "",
			wantReview:  false,
		},
		{
			name:        "internal only",
			state:       state("v1.2.3", one, two),
			answers:     answers(state("v1.2.3", one, two), KindInternal, nil, nil),
			wantBump:    BumpNone,
			wantVersion: "",
		},
		{
			name:        "fix is a patch",
			state:       state("v1.2.3", one),
			answers:     answers(state("v1.2.3", one), KindFix, nil, nil),
			wantBump:    BumpPatch,
			wantVersion: "v1.2.4",
		},
		{
			name:        "dependency update is a patch",
			state:       state("v1.2.3", one),
			answers:     answers(state("v1.2.3", one), KindDependency, nil, nil),
			wantBump:    BumpPatch,
			wantVersion: "v1.2.4",
		},
		{
			name:        "capability is a minor",
			state:       state("v1.2.3", one),
			answers:     answers(state("v1.2.3", one), KindCapability, nil, nil),
			wantBump:    BumpMinor,
			wantVersion: "v1.3.0",
		},
		{
			name: "a weak judgment that decides the bump goes to review",
			state: func() State {
				change := Change{ID: "c3", Subject: "three"}

				return state("v1.2.3", change)
			}(),
			answers: map[string]Answer{
				changeKindPrefix + "c3":         {Type: "choice", Choice: string(KindCapability), Confidence: 0.4},
				changeKindReversedPrefix + "c3": {Type: "choice", Choice: string(KindCapability), Confidence: 0.45},
			},
			wantBump:    BumpMinor,
			wantVersion: "v1.3.0",
			wantReview:  true,
			wantIn:      "rests only on weak judgments",
		},
		{
			name: "a weak judgment below a strong one does not block",
			state: func() State {
				change := Change{ID: "d4", Subject: "four"}

				return state("v1.2.3", change, one)
			}(),
			answers: func() map[string]Answer {
				got := answers(state("v1.2.3", one), KindBreaking, nil, nil)
				got[changeKindPrefix+"d4"] = Answer{Type: "choice", Choice: string(KindFix), Confidence: 0.4}
				got[changeKindReversedPrefix+"d4"] = Answer{Type: "choice", Choice: string(KindFix), Confidence: 0.4}

				return got
			}(),
			wantBump:    BumpMajor,
			wantVersion: "v2.0.0",
			wantReview:  false,
		},
		{
			name:        "breaking is a major after 1.0",
			state:       state("v1.2.3", one),
			answers:     answers(state("v1.2.3", one), KindBreaking, nil, nil),
			wantBump:    BumpMajor,
			wantVersion: "v2.0.0",
		},
		{
			name:        "breaking is a minor before 1.0",
			state:       state("v0.3.0", one),
			answers:     answers(state("v0.3.0", one), KindBreaking, nil, nil),
			wantBump:    BumpMinor,
			wantVersion: "v0.4.0",
		},
		{
			name: "highest kind wins across changes", state: state("v0.3.0", one, two),
			answers: func() map[string]Answer {
				got := answers(state("v0.3.0", one, two), KindFix, nil, nil)
				got[changeKindPrefix+"b2"] = Answer{Type: "choice", Choice: string(KindCapability), Confidence: 0.9}
				got[changeKindReversedPrefix+"b2"] = Answer{
					Type:       "choice",
					Choice:     string(KindCapability),
					Confidence: 0.9,
				}

				return got
			}(),
			wantBump: BumpMinor, wantVersion: "v0.4.0",
		},
		{
			name: "no tag yet proposes a first release", state: State{Project: "demo", Changes: []Change{one}},
			answers:  answers(state("", one), KindCapability, nil, nil),
			wantBump: BumpMinor, wantVersion: "v0.1.0",
		},
		{
			name: "disputed change that decides the bump needs review", state: state("v1.2.3", one),
			answers:  answers(state("v1.2.3", one), KindFix, map[string]ChangeKind{"a1": KindCapability}, nil),
			wantBump: BumpMinor, wantVersion: "v1.3.0", wantReview: true, wantIn: "disagree",
		},
		{
			name: "disputed change below the highest kind does not block", state: state("v1.2.3", one, two),
			answers: func() map[string]Answer {
				got := answers(state("v1.2.3", one, two), KindBreaking, nil, nil)
				got[changeKindPrefix+"a1"] = Answer{Type: "choice", Choice: string(KindFix), Confidence: 0.9}
				got[changeKindReversedPrefix+"a1"] = Answer{
					Type:       "choice",
					Choice:     string(KindInternal),
					Confidence: 0.9,
				}

				return got
			}(),
			wantBump: BumpMajor, wantVersion: "v2.0.0", wantReview: false,
		},
		{
			name: "aggregate higher than every single change needs review", state: state("v1.2.3", one),
			answers: func() map[string]Answer {
				got := answers(state("v1.2.3", one), KindFix, nil, nil)
				got[aggregateBreaks] = Answer{Type: "noul", Noul: 0.91}

				return got
			}(),
			wantBump: BumpPatch, wantVersion: "v1.2.4", wantReview: true, wantIn: "read as a whole",
		},
		{
			name: "aggregate never lowers a verdict", state: state("v1.2.3", one),
			answers: func() map[string]Answer {
				got := answers(state("v1.2.3", one), KindCapability, nil, nil)
				for name, value := range map[string]float64{aggregateBreaks: 0.01, aggregateCapability: 0.02, aggregateDefect: 0.03} {
					got[name] = Answer{Type: "noul", Noul: value}
				}

				return got
			}(),
			wantBump: BumpMinor, wantVersion: "v1.3.0", wantReview: false,
		},
		{
			name: "unsettled higher aggregate is a note, not a block", state: state("v1.2.3", one),
			answers: func() map[string]Answer {
				got := answers(state("v1.2.3", one), KindFix, nil, nil)
				got[aggregateBreaks] = Answer{Type: "noul", Noul: 0.49}

				return got
			}(),
			wantBump: BumpPatch, wantVersion: "v1.2.4", wantReview: false, wantIn: "might contain a breaking change",
		},
		{
			name: "unfinished work needs review", state: state("v1.2.3", one),
			answers: func() map[string]Answer {
				got := answers(state("v1.2.3", one), KindCapability, nil, nil)
				got[unfinishedPartial] = Answer{Type: "noul", Noul: 0.9}

				return got
			}(),
			wantBump: BumpMinor, wantVersion: "v1.3.0", wantReview: true, wantIn: "unfinished work",
		},
		{
			name: "aggregate dependency reads as a patch on its own", state: state("v1.2.3"),
			answers: func() map[string]Answer {
				got := answers(state("v1.2.3"), KindInternal, nil, nil)
				got[aggregateDependency] = Answer{Type: "noul", Noul: 0.95}

				return got
			}(),
			wantBump: BumpNone, wantVersion: "", wantReview: true, wantIn: "read as a whole",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			verdict, err := Decide(test.state, test.answers)
			if err != nil {
				t.Fatalf("Decide: %v", err)
			}

			if verdict.Bump != test.wantBump {
				t.Errorf("Bump = %s, want %s (summary: %s)", verdict.Bump, test.wantBump, verdict.Summary)
			}

			if verdict.RecommendedVersion != test.wantVersion {
				t.Errorf("RecommendedVersion = %q, want %q", verdict.RecommendedVersion, test.wantVersion)
			}

			if verdict.NeedsReview != test.wantReview {
				t.Errorf(
					"NeedsReview = %t, want %t (reasons %v)",
					verdict.NeedsReview,
					test.wantReview,
					verdict.ReviewReasons,
				)
			}

			if test.wantIn != "" {
				joined := strings.Join(verdict.ReviewReasons, "\n") + "\n" + strings.Join(verdict.Notes, "\n")
				if !strings.Contains(joined, test.wantIn) {
					t.Errorf("reasons and notes %q do not mention %q", joined, test.wantIn)
				}
			}
		})
	}
}

func TestDecideChangelogEntries(t *testing.T) {
	t.Parallel()

	state := State{
		Project:        "demo",
		CurrentVersion: "v0.3.0",
		ChangelogEntries: []ChangelogEntry{
			{ID: "e1", Section: "Added", Text: "docs"},
			{ID: "e2", Section: "Fixed", Text: "crash"},
		},
	}

	got, err := Decide(
		state,
		answers(state, KindInternal, nil, map[string]ChangeKind{"e1": KindInternal, "e2": KindFix}),
	)
	if err != nil {
		t.Fatalf("Decide: %v", err)
	}

	if got.Bump != BumpPatch || got.RecommendedVersion != "v0.3.1" {
		t.Errorf("bump = %s %s, want patch v0.3.1", got.Bump, got.RecommendedVersion)
	}

	if len(got.InternalChangelog) != 1 || got.InternalChangelog[0].ID != "e1" {
		t.Errorf("InternalChangelog = %+v, want only e1", got.InternalChangelog)
	}

	if len(got.ReleaseNotes) != 1 || got.ReleaseNotes[0].Source != SourceChangelog ||
		got.ReleaseNotes[0].Text != "crash" {
		t.Errorf("ReleaseNotes = %+v, want the changelog fix", got.ReleaseNotes)
	}

	if got.Counts[KindInternal] != 1 {
		t.Errorf("Counts = %v, want one internal item", got.Counts)
	}
}

func TestDecideRejectsBadAnswers(t *testing.T) {
	t.Parallel()

	state := State{Project: "demo", CurrentVersion: "v1.0.0", Changes: []Change{{ID: "a1", Subject: "one"}}}

	missing := answers(state, KindFix, nil, nil)
	delete(missing, changeKindPrefix+"a1")

	if _, err := Decide(state, missing); !errors.Is(err, ErrMissingAnswer) {
		t.Errorf("missing answer: err = %v, want ErrMissingAnswer", err)
	}

	unknown := answers(state, "refactor", nil, nil)
	if _, err := Decide(state, unknown); !errors.Is(err, ErrUnknownChangeKind) {
		t.Errorf("unknown option: err = %v, want ErrUnknownChangeKind", err)
	}

	if _, err := Decide(State{Project: "demo", CurrentVersion: "latest"}, nil); err == nil {
		t.Error("invalid current version: want an error")
	}
}

func TestQuestionsDeterministic(t *testing.T) {
	t.Parallel()

	state := State{
		Project:        "demo",
		CurrentVersion: "v1.0.0",
		Changes: []Change{
			{ID: "a1", Subject: "first", Areas: []string{"cmd", "internal/domain"}, Size: "small"},
			{ID: "b2", Subject: strings.Repeat("long ", 80)},
		},
		ChangelogEntries: []ChangelogEntry{{ID: "e1", Section: "Added", Text: "thing"}},
	}

	render := func() string {
		names, questions := Questions(state)

		type ordered struct {
			Name     string   `json:"name"`
			Question Question `json:"question"`
		}

		sequence := make([]ordered, 0, len(names))
		for _, name := range names {
			sequence = append(sequence, ordered{Name: name, Question: questions[name]})
		}

		raw, err := json.Marshal(sequence)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}

		return string(raw)
	}

	first := render()
	for range 20 {
		if again := render(); again != first {
			t.Fatalf("Questions output changes between calls (map order leaked into the payload)")
		}
	}

	var sequence []struct {
		Name     string `json:"name"`
		Question struct {
			Type         string         `json:"type"`
			Instructions string         `json:"instructions"`
			Criteria     map[string]any `json:"criteria"`
		} `json:"question"`
	}
	if err := json.Unmarshal([]byte(first), &sequence); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	wantNames := []string{
		"change_kind_a1",
		"change_kind_reversed_a1",
		"change_kind_b2",
		"change_kind_reversed_b2",
		"entry_kind_e1",
		aggregateBreaks,
		aggregateCapability,
		aggregateDefect,
		aggregateUserVisible,
		aggregateDependency,
		unfinishedMigration,
		unfinishedPartial,
	}
	if len(sequence) != len(wantNames) {
		t.Fatalf("got %d questions, want %d", len(sequence), len(wantNames))
	}

	for index, want := range wantNames {
		if sequence[index].Name != want {
			t.Errorf("question %d = %s, want %s", index, sequence[index].Name, want)
		}
	}

	forward := firstJSONKey(t, first, "change_kind_a1")

	reversed := firstJSONKey(t, first, "change_kind_reversed_a1")
	if forward != "breaking_change" || reversed != "internal_only" {
		t.Errorf("criteria start with %q then %q, want breaking_change then internal_only", forward, reversed)
	}

	if !strings.Contains(
		sequence[0].Question.Instructions,
		`(files in: cmd, internal/domain). What kind of change is this for the users of demo?`,
	) {
		t.Errorf("change question = %q", sequence[0].Question.Instructions)
	}

	if strings.Contains(sequence[2].Question.Instructions, "files in:") {
		t.Errorf("change without areas still names files: %q", sequence[2].Question.Instructions)
	}

	if !strings.HasSuffix(
		sequence[2].Question.Instructions,
		"…\". What kind of change is this for the users of demo?",
	) {
		t.Errorf("long subject is not truncated: %q", sequence[2].Question.Instructions)
	}

	if !strings.Contains(sequence[4].Question.Instructions, `Changelog entry under "Added": "thing".`) {
		t.Errorf("entry question = %q", sequence[4].Question.Instructions)
	}

	if !strings.Contains(sequence[5].Question.Instructions, "`changes` and `changelog_entries`") {
		t.Errorf("aggregate question = %q", sequence[5].Question.Instructions)
	}
}

func TestQuestionsListReference(t *testing.T) {
	t.Parallel()

	_, onlyChanges := Questions(State{Project: "p", Changes: []Change{{ID: "a1"}}})
	if !strings.Contains(onlyChanges[aggregateBreaks].Instructions, "listed in `changes` break") {
		t.Errorf("changes-only reference = %q", onlyChanges[aggregateBreaks].Instructions)
	}

	_, onlyEntries := Questions(State{Project: "p", ChangelogEntries: []ChangelogEntry{{ID: "e1"}}})
	if !strings.Contains(onlyEntries[unfinishedMigration].Instructions, "listed in `changelog_entries` leave") {
		t.Errorf("entries-only reference = %q", onlyEntries[unfinishedMigration].Instructions)
	}
}

// TestQuestionsAndDecideAgreeOnNames pins the contract between the two halves:
// every name Questions emits is a name Decide reads, and vice versa.
func TestQuestionsAndDecideAgreeOnNames(t *testing.T) {
	t.Parallel()

	state := State{
		Project:          "demo",
		CurrentVersion:   "v1.0.0",
		Changes:          []Change{{ID: "a1"}, {ID: "b2"}},
		ChangelogEntries: []ChangelogEntry{{ID: "e1"}},
	}
	names, _ := Questions(state)

	answered := map[string]Answer{}
	for _, name := range names {
		answered[name] = Answer{Type: "noul", Noul: rand.Float64() * noThreshold}
	}

	for _, change := range state.Changes {
		answered[changeKindPrefix+change.ID] = Answer{Type: "choice", Choice: string(KindFix), Confidence: 0.9}
		answered[changeKindReversedPrefix+change.ID] = Answer{Type: "choice", Choice: string(KindFix), Confidence: 0.9}
	}

	answered[entryKindPrefix+"e1"] = Answer{Type: "choice", Choice: string(KindInternal), Confidence: 0.9}

	verdict, err := Decide(state, answered)
	if err != nil {
		t.Fatalf("Decide with answers to exactly the emitted questions: %v", err)
	}

	if verdict.Bump != BumpPatch {
		t.Errorf("Bump = %s, want patch", verdict.Bump)
	}
}

// firstJSONKey returns the first key of the criteria object of the named
// question inside a rendered Questions payload.
func firstJSONKey(t *testing.T, payload, name string) string {
	t.Helper()

	start := strings.Index(payload, `"name":"`+name+`"`)
	if start == -1 {
		t.Fatalf("question %s not in payload", name)
	}

	criteria := strings.Index(payload[start:], `"criteria":{`)
	if criteria == -1 {
		t.Fatalf("question %s has no criteria", name)
	}

	rest := payload[start+criteria+len("\"criteria\":{\""):]
	end := strings.Index(rest, `"`)

	return rest[:end]
}
