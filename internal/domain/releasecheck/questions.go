package releasecheck

import (
	"strings"
	"unicode/utf8"
)

// Question name prefixes. Answers come back keyed by name, so each judgment
// finds its answer through the prefix and the change or entry ID.
const (
	changeKindPrefix         = "change_kind_"
	changeKindReversedPrefix = "change_kind_reversed_"
	entryKindPrefix          = "entry_kind_"

	aggregateBreaks      = "aggregate_breaks"
	aggregateCapability  = "aggregate_capability"
	aggregateDefect      = "aggregate_defect"
	aggregateUserVisible = "aggregate_user_visible"
	aggregateDependency  = "aggregate_dependency"
	unfinishedMigration  = "unfinished_migration"
	unfinishedPartial    = "unfinished_partial"
)

const (
	questionTypeChoice = "choice"
	questionTypeNoul   = "noul"

	maxSubjectLength = 240
	maxEntryLength   = 320

	breaksTrue  = "A function, option, flag, file format or default behaviour changed so that existing code, scripts or setups stop working or give a different result"
	breaksFalse = "Everything that worked in the previous release still works the same way"
)

// kindCriteria describes the five change kinds in the order that reads from
// the most to the least consequential. Field order is the order the options
// reach the model.
type kindCriteria struct {
	BreakingChange   string `json:"breaking_change"`
	NewCapability    string `json:"new_capability"`
	DefectFix        string `json:"defect_fix"`
	DependencyUpdate string `json:"dependency_or_toolchain_update"`
	InternalOnly     string `json:"internal_only"`
}

// reversedKindCriteria carries the same five options in the opposite order.
// Asking every change twice, once in each order, shows when the answer depends
// on the position of an option rather than on the change.
type reversedKindCriteria struct {
	InternalOnly     string `json:"internal_only"`
	DependencyUpdate string `json:"dependency_or_toolchain_update"`
	DefectFix        string `json:"defect_fix"`
	NewCapability    string `json:"new_capability"`
	BreakingChange   string `json:"breaking_change"`
}

const (
	describeBreaking   = "Something that worked before now stops working or gives a different result unless the user changes their code, config or commands"
	describeCapability = "Users can do something they could not do before"
	describeFix        = "Behaviour of the project that was wrong or broken now works as intended"
	describeDependency = "Only dependency versions, the required Go version, or build and packaging metadata changed; the project's own code behaves the same"
	describeInternal   = "Refactoring, documentation, tests, build or CI changes that leave what the project does for its users the same"
)

type noulCriteria struct {
	True  string `json:"true"`
	False string `json:"false"`
}

// truncate shortens text to max runes and marks the cut with an ellipsis.
func truncate(text string, max int) string {
	if utf8.RuneCountInString(text) <= max {
		return text
	}

	runes := []rune(text)

	return strings.TrimSpace(string(runes[:max])) + "…"
}

func changeLead(change Change) string {
	subject := truncate(strings.TrimSpace(change.Subject), maxSubjectLength)
	if len(change.Areas) == 0 {
		return "Change: \"" + subject + "\"."
	}

	return "Change: \"" + subject + "\" (files in: " + strings.Join(change.Areas, ", ") + ")."
}

// Questions builds every question asked about a state. The returned names are
// in send order, so the request payload is the same for the same state.
func Questions(state State) ([]string, map[string]Question) {
	names := make([]string, 0, 3*len(state.Changes)+len(state.ChangelogEntries)+7)
	questions := make(map[string]Question, cap(names))

	forward := kindCriteria{describeBreaking, describeCapability, describeFix, describeDependency, describeInternal}
	reversed := reversedKindCriteria{
		describeInternal,
		describeDependency,
		describeFix,
		describeCapability,
		describeBreaking,
	}

	for _, change := range state.Changes {
		lead := changeLead(change)
		names = append(names, changeKindPrefix+change.ID)
		questions[changeKindPrefix+change.ID] = Question{
			Type:         questionTypeChoice,
			Instructions: lead + " What kind of change is this for the users of " + state.Project + "?",
			Criteria:     forward,
		}
		names = append(names, changeKindReversedPrefix+change.ID)
		questions[changeKindReversedPrefix+change.ID] = Question{
			Type:         questionTypeChoice,
			Instructions: lead + " What kind of change is this for the users of " + state.Project + "?",
			Criteria:     reversed,
		}
	}

	for _, entry := range state.ChangelogEntries {
		name := entryKindPrefix + entry.ID
		names = append(names, name)
		questions[name] = Question{
			Type: questionTypeChoice,
			Instructions: "Changelog entry under \"" + entry.Section + "\": \"" + truncate(
				strings.TrimSpace(entry.Text),
				maxEntryLength,
			) +
				"\". What kind of change does this entry describe for the users of " + state.Project + "?",
			Criteria: forward,
		}
	}

	list := listReference(state)
	add := func(name, instructions string, criteria *noulCriteria) {
		question := Question{Type: questionTypeNoul, Instructions: instructions}
		if criteria != nil {
			question.Criteria = *criteria
		}

		names = append(names, name)
		questions[name] = question
	}
	add(
		aggregateBreaks,
		"Do the changes listed in "+list+" break something that worked in the previous release of "+state.Project+"?",
		&noulCriteria{True: breaksTrue, False: breaksFalse},
	)
	add(
		aggregateCapability,
		"Do the changes listed in "+list+" let users of "+state.Project+" do something they could not do before?",
		nil,
	)
	add(
		aggregateDefect,
		"Do the changes listed in "+list+" fix behaviour of "+state.Project+" that was wrong or broken?",
		nil,
	)
	add(
		aggregateUserVisible,
		"Do the changes listed in "+list+" alter what "+state.Project+" does for its users?",
		&noulCriteria{
			True:  "A user of the project would notice a difference in behaviour, output or options",
			False: "Only internal work such as refactoring without behaviour change, documentation, tests, build or CI configuration",
		},
	)
	add(
		aggregateDependency,
		"Do the changes listed in "+list+" update dependency versions or the required Go version of "+state.Project+"?",
		nil,
	)
	add(
		unfinishedMigration,
		"Do the changes listed in "+list+" leave "+state.Project+" half-way through a migration or rewrite?",
		&noulCriteria{
			True:  "A migration, rename or port is applied to some parts of the project but announced as still pending for others",
			False: "Every migration, rename or port mentioned in the changes is complete",
		},
	)
	add(
		unfinishedPartial,
		"Is a change listed in "+list+" described as a first step, a partial implementation or a placeholder?",
		&noulCriteria{
			True:  "The wording says the change is partial, temporary, experimental or waiting on a follow-up change",
			False: "Each listed change reads as a finished change",
		},
	)

	return names, questions
}

// listReference names the state fields that hold changes, in backticks, so a
// question points at the list the model should read.
func listReference(state State) string {
	switch {
	case len(state.ChangelogEntries) == 0:
		return "`changes`"
	case len(state.Changes) == 0:
		return "`changelog_entries`"
	default:
		return "`changes` and `changelog_entries`"
	}
}
