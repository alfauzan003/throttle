package providers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGroqChat_TranslatesOpenAIRequestAndResponse(t *testing.T) {
	t.Parallel()

	fixture, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "groq_chat_response.json"))
	if err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/openai/v1/chat/completions" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer groq-test-key" {
			t.Fatalf("unexpected auth header: %q", got)
		}

		var req map[string]any
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		if req["model"] != "llama-3.3-70b-versatile" {
			t.Fatalf("unexpected model: %#v", req["model"])
		}
		if req["stream"] != false {
			t.Fatalf("unexpected stream flag: %#v", req["stream"])
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(fixture)
	}))
	defer server.Close()

	provider := NewGroq(HTTPConfig{
		BaseURL:    server.URL,
		APIKey:     "groq-test-key",
		HTTPClient: server.Client(),
	})

	resp, err := provider.Chat(context.Background(), ChatRequest{
		Model: "llama-3.3-70b-versatile",
		Messages: []Message{
			{Role: "user", Content: "Say hello"},
		},
		MaxTokens: 64,
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Model != "llama-3.3-70b-versatile" {
		t.Fatalf("unexpected model: %q", resp.Model)
	}
	if got := resp.Choices[0].Message.Content; got != "Hello from Groq." {
		t.Fatalf("unexpected content: %q", got)
	}
	if resp.Usage.InputTokens != 18 || resp.Usage.OutputTokens != 7 || resp.Usage.TotalTokens != 25 {
		t.Fatalf("unexpected usage: %+v", resp.Usage)
	}
}

func TestGroqChatStream_ParsesSSEChunks(t *testing.T) {
	t.Parallel()

	fixture, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "groq_chat_stream.txt"))
	if err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write(fixture)
	}))
	defer server.Close()

	provider := NewGroq(HTTPConfig{
		BaseURL:    server.URL,
		APIKey:     "groq-test-key",
		HTTPClient: server.Client(),
	})

	stream, err := provider.ChatStream(context.Background(), ChatRequest{
		Model: "llama-3.3-70b-versatile",
		Messages: []Message{
			{Role: "user", Content: "Say hello"},
		},
		MaxTokens: 64,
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

	if got := text.String(); got != "Hello from Groq stream." {
		t.Fatalf("unexpected streamed text: %q", got)
	}
	if finalUsage == nil {
		t.Fatal("expected final usage event")
	}
	if finalUsage.InputTokens != 19 || finalUsage.OutputTokens != 5 || finalUsage.TotalTokens != 24 {
		t.Fatalf("unexpected final usage: %+v", *finalUsage)
	}
}
