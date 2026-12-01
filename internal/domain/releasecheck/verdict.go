package releasecheck

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// Thresholds for reading a judgment. Above yesThreshold a Noul reads as
// true, below noThreshold as false; in between the state does not settle the
// question and the verdict says so instead of guessing. A choice below
// confidentThreshold that decides the bump sends the verdict to review.
const (
	yesThreshold       = 0.7
	noThreshold        = 0.3
	confidentThreshold = 0.5
)

// Source values say where an item under judgment came from.
const (
	SourceCommit    = "commit"
	SourceChangelog = "changelog"
)

// ItemJudgment is the model's judgment about one commit or one changelog entry.
type ItemJudgment struct {
	ID            string             `json:"id"`
	Text          string             `json:"text"`
	Source        string             `json:"source"`
	Section       string             `json:"section,omitempty"`
	Kind          ChangeKind         `json:"kind"`
	ReversedKind  ChangeKind         `json:"reversed_kind,omitempty"`
	DecisiveKind  ChangeKind         `json:"decisive_kind"`
	Agrees        bool               `json:"agrees"`
	Confidence    float64            `json:"confidence"`
	Probabilities map[string]float64 `json:"probabilities,omitempty"`
}

// AggregateJudgment holds the probabilities of the questions asked about the
// whole change set.
type AggregateJudgment struct {
	Breaks      float64 `json:"breaks"`
	Capability  float64 `json:"capability"`
	Defect      float64 `json:"defect"`
	UserVisible float64 `json:"user_visible"`
	Dependency  float64 `json:"dependency"`
	Unfinished  float64 `json:"unfinished"`
}

// Verdict is the release decision for one state.
type Verdict struct {
	Project            string             `json:"project"`
	CurrentVersion     string             `json:"current_version"`
	Bump               Bump               `json:"bump"`
	RecommendedVersion string             `json:"recommended_version,omitempty"`
	HighestKind        ChangeKind         `json:"highest_kind"`
	Summary            string             `json:"summary"`
	Counts             map[ChangeKind]int `json:"counts"`
	Items              []ItemJudgment     `json:"items"`
	ReleaseNotes       []ItemJudgment     `json:"release_notes"`
	InternalChangelog  []ItemJudgment     `json:"internal_changelog_entries"`
	Disputed           []ItemJudgment     `json:"disputed"`
	Aggregate          AggregateJudgment  `json:"aggregate"`
	AggregateBump      Bump               `json:"aggregate_bump"`
	NeedsReview        bool               `json:"needs_review"`
	ReviewReasons      []string           `json:"review_reasons"`
	Notes              []string           `json:"notes"`
	Model              string             `json:"model,omitempty"`
	InputTokens        int                `json:"input_tokens"`
}

// Decide turns the model's answers about a state into a release verdict.
//
// The truth table: every change and changelog entry gets the kind the model
// chose for it; the highest kind among them sets the bump (breaking over
// capability over fix or dependency over internal). A change the two option
// orders judge differently counts as the higher of the two kinds and is
// flagged. The aggregate questions never lower a verdict, they only raise it
// to "needs review" when the change set reads as a whole as something bigger
// than any single change, or as unfinished work.
//
// A missing or unknown answer is an error: a failed judgment must surface as
// a failure, never read as "internal".
func Decide(state State, answers map[string]Answer) (Verdict, error) {
	current := Version{}

	if state.CurrentVersion != "" {
		parsed, err := ParseVersion(state.CurrentVersion)
		if err != nil {
			return Verdict{}, err
		}

		current = parsed
	}

	verdict := Verdict{
		Project:        state.Project,
		CurrentVersion: current.String(),
		Bump:           BumpNone,
		HighestKind:    KindInternal,
		Counts:         map[ChangeKind]int{},
	}

	for _, change := range state.Changes {
		judgment, decisive, err := judgeChange(change, answers)
		if err != nil {
			return Verdict{}, err
		}

		verdict.absorb(judgment, decisive)
	}

	for _, entry := range state.ChangelogEntries {
		judgment, decisive, err := judgeEntry(entry, answers)
		if err != nil {
			return Verdict{}, err
		}

		verdict.absorb(judgment, decisive)
	}

	sortReleaseNotes(verdict.ReleaseNotes)

	verdict.Aggregate = readAggregate(answers)
	verdict.AggregateBump = BumpFor(verdict.Aggregate.highestKind(), current.IsPreRelease())

	verdict.Bump = BumpFor(verdict.HighestKind, current.IsPreRelease())
	if verdict.Bump != BumpNone {
		verdict.RecommendedVersion = current.Next(verdict.Bump).String()
	}

	verdict.ReviewReasons = reviewReasons(verdict)
	verdict.NeedsReview = len(verdict.ReviewReasons) > 0
	verdict.Notes = notes(verdict)
	verdict.Summary = summarize(verdict)

	return verdict, nil
}

