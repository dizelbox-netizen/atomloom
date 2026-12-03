package sessionstrategy

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/openingrange"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

func TestOpeningRangeTradingSignalsMatchResearchOnClosedM5(t *testing.T) {
	bars := orbFixture(14)
	orbBreak(bars, 11)
	confirmationBar(bars, 12, 101.2)
	var minutes []moex.Candle
	for _, bar := range bars {
		for offset := 0; offset < 5; offset++ {
			minute := bar
			minute.Begin = bar.Begin.Add(time.Duration(offset) * time.Minute)
			minute.Volume = bar.Volume / 5
			if offset != 4 {
				minute.Close = bar.Open
			}
			minutes = append(minutes, minute)
		}
	}
	for _, name := range openingrange.Names() {
		t.Run(name, func(t *testing.T) {
			cfg, _ := DefaultOpeningRangeConfig().ForVariant(name)
			reference, err := NewOpeningRange(cfg)
			if err != nil {
				t.Fatal(err)
			}
			runtime := strategy.NewSet(strategy.SetConfig{Enabled: map[string]bool{name: true}})
			evaluate := func(prefix []moex.Candle) strategy.Result {
				bar := prefix[len(prefix)-1]
				market := &trades.EntryMarketData{
					BarBegin: bar.Begin, ObservedAt: bar.Begin.Add(time.Minute + time.Second),
					VolumeReceiptID: strings.Repeat("a", 64), IntervalMinutes: 1,
				}
				got, handled := runtime.EvaluateOpeningRange(prefix, market)
				if !handled {
					t.Fatal("ORB was not evaluated")
				}
				return got
			}
			buys := 0
			for n := 1; n <= len(minutes); n++ {
				got := evaluate(minutes[:n])
				want := strategy.Hold
				if n%5 == 0 {
					want = reference.EvaluateClosed(bars[:n/5], 5).Signal
				}
				if got.Signal != want || got.Fired != (want == strategy.Buy) {
					t.Fatalf("minute %d: got %+v, want %s", n, got, want)
				}
				if got.Fired {
					buys++
				}
			}
			if buys != 1 {
				t.Fatalf("fixture produced %d purchases", buys)
			}
			gap := append(append([]moex.Candle{}, minutes[:4]...), minutes[5:65]...)
			if got := evaluate(gap); got.Fired || got.Detail != "В минутном ряду есть пропуск или нарушен порядок свечей" {
				t.Fatalf("missing minute was accepted: %+v", got)
			}
		})
	}
}

