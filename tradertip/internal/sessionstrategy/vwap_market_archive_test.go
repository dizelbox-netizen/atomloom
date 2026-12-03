package sessionstrategy

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

type vwapComparison struct {
	Date, Ticker, SnapshotID                          string
	WireAttempts, WindowMinutes, ExpectedMinutes      int
	MinutesByIssue                                    map[string]int
	CompleteWindow                                    bool
	ComparedCloses, SignalChanges, ReasonChanges      int
	ProxyBuys, ObservedBuys                           int
	FirstInvalidMinuteMSK                             string
	LastComparedAtMSK                                 string
	MeanAbsVWAPDifferenceBPS, MaxAbsVWAPDifferenceBPS float64
	ChangedReasons                                    map[string]int
	Changes                                           []vwapDecisionChange `json:",omitempty"`
}

type vwapDecisionChange struct {
	AtMSK, ProxyReason, ObservedReason string
	ProxySignal, ObservedSignal        strategy.Signal
	ProxyVWAP, ObservedVWAP, Close     float64
}

// This replays retained source bytes and evaluates signals only. It is opt-in
// because a deployed package need not include the research artifacts.
func TestVWAPObservedMarketArchive(t *testing.T) {
	if os.Getenv("TRADERTIP_TEST_VWAP_ARCHIVE") != "1" {
		t.Skip("optional retained ISS captures")
	}
	root := "../../research/moex-vwap-turnover-2026-11-18"
	var plan struct {
		DaysMSK, Tickers          []string
		MaxRequests               int
		RequestBudgetPerTickerDay int
	}
	readVWAPJSON(t, filepath.Join(root, "protocol.json"), &plan)
	if len(plan.Tickers) != 2 || len(plan.DaysMSK) != 2 {
		t.Fatal("fixed comparison scope changed")
	}
	cfg := DefaultVWAPReversionConfig()
	legacy, err := NewVWAPReversion(cfg)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ObservedTurnoverCurrency = "RUB"
	observed, err := NewVWAPReversion(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var report []vwapComparison
	totalAttempts := 0
	for _, day := range plan.DaysMSK {
		start, err := time.ParseInLocation(time.DateOnly, day, moscow)
		if err != nil {
			t.Fatal(err)
		}
		for _, ticker := range plan.Tickers {
			path := filepath.Join(root, "captures", ticker+"-"+day)
			var binding struct{ Request moex.CandleCaptureRequest }
			readVWAPJSON(t, filepath.Join(path, "plan.json"), &binding)
			if r := binding.Request; r.Ticker != ticker || r.Interval != 1 ||
				!r.From.Equal(start) || !r.Through.Equal(start.Add(24*time.Hour-time.Second)) {
				t.Fatal("capture differs from the frozen selection", r)
			}
			var receipt struct {
				Capture                          moex.CandleCapture
				CaptureComplete, StorageVerified bool
				TotalWireAttempts                int
			}
			readVWAPJSON(t, path+".stdout", &receipt)
			limits := moex.CandleLimits{MaxRows: 1440, MaxBytes: 8 << 20, MaxRequests: 8}
			rows, result, err := moex.LoadCapturedCandles(context.Background(), filepath.Join(path, "data"), binding.Request, limits)
			if err != nil || !receipt.CaptureComplete || !receipt.StorageVerified || result != receipt.Capture ||
				receipt.TotalWireAttempts < 1 || receipt.TotalWireAttempts > plan.RequestBudgetPerTickerDay {
				t.Fatal("capture failed terminal/receipt verification", err)
			}
			totalAttempts += receipt.TotalWireAttempts
			r := compareVWAPCloses(t, legacy, observed, rows, start.Add(10*time.Hour))
			r.Date, r.Ticker, r.SnapshotID, r.WireAttempts = day, ticker, result.SnapshotID, receipt.TotalWireAttempts
			report = append(report, r)
		}
	}
	if totalAttempts > plan.MaxRequests {
		t.Fatal("captured requests exceeded the registered budget", totalAttempts)
	}
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("VWAP_COMPARISON=" + string(data))
}

func readVWAPJSON(t *testing.T, path string, dst interface{}) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		t.Fatal(err)
	}
}

