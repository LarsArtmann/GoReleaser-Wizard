// Package typesafe is the HTTP client for TypeSafe's System One API. Jev, the
// model behind it, answers typed questions about a state with calibrated
// probabilities; this package sends the state and the questions and returns the
// answers as typed data.
package typesafe

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/LarsArtmann/GoReleaser-Wizard/internal/domain"
)

const (
	// DefaultBaseURL is the System One endpoint.
	DefaultBaseURL = "https://api.typesafe.ai/v1/systemone"
	// DefaultModel is a versioned model ID rather than an alias. An alias
	// moves with every release and would silently change the judgments the
	// release-check thresholds were tuned on.
	DefaultModel = "jev-1.14.0"
	// DefaultTimeout bounds one request.
	DefaultTimeout = 60 * time.Second

	maxErrorBody = 600
)

// ErrMissingAPIKey is returned before any request when the key is empty, so a
// missing secret surfaces as a configuration error, not as a failed judgment.
var ErrMissingAPIKey = errors.New("typesafe: API key is empty")

// Client calls the System One API.
type Client struct {
	BaseURL string
	Model   string
	APIKey  string
	HTTP    *http.Client
}

// New creates a client with the pinned model and endpoint.
func New(apiKey string) *Client {
	return &Client{
		BaseURL: DefaultBaseURL,
		Model:   DefaultModel,
		APIKey:  apiKey,
		HTTP:    &http.Client{Timeout: DefaultTimeout},
	}
}

// Request is the System One request body. The state is inlined as a JSON
// object; its field order follows the struct it is marshaled from, and the
// question names are sorted, so the same inputs always produce the same bytes.
type Request[Q any] struct {
	Model     string          `json:"model"`
	State     jsontext.Value  `json:"state"`
	Questions map[string]Q    `json:"questions"`
}

// Question is one typed question on the wire: a `choice` among named
// options, a `noul` yes/no probability or a `score` on a rubric.
type Question struct {
	Type         string `json:"type"`
	Instructions string `json:"instructions"`
	Criteria     any    `json:"criteria,omitempty"`
}

// Usage is the billable token count of a request. Output tokens are free.
type Usage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

// Response carries the answers keyed by question name.
type Response[A any] struct {
	Model   string         `json:"model"`
	Answers map[string]A  `json:"answers"`
	Usage   Usage          `json:"usage"`
}

// MarshalRequest renders the exact bytes sent to the API. Callers persist them
// so any verdict can be reproduced from its payload.
func MarshalRequest[Q any](model string, state any, questions map[string]Q) ([]byte, error) {
	stateRaw, err := json.Marshal(state, json.Deterministic(true))
	if err != nil {
		return nil, fmt.Errorf("marshal state: %w", err)
	}

	// Deterministic sorts map keys: without it the encoder writes map entries
	// in random order, and the position of an option can move an answer.
	payload, err := json.Marshal(Request[Q]{Model: model, State: jsontext.Value(stateRaw), Questions: questions}, json.Deterministic(true))
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	return payload, nil
}

// Ask sends one request and returns the answers. A missing key, a transport
// failure and any non-200 response come back as errors: a call that did not
// happen must never read as an answer.
func (c *Client) Ask[A any](ctx context.Context, state any, questions map[string]Question) (Response[A], error) {
	var response Response[A]

	if strings.TrimSpace(c.APIKey) == "" {
		return response, ErrMissingAPIKey
	}

	payload, err := MarshalRequest(c.Model, state, questions)
	if err != nil {
		return response, err
	}

	body, err := c.post(ctx, payload)
	if err != nil {
		return response, err
	}

	if err := json.Unmarshal(body, &response); err != nil {
		return response, apiError("returned a body that is not a System One response", fmt.Sprintf("%v", err), "").
			WithCause(err)
	}

	return response, nil
}

func (c *Client) post(ctx context.Context, payload []byte) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL, bytes.NewReader(payload))
	if err != nil {
		return nil, domain.NewExternalServiceError(
			domain.ErrTypeSafeAPIError, "Cannot build the TypeSafe request", err.Error(),
		).WithCause(err)
	}
	request.Header.Set("Authorization", "Bearer "+c.APIKey)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")

	httpClient := c.HTTP
	if httpClient == nil {
		httpClient = &http.Client{Timeout: DefaultTimeout}
	}

	result, err := httpClient.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return nil, domain.NewExternalServiceError(
				domain.ErrTypeSafeAPIError, "TypeSafe request timed out", ctx.Err().Error(),
			).WithSuggestion("Raise --timeout or run again when the API answers.").WithCause(ctx.Err())
		}
		return nil, domain.NewExternalServiceError(
			domain.ErrTypeSafeAPIError, "Cannot reach TypeSafe", err.Error(),
		).WithCause(err)
	}
	defer result.Body.Close()

	body, err := io.ReadAll(io.LimitReader(result.Body, 1<<20))
	if err != nil {
		return nil, domain.NewExternalServiceError(
			domain.ErrTypeSafeAPIError, "Cannot read the TypeSafe response", err.Error(),
		).WithCause(err)
	}
	if result.StatusCode != http.StatusOK {
		return nil, statusError(result.StatusCode, result.Header.Get("Retry-After"), body)
	}

	return body, nil
}

// statusError turns a non-200 response into an error that names the cause and
// the way out.
func statusError(status int, retryAfter string, body []byte) error {
	details := truncate(strings.TrimSpace(string(body)), maxErrorBody)
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return apiError("rejected the API key", fmt.Sprintf("HTTP %d: %s", status, details),
			"Set TYPESAFE_API_KEY to a key that can reach the System One API.")
	case http.StatusTooManyRequests:
		wait := retryAfter
		if wait == "" {
			wait = "a while"
		}
		return apiError("rate limited the request", fmt.Sprintf("HTTP 429, retry after %s seconds: %s", wait, details),
			"Run fewer release checks at once or retry later.")
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return apiError("rejected the request", fmt.Sprintf("HTTP %d: %s", status, details),
			"Check the dumped request payload (--dump-request); the detail field names the invalid value.")
	case http.StatusNotFound:
		return apiError("does not know the model or endpoint", fmt.Sprintf("HTTP 404: %s", details),
			"Check --model against GET /v1/models and the endpoint URL.")
	default:
		if status >= http.StatusInternalServerError {
			return apiError("is unavailable", fmt.Sprintf("HTTP %d: %s", status, details), "Retry later.")
		}
		return apiError("answered with an unexpected status", fmt.Sprintf("HTTP %d: %s", status, details), "")
	}
}

func apiError(message, details, suggestion string) *domain.DomainError {
	err := domain.NewExternalServiceError(domain.ErrTypeSafeAPIError, "TypeSafe "+message, details)
	if suggestion != "" {
		return err.WithSuggestion(suggestion)
	}
	return err
}

func truncate(text string, max int) string {
	if len(text) <= max {
		return text
	}
	return text[:max] + "…"
}
