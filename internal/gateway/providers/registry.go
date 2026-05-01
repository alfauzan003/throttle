package providers

import "fmt"

type Registry struct {
	pricing   PricingTable
	providers map[string]Provider
}

type ResolvedModel struct {
	Provider       Provider
	CanonicalModel string
	UpstreamModel  string
	Pricing        ModelPricing
}

func NewRegistry(pricing PricingTable, providers map[string]Provider) (*Registry, error) {
	if len(providers) == 0 {
		return nil, fmt.Errorf("at least one provider is required")
	}
	for name, provider := range providers {
		if provider == nil {
			return nil, fmt.Errorf("provider %q is nil", name)
		}
	}

	copyMap := make(map[string]Provider, len(providers))
	for name, provider := range providers {
		copyMap[name] = provider
	}

	return &Registry{
		pricing:   pricing,
		providers: copyMap,
	}, nil
}

func (r *Registry) Resolve(model string) (ResolvedModel, error) {
	pricing, ok := r.pricing.Lookup(model)
	if !ok {
		return ResolvedModel{}, fmt.Errorf("unknown model %q", model)
	}

	provider, ok := r.providers[pricing.Provider]
	if !ok {
		return ResolvedModel{}, fmt.Errorf("provider %q is not registered", pricing.Provider)
	}

	return ResolvedModel{
		Provider:       provider,
		CanonicalModel: model,
		UpstreamModel:  pricing.UpstreamModel,
		Pricing:        pricing,
	}, nil
}

func (r *Registry) Models() []string {
	return r.pricing.Names()
}
