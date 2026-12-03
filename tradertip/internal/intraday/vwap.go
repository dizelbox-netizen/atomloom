package intraday

import (
	"math"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/sessioncalendar"
)

// VWAPPolicy declares a program feature window, not an exchange schedule or a
// trade-tape VWAP. The program's main window starts at 10:00 Moscow time.
const VWAPPolicy = "program-10h-msk-closed-contiguous-hlc3-vwap-v1"

type VWAPContext struct {
	IntervalMinutes int
	AsOf            time.Time
	Ticker          string
	Calendar        *sessioncalendar.Calendar
}

// VWAPObservation describes coverage as well as the numeric proxy. An empty
// CalendarID certifies no exchange phases. Excluded windows require a known
// declaration; missing candles alone never prove a halt or zero turnover.
type VWAPObservation struct {
	Policy                   string `json:"policy"`
	IntervalMinutes          int    `json:"intervalMinutes"`
	Anchor, Through, AsOf    time.Time
	Value, LastClose, Volume float64
	ReferencePrice           float64
	ReferenceBegin           time.Time
	IgnoredFormingBars       int
	Bars, ExcludedWindows    int
	CalendarID               string `json:",omitempty"`
	Issue                    string `json:"issue,omitempty"`
}

func vwapFinite(value float64) bool { return !math.IsNaN(value) && !math.IsInf(value, 0) }

func (o VWAPObservation) Available() bool {
	valid := o.Policy == VWAPPolicy && o.Issue == "" && o.IntervalMinutes > 0 && o.IntervalMinutes <= 60 && 60%o.IntervalMinutes == 0 &&
		!o.Anchor.IsZero() && o.Through.After(o.Anchor) && !o.Through.After(o.AsOf) &&
		o.Bars > 0 && o.Volume > 0 && o.Value > 0 && o.LastClose > 0 && o.ReferencePrice > 0 &&
		!o.ReferenceBegin.IsZero() && o.IgnoredFormingBars >= 0 && o.IgnoredFormingBars <= 1 &&
		vwapFinite(o.Value) && vwapFinite(o.LastClose) && vwapFinite(o.Volume) && vwapFinite(o.ReferencePrice)
	if !valid {
		return false
	}
	step := time.Duration(o.IntervalMinutes) * time.Minute
	if o.IgnoredFormingBars == 0 {
		return o.ReferenceBegin.Add(step).Equal(o.Through)
	}
	return o.ReferenceBegin.Equal(o.Through) && !o.ReferenceBegin.After(o.AsOf) && o.ReferenceBegin.Add(step).After(o.AsOf)
}

