package typesafe

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LarsArtmann/GoReleaser-Wizard/internal/domain"
)

type wireAnswer struct {
	Type   string  `json:"type"`
	Choice string  `json:"choice"`
	Noul   float64 `json:"noul"`
}

type wireState struct {
	Project string `json:"project"`
	Changes []int  `json:"changes"`
}

func sampleQuestions() map[string]Question {
	return map[string]Question{
		"zeta":  {Type: "noul", Instructions: "Is it broken?"},
		"alpha": {Type: "choice", Instructions: "What kind?", Criteria: map[string]string{"b": "second", "a": "first"}},
	}
}

func TestAskSendsOneDeterministicPayload(t *testing.T) {
	t.Parallel()

	type captured struct {
		body          string
		authorization string
		contentType   string
		method        string
		path          string
	}

	var (
		mu       sync.Mutex
		received []captured
	)

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		raw := make([]byte, request.ContentLength)
		_, _ = request.Body.Read(raw)

		mu.Lock()

		received = append(received, captured{
			body:          string(raw),
			authorization: request.Header.Get("Authorization"),
			contentType:   request.Header.Get("Content-Type"),
			method:        request.Method,
			path:          request.URL.Path,
		})
		mu.Unlock()
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write(
			[]byte(
				`{"model":"jev-1.14.0","answers":{"alpha":{"type":"choice","choice":"a","confidence":0.9,"probabilities":{"a":0.9,"b":0.1}},"zeta":{"type":"noul","noul":0.04}},"usage":{"input_tokens":321,"output_tokens":12}}`,
			),
		)
	}))
	defer server.Close()

	client := New("secret-key")
	client.BaseURL = server.URL + "/v1/systemone"
	state := wireState{Project: "demo", Changes: []int{1, 2}}

	var answers map[string]wireAnswer

	for range 5 {
		response, err := client.Ask[wireAnswer](context.Background(), mustPayload(t, state))
		if err != nil {
			t.Fatalf("Ask: %v", err)
		}

		if response.Model != "jev-1.14.0" || response.Usage.InputTokens != 321 || response.Usage.OutputTokens != 12 {
			t.Errorf("response meta = %+v", response)
		}

		if response.Answers["alpha"].Choice != "a" || response.Answers["zeta"].Noul != 0.04 {
			t.Errorf("answers = %+v", response.Answers)
		}

		answers = response.Answers
	}

	if len(answers) != 2 {
		t.Fatalf("answers = %d, want 2", len(answers))
	}

	mu.Lock()
	defer mu.Unlock()

	if len(received) != 5 {
		t.Fatalf("server saw %d requests, want 5", len(received))
	}

	first := received[0]
	for index, request := range received {
		if request.body != first.body {
			t.Fatalf("request %d differs from the first:\n%s\n%s", index, first.body, request.body)
		}

		if request.authorization != "Bearer secret-key" {
			t.Errorf("request %d authorization = %q", index, request.authorization)
		}

		if request.method != http.MethodPost || request.path != "/v1/systemone" {
			t.Errorf("request %d = %s %s", index, request.method, request.path)
		}

		if request.contentType != "application/json" {
			t.Errorf("request %d content type = %q", index, request.contentType)
		}
	}

	for _, want := range []string{`"model":"jev-1.14.0"`, `"state":{"project":"demo","changes":[1,2]}`, `"questions":{"alpha":`, `"zeta":`} {
		if !strings.Contains(first.body, want) {
			t.Errorf("payload lacks %s: %s", want, first.body)
		}
	}

	if strings.Index(first.body, `"alpha":`) > strings.Index(first.body, `"zeta":`) {
		t.Errorf("question names are not in a stable order: %s", first.body)
	}
}

