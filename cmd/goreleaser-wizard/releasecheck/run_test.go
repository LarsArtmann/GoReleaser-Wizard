package releasecheck

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/LarsArtmann/GoReleaser-Wizard/internal/domain"
	"github.com/LarsArtmann/GoReleaser-Wizard/internal/domain/releasecheck"
	"github.com/LarsArtmann/GoReleaser-Wizard/internal/typesafe"
)

type wireRequest struct {
	Model     string                       `json:"model"`
	State     releasecheck.State           `json:"state"`
	Questions map[string]typesafe.Question `json:"questions"`
}

func fixedClock() time.Time {
	return time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
}

func oneChangeRunner() *fakeRunner {
	return &fakeRunner{responses: map[string]string{
		"tag --merged HEAD --sort=-v:refname":                                 "v1.0.0\n",
		"rev-list --count v1.0.0..HEAD":                                       "2",
		"log -1 --format=%cs v1.0.0":                                          "2026-11-01",
		"log --no-merges --format=@@%h%x09%cs%x09%s --name-only v1.0.0..HEAD": "@@a1b2c3d\t2026-11-20\tdrop support for Go 1.24\n\tdoc.md\n",
	}}
}

func runOptions(server *httptest.Server) Options {
	return Options{
		RepoDir:    "/r",
		Runner:     oneChangeRunner(),
		ReadFile:   fakeFiles{}.Read,
		Today:      fixedClock(),
		APIKey:     "test-key",
		BaseURL:    server.URL,
		HTTPClient: server.Client(),
		Timeout:    5 * time.Second,
	}
}

func breakingAnswers(body []byte) ([]byte, error) {
	var request wireRequest
	if err := json.Unmarshal(body, &request); err != nil {
		return nil, err
	}

	answers := make(map[string]releasecheck.Answer, len(request.Questions))
	for name, question := range request.Questions {
		if question.Type == "choice" {
			answers[name] = releasecheck.Answer{Type: "choice", Choice: "breaking_change", Confidence: 0.95}

			continue
		}

		answers[name] = releasecheck.Answer{Type: "noul", Noul: 0.05}
	}

	raw, err := json.Marshal(typesafe.Response[releasecheck.Answer]{
		Model:   "jev-test",
		Answers: answers,
		Usage:   typesafe.Usage{InputTokens: 1234},
	})
	if err != nil {
		return nil, err
	}

	return raw, nil
}

func TestRunSendsStateAndQuestionsAndDecides(t *testing.T) {
	t.Parallel()

	var (
		gotBody   []byte
		gotKey    string
		gotMethod string
	)

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		gotMethod = request.Method
		gotKey = request.Header.Get("Authorization")

		var err error

		gotBody, err = io.ReadAll(request.Body)
		if err != nil {
			http.Error(writer, err.Error(), http.StatusBadRequest)

			return
		}

		raw, err := breakingAnswers(gotBody)
		if err != nil {
			http.Error(writer, err.Error(), http.StatusBadRequest)

			return
		}

		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write(raw)
	}))
	defer server.Close()

	result, err := Run(context.Background(), runOptions(server))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if gotMethod != http.MethodPost || gotKey != "Bearer test-key" {
		t.Errorf("request = %s auth %q", gotMethod, gotKey)
	}

	var request wireRequest
	if err := json.Unmarshal(gotBody, &request); err != nil {
		t.Fatalf("request body: %v", err)
	}

	if request.Model == "" || request.State.Project == "" || len(request.State.Changes) != 1 {
		t.Errorf("state/model in request = %+v", request)
	}

	for _, name := range []string{
		"change_kind_a1b2c3d",
		"change_kind_reversed_a1b2c3d",
		"aggregate_breaks",
		"unfinished_migration",
		"unfinished_partial",
	} {
		if _, ok := request.Questions[name]; !ok {
			t.Errorf("question %q missing from the request", name)
		}
	}

	if !result.Asked {
		t.Fatal("Run should report that the API answered")
	}

	if result.Verdict.Bump != releasecheck.BumpMajor || result.Verdict.RecommendedVersion != "v2.0.0" {
		t.Errorf("verdict = %s -> %q, want MAJOR -> v2.0.0", result.Verdict.Bump, result.Verdict.RecommendedVersion)
	}

	if result.Verdict.Model != "jev-test" || result.Verdict.InputTokens != 1234 {
		t.Errorf("model/usage not carried into the verdict: %+v", result.Verdict)
	}

	if len(result.Payload) == 0 || string(result.Payload) != string(gotBody) {
		t.Error("Payload should be the exact bytes sent")
	}
}

