package strategy

// A receipt is opaque at the strategy boundary. The native consumer verifier,
// not this setter or a model, must validate its contents and provenance.
const MaxProviderObservation = 2 << 20

func WithProviderObservation(result Result, receipt string) Result {
	result.providerObservation = ""
	if (result.Name == AI2StrategyName || result.Name == AI2ProgName) && len(receipt) <= MaxProviderObservation {
		result.providerObservation = receipt
	}
	return result
}

// Return only the single immutable observation shared by the selected pair.
// A disabled source contributes neither a result nor evidence. No callback,
// global cache, provider read, model lock or Detail parsing occurs here.
func (s *Set) AI2ObservationFrom(results []Result) string {
	var found string
	for _, result := range results {
		if result.Name != AI2StrategyName && result.Name != AI2ProgName {
			continue
		}
		if result.providerObservation == "" {
			continue
		}
		if found != "" && found != result.providerObservation {
			return ""
		}
		found = result.providerObservation
	}
	return found
}

// Independent evidence channel for the native tabular recommendation. Keeping
// it separate preserves AI2's paired-receipt contract and public Result JSON.
func WithAIRecommendationObservation(result Result, receipt, model string) Result {
	result.aiRecommendationObservation, result.aiRecommendationModel = "", ""
	if result.Name == AIStrategyName && len(receipt) <= 512<<10 && len(model) <= 8<<20 {
		result.aiRecommendationObservation, result.aiRecommendationModel = receipt, model
	}
	return result
}
func (s *Set) AIRecommendationObservationFrom(results []Result) (string, string) {
	var receipt, model string
	for _, r := range results {
		if r.Name != AIStrategyName || r.aiRecommendationObservation == "" {
			continue
		}
		if receipt != "" {
			return "", ""
		}
		receipt, model = r.aiRecommendationObservation, r.aiRecommendationModel
	}
	return receipt, model
}

func WithForecastObservation(result Result, receipt, parameters string) Result {
	result.forecastObservation, result.forecastParameters = "", ""
	if result.Name == AIProgName && len(receipt) <= 16<<20 && len(parameters) <= 64<<20 {
		result.forecastObservation, result.forecastParameters = receipt, parameters
	}
	return result
}
func (s *Set) ForecastObservationFrom(results []Result) (string, string) {
	var receipt, parameters string
	for _, r := range results {
		if r.Name != AIProgName || r.forecastObservation == "" {
			continue
		}
		if receipt != "" {
			return "", ""
		}
		receipt, parameters = r.forecastObservation, r.forecastParameters
	}
	return receipt, parameters
}
