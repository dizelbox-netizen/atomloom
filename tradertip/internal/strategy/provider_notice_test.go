package strategy

import (
	"strings"
	"testing"
)

func TestProviderNoticeFailureHasSafeAggregateReason(t *testing.T) {
	for _, route := range providerSelectionRoutes() {
		t.Run(route.name, func(t *testing.T) {
			s := NewSet(SetConfig{Enabled: map[string]bool{AIStrategyName: true}})
			s.SetAISignal(func(string) Result { panic("private-provider-notice-marker") })
			rows := route.run(s)
			signal, score, reason := s.AggregateFrom(rows)
			if signal != Hold || score != 0 || !strings.Contains(reason, "NO_TRADE") || !strings.Contains(reason, AIStrategyName) || strings.Contains(reason, "private-provider-notice-marker") {
				t.Fatal("safe provider failure disappeared from aggregate", signal, score, reason)
			}
		})
	}
}

func TestProviderNoticeHealthySourceKeepsSignalWithVisibleDegradation(t *testing.T) {
	s := NewSet(SetConfig{Enabled: map[string]bool{AIStrategyName: true, AIProgName: true}})
	s.SetAISignal(func(string) Result { panic("private-provider-notice-marker") })
	s.SetAIProgSignal(func(string) Result { return Result{Name: AIProgName, Signal: Buy, Score: .6, Fired: true} })
	rows := s.EvaluateAllForTicker(nil, "SBER")
	signal, score, reason := s.AggregateFrom(rows)
	if signal != Buy || score != .6 || !strings.Contains(reason, AIStrategyName) || !strings.Contains(reason, AIProgName) || strings.HasPrefix(reason, "NO_TRADE") {
		t.Fatal("healthy source changed or failed source was hidden", signal, score, reason)
	}
}

func TestProviderNoticeDoesNotParseUntrustedNeutralDetail(t *testing.T) {
	s := NewSet(SetConfig{Enabled: map[string]bool{AIStrategyName: true}})
	s.SetAISignal(func(string) Result {
		return Result{Name: AIStrategyName, Signal: Hold, Score: .2, Detail: "NO_TRADE: private-untrusted-detail-marker"}
	})
	rows := s.EvaluateAllForTicker(nil, "SBER")
	signal, score, reason := s.AggregateFrom(rows)
	if signal != Hold || score != .2 || reason != "" {
		t.Fatal("free-form detail became an asserted provider failure", signal, score, reason)
	}
}
