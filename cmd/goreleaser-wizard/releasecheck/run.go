package releasecheck

import (
	"context"
	"net/http"
	"time"

	"github.com/LarsArtmann/GoReleaser-Wizard/internal/domain"
	"github.com/LarsArtmann/GoReleaser-Wizard/internal/domain/releasecheck"
	"github.com/LarsArtmann/GoReleaser-Wizard/internal/typesafe"
)

// Options configure one release check.
type Options struct {
	// RepoDir is the repository root; "." by default.
	RepoDir string
	// Since is the last release tag; empty picks the newest one.
	Since string
	// MaxChanges and MaxEntries cap the two lists sent to the model.
	MaxChanges int
	MaxEntries int
	// Offline skips the API and reports only what code measures.
	Offline bool
	// Model, BaseURL, Timeout and HTTPClient override the client defaults.
	Model      string
	BaseURL    string
	Timeout    time.Duration
	HTTPClient *http.Client
	// APIKey is the TypeSafe key.
	APIKey string
	// Runner, ReadFile and Today exist for tests.
	Runner   GitRunner
	ReadFile func(path string) ([]byte, error)
	Today    time.Time
}

// Result is everything one check learned.
type Result struct {
	State   releasecheck.State   `json:"-"`
	Facts   Facts                `json:"facts"`
	Verdict releasecheck.Verdict `json:"verdict"`
	// Asked is true when the API answered; false when there was nothing to
	// judge or the check ran offline.
	Asked bool `json:"asked"`
	// IssueURL is the tracker issue the check opened, refreshed or closed;
	// empty when the check did not touch the tracker.
	IssueURL string `json:"issue_url,omitempty"`
	// Payload is the exact request sent, so the verdict can be reproduced.
	Payload []byte `json:"-"`
}

// Run collects the state of a repository and, unless there is nothing to
// judge or the check runs offline, asks the model to judge every change.
func Run(ctx context.Context, opts Options) (Result, error) {
	if opts.RepoDir == "" {
		opts.RepoDir = "."
	}

	state, facts, err := Collect(ctx, CollectOptions{
		RepoDir:    opts.RepoDir,
		Since:      opts.Since,
		MaxChanges: opts.MaxChanges,
		MaxEntries: opts.MaxEntries,
		Runner:     opts.Runner,
		ReadFile:   opts.ReadFile,
		Today:      opts.Today,
	})
	if err != nil {
		return Result{}, err
	}

	result := Result{State: state, Facts: facts}

	if len(state.Changes) == 0 && len(state.ChangelogEntries) == 0 {
		result.Verdict, err = releasecheck.Decide(state, emptyAnswers())

		return result, err
	}

	if opts.Offline {
		return result, nil
	}

	_, questions := releasecheck.Questions(state)

	wire := make(map[string]typesafe.Question, len(questions))
	for name, question := range questions {
		wire[name] = typesafe.Question{
			Type:         question.Type,
			Instructions: question.Instructions,
			Criteria:     question.Criteria,
		}
	}

	client := typesafe.New(opts.APIKey)
	if opts.Model != "" {
		client.Model = opts.Model
	}

	if opts.BaseURL != "" {
		client.BaseURL = opts.BaseURL
	}

	if opts.Timeout > 0 {
		client.HTTP.Timeout = opts.Timeout
	}

	if opts.HTTPClient != nil {
		client.HTTP = opts.HTTPClient
	}

	result.Payload, err = typesafe.MarshalRequest(client.Model, state, wire)
	if err != nil {
		return Result{}, domain.NewSystemError(
			domain.ErrConfigGeneration,
			"Cannot build the TypeSafe request",
			err.Error(),
			err,
		)
	}

	response, err := client.Ask[releasecheck.Answer](ctx, result.Payload)
	if err != nil {
		return Result{}, err
	}

	result.Verdict, err = releasecheck.Decide(state, response.Answers)
	if err != nil {
		return Result{}, domain.NewExternalServiceError(
			domain.ErrTypeSafeAPIError, "TypeSafe answers do not match the questions", err.Error(),
		).WithCause(err)
	}

	result.Verdict.Model = response.Model
	result.Verdict.InputTokens = response.Usage.InputTokens
	result.Asked = true

	return result, nil
}

// emptyAnswers reads every aggregate probability as zero, which is what an
// empty change set means.
func emptyAnswers() map[string]releasecheck.Answer {
	return map[string]releasecheck.Answer{}
}