func judgeChange(change Change, answers map[string]Answer) (ItemJudgment, ChangeKind, error) {
	forward, ok := answers[changeKindPrefix+change.ID]
	if !ok {
		return ItemJudgment{}, KindInternal, fmt.Errorf("change %s: %w", change.ID, ErrMissingAnswer)
	}

	kind := ChangeKind(forward.Choice)
	if !kind.IsValid() {
		return ItemJudgment{}, KindInternal, fmt.Errorf(
			"change %s: %q: %w",
			change.ID,
			forward.Choice,
			ErrUnknownChangeKind,
		)
	}

	judgment := ItemJudgment{
		ID:            change.ID,
		Text:          change.Subject,
		Source:        SourceCommit,
		Kind:          kind,
		DecisiveKind:  kind,
		Agrees:        true,
		Confidence:    forward.Confidence,
		Probabilities: forward.Probabilities,
	}
	decisive := kind

	if reversed, ok := answers[changeKindReversedPrefix+change.ID]; ok {
		reversedKind := ChangeKind(reversed.Choice)
		if !reversedKind.IsValid() {
			return ItemJudgment{}, KindInternal, fmt.Errorf(
				"change %s: %q: %w",
				change.ID,
				reversed.Choice,
				ErrUnknownChangeKind,
			)
		}

		judgment.ReversedKind = reversedKind
		judgment.DecisiveKind = decisive

		judgment.Agrees = reversedKind == kind
		if reversedKind.Rank() > decisive.Rank() {
			decisive = reversedKind
		}
	}

	return judgment, decisive, nil
}

func judgeEntry(entry ChangelogEntry, answers map[string]Answer) (ItemJudgment, ChangeKind, error) {
	answer, ok := answers[entryKindPrefix+entry.ID]
	if !ok {
		return ItemJudgment{}, KindInternal, fmt.Errorf("changelog entry %s: %w", entry.ID, ErrMissingAnswer)
	}

	kind := ChangeKind(answer.Choice)
	if !kind.IsValid() {
		return ItemJudgment{}, KindInternal, fmt.Errorf(
			"changelog entry %s: %q: %w",
			entry.ID,
			answer.Choice,
			ErrUnknownChangeKind,
		)
	}

	return ItemJudgment{
		ID:            entry.ID,
		Text:          entry.Text,
		Source:        SourceChangelog,
		Section:       entry.Section,
		Kind:          kind,
		DecisiveKind:  kind,
		Agrees:        true,
		Confidence:    answer.Confidence,
		Probabilities: answer.Probabilities,
	}, kind, nil
}

// sortReleaseNotes orders the user-facing changes from the most to the least
// consequential and keeps the input order among equals, so a breaking change
// always leads the release notes.
func sortReleaseNotes(notes []ItemJudgment) {
	sort.SliceStable(notes, func(i, j int) bool {
		return notes[i].DecisiveKind.Rank() > notes[j].DecisiveKind.Rank()
	})
}

// absorb folds one judgment into the verdict. Decisive is the kind that
// counts: the chosen kind, or the higher of the two when the orders disagree.
func (v *Verdict) absorb(judgment ItemJudgment, decisive ChangeKind) {
	v.Items = append(v.Items, judgment)

	v.Counts[decisive]++
	if decisive.Rank() > v.HighestKind.Rank() {
		v.HighestKind = decisive
	}

	if decisive.Rank() > 0 {
		// DecisiveKind is the kind the verdict counts: the chosen one, or the
		// higher of the two when the option orders disagree.
		judgment.DecisiveKind = decisive
		v.ReleaseNotes = append(v.ReleaseNotes, judgment)
	}

	if judgment.Source == SourceChangelog && decisive == KindInternal {
		v.InternalChangelog = append(v.InternalChangelog, judgment)
	}

	if !judgment.Agrees {
		v.Disputed = append(v.Disputed, judgment)
	}
}

func noul(answers map[string]Answer, name string) float64 {
	return answers[name].Noul
}

func readAggregate(answers map[string]Answer) AggregateJudgment {
	return AggregateJudgment{
		Breaks:      noul(answers, aggregateBreaks),
		Capability:  noul(answers, aggregateCapability),
		Defect:      noul(answers, aggregateDefect),
		UserVisible: noul(answers, aggregateUserVisible),
		Dependency:  noul(answers, aggregateDependency),
		Unfinished:  math.Max(noul(answers, unfinishedMigration), noul(answers, unfinishedPartial)),
	}
}

