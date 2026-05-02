package stream

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/habibalfauzan1/throttle/internal/gateway/providers"
)

var ErrStreamIncomplete = errors.New("stream ended before done marker")

type openAIChunk struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	Model   string `json:"model"`
	Choices []struct {
		Index int `json:"index"`
		Delta struct {
			Role    string `json:"role,omitempty"`
			Content string `json:"content,omitempty"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason,omitempty"`
	} `json:"choices"`
}

func ForwardChatCompletions(w http.ResponseWriter, model string, events <-chan providers.StreamEvent) (providers.Usage, error) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	flusher, _ := w.(http.Flusher)
	firstChunk := true
	var finalUsage providers.Usage

	for event := range events {
		if event.Err != nil {
			return finalUsage, event.Err
		}
		if event.Usage != nil {
			finalUsage = *event.Usage
		}
		if event.Done {
			if _, err := fmt.Fprint(w, "data: [DONE]\n\n"); err != nil {
				return finalUsage, err
			}
			if flusher != nil {
				flusher.Flush()
			}
			return finalUsage, nil
		}
		if event.Delta == "" && event.FinishReason == "" {
			continue
		}

		chunk := openAIChunk{
			ID:     "chatcmpl-stream",
			Object: "chat.completion.chunk",
			Model:  model,
			Choices: []struct {
				Index int `json:"index"`
				Delta struct {
					Role    string `json:"role,omitempty"`
					Content string `json:"content,omitempty"`
				} `json:"delta"`
				FinishReason string `json:"finish_reason,omitempty"`
			}{
				{Index: 0, FinishReason: event.FinishReason},
			},
		}
		if firstChunk {
			chunk.Choices[0].Delta.Role = "assistant"
			firstChunk = false
		}
		chunk.Choices[0].Delta.Content = event.Delta

		raw, err := json.Marshal(chunk)
		if err != nil {
			return finalUsage, err
		}
		if _, err := fmt.Fprintf(w, "data: %s\n\n", raw); err != nil {
			return finalUsage, err
		}
		if flusher != nil {
			flusher.Flush()
		}
	}

	return finalUsage, ErrStreamIncomplete
}
