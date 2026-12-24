package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/PatchMon/PatchMon/server-source-code/internal/models"
	"github.com/PatchMon/PatchMon/server-source-code/internal/util"
)

func ptr(s string) *string { return &s }

func localSettings(t *testing.T, provider string, handler http.HandlerFunc) *models.Settings {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	s := &models.Settings{AiProvider: provider, AiModel: ptr("hermes3:8b")}
	if err := SetBaseURL(s, srv.URL); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestNormaliseBaseURL(t *testing.T) {
	for raw, want := range map[string]string{
		"http://192.168.1.50:11434":                    "http://192.168.1.50:11434/v1",
		" http://192.168.1.50:11434/ ":                 "http://192.168.1.50:11434/v1",
		"192.168.1.50:1234":                            "http://192.168.1.50:1234/v1",
		"HTTP://127.0.0.1:8080/v1/":                    "http://127.0.0.1:8080/v1",
		"https://10.0.0.5/llm/v1":                      "https://10.0.0.5/llm/v1",
		"http://192.168.1.50:8000/v1/chat/completions": "http://192.168.1.50:8000/v1",
		"http://169.254.169.254/v1":                    "",
		"http://metadata.google.internal":              "",
		"http://user:pass@192.168.1.50":                "",
		"http://192.168.1.50/v1?x=1":                   "",
		"file:///etc/passwd":                           "",
	} {
		got, err := NormaliseBaseURL(raw)
		if got != want || (err != nil) != (want == "") {
			t.Errorf("NormaliseBaseURL(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
}

func TestSwitchingProviderDropsKeyURLAndModel(t *testing.T) {
	s := &models.Settings{AiProvider: "openai", AiAPIKey: ptr("k"), AiModel: ptr("gpt-4o")}
	SetProvider(s, "openai")
	if s.AiAPIKey == nil || s.AiModel == nil {
		t.Fatal("selecting the same provider must keep its settings")
	}
	SetProvider(s, ProviderOllama)
	if s.AiProvider != ProviderOllama || s.AiAPIKey != nil || s.AiModel != nil || s.AiBaseURL != nil {
		t.Fatalf("settings of the old provider kept: %+v", s)
	}
}

func TestChangingServerDropsKey(t *testing.T) {
	s := &models.Settings{AiProvider: ProviderCustom, AiBaseURL: ptr("http://10.0.0.5:8000/v1"), AiAPIKey: ptr("k")}
	if err := SetBaseURL(s, "http://10.0.0.5:8000/api/v1"); err != nil || s.AiAPIKey == nil {
		t.Fatalf("key dropped for the same server (err %v)", err)
	}
	if err := SetBaseURL(s, "http://10.0.0.6:8000"); err != nil || s.AiAPIKey != nil {
		t.Fatalf("key kept for another server (err %v)", err)
	}
}

func TestCheckConfigured(t *testing.T) {
	tests := []struct {
		name string
		s    models.Settings
		ok   bool
	}{
		{"cloud without key", models.Settings{AiProvider: "openai"}, false},
		{"cloud with key", models.Settings{AiProvider: "openai", AiAPIKey: ptr("k")}, true},
		{"local without url", models.Settings{AiProvider: ProviderOllama, AiModel: ptr("m")}, false},
		{"local without model", models.Settings{AiProvider: ProviderOllama, AiBaseURL: ptr("http://h/v1")}, false},
		{"local without key", models.Settings{AiProvider: ProviderOllama, AiBaseURL: ptr("http://h/v1"), AiModel: ptr("m")}, true},
	}
	for _, tt := range tests {
		if got := CheckConfigured(&tt.s) == nil; got != tt.ok {
			t.Errorf("%s: configured = %v, want %v", tt.name, got, tt.ok)
		}
	}
}

func TestLocalAssistance(t *testing.T) {
	for _, provider := range []string{ProviderOllama, ProviderCustom} {
		t.Run(provider, func(t *testing.T) {
			s := localSettings(t, provider, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/chat/completions" {
					t.Errorf("path = %q", r.URL.Path)
				}
				if h := r.Header.Get("Authorization"); h != "" {
					t.Errorf("Authorization sent without a key: %q", h)
				}
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				if body["model"] != "hermes3:8b" {
					t.Errorf("model = %v", body["model"])
				}
				if _, sent := body["reasoning_effort"]; sent != (provider == ProviderOllama) {
					t.Errorf("reasoning_effort sent = %v", sent)
				}
				_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"<think>hm</think>\n\nls -la"}}]}`)
			})
			got, err := NewService(nil).GetAssistance(context.Background(), s, "hi", "", nil)
			if err != nil || got != "ls -la" {
				t.Fatalf("got %q, %v", got, err)
			}
		})
	}
}

func TestLocalSendsOptionalKey(t *testing.T) {
	t.Setenv("AI_ENCRYPTION_KEY", strings.Repeat("ab", 32))
	enc, err := util.NewEncryption()
	if err != nil {
		t.Fatal(err)
	}
	s := localSettings(t, ProviderCustom, func(w http.ResponseWriter, r *http.Request) {
		if h := r.Header.Get("Authorization"); h != "Bearer local-key" {
			t.Errorf("Authorization = %q", h)
		}
		_, _ = io.WriteString(w, `{"data":[{"id":"qwen3:8b"},{"id":"hermes3:8b"}]}`)
	})
	key, err := enc.Encrypt("local-key")
	if err != nil {
		t.Fatal(err)
	}
	s.AiAPIKey = &key
	list, err := NewService(enc).ListLocalModels(context.Background(), s)
	if err != nil || len(list) != 2 || list[0].ID != "hermes3:8b" {
		t.Fatalf("got %v, %v", list, err)
	}
}

func TestLocalDoesNotFollowRedirects(t *testing.T) {
	s := localSettings(t, ProviderCustom, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Errorf("redirect followed to %q", r.URL.Path)
		}
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	})
	if _, err := NewService(nil).ListLocalModels(context.Background(), s); err == nil {
		t.Fatal("want an error for a redirect")
	}
}

func TestStripThinking(t *testing.T) {
	for in, want := range map[string]string{
		"plain":                              "plain",
		"<think>a</think>b":                  "b",
		"\n<think>\na\n</think>\n\nb":        "b",
		"a\n</think>\nb":                     "b",
		"<think>cut off":                     "",
		"Models print <think>x</think> tags": "Models print <think>x</think> tags",
	} {
		if got := stripThinking(in); got != want {
			t.Errorf("stripThinking(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestProvidersKeepOrderAndNonNullModels(t *testing.T) {
	list := NewService(nil).GetProviders()
	if len(list) != len(providers) || list[0].ID != defaultProvider {
		t.Fatalf("unexpected providers: %+v", list)
	}
	for _, p := range list {
		if p.Models == nil {
			t.Errorf("%s: models would encode as null", p.ID)
		}
	}
}
