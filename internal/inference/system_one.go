package inference

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	systemOneMaxRetries        = 3
	systemOneRetryWait         = time.Second
	maxSystemOneErrorBodyBytes = 4096
	statusOverloaded           = 529
	kevTruncateHint            = "KEV_TRUNCATE_STATES"
)

var errTruncated = fmt.Errorf("the server answered on only the start of the state: %w", ErrInputTooLarge)

// SystemOneError is a non-2xx response from a System One server; ErrorType is the body's detail.error_type when it has one.
type SystemOneError struct {
	Status     int
	ErrorType  string
	Body       string
	retryAfter time.Duration
	stateLimit bool
}

func (e *SystemOneError) Error() string {
	if e.Body == "" {
		return fmt.Sprintf("system one api error: %d %s", e.Status, http.StatusText(e.Status))
	}

	return fmt.Sprintf("system one api error: %d %s: %s", e.Status, http.StatusText(e.Status), e.Body)
}

func (e *SystemOneError) Is(target error) bool {
	switch target {
	case ErrKeyRejected:
		return e.Status == http.StatusUnauthorized || e.Status == http.StatusForbidden
	case ErrInputTooLarge:
		return e.ErrorType == "max_tokens_exceeded" || e.stateLimit
	default:
		return false
	}
}

func (e *SystemOneError) retryable() bool {
	return e.Status == http.StatusTooManyRequests || e.Status == statusOverloaded
}

type SystemOneProvider struct {
	apiKey    string
	model     string
	endpoint  string
	client    *http.Client
	retryWait time.Duration
}

func NewSystemOneProvider(baseURL, apiKey, model string, timeout time.Duration) (*SystemOneProvider, error) {
	return newSystemOneProvider(baseURL, apiKey, model, &http.Client{Timeout: timeout, CheckRedirect: refuseRedirect})
}

// A redirect could carry the key to another scheme, port or subdomain, so the redirect response is returned as it is.
func refuseRedirect(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}

func newSystemOneProvider(baseURL, apiKey, model string, httpClient *http.Client) (*SystemOneProvider, error) {
	endpoint, err := url.JoinPath(baseURL, "v1", "systemone")
	if err != nil {
		return nil, fmt.Errorf("system one base url %q: %w", baseURL, err)
	}

	return &SystemOneProvider{apiKey: apiKey, model: model, endpoint: endpoint, client: httpClient, retryWait: systemOneRetryWait}, nil
}

// Ask asks every question about state in one call and returns each answer by question name.
func (p *SystemOneProvider) Ask(ctx context.Context, state string, questions map[string]Question) (AskReply, error) {
	payload, err := p.requestBody(state, questions)
	if err != nil {
		return AskReply{}, err
	}

	for attempt := 0; ; attempt++ {
		reply, err := p.post(ctx, payload, questions)
		reply.Retries = attempt

		var apiErr *SystemOneError
		if err == nil || !errors.As(err, &apiErr) || !apiErr.retryable() || attempt == systemOneMaxRetries {
			return reply, err
		}

		wait := apiErr.retryAfter
		if wait == 0 {
			wait = p.retryWait << attempt
		}

		if p.client.Timeout > 0 && apiErr.retryAfter > p.client.Timeout {
			return reply, fmt.Errorf("the server asked to wait %v before retrying, longer than the %v timeout: %w", wait, p.client.Timeout, err)
		}

		select {
		case <-ctx.Done():
			return AskReply{Retries: attempt}, ctx.Err()
		case <-time.After(wait):
		}
	}
}

func (p *SystemOneProvider) requestBody(state string, questions map[string]Question) ([]byte, error) {
	type sentQuestion struct {
		Type         string `json:"type"`
		Instructions string `json:"instructions"`
		Criteria     any    `json:"criteria,omitempty"`
	}

	sent := make(map[string]sentQuestion, len(questions))
	for name, question := range questions {
		sent[name] = sentQuestion{Type: question.Type, Instructions: question.Instructions, Criteria: criteriaOf(question)}
	}

	payload, err := json.Marshal(map[string]any{"model": p.model, "state": state, "questions": sent})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal system one request: %w", err)
	}

	return payload, nil
}

// A score level is sent as a one-key object of its name and description, the same shape the config writes it in.
func criteriaOf(asked Question) any {
	switch asked.Type {
	case QuestionChoice:
		return asked.Options
	case QuestionScore:
		levels := make([]map[string]string, len(asked.Levels))
		for i, level := range asked.Levels {
			levels[i] = map[string]string{level.Name: level.Description}
		}

		return levels
	default:
		return nil
	}
}

func (p *SystemOneProvider) post(ctx context.Context, payload []byte, questions map[string]Question) (AskReply, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint, bytes.NewReader(payload))
	if err != nil {
		return AskReply{}, fmt.Errorf("failed to build system one request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")

	if p.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.apiKey)
	}

	resp, err := p.client.Do(req)
	if err != nil {
		return AskReply{}, fmt.Errorf("system one request failed: %w", err)
	}

	defer func() { _ = resp.Body.Close() }() //nolint:errcheck // closing a read response body can't change the result

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return AskReply{}, systemOneResponseError(resp)
	}

	return decodeAnswers(resp.Body, questions)
}

