package strategy

// ActiveProviderNames reports the external strategies enabled for evaluation.
// It does not read or invoke their models.
func (s *Set) ActiveProviderNames() []string {
	providers := s.selectedProviders("")
	names := make([]string, 0, len(providers))
	for _, provider := range providers {
		names = append(names, provider.name)
	}
	return names
}

// selectedProviders owns one view of the active callback list. A provider may
// replace another provider while being called; that replacement applies to the
// next evaluation. No Set lock is held across external code. The functions'
// own mutable models/inputs are not frozen by copying function values.
func (s *Set) selectedProviders(ticker string) []externalProvider {
	s.mu.RLock()
	defer s.mu.RUnlock()
	providers := []externalProvider{
		{AIStrategyName, s.ai}, {AIProgName, s.aiProg},
		{AI2StrategyName, s.ai2}, {AI2ProgName, s.ai2Prog},
	}
	if s.ai2Pair != nil {
		providers[2], providers[3] = ai2PairProviders(ticker, s.ai2Pair)
	}
	selected := make([]externalProvider, 0, len(providers))
	for _, provider := range providers {
		if provider.call != nil && (len(s.enabled) == 0 || s.enabled[provider.name]) {
			selected = append(selected, provider)
		}
	}
	return selected
}

func appendProviderResults(results []Result, ticker string, providers []externalProvider) []Result {
	for _, provider := range providers {
		results = append(results, provider.evaluate(ticker))
	}
	return results
}
