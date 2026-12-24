package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/PatchMon/PatchMon/server-source-code/internal/models"
	"github.com/PatchMon/PatchMon/server-source-code/internal/netguard"
)

// Self-hosted providers: the admin supplies the address and the model name, and
// the API key is optional. Both speak the OpenAI chat completions API.
const (
	defaultProvider = "openrouter"

	ProviderOllama = "ollama"
	ProviderCustom = "custom"
)

const (
	// LocalRequestTimeout bounds one request to a self-hosted model. The first
	// request after an idle period also has to load the model into memory.
	LocalRequestTimeout = 120 * time.Second

	localModelsTimeout   = 10 * time.Second
	maxLocalResponseSize = 4 << 20
	maxErrorBodyLen      = 500
)

var localClient = netguard.GuardedLocalClient(LocalRequestTimeout)

// IsProvider reports whether id names a supported provider.
func IsProvider(id string) bool {
	_, ok := providers[id]
	return ok
}

// IsLocalProvider reports whether id names a self-hosted provider.
func IsLocalProvider(id string) bool {
	return providers[id].local
}

// SetProvider switches the provider. The API key, address and model belong to
// one provider each, so they are cleared: a cloud key must never be sent to
// another server.
func SetProvider(s *models.Settings, provider string) {
	if s.AiProvider == provider || (s.AiProvider == "" && provider == defaultProvider) {
		return
	}
	s.AiProvider = provider
	s.AiAPIKey = nil
	s.AiBaseURL = nil
	s.AiModel = nil
}

// SetBaseURL stores the address of a self-hosted provider; an empty address
// clears it. The stored API key is dropped when the address points to a
// different server.
func SetBaseURL(s *models.Settings, raw string) error {
	if strings.TrimSpace(raw) == "" {
		s.AiBaseURL = nil
		s.AiAPIKey = nil
		return nil
	}
	normalised, err := NormaliseBaseURL(raw)
	if err != nil {
		return err
	}
	if s.AiBaseURL == nil || !sameOrigin(*s.AiBaseURL, normalised) {
		s.AiAPIKey = nil
	}
	s.AiBaseURL = &normalised
	return nil
}

func sameOrigin(a, b string) bool {
	ua, errA := url.Parse(a)
	ub, errB := url.Parse(b)
	return errA == nil && errB == nil && ua.Scheme == ub.Scheme && ua.Host == ub.Host
}

// NormaliseBaseURL validates the address of an OpenAI-compatible server and
// returns it without a trailing slash. An address without a path gets /v1,
// which is where Ollama, LM Studio, vLLM and llama.cpp serve the API.
func NormaliseBaseURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	if err := netguard.ValidateLocalURL(raw); err != nil {
		return "", err
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("url must not contain a query or fragment")
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	path := strings.TrimRight(u.Path, "/")
	path = strings.TrimSuffix(path, "/chat/completions")
	if path == "" {
		path = "/v1"
	}
	u.Path, u.RawPath = path, ""
	return u.String(), nil
}

// CheckConfigured returns an error naming the first setting that is missing for
// the selected provider.
func CheckConfigured(s *models.Settings) error {
	if IsLocalProvider(s.AiProvider) {
		if s.AiBaseURL == nil || *s.AiBaseURL == "" {
			return errors.New("AI server URL not configured")
		}
		if s.AiModel == nil || *s.AiModel == "" {
			return errors.New("AI model not configured")
		}
		return nil
	}
	if s.AiAPIKey == nil || *s.AiAPIKey == "" {
		return errors.New("AI API key not configured")
	}
	return nil
}

// ListLocalModels asks the configured self-hosted server which models it offers.
func (s *Service) ListLocalModels(ctx context.Context, settings *models.Settings) ([]Model, error) {
	if !IsLocalProvider(settings.AiProvider) {
		return nil, errors.New("the selected AI provider has a fixed model list")
	}
	if settings.AiBaseURL == nil || *settings.AiBaseURL == "" {
		return nil, errors.New("AI server URL not configured")
	}
	apiKey, err := s.decryptKey(settings)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, localModelsTimeout)
	defer cancel()
	data, err := localRequest(ctx, http.MethodGet, *settings.AiBaseURL+"/models", apiKey, nil)
	if err != nil {
		return nil, err
	}
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("the AI server did not return a model list: %w", err)
	}
	list := make([]Model, 0, len(out.Data))
	for _, m := range out.Data {
		if m.ID != "" {
			list = append(list, Model{ID: m.ID, Name: m.ID})
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	return list, nil
}

func callLocal(ctx context.Context, provider, baseURL, apiKey, model string, messages []Message, opts *callOptions) (string, error) {
	body := map[string]interface{}{
		"model":       model,
		"messages":    messages,
		"max_tokens":  max(opts.maxTokens, reasoningMinMaxTokens),
		"temperature": opts.temperature,
		"stream":      false,
	}
	if provider == ProviderOllama {
		// Thinking makes a local model many times slower. Ollama ignores this for
		// models that cannot think; other servers may reject the field.
		body["reasoning_effort"] = "none"
	}
	reqBody, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	data, err := localRequest(ctx, http.MethodPost, baseURL+"/chat/completions", apiKey, reqBody)
	if err != nil {
		return "", err
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return "", fmt.Errorf("the AI server did not return a chat completion: %w", err)
	}
	if len(out.Choices) == 0 {
		return "", errors.New("the AI server returned no answer")
	}
	text := stripThinking(out.Choices[0].Message.Content)
	if text == "" && out.Choices[0].FinishReason == "length" {
		return "", errors.New("the AI server returned no text before reaching its token limit")
	}
	return text, nil
}

// stripThinking removes the reasoning some self-hosted models put in front of
// the answer. The opening tag can be missing, because several chat templates
// add it to the prompt.
func stripThinking(s string) string {
	const open, end = "<think>", "</think>"
	trimmed := strings.TrimLeft(s, " \t\r\n")
	i := strings.Index(trimmed, end)
	if strings.HasPrefix(trimmed, open) {
		if i < 0 {
			return ""
		}
	} else if i < 0 || strings.Contains(trimmed[:i], open) {
		return s
	}
	return strings.TrimLeft(trimmed[i+len(end):], " \t\r\n")
}

func localRequest(ctx context.Context, method, target, apiKey string, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	resp, err := localClient.Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) && urlErr.Timeout() {
			return nil, errors.New("the AI server did not answer in time")
		}
		return nil, fmt.Errorf("could not reach the AI server: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxLocalResponseSize))
	if err != nil {
		return nil, fmt.Errorf("could not read the AI server's answer: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		text := strings.TrimSpace(string(data))
		if len(text) > maxErrorBodyLen {
			text = strings.ToValidUTF8(text[:maxErrorBodyLen], "") + "..."
		}
		return nil, fmt.Errorf("AI server error: %d - %s", resp.StatusCode, text)
	}
	return data, nil
}
