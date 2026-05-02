package stream

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/habibalfauzan1/throttle/internal/gateway/providers"
)

func TestForwardChatCompletions_WritesOpenAIStyleSSE(t *testing.T) {
	rec := httptest.NewRecorder()
	events := make(chan providers.StreamEvent, 4)
	events <- providers.StreamEvent{Delta: "Hello"}
	events <- providers.StreamEvent{Delta: " there"}
	events <- providers.StreamEvent{FinishReason: "stop", Usage: &providers.Usage{InputTokens: 21, OutputTokens: 4, TotalTokens: 25}}
	events <- providers.StreamEvent{Done: true}
	close(events)

	usage, err := ForwardChatCompletions(rec, "groq/llama-3.3-70b", events)
	if err != nil {
		t.Fatal(err)
	}
	if usage.InputTokens != 21 || usage.OutputTokens != 4 || usage.TotalTokens != 25 {
		t.Fatalf("unexpected usage: %+v", usage)
	}

	body := rec.Body.String()
	if !strings.Contains(body, `data: {"id":"chatcmpl-stream","object":"chat.completion.chunk","model":"groq/llama-3.3-70b"`) {
		t.Fatalf("unexpected first chunk: %s", body)
	}
	if !strings.Contains(body, `"content":"Hello"`) || !strings.Contains(body, `"content":" there"`) {
		t.Fatalf("missing content deltas: %s", body)
	}
	if !strings.Contains(body, `"finish_reason":"stop"`) {
		t.Fatalf("missing finish_reason chunk: %s", body)
	}
	if !strings.Contains(body, "data: [DONE]") {
		t.Fatalf("missing done marker: %s", body)
	}
}

func TestForwardChatCompletions_ReturnsErrorWhenStreamEndsWithoutDone(t *testing.T) {
	rec := httptest.NewRecorder()
	events := make(chan providers.StreamEvent, 1)
	events <- providers.StreamEvent{Delta: "partial"}
	close(events)

	_, err := ForwardChatCompletions(rec, "groq/llama-3.3-70b", events)
	if err == nil {
		t.Fatal("expected error for truncated stream")
	}
}
