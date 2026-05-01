package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

type geminiProvider struct {
	baseURL *url.URL
	apiKey  string
	client  *http.Client
}

type geminiRequest struct {
	Contents []geminiContent `json:"contents"`
	GenerationConfig struct {
		MaxOutputTokens int `json:"maxOutputTokens,omitempty"`
		Temperature     float64 `json:"temperature,omitempty"`
	} `json:"generationConfig,omitempty"`
}

type geminiContent struct {
	Role  string `json:"role"`
	Parts []struct {
		Text string `json:"text"`
	} `json:"parts"`
}

type geminiResponse struct {
	Candidates []struct {
		Content struct {
			Role  string `json:"role"`
			Parts []struct {
				Text string `json:"text"`
			} `json:"parts"`
		} `json:"content"`
		FinishReason string `json:"finishReason"`
		Index        int    `json:"index"`
	} `json:"candidates"`
	UsageMetadata struct {
		PromptTokenCount     int `json:"promptTokenCount"`
		CandidatesTokenCount int `json:"candidatesTokenCount"`
		TotalTokenCount      int `json:"totalTokenCount"`
	} `json:"usageMetadata"`
	ModelVersion string `json:"modelVersion"`
}

type geminiStreamChunk geminiResponse

func NewGemini(cfg HTTPConfig) Provider {
	parsed, _ := url.Parse(cfg.BaseURL)
	return &geminiProvider{
		baseURL: parsed,
		apiKey:  cfg.APIKey,
		client:  cfg.client(),
	}
}

func (p *geminiProvider) Name() string {
	return "gemini"
}

func (p *geminiProvider) Chat(ctx context.Context, req ChatRequest) (ChatResponse, error) {
	endpoint := joinURL(p.baseURL, "/v1beta/models/"+req.Model+":generateContent")
	resp, err := sendJSON(ctx, p.client, http.MethodPost, endpoint+"?key="+url.QueryEscape(p.apiKey), nil, buildGeminiRequest(req))
	if err != nil {
		return ChatResponse{}, err
	}

	var raw geminiResponse
	if err := decodeJSONResponse(resp, &raw); err != nil {
		return ChatResponse{}, err
	}
	return convertGeminiResponse(raw), nil
}

func (p *geminiProvider) ChatStream(ctx context.Context, req ChatRequest) (<-chan StreamEvent, error) {
	endpoint := joinURL(p.baseURL, "/v1beta/models/"+req.Model+":streamGenerateContent")
	query := "?alt=sse&key=" + url.QueryEscape(p.apiKey)
	resp, err := sendJSON(ctx, p.client, http.MethodPost, endpoint+query, nil, buildGeminiRequest(req))
	if err != nil {
		return nil, err
	}

	return streamSSE(resp.Body, func(payload []byte) (StreamEvent, error) {
		var chunk geminiStreamChunk
		if err := json.Unmarshal(payload, &chunk); err != nil {
			return StreamEvent{}, fmt.Errorf("decode gemini chunk: %w", err)
		}

		event := StreamEvent{}
		if len(chunk.Candidates) > 0 {
			event.Delta = geminiText(chunk.Candidates[0].Content.Parts)
			event.FinishReason = chunk.Candidates[0].FinishReason
		}
		if chunk.UsageMetadata.TotalTokenCount > 0 {
			event.Usage = &Usage{
				InputTokens:  chunk.UsageMetadata.PromptTokenCount,
				OutputTokens: chunk.UsageMetadata.CandidatesTokenCount,
				TotalTokens:  chunk.UsageMetadata.TotalTokenCount,
			}
		}
		return event, nil
	}), nil
}

func buildGeminiRequest(req ChatRequest) geminiRequest {
	out := geminiRequest{
		Contents: make([]geminiContent, 0, len(req.Messages)),
	}
	if req.MaxTokens > 0 {
		out.GenerationConfig.MaxOutputTokens = req.MaxTokens
	}
	if req.Temperature != 0 {
		out.GenerationConfig.Temperature = req.Temperature
	}

	for _, message := range req.Messages {
		role := message.Role
		if role == "assistant" {
			role = "model"
		}
		if role == "system" {
			role = "user"
		}

		part := struct {
			Text string `json:"text"`
		}{Text: message.Content}
		out.Contents = append(out.Contents, geminiContent{
			Role:  role,
			Parts: []struct{ Text string `json:"text"` }{part},
		})
	}

	return out
}

func convertGeminiResponse(raw geminiResponse) ChatResponse {
	choices := make([]ChatChoice, 0, len(raw.Candidates))
	for _, candidate := range raw.Candidates {
		choices = append(choices, ChatChoice{
			Index: candidate.Index,
			Message: Message{
				Role:    "assistant",
				Content: geminiText(candidate.Content.Parts),
			},
			FinishReason: candidate.FinishReason,
		})
	}

	return ChatResponse{
		Model:   raw.ModelVersion,
		Choices: choices,
		Usage: Usage{
			InputTokens:  raw.UsageMetadata.PromptTokenCount,
			OutputTokens: raw.UsageMetadata.CandidatesTokenCount,
			TotalTokens:  raw.UsageMetadata.TotalTokenCount,
		},
	}
}

func geminiText(parts []struct{ Text string `json:"text"` }) string {
	text := ""
	for _, part := range parts {
		text += part.Text
	}
	return text
}
