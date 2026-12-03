package intraday

import (
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/sessioncalendar"
)

func vwapTestInput() ([]moex.Candle, VWAPContext) {
	at := time.Date(2023, 2, 28, 10, 0, 0, 0, time.FixedZone("MSK", 10800))
	cs := []moex.Candle{{Begin: at, Open: 100, High: 100, Low: 100, Close: 100, Volume: 100},
		{Begin: at.Add(5 * time.Minute), Open: 110, High: 110, Low: 110, Close: 110, Volume: 100}}
	return cs, VWAPContext{IntervalMinutes: 5, AsOf: at.Add(10 * time.Minute), Ticker: "A"}
}

func vwapTestCalendar(t *testing.T, ctx VWAPContext, mode string, known time.Time) *sessioncalendar.Calendar {
	t.Helper()
	at := ctx.AsOf.Add(-15 * time.Minute)
	r := sessioncalendar.Record{Day: "2023-02-28", KnownAt: known, PublishedAt: at.Add(-time.Hour),
		SourceURL: "https://example.test/synthetic-vwap-calendar", SourceSHA256: strings.Repeat("a", 64),
		Phases: []sessioncalendar.Phase{{From: at, Until: at.Add(5 * time.Minute), Mode: sessioncalendar.Continuous},
			{From: at.Add(5 * time.Minute), Until: at.Add(10 * time.Minute), Mode: mode},
			{From: at.Add(10 * time.Minute), Until: at.Add(8 * time.Hour), Mode: sessioncalendar.Continuous}}}
	raw, err := json.Marshal(sessioncalendar.Document{Schema: sessioncalendar.Schema, Board: "TQBR", Records: []sessioncalendar.Record{r}})
	if err != nil {
		t.Fatal(err)
	}
	c, err := sessioncalendar.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestProgramVWAPHandReferencePriorDayAndUTC(t *testing.T) {
	cs, ctx := vwapTestInput()
	before := append([]moex.Candle(nil), cs...)
	got := ProgramVWAP(cs, ctx)
	if !got.Available() || got.Value != 105 || got.LastClose != 110 || got.Volume != 200 || got.Bars != 2 || got.ExcludedWindows != 0 || got.CalendarID != "" || got.Anchor != cs[0].Begin.UTC() {
		t.Fatal("manual mean105 differs", got)
	}
	previous := moex.Candle{Begin: cs[0].Begin.Add(-24 * time.Hour), Open: 200, High: 200, Low: 200, Close: 200, Volume: 1000}
	wide := append([]moex.Candle{previous}, cs...)
	if !reflect.DeepEqual(ProgramVWAP(wide, ctx), got) || !reflect.DeepEqual(cs, before) {
		t.Fatal("prior day changed the same closed window, or input mutated")
	}
	for i := range wide {
		wide[i].Begin = wide[i].Begin.UTC()
	}
	ctx.AsOf = ctx.AsOf.UTC()
	if !reflect.DeepEqual(ProgramVWAP(wide, ctx), got) {
		t.Fatal("UTC/MSK changes reference")
	}
}

func TestProgramVWAPCoverageAndFutureAreExplicit(t *testing.T) {
	for _, name := range []string{"clock", "daily", "asof", "before_anchor", "missing_start", "gap", "duplicate", "reverse", "grid", "future_begin", "zero_time"} {
		t.Run(name, func(t *testing.T) {
			cs, ctx := vwapTestInput()
			switch name {
			case "clock":
				ctx.IntervalMinutes = 0
			case "daily":
				ctx.IntervalMinutes = 1440
			case "asof":
				ctx.AsOf = time.Time{}
			case "before_anchor":
				ctx.AsOf = cs[0].Begin
			case "missing_start":
				cs = cs[1:]
			case "gap":
				cs[1].Begin = cs[1].Begin.Add(5 * time.Minute)
				ctx.AsOf = ctx.AsOf.Add(5 * time.Minute)
			case "duplicate":
				cs[1].Begin = cs[0].Begin
			case "reverse":
				cs[0], cs[1] = cs[1], cs[0]
			case "grid":
				cs[0].Begin = cs[0].Begin.Add(time.Minute)
			case "future_begin":
				cs[1].Begin = ctx.AsOf.Add(time.Minute)
			case "zero_time":
				cs[1].Begin = time.Time{}
			}
			r := ProgramVWAP(cs, ctx)
			if r.Available() || r.Value != 0 || r.Issue == "" {
				t.Fatal("incomplete/future input admitted", r)
			}
			if _, err := json.Marshal(r); err != nil {
				t.Fatal("failure observation is not serializable", err)
			}
		})
	}
}

func TestProgramVWAPFormingBarPriceIsSeparateFromClosedMean(t *testing.T) {
	cs, ctx := vwapTestInput()
	ctx.AsOf = ctx.AsOf.Add(-time.Second)
	first := ProgramVWAP(cs, ctx)
	if !first.Available() || first.Value != 100 || first.LastClose != 100 || first.ReferencePrice != 110 || first.IgnoredFormingBars != 1 || first.Through != cs[1].Begin.UTC() {
		t.Fatal("forming bar entered closed mean, or usable quote lost", first)
	}
	cs[1].High, cs[1].Close, cs[1].Volume = 900, 900, 999999
	second := ProgramVWAP(cs, ctx)
	if !second.Available() || second.Value != first.Value || second.Volume != first.Volume || second.ReferencePrice != 900 {
		t.Fatal("forming HLC/volume changed the closed feature", first, second)
	}
}

func TestProgramVWAPOHLCVAndPrecision(t *testing.T) {
	for _, name := range []string{"negative_volume", "volume_precision", "total_precision", "nan", "infinity", "range", "open", "zero_volume", "one_zero", "large_prices"} {
		t.Run(name, func(t *testing.T) {
			cs, ctx := vwapTestInput()
			switch name {
			case "negative_volume":
				cs[0].Volume = -1
			case "volume_precision":
				cs[0].Volume = (1 << 53) + 1
			case "total_precision":
				cs[0].Volume = 1 << 53
				cs[1].Volume = 1
			case "nan":
				cs[0].High = math.NaN()
			case "infinity":
				cs[0].High = math.Inf(1)
			case "range":
				cs[0].High = 99
			case "open":
				cs[0].Open = 0
			case "zero_volume":
				cs[0].Volume = 0
				cs[1].Volume = 0
			case "one_zero":
				cs[0].Volume = 0
			case "large_prices":
				for i := range cs {
					cs[i].Open = 1e300
					cs[i].High = 1e300
					cs[i].Low = 1e300
					cs[i].Close = 1e300
				}
			}
			r := ProgramVWAP(cs, ctx)
			if name == "one_zero" {
				if !r.Available() || r.Value != 110 || r.Volume != 100 || r.Bars != 2 {
					t.Fatal(r)
				}
			} else if name == "large_prices" {
				if !r.Available() || math.Abs(r.Value/1e300-1) > 1e-14 {
					t.Fatal(r)
				}
			} else if r.Available() || r.Value != 0 || r.Issue == "" {
				t.Fatal("invalid value admitted", r)
			}
		})
	}
}

func TestProgramVWAPKnownPhasesExplainGapsWithoutFilling(t *testing.T) {
	for _, mode := range []string{sessioncalendar.Halt, sessioncalendar.Break, sessioncalendar.OpeningAuction, sessioncalendar.ClosingAuction, sessioncalendar.Unknown} {
		t.Run(mode, func(t *testing.T) {
			cs, ctx := vwapTestInput()
			cs[1].Begin = cs[1].Begin.Add(5 * time.Minute)
			ctx.AsOf = ctx.AsOf.Add(5 * time.Minute)
			if ProgramVWAP(cs, ctx).Issue != "vwap_window_incomplete" {
				t.Fatal("gap was silently filled")
			}
			ctx.Calendar = vwapTestCalendar(t, ctx, mode, cs[0].Begin.Add(-time.Hour))
			r := ProgramVWAP(cs, ctx)
			if mode == sessioncalendar.Unknown {
				if r.Available() || r.Issue != "vwap_calendar_unavailable" {
					t.Fatal(r)
				}
			} else if !r.Available() || r.Value != 105 || r.Volume != 200 || r.Bars != 2 || r.ExcludedWindows != 1 || r.CalendarID == "" {
				t.Fatal(r)
			}
		})
	}
}

func TestProgramVWAPAuctionIsExcludedHaltVolumeIsConflict(t *testing.T) {
	for _, mode := range []string{sessioncalendar.Halt, sessioncalendar.OpeningAuction} {
		cs, ctx := vwapTestInput()
		ctx.AsOf = ctx.AsOf.Add(5 * time.Minute)
		cs[1].Begin = cs[1].Begin.Add(5 * time.Minute)
		auction := cs[0]
		auction.Begin = auction.Begin.Add(5 * time.Minute)
		auction.Volume = 9999
		auction.Open, auction.High, auction.Low, auction.Close = 500, 500, 500, 500
		cs = []moex.Candle{cs[0], auction, cs[1]}
		ctx.Calendar = vwapTestCalendar(t, ctx, mode, cs[0].Begin.Add(-time.Hour))
		r := ProgramVWAP(cs, ctx)
		if mode == sessioncalendar.Halt {
			if r.Available() || r.Issue != "vwap_bar_during_halt_or_break" {
				t.Fatal(r)
			}
		} else if !r.Available() || r.Value != 105 || r.Volume != 200 || r.ExcludedWindows != 1 {
			t.Fatal(r)
		}
	}
}

func TestProgramVWAPFutureCalendarAndCurrentNoncontinuous(t *testing.T) {
	cs, ctx := vwapTestInput()
	cs[1].Begin = cs[1].Begin.Add(5 * time.Minute)
	ctx.AsOf = ctx.AsOf.Add(5 * time.Minute)
	ctx.Calendar = vwapTestCalendar(t, ctx, sessioncalendar.Halt, ctx.AsOf.Add(time.Minute))
	if r := ProgramVWAP(cs, ctx); r.Available() || r.Issue != "vwap_calendar_unavailable" {
		t.Fatal("future calendar used", r)
	}
	ctx.AsOf = ctx.AsOf.Add(2 * time.Minute)
	if r := ProgramVWAP(cs, ctx); !r.Available() || r.Value != 105 {
		t.Fatal("newly available historical declaration ignored", r)
	}
	cs, ctx = vwapTestInput()
	ctx.AsOf = ctx.AsOf.Add(5 * time.Minute)
	ctx.Calendar = vwapTestCalendar(t, ctx, sessioncalendar.Break, cs[0].Begin.Add(-time.Hour))
	cs[1].Volume = 0
	if r := ProgramVWAP(cs, ctx); r.Available() || r.Issue != "vwap_current_phase_not_continuous" {
		t.Fatal(r)
	}
}
