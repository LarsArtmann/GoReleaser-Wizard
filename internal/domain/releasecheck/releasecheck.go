// Package releasecheck decides whether a Go project is due for a release and
// which semantic-version bump its unreleased changes call for.
//
// The work is split the way a System One model works best: the model judges
// one change at a time, and code decides what those judgments mean. Everything
// the model reads (State), every question asked of it (Questions) and the
// truth table that turns answers into a Verdict live in this package, so the
// wording people audit sits next to the policy that consumes it.
package releasecheck

import (
	"encoding/json/v2"
	"errors"
	"fmt"
)

// ChangeKind is what a single change means for the people who use a project.
// The values are the option names sent to the model: they describe the
// content, which is what the model needs, and code maps them onto version
// bumps.
type ChangeKind string

const (
	// KindInternal covers refactoring, documentation, tests, build and CI
	// changes that leave what the project does for its users the same.
	KindInternal ChangeKind = "internal_only"
	// KindDependency covers dependency versions, the required Go version and
	// build or packaging metadata.
	KindDependency ChangeKind = "dependency_or_toolchain_update"
	// KindFix covers behaviour that was wrong and now works as intended.
	KindFix ChangeKind = "defect_fix"
	// KindCapability covers something users can do that they could not do
	// before.
	KindCapability ChangeKind = "new_capability"
	// KindBreaking covers something that worked before and stops working, or
	// gives a different result, unless the user changes code, config or
	// commands.
	KindBreaking ChangeKind = "breaking_change"
)

// Bump is the semantic-version increment a set of changes calls for.
type Bump string

const (
	BumpNone  Bump = "none"
	BumpPatch Bump = "patch"
	BumpMinor Bump = "minor"
	BumpMajor Bump = "major"
)

var kindRank = map[ChangeKind]int{
	KindInternal:   0,
	KindDependency: 1,
	KindFix:        1,
	KindCapability: 2,
	KindBreaking:   3,
}

var bumpRank = map[Bump]int{
	BumpNone:  0,
	BumpPatch: 1,
	BumpMinor: 2,
	BumpMajor: 3,
}

// Rank orders kinds by how much they demand of a release. Kinds with the same
// rank lead to the same bump.
func (k ChangeKind) Rank() int {
	return kindRank[k]
}

// IsValid reports whether the kind is one of the five known option names.
func (k ChangeKind) IsValid() bool {
	_, ok := kindRank[k]

	return ok
}

// Rank orders bumps from none to major.
func (b Bump) Rank() int {
	return bumpRank[b]
}

// BumpFor maps one change kind onto the version bump it requires. A project
// that has not reached 1.0 expresses breaking changes as a minor bump, which
// SemVer permits for 0.x.
func BumpFor(kind ChangeKind, preRelease bool) Bump {
	switch kind {
	case KindBreaking:
		if preRelease {
			return BumpMinor
		}

		return BumpMajor
	case KindCapability:
		return BumpMinor
	case KindFix, KindDependency:
		return BumpPatch
	default:
		return BumpNone
	}
}

// Change is one commit since the last release, reduced to what a maintainer
// would read in a log to judge it.
type Change struct {
	ID      string   `json:"id"`
	Date    string   `json:"date,omitempty"`
	Subject string   `json:"subject"`
	Areas   []string `json:"areas,omitempty"`
	Size    string   `json:"size,omitempty"`
}

// ChangelogEntry is one top-level bullet of the unreleased changelog section.
type ChangelogEntry struct {
	ID      string `json:"id"`
	Section string `json:"section"`
	Text    string `json:"text"`
}

// State is everything the model reads. It is built by code from git and the
// changelog and holds only what a person would look at to judge a release:
// what the project is, which version is current, and what changed since.
type State struct {
	Project          string           `json:"project"`
	Description      string           `json:"description,omitempty"`
	CurrentVersion   string           `json:"current_version"`
	ChangesNote      string           `json:"changes_note,omitempty"`
	Changes          []Change         `json:"changes"`
	ChangelogEntries []ChangelogEntry `json:"changelog_entries,omitempty"`
}

// Question is one typed question asked about a State.
type Question struct {
	Type         string `json:"type"`
	Instructions string `json:"instructions"`
	Criteria     any    `json:"criteria,omitempty"`
}

// Answer is the model's answer to one Question.
type Answer struct {
	Type          string             `json:"type"`
	Choice        string             `json:"choice,omitempty"`
	Confidence    float64            `json:"confidence,omitempty"`
	Probabilities map[string]float64 `json:"probabilities,omitempty"`
	Noul          float64            `json:"noul"`
}

// MarshalState renders a State as the JSON object sent to the model.
func MarshalState(state State) ([]byte, error) {
	raw, err := json.Marshal(state)
	if err != nil {
		return nil, fmt.Errorf("marshal release-check state: %w", err)
	}

	return raw, nil
}

// Errors surfaced by Decide. A missing or unknown answer is a failure of the
// judgment, never a reading of the change.
var (
	ErrMissingAnswer     = errors.New("missing answer")
	ErrUnknownChangeKind = errors.New("unknown change kind")
)
