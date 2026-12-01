package releasecheck

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"strconv"
	"strings"

	"github.com/LarsArtmann/GoReleaser-Wizard/internal/domain/releasecheck"
)

// maxPrintedItems bounds the lists in the text report.
const maxPrintedItems = 60

// Report is the JSON shape of one check, for scripts and issue bodies.
type Report struct {
	Facts            Facts                       `json:"facts"`
	Verdict          releasecheck.Verdict        `json:"verdict"`
	Changes          []releasecheck.ItemJudgment `json:"changes"`
	ChangelogEntries []releasecheck.ItemJudgment `json:"changelog_entries"`
}

// Report builds the JSON view of a result. Items the model did not judge, or
// judged internal, are listed too, so a reader sees the whole change set.
func (r Result) Report() Report {
	report := Report{Facts: r.Facts, Verdict: r.Verdict}

	judged := make(map[string]releasecheck.ItemJudgment, len(r.Verdict.Items))
	for _, item := range r.Verdict.Items {
		judged[item.ID] = item
	}

	for _, change := range r.State.Changes {
		report.Changes = append(report.Changes, itemFor(judged, change.ID, change.Subject, releasecheck.SourceCommit))
	}

	for _, entry := range r.State.ChangelogEntries {
		report.ChangelogEntries = append(
			report.ChangelogEntries,
			itemFor(judged, entry.ID, entry.Text, releasecheck.SourceChangelog),
		)
	}

	return report
}

func itemFor(judged map[string]releasecheck.ItemJudgment, id, text, source string) releasecheck.ItemJudgment {
	if item, ok := judged[id]; ok {
		return item
	}

	return releasecheck.ItemJudgment{ID: id, Text: text, Source: source, Agrees: true}
}

// RenderJSON renders the report as indented JSON.
func RenderJSON(result Result) ([]byte, error) {
	raw, err := json.Marshal(result.Report(), jsontext.WithIndent("  "))
	if err != nil {
		return nil, fmt.Errorf("render release-check report: %w", err)
	}

	return append(raw, '\n'), nil
}

// StepOutput renders the verdict in the KEY=VALUE form workflow runners read
// from an output file.
func StepOutput(result Result) string {
	lines := []string{
		"project=" + result.State.Project,
		"repo=" + result.Facts.Repo,
		"tag=" + result.Facts.Tag,
		"bump=" + string(result.Verdict.Bump),
		"recommended_version=" + result.Verdict.RecommendedVersion,
		"needs_review=" + strconv.FormatBool(result.Verdict.NeedsReview),
		"issue_url=" + result.IssueURL,
	}

	return strings.Join(lines, "\n") + "\n"
}

// RenderText renders the report a person reads in a terminal or a CI log.
func RenderText(result Result) string {
	var builder strings.Builder

	facts := result.Facts
	builder.WriteString("Release check: " + result.State.Project + "\n")

	if facts.Tag == "" {
		builder.WriteString("  no release tag yet; " + commitLine(facts) + "\n")
	} else {
		sinceLine := fmt.Sprintf(
			"  since %s (%s, %d days ago): %s",
			facts.Tag,
			facts.TagDate,
			facts.DaysSinceTag,
			commitLine(facts),
		)
		builder.WriteString(sinceLine + "\n")
	}

	if facts.ChangelogSource != "" {
		builder.WriteString(
			"  changelog: " + facts.ChangelogSource + ", " + fmt.Sprintf("%d entries", facts.ListedEntries) + "\n",
		)
	}

	if !result.Asked {
		builder.WriteString("\nNo verdict: " + offlineReason(result) + "\n")

		return builder.String()
	}

	verdict := result.Verdict
	builder.WriteString("\nVerdict: " + verdictLine(verdict) + "\n")
	builder.WriteString("  " + verdict.Summary + "\n")

	if len(verdict.ReleaseNotes) > 0 {
		builder.WriteString("\nChanges that make the release:\n")

		for _, item := range firstN(verdict.ReleaseNotes, maxPrintedItems) {
			builder.WriteString("  [" + string(item.DecisiveKind) + "] " + item.Text + "\n")
		}
	}

	if len(verdict.InternalChangelog) > 0 {
		builder.WriteString("\nChangelog entries that are not user-facing (review the release notes):\n")

		for _, item := range firstN(verdict.InternalChangelog, maxPrintedItems) {
			builder.WriteString("  [" + item.Section + "] " + item.Text + "\n")
		}
	}

	if verdict.NeedsReview {
		builder.WriteString("\nNeeds review:\n")

		for _, reason := range verdict.ReviewReasons {
			builder.WriteString("  - " + reason + "\n")
		}
	}

	if len(verdict.Notes) > 0 {
		builder.WriteString("\nNotes:\n")

		for _, note := range verdict.Notes {
			builder.WriteString("  - " + note + "\n")
		}
	}

	aggregate := verdict.Aggregate
	fmt.Fprintf(
		&builder,
		"\nChange set as a whole (probabilities): breaking %.2f, new capability %.2f, defect fix %.2f, user-visible %.2f, dependency update %.2f, unfinished %.2f\n",
		aggregate.Breaks,
		aggregate.Capability,
		aggregate.Defect,
		aggregate.UserVisible,
		aggregate.Dependency,
		aggregate.Unfinished,
	)

	if verdict.Model != "" {
		fmt.Fprintf(&builder, "Model %s, %d input tokens\n", verdict.Model, verdict.InputTokens)
	}

	if result.IssueURL != "" {
		builder.WriteString("Issue: " + result.IssueURL + "\n")
	}

	return builder.String()
}

func commitLine(facts Facts) string {
	line := fmt.Sprintf("%d commits, %d informative", facts.TotalCommits, facts.InformativeCommits)
	if facts.NoiseCommits > 0 {
		line += fmt.Sprintf(", %d auto-commit noise", facts.NoiseCommits)
	}

	if facts.TruncatedChanges {
		line += fmt.Sprintf(", the %d most recent listed", facts.ListedChanges)
	}

	return line
}

func offlineReason(result Result) string {
	switch {
	case len(result.State.Changes) == 0 && len(result.State.ChangelogEntries) == 0:
		return "nothing changed since " + result.Verdict.CurrentVersion + ", no release needed"
	default:
		return "ran offline; drop --offline and set TYPESAFE_API_KEY to judge the changes"
	}
}

func verdictLine(verdict releasecheck.Verdict) string {
	line := strings.ToUpper(string(verdict.Bump))
	if verdict.RecommendedVersion != "" {
		line += " -> " + verdict.RecommendedVersion
	}

	if verdict.NeedsReview {
		line += " (needs review)"
	}

	return line
}

func firstN[T any](items []T, max int) []T {
	if len(items) <= max {
		return items
	}

	return items[:max]
}
