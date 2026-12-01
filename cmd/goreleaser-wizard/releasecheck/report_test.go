package releasecheck

import (
	"context"
	"encoding/json/v2"
	"strings"
	"testing"

	"github.com/LarsArtmann/GoReleaser-Wizard/internal/domain/releasecheck"
)

func judgedResult() Result {
	state, facts, err := Collect(
		context.Background(),
		CollectOptions{RepoDir: "/r", Runner: oneChangeRunner(), ReadFile: fakeFiles{}.Read, Today: fixedClock()},
	)
	if err != nil {
		panic(err)
	}

	verdict, err := releasecheck.Decide(state, map[string]releasecheck.Answer{
		"change_kind_" + state.Changes[0].ID:          {Type: "choice", Choice: "breaking_change", Confidence: 0.95},
		"change_kind_reversed_" + state.Changes[0].ID: {Type: "choice", Choice: "breaking_change", Confidence: 0.93},
		"aggregate_breaks":                            {Type: "noul", Noul: 0.9},
		"aggregate_capability":                        {Type: "noul", Noul: 0.1},
		"aggregate_defect":                            {Type: "noul", Noul: 0.1},
		"aggregate_user_visible":                      {Type: "noul", Noul: 0.9},
		"aggregate_dependency":                        {Type: "noul", Noul: 0.1},
		"unfinished_migration":                        {Type: "noul", Noul: 0.1},
		"unfinished_partial":                          {Type: "noul", Noul: 0.1},
	})
	if err != nil {
		panic(err)
	}

	verdict.Model = "jev-test"

	return Result{State: state, Facts: facts, Verdict: verdict, Asked: true}
}

func TestReportJSONRoundTrips(t *testing.T) {
	t.Parallel()

	raw, err := RenderJSON(judgedResult())
	if err != nil {
		t.Fatalf("RenderJSON: %v", err)
	}

	var report Report
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatalf("round trip: %v", err)
	}

	if report.Facts.Tag != "v1.0.0" || report.Verdict.Bump != releasecheck.BumpMajor {
		t.Errorf("facts/verdict lost: %+v %+v", report.Facts, report.Verdict.Bump)
	}

	if len(report.Changes) != 1 || report.Changes[0].DecisiveKind != releasecheck.KindBreaking {
		t.Errorf("changes = %+v", report.Changes)
	}

	if !strings.Contains(string(raw), "\"changes\"") || !strings.Contains(string(raw), "\n  \"verdict\"") {
		t.Errorf("JSON should be indented and carry the change list")
	}
}

func TestReportListsUnjudgedItems(t *testing.T) {
	t.Parallel()

	state, facts, _ := Collect(
		context.Background(),
		CollectOptions{RepoDir: "/r", Runner: oneChangeRunner(), ReadFile: fakeFiles{}.Read, Today: fixedClock()},
	)

	report := Result{State: state, Facts: facts}.Report()
	if len(report.Changes) != 1 || report.Changes[0].Kind != "" || !report.Changes[0].Agrees {
		t.Errorf("an offline report should still list every change unjudged: %+v", report.Changes)
	}
}

func TestStepOutputIsMachineReadable(t *testing.T) {
	t.Parallel()

	output := StepOutput(judgedResult())
	for _, line := range []string{"repo=GoReleaser-Wizard\n", "tag=v1.0.0\n", "bump=major\n", "recommended_version=v2.0.0\n", "needs_review=false\n"} {
		if !strings.Contains(output, line) {
			t.Errorf("step output misses %q:\n%s", line, output)
		}
	}

	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		if strings.ContainsAny(line, " \t") {
			t.Errorf("step output lines must not contain whitespace: %q", line)
		}
	}
}

func TestRenderTextExplainsOfflineAndEmpty(t *testing.T) {
	t.Parallel()

	state, facts, _ := Collect(
		context.Background(),
		CollectOptions{RepoDir: "/r", Runner: oneChangeRunner(), ReadFile: fakeFiles{}.Read, Today: fixedClock()},
	)

	offline := RenderText(Result{State: state, Facts: facts, Asked: false})
	if !strings.Contains(offline, "No verdict: ran offline") || !strings.Contains(offline, "since v1.0.0") {
		t.Errorf("offline text should name the reason and the baseline:\n%s", offline)
	}

	text := RenderText(judgedResult())
	for _, want := range []string{"Verdict: MAJOR -> v2.0.0", "[breaking_change] drop support", "Model jev-test"} {
		if !strings.Contains(text, want) {
			t.Errorf("text report misses %q:\n%s", want, text)
		}
	}
}
