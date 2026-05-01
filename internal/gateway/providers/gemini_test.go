package providers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGeminiChat_TranslatesOpenAIRequestAndResponse(t *testing.T) {
	t.Parallel()

	fixture, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "gemini_chat_response.json"))
	if err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1beta/models/gemini-2.0-flash:generateContent" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if got := r.URL.Query().Get("key"); got != "gemini-test-key" {
			t.Fatalf("unexpected key query: %q", got)
		}

		var req struct {
			Contents []struct {
				Role  string `json:"role"`
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"contents"`
			GenerationConfig struct {
				MaxOutputTokens int `json:"maxOutputTokens"`
			} `json:"generationConfig"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		if len(req.Contents) != 2 {
			t.Fatalf("unexpected contents length: %d", len(req.Contents))
		}
		if req.Contents[0].Role != "user" || req.Contents[0].Parts[0].Text != "Hello" {
			t.Fatalf("unexpected first content: %+v", req.Contents[0])
		}
		if req.Contents[1].Role != "model" || req.Contents[1].Parts[0].Text != "Hi there" {
			t.Fatalf("unexpected second content: %+v", req.Contents[1])
		}
		if req.GenerationConfig.MaxOutputTokens != 32 {
			t.Fatalf("unexpected max output tokens: %d", req.GenerationConfig.MaxOutputTokens)
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(fixture)
	}))
	defer server.Close()

	provider := NewGemini(HTTPConfig{
		BaseURL:    server.URL,
		APIKey:     "gemini-test-key",
		HTTPClient: server.Client(),
	})

	resp, err := provider.Chat(context.Background(), ChatRequest{
		Model: "gemini-2.0-flash",
		Messages: []Message{
			{Role: "user", Content: "Hello"},
			{Role: "assistant", Content: "Hi there"},
		},
		MaxTokens: 32,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := resp.Choices[0].Message.Content; got != "Hello from Gemini." {
		t.Fatalf("unexpected content: %q", got)
	}
	if resp.Usage.InputTokens != 16 || resp.Usage.OutputTokens != 6 || resp.Usage.TotalTokens != 22 {
		t.Fatalf("unexpected usage: %+v", resp.Usage)
	}
}

func TestGeminiChatStream_ParsesStreamGenerateContent(t *testing.T) {
	t.Parallel()

	fixture, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "gemini_chat_stream.txt"))
	if err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1beta/models/gemini-2.0-flash:streamGenerateContent" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		query := r.URL.Query()
		if query.Get("key") != "gemini-test-key" {
			t.Fatalf("unexpected key query: %q", query.Get("key"))
		}
		if query.Get("alt") != "sse" {
			t.Fatalf("unexpected alt query: %q", query.Get("alt"))
		}

		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write(fixture)
	}))
	defer server.Close()

	provider := NewGemini(HTTPConfig{
		BaseURL:    server.URL,
		APIKey:     "gemini-test-key",
		HTTPClient: server.Client(),
	})

	stream, err := provider.ChatStream(context.Background(), ChatRequest{
		Model: "gemini-2.0-flash",
		Messages: []Message{
			{Role: "user", Content: "Hello"},
		},
		MaxTokens: 32,
	})
	if err != nil {
		t.Fatal(err)
	}

	var text strings.Builder
	var finalUsage *Usage
	for event := range stream {
		if event.Err != nil {
			t.Fatal(event.Err)
		}
		text.WriteString(event.Delta)
		if event.Usage != nil {
			u := *event.Usage
			finalUsage = &u
		}
	}

	if got := text.String(); got != "Hello from Gemini stream." {
		t.Fatalf("unexpected streamed text: %q", got)
	}
	if finalUsage == nil {
		t.Fatal("expected final usage event")
	}
	if finalUsage.InputTokens != 17 || finalUsage.OutputTokens != 5 || finalUsage.TotalTokens != 22 {
		t.Fatalf("unexpected final usage: %+v", *finalUsage)
	}
}

func TestGeminiURLBuilder_JoinsBasePathCorrectly(t *testing.T) {
	base, err := url.Parse("https://example.com/root/")
	if err != nil {
		t.Fatal(err)
	}
	got := joinURL(base, "/v1beta/models/gemini-2.0-flash:generateContent")
	if got != "https://example.com/root/v1beta/models/gemini-2.0-flash:generateContent" {
		t.Fatalf("unexpected joined URL: %q", got)
	}
}
