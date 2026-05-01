package estimate

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/habibalfauzan1/throttle/internal/gateway/providers"
)

func TestCountMessages_FallsBackForUnknownModel(t *testing.T) {
	count, err := CountMessages("unknown-model", []providers.Message{
		{Role: "user", Content: "Count these tokens please."},
	})
	if err != nil {
		t.Fatal(err)
	}
	if count <= 0 {
		t.Fatalf("expected positive token count, got %d", count)
	}
}

func TestCost_UsesPricingTableAndMaxTokens(t *testing.T) {
	table, err := providers.LoadPricing(filepath.Join("..", "..", "..", "config", "pricing.yaml"))
	if err != nil {
		t.Fatal(err)
	}

	estimate, err := Cost(table, "groq/llama-3.3-70b", []providers.Message{
		{Role: "system", Content: "You are concise."},
		{Role: "user", Content: "Say hello in one sentence."},
	}, 64)
	if err != nil {
		t.Fatal(err)
	}

	if estimate.InputTokens <= 0 {
		t.Fatalf("expected positive input token count, got %d", estimate.InputTokens)
	}
	if estimate.OutputTokens != 64 {
		t.Fatalf("want output token count 64, got %d", estimate.OutputTokens)
	}

	want := (float64(estimate.InputTokens)*0.59 + float64(64)*0.79) / 1_000_000
	if math.Abs(estimate.CostUSD-want) > 1e-12 {
		t.Fatalf("unexpected cost: got %.12f want %.12f", estimate.CostUSD, want)
	}
}

func TestCost_RejectsUnknownPricingModel(t *testing.T) {
	table, err := providers.LoadPricing(filepath.Join("..", "..", "..", "config", "pricing.yaml"))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := Cost(table, "groq/not-real", []providers.Message{{Role: "user", Content: "Hi"}}, 16); err == nil {
		t.Fatal("expected missing pricing model to fail")
	}
}