// highestKind reads the aggregate probabilities as one change kind, using the
// same precedence as single changes.
func (a AggregateJudgment) highestKind() ChangeKind {
	switch {
	case a.Breaks > yesThreshold:
		return KindBreaking
	case a.Capability > yesThreshold:
		return KindCapability
	case a.Defect > yesThreshold || a.UserVisible > yesThreshold:
		return KindFix
	case a.Dependency > yesThreshold:
		return KindDependency
	default:
		return KindInternal
	}
}

// unsettled reports whether a probability sits in the band where the state
// does not settle the question.
func unsettled(probability float64) bool {
	return probability > noThreshold && probability <= yesThreshold
}

func reviewReasons(v Verdict) []string {
	var reasons []string

	for _, disputed := range v.Disputed {
		if disputed.DecisiveKind == v.HighestKind && v.HighestKind != KindInternal {
			reasons = append(reasons, fmt.Sprintf(
				"the two option orders disagree on %q (%s vs %s) and it decides the bump",
				truncate(disputed.Text, 80), disputed.Kind, disputed.ReversedKind))
		}
	}

	if decisive, confident := v.restsOnConfidentJudgment(); !confident && decisive.Confidence >= 0 {
		reasons = append(reasons, fmt.Sprintf(
			"the %s release rests only on weak judgments (best confidence %.2f), starting with %q",
			v.HighestKind, decisive.Confidence, truncate(decisive.Text, 80)))
	}

	if v.AggregateBump.Rank() > v.Bump.Rank() {
		reasons = append(reasons, fmt.Sprintf(
			"read as a whole the changes suggest a %s release while no single change does", v.AggregateBump))
	}

	if v.Aggregate.Unfinished > yesThreshold {
		reasons = append(reasons, fmt.Sprintf(
			"the changes read as unfinished work (probability %.2f)", v.Aggregate.Unfinished))
	}

	return reasons
}

// restsOnConfidentJudgment reports the item that sets the bump and whether
// any item of that kind was judged with confidence. A bump that rests only on
// weak judgments is a guess and goes to review; one confident item carries it.
// With no item of that kind (nothing user-facing) the confidence reads -1 and
// the caller skips the rule.
func (v Verdict) restsOnConfidentJudgment() (decisive ItemJudgment, confident bool) {
	best := ItemJudgment{Confidence: -1}

	for _, item := range v.Items {
		if item.DecisiveKind != v.HighestKind || v.HighestKind == KindInternal || !item.Agrees {
			continue
		}

		if item.Confidence >= confidentThreshold {
			confident = true
		}

		if item.Confidence > best.Confidence {
			best = item
		}
	}

	return best, confident
}

// notes lists aggregate probabilities that sit in the unsettled band for a
// kind above the verdict. They are worth a look but do not block a release.
func notes(v Verdict) []string {
	var notes []string

	for _, aspect := range []struct {
		name        string
		kind        ChangeKind
		probability float64
	}{
		{"breaking change", KindBreaking, v.Aggregate.Breaks},
		{"new capability", KindCapability, v.Aggregate.Capability},
		{"defect fix", KindFix, v.Aggregate.Defect},
		{"dependency update", KindDependency, v.Aggregate.Dependency},
	} {
		if aspect.kind.Rank() > v.HighestKind.Rank() && unsettled(aspect.probability) {
			notes = append(notes, fmt.Sprintf(
				"the change set might contain a %s (probability %.2f, below the %.1f threshold)",
				aspect.name, aspect.probability, yesThreshold))
		}
	}

	return notes
}

func summarize(v Verdict) string {
	affecting := v.Counts[KindBreaking] + v.Counts[KindCapability] + v.Counts[KindFix] + v.Counts[KindDependency]
	total := affecting + v.Counts[KindInternal]

	if v.Bump == BumpNone {
		if total == 0 {
			return "nothing changed since " + v.CurrentVersion
		}

		return fmt.Sprintf("none of the %d changes affect users, no release needed", total)
	}

	return fmt.Sprintf(
		"%d of %d changes affect users: %d breaking, %d new capabilities, %d fixes, %d dependency updates",
		affecting,
		total,
		v.Counts[KindBreaking],
		v.Counts[KindCapability],
		v.Counts[KindFix],
		v.Counts[KindDependency],
	)
}

// String renders the verdict as one line for logs and issue titles.
func (v Verdict) String() string {
	line := v.Project + " " + v.CurrentVersion + ": " + string(v.Bump)
	if v.RecommendedVersion != "" {
		line += " -> " + v.RecommendedVersion
	}

	if v.NeedsReview {
		line += " (needs review: " + strings.Join(v.ReviewReasons, "; ") + ")"
	}

	return line
}
