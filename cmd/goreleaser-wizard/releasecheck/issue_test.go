package releasecheck

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/LarsArtmann/GoReleaser-Wizard/internal/domain"
	"github.com/LarsArtmann/GoReleaser-Wizard/internal/domain/releasecheck"
)

// fakeForgejo records requests and answers them from a small in-memory issue
// list, the way the real tracker does for search, create and edit.
type fakeForgejo struct {
	mu       sync.Mutex
	requests []string
	issues   []issueWithBody
	next     int
	status   int
}

func (f *fakeForgejo) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.requests = append(f.requests, request.Method+" "+request.URL.RequestURI())

	if request.Header.Get("Authorization") != "token secret" {
		writer.WriteHeader(http.StatusUnauthorized)

		return
	}

	if f.status != 0 {
		writer.WriteHeader(f.status)
		_, _ = writer.Write([]byte(`<html>nope</html>`))

		return
	}

	writer.Header().Set("Content-Type", "application/json")

	switch request.Method {
	case http.MethodGet:
		query := request.URL.Query().Get("q")
		found := []issueWithBody{}
		for _, issue := range f.issues {
			if issue.State == "open" && strings.Contains(issue.Title, query) {
				found = append(found, issue)
			}
		}

		writeJSON(writer, found)
	case http.MethodPost:
		var payload map[string]string
		_ = json.NewDecoder(request.Body).Decode(&payload)

		f.next++
		issue := issueWithBody{
			ForgejoIssue: ForgejoIssue{Index: f.next, Title: payload["title"], State: "open"},
			Body:         payload["body"],
		}
		f.issues = append(f.issues, issue)
		writeJSON(writer, issue)
	case http.MethodPatch:
		var payload map[string]string
		_ = json.NewDecoder(request.Body).Decode(&payload)

		for index, issue := range f.issues {
			if "/api/v1/repos/lars/demo/issues/"+itoa(issue.Index) == request.URL.Path {
				if payload["body"] != "" {
					f.issues[index].Body = payload["body"]
				}

				if payload["state"] != "" {
					f.issues[index].State = payload["state"]
				}
			}
		}

		writer.WriteHeader(http.StatusNoContent)
	}
}

func itoa(value int) string {
	return strconv.Itoa(value)
}

func dueResult(bump releasecheck.Bump) Result {
	return Result{
		State: releasecheck.State{Project: "demo"},
		Verdict: releasecheck.Verdict{
			CurrentVersion: "v1.0.0", Bump: bump, RecommendedVersion: "v1.1.0",
		},
	}
}

func TestEnsureIssueOpensRefreshesAndCloses(t *testing.T) {
	t.Parallel()

	tracker := &fakeForgejo{}
	server := httptest.NewServer(tracker)
	defer server.Close()

	config := ForgejoIssueConfig{BaseURL: server.URL, Repository: "lars/demo", Token: "secret"}
	ctx := context.Background()

	created, err := EnsureIssue(ctx, server.Client(), config, dueResult(releasecheck.BumpMinor), "body v1")
	if err != nil {
		t.Fatalf("open: %v", err)
	}

	if !created.Created || created.URL != server.URL+"/lars/demo/issues/1" {
		t.Errorf("first update = %+v", created)
	}

	again, err := EnsureIssue(ctx, server.Client(), config, dueResult(releasecheck.BumpMinor), "body v2")
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}

	if again.Created || again.URL != created.URL {
		t.Errorf("second update must refresh the same issue: %+v", again)
	}

	if tracker.issues[0].Body == "body v1" || !strings.Contains(tracker.issues[0].Body, "body v2") {
		t.Errorf("issue body was not refreshed: %q", tracker.issues[0].Body)
	}

	same, err := EnsureIssue(ctx, server.Client(), config, dueResult(releasecheck.BumpMinor), "body v2")
	if err != nil || same.URL != created.URL {
		t.Errorf("unchanged verdict should be a no-op: %+v %v", same, err)
	}

	before := len(tracker.requests)
	closed, err := EnsureIssue(ctx, server.Client(), config, dueResult(releasecheck.BumpNone), "")
	if err != nil {
		t.Fatalf("close: %v", err)
	}

	if !closed.Closed || tracker.issues[0].State != "closed" {
		t.Errorf("a due-nothing verdict must close the issue: %+v state=%s", closed, tracker.issues[0].State)
	}

	if len(tracker.requests) != before+2 {
		t.Errorf("closing should be one search and one patch, got %v", tracker.requests[before:])
	}
}

