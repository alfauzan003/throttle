package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

type openAICompatibleProvider struct {
	name     string
	baseURL  *url.URL
	apiKey   string
	client   *http.Client
	chatPath string
}

type openAIChatRequest struct {
	Model       string    `json:"model"`
	Messages    []Message `json:"messages"`
	MaxTokens   int       `json:"max_tokens,omitempty"`
	Temperature float64   `json:"temperature,omitempty"`
	Stream      bool      `json:"stream"`
}

type openAIChatResponse struct {
	ID      string `json:"id"`
	Model   string `json:"model"`
	Choices []struct {
		Index        int `json:"index"`
		Message      struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
}

type openAIChunk struct {
	Choices []struct {
		Delta struct {
			Content string `json:"content"`
		} `json:"delta"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
}

func NewGroq(cfg HTTPConfig) Provider {
	return newOpenAICompatibleProvider("groq", cfg, "/openai/v1/chat/completions")
}

func NewTogether(cfg HTTPConfig) Provider {
	return newOpenAICompatibleProvider("together", cfg, "/v1/chat/completions")
}

func newOpenAICompatibleProvider(name string, cfg HTTPConfig, chatPath string) Provider {
	parsed, _ := url.Parse(cfg.BaseURL)
	return &openAICompatibleProvider{
		name:     name,
		baseURL:  parsed,
		apiKey:   cfg.APIKey,
		client:   cfg.client(),
		chatPath: chatPath,
	}
}

func (p *openAICompatibleProvider) Name() string {
	return p.name
}

func (p *openAICompatibleProvider) Chat(ctx context.Context, req ChatRequest) (ChatResponse, error) {
	resp, err := sendJSON(ctx, p.client, http.MethodPost, joinURL(p.baseURL, p.chatPath), map[string]string{
		"Authorization": "Bearer " + p.apiKey,
	}, openAIChatRequest{
		Model:       req.Model,
		Messages:    req.Messages,
		MaxTokens:   req.MaxTokens,
		Temperature: req.Temperature,
		Stream:      false,
	})
	if err != nil {
		return ChatResponse{}, err
	}

	var raw openAIChatResponse
	if err := decodeJSONResponse(resp, &raw); err != nil {
		return ChatResponse{}, err
	}
	return convertOpenAIResponse(raw), nil
}

func (p *openAICompatibleProvider) ChatStream(ctx context.Context, req ChatRequest) (<-chan StreamEvent, error) {
	resp, err := sendJSON(ctx, p.client, http.MethodPost, joinURL(p.baseURL, p.chatPath), map[string]string{
		"Authorization": "Bearer " + p.apiKey,
	}, openAIChatRequest{
		Model:       req.Model,
		Messages:    req.Messages,
		MaxTokens:   req.MaxTokens,
		Temperature: req.Temperature,
		Stream:      true,
	})
	if err != nil {
		return nil, err
	}

	return streamSSE(resp.Body, func(payload []byte) (StreamEvent, error) {
		var chunk openAIChunk
		if err := json.Unmarshal(payload, &chunk); err != nil {
			return StreamEvent{}, fmt.Errorf("decode openai chunk: %w", err)
		}

		event := StreamEvent{}
		if len(chunk.Choices) > 0 {
			event.Delta = chunk.Choices[0].Delta.Content
			if chunk.Choices[0].FinishReason != nil {
				event.FinishReason = *chunk.Choices[0].FinishReason
			}
		}
		if chunk.Usage != nil {
			event.Usage = &Usage{
				InputTokens:  chunk.Usage.PromptTokens,
				OutputTokens: chunk.Usage.CompletionTokens,
				TotalTokens:  chunk.Usage.TotalTokens,
			}
		}
		return event, nil
	}), nil
}

func convertOpenAIResponse(raw openAIChatResponse) ChatResponse {
	choices := make([]ChatChoice, 0, len(raw.Choices))
	for _, choice := range raw.Choices {
		choices = append(choices, ChatChoice{
			Index: choice.Index,
			Message: Message{
				Role:    choice.Message.Role,
				Content: choice.Message.Content,
			},
			FinishReason: choice.FinishReason,
		})
	}

	return ChatResponse{
		ID:      raw.ID,
		Model:   raw.Model,
		Choices: choices,
		Usage: Usage{
			InputTokens:  raw.Usage.PromptTokens,
			OutputTokens: raw.Usage.CompletionTokens,
			TotalTokens:  raw.Usage.TotalTokens,
		},
	}
}
