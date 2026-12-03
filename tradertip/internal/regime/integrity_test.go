package regime

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"reflect"
	"testing"

	"tradertip/internal/moex"
)

func regimeIntegrityIssue(t *testing.T, r Result) string {
	t.Helper()
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatalf("unserializable regime result: %+v: %v", r, err)
	}
	var v struct{ DataIssue string }
	if err = json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	return v.DataIssue
}

func TestRegimeIntegrityInvalidPricesNeverBecomeARegime(t *testing.T) {
	for _, n := range []int{1, 29, 30, 80} {
		for _, at := range []int{0, n / 2, n - 1} {
			for _, bad := range []float64{0, -1, math.NaN(), math.Inf(1), math.Inf(-1)} {
				t.Run(fmt.Sprintf("n%d_at%d_%v", n, at, bad), func(t *testing.T) {
					prices := uptrend(n)
					prices[at] = bad
					before := append([]float64(nil), prices...)
					r := Detect(prices)
					if r.Mode != Unknown || r.SizeFactor != 0 || regimeIntegrityIssue(t, r) != "regime_prices_invalid" {
						t.Fatalf("invalid prices classified as usable: %+v", r)
					}
					for i, value := range before {
						if math.Float64bits(value) != math.Float64bits(prices[i]) {
							t.Fatal("detector mutated input")
						}
					}
				})
			}
		}
	}
}

func TestRegimeIntegrityArithmeticOverflowIsUnavailable(t *testing.T) {
	for _, name := range []string{"mean_overflow", "return_overflow", "variance_overflow"} {
		t.Run(name, func(t *testing.T) {
			prices := make([]float64, 40)
			for i := range prices {
				prices[i] = 1
			}
			switch name {
			case "mean_overflow":
				for i := range prices {
					prices[i] = math.MaxFloat64
				}
			case "return_overflow":
				prices[0], prices[1] = math.SmallestNonzeroFloat64, math.MaxFloat64/100
			case "variance_overflow":
				prices[1] = 1e200
			}
			r := Detect(prices)
			if r.Mode != Unknown || r.SizeFactor != 0 || r.TrendSlope != 0 || r.Volatility != 0 || r.VolPercentile != 0 || regimeIntegrityIssue(t, r) != "regime_arithmetic_invalid" {
				t.Fatalf("nonfinite calculation classified as usable: %+v", r)
			}
		})
	}
}

func TestRegimeIntegrityHandCalculatedShockAndWarmup(t *testing.T) {
	for n := 0; n < 30; n++ {
		r := Detect(uptrend(n))
		if r.Mode != Unknown || r.SizeFactor != 1 || regimeIntegrityIssue(t, r) != "" {
			t.Fatalf("valid warmup semantics changed: n=%d %+v", n, r)
		}
	}
	prices := make([]float64, 31)
	for i := range prices {
		prices[i] = 100
	}
	prices[30] = 200
	// Eleven 20-return windows: ten sigma=0, then one return 1 and nineteen 0.
	// Mean .05, variance .0475, largest midrank is 10.5/11 = 21/22.
	r := Detect(prices)
	if r.Mode != Volatile || r.SizeFactor != .5 || math.Abs(r.TrendSlope-2.0/31) > 1e-14 || math.Abs(r.Volatility-math.Sqrt(.0475)) > 1e-14 || r.VolPercentile != 21.0/22 || regimeIntegrityIssue(t, r) != "" {
		t.Fatalf("manual shock calculation differs: %+v", r)
	}
	prices[15] = math.NaN()
	if Detect(prices).Mode != Unknown {
		t.Fatal("invalid intermediate prefix admitted")
	}
	prices[15] = 100
	if !reflect.DeepEqual(Detect(prices), r) {
		t.Fatal("failure poisoned later clean observation")
	}
}

func TestRegimeIntegrityClosedFixturePrefixesRemainCompatible(t *testing.T) {
	raw, err := os.ReadFile("../sessionstrategy/testdata/reclaim-sma-equality.json")
	if err != nil {
		t.Fatal("required frozen fixture missing:", err)
	}
	var fixture struct{ Candles []moex.Candle }
	if err = json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	cs := fixture.Candles
	if len(cs) != 32 {
		t.Fatal("insufficient fixture")
	}
	prices := make([]float64, len(cs))
	for i, c := range cs {
		prices[i] = c.Close
	}
	checked := 0
	for n := 30; n <= len(prices); n++ {
		// Explicit closed prefix. Mutating unseen future values must not change
		// classification. No P/L, selection, model fit or OOS claim here.
		got := Detect(prices[:n])
		if regimeIntegrityIssue(t, got) != "" {
			t.Fatal("valid archived prefix rejected", n, got)
		}
		want := refDetect(prices[:n])
		assertRegimeEq(t, fmt.Sprintf("GAZP prefix%d", n), got, want)
		future := append([]float64(nil), prices...)
		for i := n; i < len(future); i++ {
			future[i] = math.NaN()
		}
		if !reflect.DeepEqual(Detect(future[:n]), got) {
			t.Fatal("future data changed the closed prefix", n)
		}
		checked++
	}
	t.Logf("RGI1_CLOSED_PREFIXES=%d; source=archived-GAZP-5m; financial_experiments=0", checked)
}
