package main

import (
	"reflect"
	"strings"
	"testing"

	"tradertip/internal/strategy"
)

func TestStartupSelectionUnknownOrMalformedNamesFailClosed(t *testing.T) {
	for _, test := range []struct{ include, exclude, flag string }{
		{"not-a-known-strategy", "", "--strategy"},
		{"композит,typo", "", "--strategy"},
		{"", "typo", "--no-strategy"},
		{"композит", "typo", "--no-strategy"},
		{" ", "", "--strategy"},
		{"", ",", "--no-strategy"},
		{"композит,", "", "--strategy"},
		{"композит,,канал", "", "--strategy"},
		{"Композит", "", "--strategy"},
		{strings.Repeat("x", 16385), "", "--strategy"},
	} {
		selected, err := strategyFlagSet(test.include, test.exclude)
		if err == nil || selected != nil || !strings.Contains(err.Error(), test.flag) {
			t.Fatalf("invalid selection did not stop startup: include=%q exclude=%q selected=%v err=%v", test.include, test.exclude, selected, err)
		}
	}
}

func TestStartupSelectionExclusionNarrowsActualSet(t *testing.T) {
	selected, err := strategyFlagSet("пробой-ретест,канал,"+strategy.AI2ProgName, "канал,"+strategy.AI2ProgName)
	if err != nil {
		t.Fatal(err)
	}
	set := strategy.NewSet(strategy.SetConfig{Enabled: selected})
	if !reflect.DeepEqual(set.Names(), []string{"пробой-ретест"}) || selected[strategy.AI2ProgName] {
		t.Fatalf("exclusion widened the requested set: %v %v", set.Names(), selected)
	}
	calls := 0
	set.SetAI2ProgSignal(func(string) strategy.Result {
		calls++
		return strategy.Result{Fired: true, Signal: strategy.Buy, Score: 1}
	})
	set.EvaluateAllForTicker(nil, "SBER")
	if calls != 0 {
		t.Fatal("explicitly excluded forecast provider was called")
	}
}

func TestStartupSelectionEmptyIntersectionCannotRestoreDefaults(t *testing.T) {
	for _, test := range [][2]string{
		{"композит", "композит"},
		{"", strings.Join(strategy.NameSet(), ",")},
	} {
		selected, err := strategyFlagSet(test[0], test[1])
		if err != nil || len(selected) != len(strategy.NameSet()) {
			t.Fatalf("empty selection needs an explicit false map: %v %v", selected, err)
		}
		for name, enabled := range selected {
			if enabled {
				t.Fatalf("unexpected strategy %s", name)
			}
		}
		set := strategy.NewSet(strategy.SetConfig{Enabled: selected})
		if len(set.Names()) != 0 || len(set.EvaluateAllForTicker(nil, "SBER")) != 0 {
			t.Fatal("explicit NO_TRADE selection enabled default strategies", set.Names())
		}
	}
}

func TestStartupSelectionDefaultsAndValidNamesRemainCompatible(t *testing.T) {
	selected, err := strategyFlagSet("", "")
	if err != nil || selected != nil {
		t.Fatal("ordinary defaults changed", err)
	}
	if len(strategy.NewSet(strategy.SetConfig{Enabled: selected}).Names()) != 11 {
		t.Fatal("unfiltered candle membership changed")
	}
	selected, err = strategyFlagSet(" композит , композит , "+strategy.AIStrategyName, "")
	if err != nil || !selected["композит"] || !selected[strategy.AIStrategyName] || selected["канал"] {
		t.Fatal("valid include list changed", selected, err)
	}
	selected, err = strategyFlagSet("", "канал")
	if err != nil || selected["канал"] || !selected["композит"] || !selected[strategy.AI2ProgName] {
		t.Fatal("ordinary exclude list changed", selected, err)
	}
}

// A breakout variant must be selected explicitly and reviewed on its own.
func TestStrategyFlagOpeningRangeIsOptInAndExclusive(t *testing.T) {
	const immediate = "ORB_IMMEDIATE"
	selected, err := strategyFlagSet("", "канал")
	if err != nil || selected[immediate] {
		t.Fatal("exclusion activated ORB", selected, err)
	}
	selected, err = strategyFlagSet(immediate, "")
	if err != nil || !selected[immediate] || selected["композит"] {
		t.Fatal("explicit ORB selection did not stand alone", selected, err)
	}
	for _, mixed := range []string{immediate + ",канал", immediate + ",ORB_DELAY_ONE_BAR", immediate + "," + strategy.AIStrategyName} {
		if _, err := strategyFlagSet(mixed, ""); err == nil {
			t.Fatal("mixed ORB profile was accepted", mixed)
		}
	}
}
