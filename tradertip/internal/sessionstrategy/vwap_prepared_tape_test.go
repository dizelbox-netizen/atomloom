package sessionstrategy

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/moex"
)

func TestObservedVWAPOnPreparedTradingDateTape(t *testing.T) {
	if os.Getenv("TRADERTIP_TEST_TRADING_DATE_TAPE") != "1" {
		t.Skip("optional retained and reconciled source tape")
	}
	dir := "../../research/moex-trading-date-2026-11-18"
	raw, err := os.ReadFile(filepath.Join(dir, "prepared.json"))
	if err != nil {
		t.Fatal(err)
	}
	var receipt struct {
		PreparedSHA256 string
	}
	readVWAPJSON(t, filepath.Join(dir, "result.json"), &receipt)
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != receipt.PreparedSHA256 {
		t.Fatal("prepared price tape changed")
	}
	var sources []struct {
		Ticker, CalendarDate      string
		Candles, ExecutionCandles []moex.Candle
		IntervalMinutes           int
	}
	if err := json.Unmarshal(raw, &sources); err != nil || len(sources) != 2 {
		t.Fatal("wrong prepared tapes", err)
	}
	cfg := DefaultVWAPReversionConfig()
	cfg.ObservedTurnoverCurrency = "RUB"
	strategy, err := NewVWAPReversion(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for i, source := range sources {
		day := []string{"2026-11-05", "2026-11-10"}[i]
		t.Run(day, func(t *testing.T) {
			if source.Ticker != "SBER" || source.CalendarDate != day || source.IntervalMinutes != 5 ||
				len(source.Candles) != 104 || len(source.ExecutionCandles) != 520 {
				t.Fatal("prepared source did not follow the declared window")
			}
			from, err := time.ParseInLocation(time.DateOnly, day, moscow)
			if err != nil {
				t.Fatal(err)
			}
			from = from.Add(10 * time.Hour)
			cash, volume := 0., 0
			for j, c := range source.ExecutionCandles {
				if !c.Begin.Equal(from.Add(time.Duration(j)*time.Minute)) || moex.TradedValueIssue(c) != "" {
					t.Fatal("invalid or shifted execution minute", c)
				}
				cash, volume = cash+c.TradedValue, volume+c.Volume
			}
			for j, c := range source.Candles {
				first := j * 5
				agg := source.ExecutionCandles[first]
				for _, minute := range source.ExecutionCandles[first+1 : first+5] {
					agg.AddVolume(minute)
				}
				if !c.Begin.Equal(agg.Begin) || c.Volume != agg.Volume || !moex.TurnoverValuesEqual(c.TradedValue, agg.TradedValue) {
					t.Fatal("signal candle differs from the five closed execution minutes", c, agg)
				}
			}
			result := strategy.EvaluateClosed(source.Candles, source.IntervalMinutes)
			if result.Reversion == nil || !moex.TurnoverValuesEqual(result.Reversion.ObservedVWAP, cash/float64(volume)) ||
				!result.At.Equal(from.Add(520*time.Minute)) {
				t.Fatal("VWAP did not carry cash and calendar clock through the native evaluator", result)
			}
		})
	}
}
