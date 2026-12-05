package releasecheck

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/LarsArtmann/GoReleaser-Wizard/internal/domain"
	"github.com/LarsArtmann/GoReleaser-Wizard/internal/domain/releasecheck"
)

// ForgejoIssueConfig names where the tracker is and how to authenticate. In
// Forgejo Actions every value comes from the runner's own variables
// (GITHUB_SERVER_URL, GITHUB_REPOSITORY, GITHUB_TOKEN); ResolveForgejoIssue
// Config reads them so a workflow needs no extra configuration.
type ForgejoIssueConfig struct {
	// BaseURL is the Forgejo root, for example https://forgejo.home.lan.
	BaseURL string
	// Repository is "owner/name".
	Repository string
	// Token authenticates the call.
	Token string
}

// ErrIssueTrackerConfig marks a tracker call that cannot be made: a missing
// URL, repository or token. It is a configuration problem, never a verdict.
var ErrIssueTrackerConfig = errors.New("issue tracker is not configured")

// ResolveForgejoIssueConfig builds the tracker configuration from explicit
// values first and the Forgejo Actions variables second.
func ResolveForgejoIssueConfig(baseURL, repository, token string, getenv func(string) string) (
	ForgejoIssueConfig,
	error,
) {
	if getenv == nil {
		getenv = func(string) string { return "" }
	}

	pick := func(explicit, name string) string {
		if explicit != "" {
			return explicit
		}

		return strings.TrimSpace(getenv(name))
	}

	config := ForgejoIssueConfig{
		BaseURL:    strings.TrimRight(pick(baseURL, "GITHUB_SERVER_URL"), "/"),
		Repository: pick(repository, "GITHUB_REPOSITORY"),
		Token:      pick(token, "GITHUB_TOKEN"),
	}

	switch {
	case config.BaseURL == "":
		return config, fmt.Errorf("%w: no Forgejo URL (set FORGEJO_URL or GITHUB_SERVER_URL)", ErrIssueTrackerConfig)
	case config.Repository == "" || !strings.Contains(config.Repository, "/"):
		return config, fmt.Errorf(
			"%w: repository %q is not owner/name (set FORGEJO_REPO or GITHUB_REPOSITORY)",
			ErrIssueTrackerConfig, config.Repository,
		)
	case config.Token == "":
		return config, fmt.Errorf("%w: no API token (set FORGEJO_TOKEN or GITHUB_TOKEN)", ErrIssueTrackerConfig)
	}

	return config, nil
}

// IssueTitle is the one title every readiness issue of a project carries, so
// the next check finds and updates it instead of opening a second one.
func IssueTitle(project string) string {
	return "Release readiness: " + project
}

// ForgejoIssue is the subset of the issue payload this package reads.
type ForgejoIssue struct {
	Index int    `json:"number"`
	Title string `json:"title"`
	State string `json:"state"`
}

// IssueUpdate is what EnsureIssue did on the tracker.
type IssueUpdate struct {
	// URL of the issue after the call.
	URL string `json:"url"`
	// Created is true when a new issue was opened, false when one was updated.
	Created bool `json:"created"`
	// Closed is true when a leftover issue was closed because no release is due.
	Closed bool `json:"closed"`
}

// EnsureIssue keeps exactly one readiness issue per project in step with the
// verdict: no release due closes an open one, a due release opens or refreshes
// it with the report. Nothing to do returns an empty IssueUpdate.
func EnsureIssue(
	ctx context.Context,
	client *http.Client,
	config ForgejoIssueConfig,
	result Result,
	body string,
) (IssueUpdate, error) {
	title := IssueTitle(result.State.Project)

	open, err := findOpenIssue(ctx, client, config, title)
	if err != nil {
		return IssueUpdate{}, err
	}

	if result.Verdict.Bump == releasecheck.BumpNone {
		if open == nil {
			return IssueUpdate{}, nil
		}

		if err := patchIssue(ctx, client, config, open.Index, map[string]string{
			"state": "closed",
			"body": "No release is due; the last check found nothing user-facing since " +
				result.Verdict.CurrentVersion + ".",
		}); err != nil {
			return IssueUpdate{}, err
		}

		return IssueUpdate{URL: issueURL(config, open.Index), Closed: true}, nil
	}

	headline := fmt.Sprintf(
		"**%s %s** is ready (%s).%s\n\n",
		result.State.Project, result.Verdict.RecommendedVersion, result.Verdict.Bump,
		reviewNotice(result),
	)
	document := headline + body

	if open == nil {
		created, err := postIssue(ctx, client, config, map[string]string{
			"title": title, "body": document,
		})
		if err != nil {
			return IssueUpdate{}, err
		}

		return IssueUpdate{URL: issueURL(config, created.Index), Created: true}, nil
	}

	if open.Body != document {
		if err := patchIssue(ctx, client, config, open.Index, map[string]string{"body": document}); err != nil {
			return IssueUpdate{}, err
		}
	}

	return IssueUpdate{URL: issueURL(config, open.Index)}, nil
}

