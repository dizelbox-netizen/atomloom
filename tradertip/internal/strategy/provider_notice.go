package strategy

import "strings"

// ProviderIssue describes a failure of one source, not permission to trade or
// a veto against other independent sources. Details never contain raw errors.
type ProviderIssue struct {
	Source string `json:"source"`
	Code   string `json:"code"`
	Detail string `json:"detail"`
}

func providerIssueDetail(code string) string {
	switch code {
	case "provider_inputs_after_request":
		return "данные модели доступны позже момента сигнала"
	case "provider_source_unavailable":
		return "источник прогноза не прошёл проверку доступности"
	case "provider_failure":
		return "сбой источника сигнала"
	case "provider_result_invalid":
		return "некорректный результат источника сигнала"
	case "provider_direction_invalid":
		return "направление и сила сигнала не согласованы"
	case "provider_state_invalid":
		return "направление и состояние сигнала не согласованы"
	default:
		return ""
	}
}

// Private evidence comes only from this package's checked provider boundary;
// no interpretation of a callback's arbitrary Detail string is performed.
func (s *Set) ProviderIssuesFrom(results []Result) []ProviderIssue {
	var issues []ProviderIssue
	for _, result := range results {
		switch result.Name {
		case AIStrategyName, AIProgName, AI2StrategyName, AI2ProgName:
		default:
			continue
		}
		if detail := providerIssueDetail(result.providerIssue); detail != "" {
			issues = append(issues, ProviderIssue{Source: result.Name, Code: result.providerIssue, Detail: detail})
		}
	}
	return issues
}

func (s *Set) providerReason(results []Result, signal Signal, reason string) string {
	issues := s.ProviderIssuesFrom(results)
	if len(issues) == 0 {
		return reason
	}
	parts := make([]string, 0, len(issues))
	for _, issue := range issues {
		parts = append(parts, issue.Source+" — "+issue.Detail)
	}
	if signal == Hold && reason == "" {
		return "NO_TRADE: " + strings.Join(parts, "; ")
	}
	return reason + " | Недоступные источники: " + strings.Join(parts, "; ")
}

// UnavailableProviderResult creates only a neutral, checked refusal. Arbitrary
// detail strings and unknown source names cannot create a trusted issue notice.
func UnavailableProviderResult(name, code string) Result {
	switch name {
	case AIStrategyName, AIProgName, AI2StrategyName, AI2ProgName:
	default:
		return Result{Name: name, Signal: Hold}
	}
	switch code {
	case "provider_inputs_after_request", "provider_source_unavailable":
		return providerHold(name, code)
	default:
		return Result{Name: name, Signal: Hold}
	}
}