func compareVWAPCloses(t *testing.T, legacy, observed *VWAPReversion, rows []moex.Candle, begin time.Time) vwapComparison {
	t.Helper()
	const window, interval = 515, 5
	report := vwapComparison{ExpectedMinutes: window, MinutesByIssue: map[string]int{}, ChangedReasons: map[string]int{}}
	byBegin := make(map[time.Time]moex.Candle, len(rows))
	for _, c := range rows {
		byBegin[c.Begin.UTC()] = c
	}
	var prefix []moex.Candle
	for i := 0; i < window; i++ {
		at := begin.Add(time.Duration(i) * time.Minute)
		c, found := byBegin[at.UTC()]
		var issue string
		if !found {
			issue = "source_minute_missing"
		} else {
			report.WindowMinutes++
			issue = moex.TradedValueIssue(c)
			if issue == "" && c.Volume == 0 {
				issue = "source_minute_zero_volume"
			}
		}
		if issue != "" {
			report.MinutesByIssue[issue]++
			if report.FirstInvalidMinuteMSK == "" {
				report.FirstInvalidMinuteMSK = at.Format(time.RFC3339)
			}
		} else if len(prefix) == i {
			prefix = append(prefix, c)
		}
	}
	report.CompleteWindow = len(prefix) == window
	compared := make([]moex.Candle, 0, len(prefix)/interval)
	cash, shares := 0., 0
	for i := 0; i+interval <= len(prefix); i += interval {
		agg := prefix[i]
		for _, c := range prefix[i+1 : i+interval] {
			agg.High, agg.Low, agg.Close = math.Max(agg.High, c.High), math.Min(agg.Low, c.Low), c.Close
			agg.AddVolume(c)
		}
		// Independently accumulate native minute cash and shares for the check.
		for _, c := range prefix[i : i+interval] {
			cash += c.TradedValue
			shares += c.Volume
		}
		compared = append(compared, agg)
		approx := legacy.EvaluateClosed(compared, interval)
		actual := observed.EvaluateClosed(compared, interval)
		want := cash / float64(shares)
		if actual.Reversion == nil || !moex.TurnoverValuesEqual(actual.Reversion.ObservedVWAP, want) || approx.VWAPProxy <= 0 {
			t.Fatal("strategy VWAP disagrees with sums of the retained native minutes", actual, want)
		}
		report.ComparedCloses++
		report.LastComparedAtMSK = actual.At.In(moscow).Format(time.RFC3339)
		bps := math.Abs(approx.VWAPProxy/want-1) * 10000
		report.MeanAbsVWAPDifferenceBPS += bps
		report.MaxAbsVWAPDifferenceBPS = math.Max(report.MaxAbsVWAPDifferenceBPS, bps)
		if approx.Reason != actual.Reason {
			report.ReasonChanges++
			report.ChangedReasons[approx.Reason+" -> "+actual.Reason]++
		}
		if approx.Reason != actual.Reason || approx.Signal != actual.Signal {
			report.Changes = append(report.Changes, vwapDecisionChange{
				AtMSK: report.LastComparedAtMSK, ProxyReason: approx.Reason, ObservedReason: actual.Reason,
				ProxySignal: approx.Signal, ObservedSignal: actual.Signal,
				ProxyVWAP: approx.VWAPProxy, ObservedVWAP: actual.Reversion.ObservedVWAP, Close: agg.Close,
			})
		}
		if approx.Signal != actual.Signal {
			report.SignalChanges++
		}
		if approx.Signal == strategy.Buy {
			report.ProxyBuys++
		}
		if actual.Signal == strategy.Buy {
			report.ObservedBuys++
		}
	}
	if report.ComparedCloses != 0 {
		report.MeanAbsVWAPDifferenceBPS /= float64(report.ComparedCloses)
	}
	return report
}
