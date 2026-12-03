package strategy

import "sync"

// SetAI2Signals binds module and forecast to one observation per evaluation.
// The selected callback is owned by that evaluation, even if replaced while
// another external provider is running. It never caches across evaluations.
// nil disables both sources. Individual setters remain explicit overrides.
func (s *Set) SetAI2Signals(pair func(string) (Result, Result)) {
	s.mu.Lock()
	s.ai2Pair, s.ai2, s.ai2Prog = pair, nil, nil
	delete(s.providerAdapters, AI2StrategyName)
	delete(s.providerAdapters, AI2ProgName)
	s.mu.Unlock()
}

// Caller holds s.mu. Preserve the other component when an old single-source
// setter overrides a paired registration. This explicitly returns to the old
// independent-callback contract; production registers the pair as one unit.
func (s *Set) detachAI2PairLocked() {
	pair := s.ai2Pair
	if pair == nil {
		return
	}
	s.ai2 = func(ticker string) Result { m, _ := pair(ticker); return m }
	s.ai2Prog = func(ticker string) Result { _, p := pair(ticker); return p }
	s.ai2Pair = nil
	delete(s.providerAdapters, AI2StrategyName)
	delete(s.providerAdapters, AI2ProgName)
}

func ai2PairProviders(ticker string, pair func(string) (Result, Result)) (externalProvider, externalProvider) {
	var once sync.Once
	var module, forecast Result
	read := func() {
		once.Do(func() {
			// Catch here so both projections receive a bounded failure, rather
			// than recovering only the first callback and leaving half a result.
			defer func() {
				if recover() != nil {
					module = providerHold(AI2StrategyName, "provider_failure")
					forecast = providerHold(AI2ProgName, "provider_failure")
				}
			}()
			module, forecast = pair(ticker)
		})
	}
	return externalProvider{AI2StrategyName, func(string) Result { read(); return module }},
		externalProvider{AI2ProgName, func(string) Result { read(); return forecast }}
}
