package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rs/zerolog"

	"github.com/habibalfauzan1/throttle/internal/gateway/oauth"
	"github.com/habibalfauzan1/throttle/internal/gateway/providers"
)

type stubModelLister struct {
	models []string
}

func (s stubModelLister) Models() []string {
	return s.models
}

func (s stubModelLister) Resolve(model string) (providers.ResolvedModel, error) {
	return providers.ResolvedModel{}, nil
}

func TestModels_ReturnsCanonicalModelList(t *testing.T) {
	srv := &Server{
		Resolver: stubLookup{},
		GithubOA: &oauth.GithubHandler{},
		Logger:   zerolog.Nop(),
		Registry: stubModelLister{models: []string{
			"gemini/gemini-2.0-flash",
			"groq/llama-3.3-70b",
		}},
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	srv.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d body=%s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Object string `json:"object"`
		Data   []struct {
			ID     string `json:"id"`
			Object string `json:"object"`
		} `json:"data"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if resp.Object != "list" {
		t.Fatalf("unexpected object: %q", resp.Object)
	}
	if len(resp.Data) != 2 || resp.Data[0].ID != "gemini/gemini-2.0-flash" || resp.Data[1].ID != "groq/llama-3.3-70b" {
		t.Fatalf("unexpected response: %+v", resp)
	}
}
