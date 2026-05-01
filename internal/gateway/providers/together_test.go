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

func TestTogetherChat_TranslatesOpenAIRequestAndResponse(t *testing.T) {
	t.Parallel()

	fixture, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "together_chat_response.json"))
	if err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer together-test-key" {
			t.Fatalf("unexpected auth header: %q", got)
		}

		var req map[string]any
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		if req["model"] != "meta-llama/Llama-3.3-70B-Instruct-Turbo-Free" {
			t.Fatalf("unexpected model: %#v", req["model"])
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(fixture)
	}))
	defer server.Close()

	provider := NewTogether(HTTPConfig{
		BaseURL:    server.URL,
		APIKey:     "together-test-key",
		HTTPClient: server.Client(),
	})

	resp, err := provider.Chat(context.Background(), ChatRequest{
		Model: "meta-llama/Llama-3.3-70B-Instruct-Turbo-Free",
		Messages: []Message{
			{Role: "user", Content: "Say hello"},
		},
		MaxTokens: 64,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := resp.Choices[0].Message.Content; got != "Hello from Together." {
		t.Fatalf("unexpected content: %q", got)
	}
	if resp.Usage.InputTokens != 20 || resp.Usage.OutputTokens != 6 || resp.Usage.TotalTokens != 26 {
		t.Fatalf("unexpected usage: %+v", resp.Usage)
	}
}

func TestTogetherChatStream_ParsesSSEChunks(t *testing.T) {
	t.Parallel()

	fixture, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "together_chat_stream.txt"))
	if err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write(fixture)
	}))
	defer server.Close()

	provider := NewTogether(HTTPConfig{
		BaseURL:    server.URL,
		APIKey:     "together-test-key",
		HTTPClient: server.Client(),
	})

	stream, err := provider.ChatStream(context.Background(), ChatRequest{
		Model: "meta-llama/Llama-3.3-70B-Instruct-Turbo-Free",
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

	if got := text.String(); got != "Hello from Together stream." {
		t.Fatalf("unexpected streamed text: %q", got)
	}
	if finalUsage == nil {
		t.Fatal("expected final usage event")
	}
	if finalUsage.InputTokens != 21 || finalUsage.OutputTokens != 5 || finalUsage.TotalTokens != 26 {
		t.Fatalf("unexpected final usage: %+v", *finalUsage)
	}
}