// ProgramVWAP consumes the current declared window's closed tail. Earlier
// dates/pre-anchor candles are irrelevant; callers independently validate the
// complete source history. Interval/as-of are explicit, never inferred from
// gaps. No input is sorted, filled, deduplicated, or modified.
func ProgramVWAP(cs []moex.Candle, ctx VWAPContext) (out VWAPObservation) {
	out.Policy, out.IntervalMinutes, out.AsOf = VWAPPolicy, ctx.IntervalMinutes, ctx.AsOf.UTC()
	out.CalendarID = ctx.Calendar.ID()
	fail := func(issue string) VWAPObservation {
		out.Issue = issue
		// An incomplete mean must not be published as a usable full window.
		out.Value = 0
		return out
	}
	if ctx.AsOf.IsZero() || ctx.IntervalMinutes <= 0 || ctx.IntervalMinutes > 60 || 60%ctx.IntervalMinutes != 0 {
		return fail("vwap_clock_unavailable")
	}
	msk := time.FixedZone("MSK", 3*60*60)
	local := ctx.AsOf.In(msk)
	out.Anchor = time.Date(local.Year(), local.Month(), local.Day(), 10, 0, 0, 0, msk).UTC()
	if !ctx.AsOf.After(out.Anchor) {
		return fail("vwap_before_program_anchor")
	}
	if len(cs) == 0 {
		return fail("vwap_history_missing")
	}
	step := time.Duration(ctx.IntervalMinutes) * time.Minute
	last := cs[len(cs)-1]
	if last.Begin.IsZero() {
		return fail("vwap_time_invalid")
	}
	if last.Begin.After(ctx.AsOf) {
		return fail("vwap_forming_or_future_bar")
	}
	if last.Close <= 0 || !vwapFinite(last.Close) {
		return fail("vwap_reference_price_invalid")
	}
	out.ReferenceBegin, out.ReferencePrice = last.Begin.UTC(), last.Close
	if last.Begin.Add(step).After(ctx.AsOf) {
		// A live quote may contain one currently forming bar. Its observed
		// price remains the reference; its incomplete HLC/volume never enter
		// the closed-bar VWAP. Future-begin bars are rejected above.
		out.IgnoredFormingBars = 1
		cs = cs[:len(cs)-1]
		if len(cs) == 0 {
			return fail("vwap_history_missing")
		}
		last = cs[len(cs)-1]
		if !last.Begin.Add(step).Equal(out.ReferenceBegin) {
			return fail("vwap_window_incomplete")
		}
		if ctx.Calendar != nil && !ctx.Calendar.WindowFor(ctx.Ticker, out.ReferenceBegin, out.ReferenceBegin.Add(step), ctx.AsOf).Allowed {
			return fail("vwap_current_phase_not_continuous")
		}
	}
	out.Through = last.Begin.Add(step).UTC()
	if out.Through.After(ctx.AsOf) {
		return fail("vwap_forming_or_future_bar")
	}
	if last.Begin.Before(out.Anchor) {
		return fail("vwap_history_missing")
	}
	first := len(cs) - 1
	for first > 0 && (cs[first-1].Begin.IsZero() || !cs[first-1].Begin.Before(out.Anchor)) {
		first--
	}
	window := cs[first:]
	for i, bar := range window {
		if bar.Begin.IsZero() || bar.Begin.Before(out.Anchor) || bar.Begin.Sub(out.Anchor)%step != 0 ||
			(i > 0 && !bar.Begin.After(window[i-1].Begin)) {
			return fail("vwap_time_order_or_grid_invalid")
		}
	}
	index, mean := 0, 0.
	var shares uint64
	for begin := out.Anchor; begin.Before(out.Through); begin = begin.Add(step) {
		end := begin.Add(step)
		present := index < len(window) && window[index].Begin.Equal(begin)
		var bar moex.Candle
		if present {
			bar = window[index]
			index++
		}
		if ctx.Calendar != nil {
			d := ctx.Calendar.ObservationFor(ctx.Ticker, begin, end, ctx.AsOf)
			if !d.Allowed {
				// Only a fully contained, explicitly known phase can explain an
				// exclusion. Unknown/closed/unpublished/cross-phase is no evidence.
				known := d.Reason == "calendar_mode_unsupported" && d.RecordID != "" &&
					!begin.Before(d.PhaseFrom) && !end.After(d.PhaseUntil)
				if !known || (d.Mode != sessioncalendar.Break && d.Mode != sessioncalendar.Halt &&
					d.Mode != sessioncalendar.OpeningAuction && d.Mode != sessioncalendar.ClosingAuction) {
					return fail("vwap_calendar_unavailable")
				}
				if present && bar.Volume != 0 && (d.Mode == sessioncalendar.Break || d.Mode == sessioncalendar.Halt) {
					return fail("vwap_bar_during_halt_or_break")
				}
				if end.Equal(out.Through) {
					return fail("vwap_current_phase_not_continuous")
				}
				out.ExcludedWindows++
				continue
			}
		}
		if !present {
			return fail("vwap_window_incomplete")
		}
		if bar.VolumeUnit != moex.VolumeShares {
			return fail("vwap_volume_unit_unavailable")
		}
		if bar.Volume < 0 || uint64(bar.Volume) > 1<<53 || bar.Open <= 0 || bar.Low <= 0 ||
			bar.High < bar.Low || bar.Close < bar.Low || bar.Close > bar.High || bar.Open < bar.Low || bar.Open > bar.High ||
			!vwapFinite(bar.Open) || !vwapFinite(bar.High) || !vwapFinite(bar.Low) || !vwapFinite(bar.Close) {
			return fail("vwap_ohlcv_invalid")
		}
		out.LastClose = bar.Close
		out.Bars++
		if bar.Volume == 0 {
			continue
		}
		volume := float64(bar.Volume)
		if uint64(bar.Volume) > (1<<53)-shares {
			return fail("vwap_arithmetic_unavailable")
		}
		shares += uint64(bar.Volume)
		total := float64(shares)
		price := bar.High/3 + bar.Low/3 + bar.Close/3
		if out.Volume == 0 {
			mean = price
		} else {
			mean += (price - mean) * (volume / total)
		}
		out.Volume = total
		if !vwapFinite(mean) || mean <= 0 {
			return fail("vwap_arithmetic_unavailable")
		}
	}
	if out.Volume == 0 {
		return fail("vwap_volume_unavailable")
	}
	out.Value = mean
	return out
}
