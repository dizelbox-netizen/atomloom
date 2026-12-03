package pairs

import (
	"math"
	"testing"
)

func TestHedgeRatioMatchesSpreadOrientation(t *testing.T) {
	a, b := make([]float64, 20), make([]float64, 20)
	for i := range a {
		b[i] = math.Exp(.1 * float64(i))
		a[i] = 3 * b[i] * b[i]
	}
	beta := HedgeRatio(a, b)
	if math.Abs(beta-2) > 1e-12 {
		t.Fatalf("beta=%v, expected 2", beta)
	}
	for _, s := range SpreadSeries(a, b, beta) {
		if math.Abs(s-math.Log(3)) > 1e-12 {
			t.Fatal("wrong residual")
		}
	}
}

func TestHalfLifeIncludesInterceptAndExactARDecay(t *testing.T) {
	x, y := make([]float64, 20), make([]float64, 20)
	for i := range x {
		x[i] = math.Pow(.5, float64(i))
		y[i] = 100 + x[i]
	}
	if math.Abs(HalfLife(x)-1) > 1e-10 || math.Abs(HalfLife(y)-1) > 1e-9 {
		t.Fatalf("level-dependent or wrong half-life: %v %v", HalfLife(x), HalfLife(y))
	}
}

func TestPairsStopsAdverseDirectionAndCrossedTarget(t *testing.T) {
	p := Default
	for _, tc := range []struct {
		long bool
		z    float64
		want string
	}{{true, -4, "стоп"}, {false, 4, "стоп"}, {true, 4, "цель"}, {false, -4, "цель"}, {true, -1, ""}, {false, 1, ""}} {
		if got := pairExitReason(tc.long, tc.z, 1, p); got != tc.want {
			t.Fatalf("%+v => %s", tc, got)
		}
	}
}

func TestPairsHandCalculatedCapitalAndBothLegFees(t *testing.T) {
	// Capital=1, A weight=1/2 and B weight=-1/2: +5% raw P/L.
	// Entry cost .001; exit cost .00105; total return .04795.
	if got := pairReturn(100, 100, 110, 100, 1, true, .2); math.Abs(got-.04795) > 1e-12 {
		t.Fatalf("return=%v", got)
	}
	// With beta=2: +.2/3-.1*2/3=0. Cost=.002*(1+1.2/3+1.1*2/3).
	want := -.002 * (1 + 1.2/3 + 1.1*2/3)
	if got := pairReturn(100, 100, 120, 110, 2, true, .4); math.Abs(got-want) > 1e-12 {
		t.Fatalf("return=%v, want=%v", got, want)
	}
}

func TestPairsNextOpenAndCapitalReconcile(t *testing.T) {
	a, b := pairSeries(600)
	r := Run(a, b, Default)
	if !r.OK || len(r.Trades) == 0 {
		t.Fatal("missing diagnostic run")
	}
	equity, pnl := 1., 0.
	for _, tr := range r.Trades {
		if tr.EntryIdx != tr.EntrySignalIdx+1 || tr.ExitIdx != tr.ExitSignalIdx+1 || tr.EntryIdx <= int(float64(r.N)*r.Params.TrainFrac) {
			t.Fatal("same-bar or training execution")
		}
		ret := pairReturn(a[tr.EntryIdx].Open, b[tr.EntryIdx].Open, a[tr.ExitIdx].Open, b[tr.ExitIdx].Open, r.HedgeRatio, tr.LongSpread, r.Params.CostPct)
		if math.Abs(ret*100-tr.RetPct) > 1e-12 || math.Abs(tr.PnL-equity*ret) > 1e-12 {
			t.Fatal("fill or capital mismatch")
		}
		pnl += tr.PnL
		equity *= 1 + ret
	}
	if math.Abs(equity-1-pnl) > 1e-12 || math.Abs(r.TotalRetPct-(equity-1)*100) > 1e-10 {
		t.Fatal("capital does not reconcile")
	}
}

func TestPairsRejectMalformedOrIncompleteInputs(t *testing.T) {
	for _, kind := range []string{"duplicate", "nonfinite", "missing open", "invalid high", "unsorted", "negative volume", "parameter"} {
		a, b := pairSeries(600)
		p := Default
		switch kind {
		case "duplicate":
			a[1].Begin = a[0].Begin
		case "nonfinite":
			a[250].Close = math.NaN()
		case "missing open":
			a[250].Open = 0
		case "invalid high":
			a[250].High = 1
		case "unsorted":
			a[1], a[2] = a[2], a[1]
		case "negative volume":
			a[250].Volume = -1
		case "parameter":
			p.TrainFrac = .99999
		}
		if Run(a, b, p).OK {
			t.Fatal("invalid diagnostic inputs accepted:", kind)
		}
	}
}