// issueWithBody is the payload shape of a read and a create.
type issueWithBody struct {
	ForgejoIssue

	Body string `json:"body"`
}

func reviewNotice(result Result) string {
	if !result.Verdict.NeedsReview {
		return ""
	}

	return " The check wants a human to confirm the bump first."
}

func issueURL(config ForgejoIssueConfig, index int) string {
	return fmt.Sprintf("%s/%s/issues/%d", config.BaseURL, config.Repository, index)
}

func (config ForgejoIssueConfig) api(path string) string {
	return config.BaseURL + "/api/v1/repos/" + config.Repository + path
}

func findOpenIssue(
	ctx context.Context,
	client *http.Client,
	config ForgejoIssueConfig,
	title string,
) (*issueWithBody, error) {
	query := url.Values{"state": {"open"}, "type": {"issues"}, "q": {title}, "limit": {"50"}}

	var found []issueWithBody
	if err := callTracker(ctx, client, config, http.MethodGet, "/issues?"+query.Encode(), nil, &found); err != nil {
		return nil, err
	}

	for _, issue := range found {
		if strings.EqualFold(strings.TrimSpace(issue.Title), title) {
			return &issue, nil
		}
	}

	return nil, nil
}

func postIssue(
	ctx context.Context,
	client *http.Client,
	config ForgejoIssueConfig,
	payload map[string]string,
) (issueWithBody, error) {
	var created issueWithBody

	err := callTracker(ctx, client, config, http.MethodPost, "/issues", payload, &created)

	return created, err
}

func patchIssue(
	ctx context.Context,
	client *http.Client,
	config ForgejoIssueConfig,
	index int,
	payload map[string]string,
) error {
	return callTracker(ctx, client, config, http.MethodPatch, fmt.Sprintf("/issues/%d", index), payload, nil)
}

func callTracker(
	ctx context.Context,
	client *http.Client,
	config ForgejoIssueConfig,
	method, path string,
	payload map[string]string,
	out any,
) error {
	if client == nil {
		client = http.DefaultClient
	}

	var body []byte

	if payload != nil {
		raw, err := json.Marshal(payload, json.Deterministic(true))
		if err != nil {
			return fmt.Errorf("marshal issue payload: %w", err)
		}

		body = raw
	}

	request, err := http.NewRequestWithContext(ctx, method, config.api(path), bytes.NewReader(body))
	if err != nil {
		return domain.NewConfigError(domain.ErrInvalidConfig, "Cannot build the Forgejo request", err.Error())
	}

	request.Header.Set("Authorization", "token "+config.Token)
	request.Header.Set("Accept", "application/json")

	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}

	response, err := client.Do(request)
	if err != nil {
		return domain.NewExternalServiceError(
			domain.ErrForgejoAPIError, "Forgejo did not answer", path,
		).WithCause(err)
	}
	defer response.Body.Close()

	raw, err := io.ReadAll(response.Body)
	if err != nil {
		return domain.NewExternalServiceError(
			domain.ErrForgejoAPIError, "Cannot read the Forgejo answer", path,
		).WithCause(err)
	}

	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return domain.NewExternalServiceError(
			domain.ErrForgejoAPIError,
			"Forgejo refused the issue request",
			fmt.Sprintf("%s %s answered %d: %s", method, path, response.StatusCode, truncateLine(string(raw), 300)),
		).WithContext(method + " " + path)
	}

	if out == nil || len(raw) == 0 {
		return nil
	}

	if err := json.Unmarshal(raw, out); err != nil {
		return domain.NewExternalServiceError(
			domain.ErrForgejoAPIError, "Cannot read the Forgejo answer", err.Error(),
		).WithCause(err)
	}

	return nil
}

// truncateLine shortens an answer for an error message and keeps it on one
// line, because a tracker error page can be a whole HTML document.
func truncateLine(text string, max int) string {
	text = strings.Join(strings.Fields(text), " ")
	if len(text) <= max {
		return text
	}

	return text[:max] + "..."
}