type rawAnswer struct {
	Noul          *float64            `json:"noul"`
	Probabilities map[string]*float64 `json:"probabilities"`
	Score         *float64            `json:"score"`
}

func decodeAnswers(r io.Reader, questions map[string]Question) (AskReply, error) {
	var body struct {
		Answers   map[string]rawAnswer `json:"answers"`
		Truncated bool                 `json:"truncated"`
		Usage     *struct {
			InputTokens  *int `json:"input_tokens"`
			OutputTokens *int `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.NewDecoder(r).Decode(&body); err != nil {
		return AskReply{}, fmt.Errorf("failed to decode system one response: %w", err)
	}

	if body.Truncated {
		return AskReply{}, errTruncated
	}

	reply := AskReply{Answers: make(map[string]Answer, len(body.Answers))}
	for name, raw := range body.Answers {
		question, asked := questions[name]
		if !asked {
			continue
		}

		answer, err := readAnswer(question, raw)
		if err != nil {
			return AskReply{}, fmt.Errorf("system one answer %q %w", name, err)
		}

		reply.Answers[name] = answer
	}

	if body.Usage != nil && body.Usage.InputTokens != nil && body.Usage.OutputTokens != nil {
		reply.Usage = Usage{InputTokens: *body.Usage.InputTokens, OutputTokens: *body.Usage.OutputTokens, Reported: true}
	}

	return reply, nil
}

// readAnswer's errors complete a sentence that starts with the answer's name.
func readAnswer(question Question, raw rawAnswer) (Answer, error) {
	switch question.Type {
	case QuestionChoice:
		return readChoice(question, raw)
	case QuestionScore:
		top := float64(len(question.Levels) - 1)

		if raw.Score == nil {
			return Answer{}, errors.New("has no score")
		}

		score, ok := inRange(*raw.Score, top)
		if !ok {
			return Answer{}, fmt.Errorf("has score %v, outside 0 to %v", *raw.Score, top)
		}

		return Answer{Score: score}, nil
	default:
		if raw.Noul == nil {
			return Answer{}, errors.New("has no noul probability")
		}

		yes, ok := inRange(*raw.Noul, 1)
		if !ok {
			return Answer{}, fmt.Errorf("has noul probability %v, outside 0 to 1", *raw.Noul)
		}

		return Answer{Yes: yes}, nil
	}
}

func readChoice(question Question, raw rawAnswer) (Answer, error) {
	if raw.Probabilities == nil {
		return Answer{}, errors.New("has no probabilities")
	}

	probabilities := make(map[string]float64, len(question.Options))
	for option := range question.Options {
		probability := raw.Probabilities[option]
		if probability == nil {
			return Answer{}, fmt.Errorf("has no probability for option %q", option)
		}

		clamped, ok := inRange(*probability, 1)
		if !ok {
			return Answer{}, fmt.Errorf("has probability %v for option %q, outside 0 to 1", *probability, option)
		}

		probabilities[option] = clamped
	}

	return Answer{Probabilities: probabilities}, nil
}

// A server's probabilities add up only to about 1, so a value a rounding error past either end is clamped rather than refused.
const rangeTolerance = 1e-6

func inRange(value, top float64) (float64, bool) {
	if value < -rangeTolerance || value > top+rangeTolerance {
		return 0, false
	}

	return min(max(value, 0), top), true
}

func systemOneResponseError(resp *http.Response) *SystemOneError {
	apiErr := &SystemOneError{Status: resp.StatusCode}
	if seconds, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && seconds > 0 {
		apiErr.retryAfter = time.Duration(seconds) * time.Second
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxSystemOneErrorBodyBytes))
	if err != nil {
		return apiErr
	}

	apiErr.Body = strings.TrimSpace(string(raw))

	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		apiErr.Body = fmt.Sprintf("a redirect to %q was refused; set base_url to the server's own URL", resp.Header.Get("Location"))

		return apiErr
	}

	// Jev's detail is an object, a list or a string depending on the error; only the object carries error_type.
	var object struct {
		Detail struct {
			ErrorType string `json:"error_type"`
		} `json:"detail"`
	}
	if json.Unmarshal(raw, &object) == nil {
		apiErr.ErrorType = object.Detail.ErrorType
	}

	// Kev refuses an over-long state with a 422 whose string detail alone names KEV_TRUNCATE_STATES.
	var text struct {
		Detail string `json:"detail"`
	}
	if resp.StatusCode == http.StatusUnprocessableEntity && json.Unmarshal(raw, &text) == nil {
		apiErr.stateLimit = strings.Contains(text.Detail, kevTruncateHint)
	}

	return apiErr
}
