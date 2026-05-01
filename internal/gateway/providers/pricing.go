package providers

import (
	"fmt"
	"os"
	"slices"

	"gopkg.in/yaml.v3"
)

type ModelPricing struct {
	Provider         string  `yaml:"provider"`
	UpstreamModel    string  `yaml:"upstream_model"`
	InputPerMillion  float64 `yaml:"input_per_million"`
	OutputPerMillion float64 `yaml:"output_per_million"`
}

type PricingTable struct {
	models map[string]ModelPricing
}

type pricingFile struct {
	Models map[string]ModelPricing `yaml:"models"`
}

func LoadPricing(path string) (PricingTable, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return PricingTable{}, fmt.Errorf("read pricing file: %w", err)
	}

	var file pricingFile
	if err := yaml.Unmarshal(raw, &file); err != nil {
		return PricingTable{}, fmt.Errorf("decode pricing yaml: %w", err)
	}
	if len(file.Models) == 0 {
		return PricingTable{}, fmt.Errorf("pricing file has no models")
	}

	table := PricingTable{models: make(map[string]ModelPricing, len(file.Models))}
	for name, model := range file.Models {
		if err := validateModelPricing(name, model); err != nil {
			return PricingTable{}, err
		}
		table.models[name] = model
	}

	return table, nil
}

func (t PricingTable) Lookup(model string) (ModelPricing, bool) {
	if t.models == nil {
		return ModelPricing{}, false
	}
	p, ok := t.models[model]
	return p, ok
}

func (t PricingTable) Names() []string {
	if t.models == nil {
		return nil
	}
	names := make([]string, 0, len(t.models))
	for name := range t.models {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func validateModelPricing(name string, model ModelPricing) error {
	if name == "" {
		return fmt.Errorf("pricing model name is required")
	}
	if model.Provider == "" {
		return fmt.Errorf("pricing model %q missing provider", name)
	}
	if model.UpstreamModel == "" {
		return fmt.Errorf("pricing model %q missing upstream model", name)
	}
	if model.InputPerMillion < 0 || model.OutputPerMillion < 0 {
		return fmt.Errorf("pricing model %q cannot have negative prices", name)
	}
	return nil
}
