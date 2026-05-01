package providers

import (
	"context"
	"reflect"
	"testing"
)

type stubProvider struct {
	name string
}

func (s stubProvider) Name() string {
	return s.name
}

func (s stubProvider) Chat(context.Context, ChatRequest) (ChatResponse, error) {
	return ChatResponse{}, nil
}

func (s stubProvider) ChatStream(context.Context, ChatRequest) (<-chan StreamEvent, error) {
	ch := make(chan StreamEvent)
	close(ch)
	return ch, nil
}

func TestRegistryResolve_ReturnsProviderAndModelMetadata(t *testing.T) {
	table, err := LoadPricing(pricingConfigPath(t))
	if err != nil {
		t.Fatal(err)
	}

	registry, err := NewRegistry(table, map[string]Provider{
		"groq":     stubProvider{name: "groq"},
		"together": stubProvider{name: "together"},
		"gemini":   stubProvider{name: "gemini"},
	})
	if err != nil {
		t.Fatal(err)
	}

	resolved, err := registry.Resolve("groq/llama-3.3-70b")
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Provider.Name() != "groq" {
		t.Fatalf("want provider groq, got %q", resolved.Provider.Name())
	}
	if resolved.CanonicalModel != "groq/llama-3.3-70b" {
		t.Fatalf("unexpected canonical model: %q", resolved.CanonicalModel)
	}
	if resolved.UpstreamModel != "llama-3.3-70b-versatile" {
		t.Fatalf("unexpected upstream model: %q", resolved.UpstreamModel)
	}
	if resolved.Pricing.InputPerMillion != 0.59 {
		t.Fatalf("unexpected pricing: %+v", resolved.Pricing)
	}
}

func TestRegistryResolve_RejectsUnknownModel(t *testing.T) {
	table, err := LoadPricing(pricingConfigPath(t))
	if err != nil {
		t.Fatal(err)
	}

	registry, err := NewRegistry(table, map[string]Provider{
		"groq":     stubProvider{name: "groq"},
		"together": stubProvider{name: "together"},
		"gemini":   stubProvider{name: "gemini"},
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := registry.Resolve("groq/not-real"); err == nil {
		t.Fatal("expected unknown model to fail")
	}
}

func TestRegistryModels_ReturnsSortedCanonicalNames(t *testing.T) {
	table, err := LoadPricing(pricingConfigPath(t))
	if err != nil {
		t.Fatal(err)
	}

	registry, err := NewRegistry(table, map[string]Provider{
		"groq":     stubProvider{name: "groq"},
		"together": stubProvider{name: "together"},
		"gemini":   stubProvider{name: "gemini"},
	})
	if err != nil {
		t.Fatal(err)
	}

	got := registry.Models()
	want := []string{
		"gemini/gemini-2.0-flash",
		"groq/llama-3.3-70b",
		"together/llama-3.3-70b",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected model list: got=%v want=%v", got, want)
	}
}