func TestAskFailsLoudly(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		status      int
		body        string
		retryAfter  string
		wantMessage string
		wantDetails string
	}{
		{
			name:        "bad key",
			status:      http.StatusUnauthorized,
			body:        `{"detail":"invalid api key"}`,
			wantMessage: "rejected the API key",
			wantDetails: "HTTP 401",
		},
		{
			name:        "forbidden",
			status:      http.StatusForbidden,
			body:        ``,
			wantMessage: "rejected the API key",
			wantDetails: "HTTP 403",
		},
		{
			name:        "rate limited",
			status:      http.StatusTooManyRequests,
			body:        `slow down`,
			retryAfter:  "30",
			wantMessage: "rate limited",
			wantDetails: "retry after 30 seconds",
		},
		{
			name:        "bad request",
			status:      http.StatusBadRequest,
			body:        `{"detail":"state is too long"}`,
			wantMessage: "rejected the request",
			wantDetails: "state is too long",
		},
		{
			name:        "unprocessed",
			status:      http.StatusUnprocessableEntity,
			body:        `x`,
			wantMessage: "rejected the request",
			wantDetails: "HTTP 422",
		},
		{
			name:        "unknown model",
			status:      http.StatusNotFound,
			body:        `no such model`,
			wantMessage: "does not know the model",
			wantDetails: "no such model",
		},
		{
			name:        "server down",
			status:      http.StatusBadGateway,
			body:        strings.Repeat("x", 2000),
			wantMessage: "is unavailable",
			wantDetails: "HTTP 502",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
				if test.retryAfter != "" {
					writer.Header().Set("Retry-After", test.retryAfter)
				}

				writer.WriteHeader(test.status)
				_, _ = writer.Write([]byte(test.body))
			}))
			defer server.Close()

			client := New("secret-key")
			client.BaseURL = server.URL + "/v1/systemone"
			_, err := client.Ask[wireAnswer](context.Background(), mustPayload(t, wireState{}))
			assertAPIError(t, err, test.wantMessage, test.wantDetails)
		})
	}
}

func TestAskMissingKeyNeverCallsTheAPI(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		t.Error("the API was called without a key")
	}))
	defer server.Close()

	client := New("  ")
	client.BaseURL = server.URL + "/v1/systemone"

	_, err := client.Ask[wireAnswer](context.Background(), mustPayload(t, wireState{}))
	if !errors.Is(err, ErrMissingAPIKey) {
		t.Fatalf("err = %v, want ErrMissingAPIKey", err)
	}
}

func TestAskTransportFailures(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))
	url := server.URL
	server.Close()

	client := New("secret-key")
	client.BaseURL = url
	_, err := client.Ask[wireAnswer](context.Background(), mustPayload(t, wireState{}))
	assertAPIError(t, err, "Cannot reach TypeSafe", "")

	slow := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		time.Sleep(200 * time.Millisecond)

		_, _ = writer.Write([]byte(`{}`))
	}))
	defer slow.Close()

	client.BaseURL = slow.URL

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()

	_, err = client.Ask[wireAnswer](ctx, mustPayload(t, wireState{}))
	assertAPIError(t, err, "timed out", "")
}

func TestAskRejectsGarbage(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = writer.Write([]byte(`<html>maintenance</html>`))
	}))
	defer server.Close()

	client := New("secret-key")
	client.BaseURL = server.URL + "/v1/systemone"
	_, err := client.Ask[wireAnswer](context.Background(), mustPayload(t, wireState{}))
	assertAPIError(t, err, "not a System One response", "")
}

func assertAPIError(t *testing.T, err error, wantMessage, wantDetails string) {
	t.Helper()

	if err == nil {
		t.Fatalf("want an error mentioning %q", wantMessage)
	}

	domainErr, ok := errors.AsType[*domain.DomainError](err)
	if !ok {
		t.Fatalf("err = %T %v, want a *domain.DomainError", err, err)
	}

	if domainErr.Code != domain.ErrTypeSafeAPIError {
		t.Errorf("code = %s, want %s", domainErr.Code, domain.ErrTypeSafeAPIError)
	}

	if !strings.Contains(domainErr.Message, wantMessage) {
		t.Errorf("message %q lacks %q", domainErr.Message, wantMessage)
	}

	if wantDetails != "" && !strings.Contains(domainErr.Details, wantDetails) {
		t.Errorf("details %q lack %q", domainErr.Details, wantDetails)
	}
}

func mustPayload(t *testing.T, state any) []byte {
	t.Helper()

	payload, err := MarshalRequest(DefaultModel, state, sampleQuestions())
	if err != nil {
		t.Fatalf("MarshalRequest: %v", err)
	}

	return payload
}
