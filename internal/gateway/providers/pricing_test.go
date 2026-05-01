package providers

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadPricing_LoadsCanonicalModels(t *testing.T) {
	table, err := LoadPricing(pricingConfigPath(t))
	if err != nil {
		t.Fatal(err)
	}

	model, ok := table.Lookup("groq/llama-3.3-70b")
	if !ok {
		t.Fatal("expected groq/llama-3.3-70b to exist")
	}
	if model.Provider != "groq" {
		t.Fatalf("want provider groq, got %q", model.Provider)
	}
	if model.UpstreamModel != "llama-3.3-70b-versatile" {
		t.Fatalf("want upstream model llama-3.3-70b-versatile, got %q", model.UpstreamModel)
	}
	if model.InputPerMillion != 0.59 || model.OutputPerMillion != 0.79 {
		t.Fatalf("unexpected pricing: %+v", model)
	}
}

func TestLoadPricing_RejectsInvalidEntry(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "pricing.yaml")
	err := os.WriteFile(path, []byte(`
models:
  bad/model:
    provider: ""
    upstream_model: ""
    input_per_million: -1
    output_per_million: 0
`), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := LoadPricing(path); err == nil {
		t.Fatal("expected invalid pricing config to fail")
	}
}

func pricingConfigPath(t *testing.T) string {
	t.Helper()
	return filepath.Join("..", "..", "..", "config", "pricing.yaml")
}