func confirmationStrategy(t *testing.T, mode string) *OpeningRange {
	t.Helper()
	cfg := DefaultOpeningRangeConfig()
	cfg.Confirmation = mode
	s, err := NewOpeningRange(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func confirmationBar(cs []moex.Candle, index int, close float64) {
	cs[index].Open, cs[index].High, cs[index].Low, cs[index].Close, cs[index].Volume = 101, 101.4, 100.4, close, 800
}

func TestOpeningConfirmationHandClockAndMatchedDelay(t *testing.T) {
	cs := orbFixture(15)
	orbBreak(cs, 11)
	confirmationBar(cs, 12, 101.2)
	baseline := orbStrategy(t).EvaluateClosed(cs[:12], 5)
	if baseline.Signal != strategy.Buy {
		t.Fatal(baseline)
	}
	for _, mode := range []string{"delay_one_bar", "hold_one_bar"} {
		t.Run(mode, func(t *testing.T) {
			s := confirmationStrategy(t, mode)
			pending := s.EvaluateClosed(cs[:12], 5)
			if pending.Signal != strategy.Hold || pending.Reason != "orb_waiting_confirmation" || pending.Score != 0 || !pending.At.Equal(baseline.At) {
				t.Fatal(pending)
			}
			confirmed := s.EvaluateClosed(cs[:13], 5)
			wantReason := "orb_delayed_entry"
			if mode == "hold_one_bar" {
				wantReason = "orb_persistence_confirmed"
			}
			if confirmed.Signal != strategy.Buy || confirmed.Reason != wantReason || confirmed.Score != 1 || !confirmed.At.Equal(baseline.At.Add(5*time.Minute)) || confirmed.SourceBars != 13 || confirmed.RelativeVolume != 2 || confirmed.OpeningHigh != 100.5 {
				t.Fatal(confirmed)
			}
			// The delayed control and persistence use the same anchor and decision
			// clock; no second relative-volume filter is imposed at confirmation.
			if cs[12].Volume >= 1000 {
				t.Fatal("fixture should have low confirmation volume")
			}
		})
	}
}

func TestOpeningConfirmationPriceFilterSeparatesSelectionFromDelay(t *testing.T) {
	for _, close := range []float64{100, 100.5, 100.7, 100.999, 101, 101.2} {
		t.Run(stringMustJSON(close), func(t *testing.T) {
			cs := orbFixture(13)
			orbBreak(cs, 11)
			cs[12].Open, cs[12].High, cs[12].Low, cs[12].Close = 100.5, 101.4, 99.9, close
			delay := confirmationStrategy(t, "delay_one_bar").EvaluateClosed(cs, 5)
			hold := confirmationStrategy(t, "hold_one_bar").EvaluateClosed(cs, 5)
			if delay.Signal != strategy.Buy || !delay.At.Equal(hold.At) || (hold.Signal == strategy.Buy) != (close >= 101) {
				t.Fatal(close, delay, hold)
			}
			if close < 101 && hold.Reason != "orb_persistence_failed" {
				t.Fatal(hold)
			}
		})
	}
}

func stringMustJSON(value float64) string { raw, _ := json.Marshal(value); return string(raw) }

func TestOpeningConfirmationConsumesRejectedFirstOpportunity(t *testing.T) {
	cs := orbFixture(17)
	orbBreak(cs, 11)
	orbBreak(cs, 14)
	confirmationBar(cs, 15, 101.2)
	for _, mode := range []string{"delay_one_bar", "hold_one_bar"} {
		t.Run(mode, func(t *testing.T) {
			s := confirmationStrategy(t, mode)
			buys := 0
			for n := len(cs); n > 0; n-- {
				d := s.EvaluateClosed(cs[:n], 5)
				if d.Signal == strategy.Buy {
					buys++
					if mode != "delay_one_bar" || n != 13 {
						t.Fatal(n, d)
					}
				}
				if n > 13 && d.Reason != "orb_already_signalled" {
					t.Fatal("later crossing retried consumed opportunity", n, d)
				}
			}
			if (mode == "delay_one_bar" && buys != 1) || (mode == "hold_one_bar" && buys != 0) {
				t.Fatal(mode, buys)
			}
		})
	}
}

func TestOpeningConfirmationPreservesCutoffAndMissingBarRefusal(t *testing.T) {
	for _, mode := range []string{"delay_one_bar", "hold_one_bar"} {
		t.Run(mode, func(t *testing.T) {
			for _, index := range []int{78, 79} {
				cs := orbFixture(index + 2)
				orbBreak(cs, index)
				confirmationBar(cs, index+1, 101.2)
				d := confirmationStrategy(t, mode).EvaluateClosed(cs, 5)
				if (d.Signal == strategy.Buy) != (index == 78) {
					t.Fatal("entry cutoff moved", index, d)
				}
			}
			cs := orbFixture(14)
			orbBreak(cs, 11)
			confirmationBar(cs, 13, 101.2)
			cs = append(cs[:12], cs[13:]...)
			d := confirmationStrategy(t, mode).EvaluateClosed(cs, 5)
			if d.Signal != strategy.Hold || d.Reason != "orb_session_gap_or_disorder" {
				t.Fatal("missing confirmation bar manufactured entry", d)
			}
		})
	}
}

func TestOpeningConfirmationDefinitionAndDefaultCompatibility(t *testing.T) {
	base, err := orbStrategy(t).ResearchDefinition()
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(base, []byte("Confirmation")) || !bytes.Contains(base, []byte("opening-range-long-v1")) {
		t.Fatal("legacy definition changed", string(base))
	}
	seen := map[string]bool{string(base): true}
	for _, mode := range []string{"delay_one_bar", "hold_one_bar"} {
		raw, err := confirmationStrategy(t, mode).ResearchDefinition()
		if err != nil || seen[string(raw)] || !bytes.Contains(raw, []byte("opening-range-long-v2")) || !bytes.Contains(raw, []byte(mode)) {
			t.Fatal(string(raw), err)
		}
		seen[string(raw)] = true
	}
	cfg := DefaultOpeningRangeConfig()
	cfg.Confirmation = "unregistered_mode"
	if _, err := NewOpeningRange(cfg); err == nil {
		t.Fatal("unknown confirmation silently accepted")
	}
}

func TestOpeningConfirmationPureAcrossPrefixesDatesAndConcurrentReaders(t *testing.T) {
	cs := orbFixture(14)
	orbBreak(cs, 11)
	confirmationBar(cs, 12, 101.2)
	before := append([]moex.Candle(nil), cs...)
	for _, mode := range []string{"delay_one_bar", "hold_one_bar"} {
		s := confirmationStrategy(t, mode)
		want := s.EvaluateClosed(cs[:13], 5)
		future := append([]moex.Candle(nil), cs...)
		future[13].Close = 999999
		if !reflect.DeepEqual(s.EvaluateClosed(future[:13], 5), want) {
			t.Fatal("future price affected prefix")
		}
		other := append([]moex.Candle(nil), cs[:13]...)
		for i := range other {
			other[i].Begin = other[i].Begin.AddDate(0, 0, 1)
		}
		if s.EvaluateClosed(other, 5).Signal != strategy.Buy || !reflect.DeepEqual(s.EvaluateClosed(cs[:13], 5), want) {
			t.Fatal("other session inherited state")
		}
		var wait sync.WaitGroup
		for n := 0; n < 4; n++ {
			wait.Add(1)
			go func() {
				defer wait.Done()
				for i := 0; i < 25; i++ {
					if !reflect.DeepEqual(s.EvaluateClosed(cs[:13], 5), want) {
						t.Error("concurrent reader changed decision")
					}
				}
			}()
		}
		wait.Wait()
	}
	if !reflect.DeepEqual(cs, before) {
		t.Fatal("source candles changed")
	}
}