func TestRunWithoutChangesSkipsTheAPI(t *testing.T) {
	t.Parallel()

	calls := 0

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		calls++

		writer.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	runner := oneChangeRunner()
	runner.responses["rev-list --count v1.0.0..HEAD"] = "0"
	runner.responses["log --no-merges --format=@@%h%x09%cs%x09%s --name-only v1.0.0..HEAD"] = ""

	options := runOptions(server)
	options.APIKey = ""
	options.Runner = runner

	result, err := Run(context.Background(), options)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if calls != 0 || result.Asked {
		t.Errorf("API called %d times with nothing to judge", calls)
	}

	if result.Verdict.Bump != releasecheck.BumpNone {
		t.Errorf("bump = %s, want none", result.Verdict.Bump)
	}
}

func TestRunOfflineReportsFactsOnly(t *testing.T) {
	t.Parallel()

	calls := 0

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		calls++
	}))
	defer server.Close()

	options := runOptions(server)
	options.Offline = true
	options.APIKey = ""

	result, err := Run(context.Background(), options)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if calls != 0 || result.Asked || result.Verdict.Bump != "" {
		t.Errorf("offline: calls=%d asked=%v bump=%s", calls, result.Asked, result.Verdict.Bump)
	}

	if result.Facts.InformativeCommits != 1 || len(result.State.Changes) != 1 {
		t.Errorf("offline should still collect: %+v", result.Facts)
	}
}

func TestRunAPIFailureIsAnErrorNotANoneBump(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusInternalServerError)
		_, _ = writer.Write([]byte(`{"error":"boom"}`))
	}))
	defer server.Close()

	result, err := Run(context.Background(), runOptions(server))
	if err == nil {
		t.Fatal("a 500 must fail the check, never read as a verdict")
	}

	var domainErr *domain.DomainError
	if !errors.As(err, &domainErr) || domainErr.Code != domain.ErrTypeSafeAPIError {
		t.Errorf("error = %v, want a TypeSafe domain error", err)
	}

	if result.Asked {
		t.Error("a failed call must not report an answer")
	}
}

func TestRunMissingAPIKeyFailsBeforeCalling(t *testing.T) {
	t.Parallel()

	options := runOptions(httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})))
	options.APIKey = ""

	_, err := Run(context.Background(), options)
	if err == nil || !strings.Contains(err.Error(), "TYPESAFE_API_KEY") {
		t.Errorf("error = %v, want the missing-key error naming the variable", err)
	}
}

func TestRunSurfacesAnUnanswerableQuestion(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)

		var wire wireRequest
		if err := json.Unmarshal(body, &wire); err != nil {
			t.Errorf("request: %v", err)
		}

		raw, _ := json.Marshal(typesafe.Response[releasecheck.Answer]{
			Answers: map[string]releasecheck.Answer{"only_one": {Type: "choice"}},
		})
		_, _ = writer.Write(raw)
	}))
	defer server.Close()

	_, err := Run(context.Background(), runOptions(server))
	if err == nil || !errors.Is(err, releasecheck.ErrMissingAnswer) {
		t.Errorf("error = %v, want ErrMissingAnswer wrapped", err)
	}
}
