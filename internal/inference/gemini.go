package inference

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"google.golang.org/genai"
)

type GeminiProvider struct {
	temperature
	apiKey     string
	model      string
	embedModel string
	baseURL    string
	client     *http.Client
}

func NewGeminiProvider(apiKey, model, embedModel string) *GeminiProvider {
	return &GeminiProvider{
		apiKey:     apiKey,
		model:      model,
		embedModel: embedModel,
		baseURL:    "https://generativelanguage.googleapis.com",
		client:     &http.Client{},
	}
}

// errorCapturingTransport remembers the status line and raw body of the
// last non-2xx response, since genai.APIError sometimes discards both.
type errorCapturingTransport struct {
	base       http.RoundTripper
	lastStatus string
	lastBody   []byte
}

func (t *errorCapturingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err != nil || resp == nil {
		return resp, err
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, readErr := io.ReadAll(resp.Body)

		_ = resp.Body.Close() //nolint:errcheck // the body is already read and replaced below
		if readErr == nil {
			t.lastStatus = resp.Status
			t.lastBody = body
		}

		// Restore the body so the genai SDK can still read and report on it.
		resp.Body = io.NopCloser(bytes.NewReader(body))
	}

	return resp, nil
}

// newClient builds a genai.Client per call (not in NewGeminiProvider) so
// tests can construct &GeminiProvider{baseURL: server.URL} directly.
func (p *GeminiProvider) newClient(ctx context.Context) (*genai.Client, *errorCapturingTransport, error) {
	httpClient := p.client
	if httpClient == nil {
		httpClient = &http.Client{}
	}

	base := httpClient.Transport
	if base == nil {
		base = http.DefaultTransport
	}

	transport := &errorCapturingTransport{base: base}

	wrapped := &http.Client{
		Transport:     transport,
		CheckRedirect: httpClient.CheckRedirect,
		Jar:           httpClient.Jar,
		Timeout:       httpClient.Timeout,
	}

	client, err := genai.NewClient(ctx, &genai.ClientConfig{
		APIKey:     p.apiKey,
		Backend:    genai.BackendGeminiAPI,
		HTTPClient: wrapped,
		HTTPOptions: genai.HTTPOptions{
			BaseURL:    p.baseURL,
			APIVersion: "v1",
		},
	})
	return client, transport, err
}

// apiError prefers the captured HTTP status/body over the SDK's own error.
func (p *GeminiProvider) apiError(err error, transport *errorCapturingTransport) error {
	if transport != nil && transport.lastStatus != "" {
		return buildAPIError(transport.lastStatus, transport.lastBody)
	}

	return fmt.Errorf("gemini api error: %w", err)
}

func buildAPIError(status string, body []byte) error {
	var errRes struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &errRes); err != nil || errRes.Error.Message == "" {
		return fmt.Errorf("gemini api error (%s): %s", status, string(body))
	}

	return fmt.Errorf("gemini api error (%s): %s", status, errRes.Error.Message)
}

func (p *GeminiProvider) Chat(ctx context.Context, system, user string) (ChatReply, error) {
	client, transport, err := p.newClient(ctx)
	if err != nil {
		return ChatReply{}, fmt.Errorf("failed to create gemini client: %w", err)
	}

	fullPrompt := fmt.Sprintf("%s\n\n%s", system, user)
	contents := []*genai.Content{genai.NewContentFromText(fullPrompt, genai.RoleUser)}
	config := &genai.GenerateContentConfig{
		ResponseMIMEType: "application/json",
	}

	if value := p.Temperature(); value != nil {
		narrowed := float32(*value)
		config.Temperature = &narrowed
	}

	resp, err := client.Models.GenerateContent(ctx, p.model, contents, config)
	if err != nil {
		return ChatReply{}, p.apiError(err, transport)
	}

	if len(resp.Candidates) == 0 || resp.Candidates[0].Content == nil || len(resp.Candidates[0].Content.Parts) == 0 {
		return ChatReply{}, fmt.Errorf("gemini returned no candidates or parts")
	}

	return ChatReply{Text: resp.Candidates[0].Content.Parts[0].Text, Usage: geminiUsage(resp.UsageMetadata)}, nil
}

// Thinking tokens are billed as output, so they count with the candidates.
func geminiUsage(metadata *genai.GenerateContentResponseUsageMetadata) Usage {
	if metadata == nil {
		return Usage{}
	}

	return Usage{
		InputTokens:  int(metadata.PromptTokenCount),
		OutputTokens: int(metadata.CandidatesTokenCount + metadata.ThoughtsTokenCount),
		Reported:     true,
	}
}

func (p *GeminiProvider) CreateEmbedding(ctx context.Context, text string, task EmbeddingTaskType) (Embedding, error) {
	client, transport, err := p.newClient(ctx)
	if err != nil {
		return Embedding{}, fmt.Errorf("failed to create gemini client: %w", err)
	}

	contents := []*genai.Content{genai.NewContentFromText(text, genai.RoleUser)}
	// Gemini's own TaskType values for asymmetric retrieval.
	config := &genai.EmbedContentConfig{TaskType: task.Pick("RETRIEVAL_DOCUMENT", "RETRIEVAL_QUERY")}

	resp, err := client.Models.EmbedContent(ctx, p.embedModel, contents, config)
	if err != nil {
		return Embedding{}, p.apiError(err, transport)
	}

	if len(resp.Embeddings) == 0 {
		return Embedding{}, fmt.Errorf("gemini returned no embeddings")
	}

	// The Gemini API reports no token count for embeddings.
	return Embedding{Vector: resp.Embeddings[0].Values}, nil
}

func (p *GeminiProvider) CountTokens(ctx context.Context, text string) (int, error) {
	client, transport, err := p.newClient(ctx)
	if err != nil {
		return 0, fmt.Errorf("failed to create gemini client: %w", err)
	}

	contents := []*genai.Content{genai.NewContentFromText(text, genai.RoleUser)}

	resp, err := client.Models.CountTokens(ctx, p.model, contents, nil)
	if err != nil {
		return 0, p.apiError(err, transport)
	}

	return int(resp.TotalTokens), nil
}
