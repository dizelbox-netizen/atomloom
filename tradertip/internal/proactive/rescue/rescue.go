// Package rescue evaluates confirmed long positions using completed minutes.
// It never sends orders or derives executable prices from candle extremes.
package rescue

import (
	"math"
	"time"
)

type Policy struct {
	Loss float64 `json:"loss"`
	Wait int     `json:"wait"`
}

func Default() Policy { return Policy{Loss: .005, Wait: 10} }
func (p Policy) Valid() bool {
	return p.Loss >= .001 && p.Loss <= .1 && p.Wait >= 3 && p.Wait <= 240
}

// Keep only a short prefix of closes and the worst closing move since entry.
// The owner binds this to a unique fill and resets it when quantity changes.
type History struct {
	Last               time.Time
	Prev, Close, Worst float64
	Count              int
}
type Decision struct {
	State  string    `json:"state"`
	Minute time.Time `json:"minute"`
	Worst  float64   `json:"worst"`
	Net    float64   `json:"net"`
}

func (d Decision) Exit() bool { return d.State == "weak" || d.State == "reversal" }
func valid(x float64) bool    { return x > 0 && x < math.Inf(1) }

// Observe consumes a completed minute once. No backfill across a gap. A rise
// gets time to develop. A recovery followed by a pullback may lock in an
// acceptable net profit before the regular price-activation level is reached.
func (h *History) Observe(p Policy, opened, at time.Time, entry, close, tick, net, floor float64) Decision {
	if !p.Valid() || !valid(entry) || !valid(close) || !valid(tick) || opened.IsZero() || at.IsZero() ||
		!at.Equal(at.Truncate(time.Minute)) || at.Add(-time.Minute).Before(opened) ||
		!at.After(h.Last) || math.IsNaN(net) || math.IsInf(net, 0) || !(floor >= 0 && floor <= 1) {
		return Decision{State: "unavailable"}
	}
	if !at.Equal(h.Last.Add(time.Minute)) || h.Count < 1 || h.Count > 3 ||
		!valid(h.Close) || (h.Count >= 2 && !valid(h.Prev)) || !(h.Worst <= 0 && h.Worst > -1) {
		*h = History{}
	}
	prev, older := h.Close, h.Prev
	h.Count = min(3, h.Count+1)
	h.Last, h.Prev, h.Close = at, prev, close
	move := close/entry - 1
	h.Worst = min(h.Worst, move)
	d := Decision{State: "watch", Minute: at, Worst: h.Worst, Net: net}
	if h.Count < 3 || at.Sub(opened) < time.Duration(p.Wait)*time.Minute {
		d.State = "warming"
		return d
	}
	if h.Worst > -p.Loss*.7 {
		return d
	}
	falling := prev-close >= tick*(1-1e-8)
	d.State = "recovery"
	if falling && net >= floor && move > 0 {
		d.State = "reversal"
	} else if falling && older-prev >= tick*(1-1e-8) && move <= -p.Loss*.7 && net <= -p.Loss {
		d.State = "weak"
	}
	return d
}