func TestEnsureIssueWithNothingDueAndNoIssueDoesNothing(t *testing.T) {
	t.Parallel()

	tracker := &fakeForgejo{}
	server := httptest.NewServer(tracker)
	defer server.Close()

	update, err := EnsureIssue(
		context.Background(), server.Client(),
		ForgejoIssueConfig{BaseURL: server.URL, Repository: "lars/demo", Token: "secret"},
		dueResult(releasecheck.BumpNone), "",
	)
	if err != nil || update != (IssueUpdate{}) {
		t.Errorf("update = %+v, err = %v; want nothing", update, err)
	}

	if len(tracker.requests) != 1 {
		t.Errorf("requests = %v, want a single search", tracker.requests)
	}
}

func TestEnsureIssueSurfacesTrackerFailures(t *testing.T) {
	t.Parallel()

	tracker := &fakeForgejo{status: http.StatusForbidden}
	server := httptest.NewServer(tracker)
	defer server.Close()

	_, err := EnsureIssue(
		context.Background(), server.Client(),
		ForgejoIssueConfig{BaseURL: server.URL, Repository: "lars/demo", Token: "secret"},
		dueResult(releasecheck.BumpMinor), "",
	)

	var domainErr *domain.DomainError
	if !errors.As(err, &domainErr) || domainErr.Code != domain.ErrForgejoAPIError {
		t.Fatalf("error = %v, want a Forgejo domain error", err)
	}

	if !strings.Contains(domainErr.Details, "403") || strings.Contains(domainErr.Details, "\n") ||
		!strings.Contains(domainErr.Details, "nope") {
		t.Errorf("error should name the status and the answer on one line: %+v", domainErr)
	}
}

func TestIssueBodyLeadsWithTheRecommendation(t *testing.T) {
	t.Parallel()

	tracker := &fakeForgejo{}
	server := httptest.NewServer(tracker)
	defer server.Close()

	result := dueResult(releasecheck.BumpMinor)
	result.Verdict.NeedsReview = true

	if _, err := EnsureIssue(
		context.Background(), server.Client(),
		ForgejoIssueConfig{BaseURL: server.URL, Repository: "lars/demo", Token: "secret"},
		result, "report",
	); err != nil {
		t.Fatal(err)
	}

	body := tracker.issues[0].Body
	for _, want := range []string{"**demo v1.1.0** is ready (minor)", "confirm the bump", "report"} {
		if !strings.Contains(body, want) {
			t.Errorf("body misses %q: %q", want, body)
		}
	}
}

func TestResolveForgejoIssueConfig(t *testing.T) {
	t.Parallel()

	env := map[string]string{"GITHUB_SERVER_URL": "https://forgejo.example/", "GITHUB_REPOSITORY": "lars/demo"}
	getenv := func(name string) string { return env[name] }

	config, err := ResolveForgejoIssueConfig("", "", "", getenv)
	if err == nil || !errors.Is(err, ErrIssueTrackerConfig) || !strings.Contains(err.Error(), "GITHUB_TOKEN") {
		t.Errorf("missing token: err = %v", err)
	}

	config, err = ResolveForgejoIssueConfig("", "", "tok", getenv)
	if err != nil || config.BaseURL != "https://forgejo.example" || config.Repository != "lars/demo" {
		t.Errorf("config = %+v err = %v", config, err)
	}

	_, err = ResolveForgejoIssueConfig("https://x", "demo", "tok", getenv)
	if err == nil || !strings.Contains(err.Error(), "owner/name") {
		t.Errorf("a repository without an owner should fail: %v", err)
	}
}

func writeJSON(writer http.ResponseWriter, value any) {
	if err := json.NewEncoder(writer).Encode(value); err != nil {
		http.Error(writer, err.Error(), http.StatusInternalServerError)
	}
}
