package std

import (
	"context"
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	eventTickMatchMaxSide   = 8192
	eventTickMatchMaxOutput = 1 << 20
)

func registerEventTickMatching(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{
			Name: "time.match_event_ticks_int", Version: "1.0.0",
			Inputs: al.Ports{"expected": al.Array, "observed": al.Array, "early": al.Int, "late": al.Int},
			Output: al.Object, Effect: al.Pure,
		},
		Apply: matchEventTicks,
	})
}

// matchEventTicks consumes each ordinal at most once. For two nondecreasing
// streams and common closed early/late tolerances, match earliest feasible
// pairs: exchanging crossing pairs preserves eligibility, so this maximizes
// match count. It is not a nearest-event or minimum-lag matcher.
func matchEventTicks(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	expectedRaw, a := in["expected"].([]any)
	observedRaw, b := in["observed"].([]any)
	early, c := in["early"].(int64)
	late, d := in["late"].(int64)
	if !a || !b || !c || !d || early < 0 || late < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(expectedRaw) > eventTickMatchMaxSide || len(observedRaw) > eventTickMatchMaxSide {
		return nil, al.Reject(al.Limit)
	}
	read := func(raw []any) ([]int64, error) {
		ticks := make([]int64, 0, len(raw))
		for i, value := range raw {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			tick, ok := value.(int64)
			if !ok || i > 0 && tick < ticks[i-1] {
				return nil, al.Reject(al.Invalid)
			}
			ticks = append(ticks, tick)
		}
		return ticks, nil
	}
	expected, err := read(expectedRaw)
	if err != nil {
		return nil, err
	}
	observed, err := read(observedRaw)
	if err != nil {
		return nil, err
	}

	pairs := make([]any, 0, min(len(expected), len(observed)))
	missing := make([]any, 0, len(expected))
	extra := make([]any, 0, len(observed))
	size := len(`{"pairs":[],"unmatched_expected":[],"unmatched_observed":[]}`)
	appendRow := func(dst *[]any, row al.Inputs) error {
		raw, err := json.Marshal(row)
		if err != nil {
			return al.Reject(al.Invalid)
		}
		n := len(raw)
		if len(*dst) != 0 {
			n++
		}
		if n > eventTickMatchMaxOutput-size {
			return al.Reject(al.Limit)
		}
		size += n
		*dst = append(*dst, row)
		return nil
	}
	unmatched := func(dst *[]any, index int, tick int64) error {
		return appendRow(dst, al.Inputs{"index": int64(index), "tick": tick})
	}
	for i, j := 0, 0; i < len(expected) || j < len(observed); {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if i == len(expected) {
			if err := unmatched(&extra, j, observed[j]); err != nil {
				return nil, err
			}
			j++
			continue
		}
		if j == len(observed) {
			if err := unmatched(&missing, i, expected[i]); err != nil {
				return nil, err
			}
			i++
			continue
		}
		e, o := expected[i], observed[j]
		var lag int64
		// The signed comparison establishes which mathematical difference
		// is nonnegative; unsigned subtraction preserves it through a signed
		// boundary. Convert to signed only after checking <= int64 tolerance.
		if o < e {
			distance := uint64(e) - uint64(o)
			if distance > uint64(early) {
				if err := unmatched(&extra, j, o); err != nil {
					return nil, err
				}
				j++
				continue
			}
			lag = -int64(distance)
		} else {
			distance := uint64(o) - uint64(e)
			if distance > uint64(late) {
				if err := unmatched(&missing, i, e); err != nil {
					return nil, err
				}
				i++
				continue
			}
			lag = int64(distance)
		}
		if err := appendRow(&pairs, al.Inputs{
			"expected_index": int64(i), "expected_tick": e,
			"observed_index": int64(j), "observed_tick": o, "lag": lag,
		}); err != nil {
			return nil, err
		}
		i++
		j++
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"pairs": pairs, "unmatched_expected": missing, "unmatched_observed": extra}, nil
}
