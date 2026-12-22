package std

import (
	"cmp"
	"context"
	"math/big"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const linearRationalLimit = 1024

type linearRationalSample struct{ at, value int64 }

func registerLinearRationalSeries(r *al.Registry) error {
	for _, op := range [...]struct {
		name string
		in   al.Ports
		out  al.Kind
		fn   func(context.Context, al.Inputs) (any, error)
	}{
		{"metrics.linear_resample_rational_int", al.Ports{"samples": al.Records, "times": al.Array, "max_gap": al.Int}, al.Records, linearRationalResample},
		{"metrics.linear_integral_rational_int", al.Ports{"samples": al.Records, "start": al.Int, "end": al.Int, "max_gap": al.Int}, al.Object, linearRationalIntegral},
	} {
		if err := r.Register(al.Func{
			Descriptor: al.Spec{Name: op.name, Version: "1.0.0", Inputs: op.in, Output: op.out, Effect: al.Pure},
			Apply:      op.fn,
		}); err != nil {
			return err
		}
	}
	return nil
}

func linearRationalInputs(ctx context.Context, in al.Inputs) ([]linearRationalSample, uint64, error) {
	if ctx.Err() != nil {
		return nil, 0, al.Reject(al.Canceled)
	}
	gap := in["max_gap"].(int64)
	raw := in["samples"].([]any)
	if len(raw) > linearRationalLimit {
		return nil, 0, al.Reject(al.Limit)
	}
	if len(raw) < 2 || gap <= 0 {
		return nil, 0, al.Reject(al.Invalid)
	}
	samples := make([]linearRationalSample, 0, len(raw))
	for _, item := range raw {
		if ctx.Err() != nil {
			return nil, 0, al.Reject(al.Canceled)
		}
		m := item.(al.Inputs)
		at, atOK := m["at"].(int64)
		value, valueOK := m["value"].(int64)
		if len(m) != 2 || !atOK || !valueOK || len(samples) != 0 && samples[len(samples)-1].at >= at {
			return nil, 0, al.Reject(al.Invalid)
		}
		samples = append(samples, linearRationalSample{at, value})
	}
	return samples, uint64(gap), nil
}

func linearRationalSpan(start, end int64) uint64 {
	// Every caller establishes start <= end, so unsigned subtraction is
	// the mathematical span even when it exceeds signed int64.
	return uint64(end) - uint64(start)
}

func linearRationalValue(a, b linearRationalSample, t int64) *big.Rat {
	// t is between the strict endpoints, inclusive. Compute the weighted
	// numerator directly to avoid signed overflow in value or time deltas.
	var left, right, den, weight big.Int
	left.Mul(left.SetInt64(a.value), weight.SetUint64(linearRationalSpan(t, b.at)))
	right.Mul(right.SetInt64(b.value), weight.SetUint64(linearRationalSpan(a.at, t)))
	left.Add(&left, &right)
	return new(big.Rat).SetFrac(&left, den.SetUint64(linearRationalSpan(a.at, b.at)))
}

func linearRationalWire(r *big.Rat) al.Inputs {
	return al.Inputs{"numerator": r.Num().String(), "denominator": r.Denom().String()}
}

func linearRationalResample(ctx context.Context, in al.Inputs) (any, error) {
	samples, gap, err := linearRationalInputs(ctx, in)
	if err != nil {
		return nil, err
	}
	times := in["times"].([]any)
	if len(times) > linearRationalLimit {
		return nil, al.Reject(al.Limit)
	}
	for _, t := range times {
		if _, ok := t.(int64); !ok {
			return bad()
		}
	}
	out := make([]any, 0, len(times))
	for _, raw := range times {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		t := raw.(int64)
		i, found := slices.BinarySearchFunc(samples, t, func(s linearRationalSample, t int64) int {
			return cmp.Compare(s.at, t)
		})
		status := "outside"
		var value any
		switch {
		case found:
			status = "observed"
			value = linearRationalWire(new(big.Rat).SetInt64(samples[i].value))
		case i > 0 && i < len(samples):
			a, b := samples[i-1], samples[i]
			if linearRationalSpan(a.at, b.at) > gap {
				status = "gap"
			} else {
				status = "interpolated"
				value = linearRationalWire(linearRationalValue(a, b, t))
			}
		}
		out = append(out, al.Inputs{"at": t, "status": status, "value": value})
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}

func linearRationalIntegral(ctx context.Context, in al.Inputs) (any, error) {
	samples, gap, err := linearRationalInputs(ctx, in)
	if err != nil {
		return nil, err
	}
	start, end := in["start"].(int64), in["end"].(int64)
	if start >= end {
		return bad()
	}
	report := func(status string, v any) al.Inputs {
		return al.Inputs{"start": start, "end": end, "status": status, "integral": v}
	}
	if start < samples[0].at || end > samples[len(samples)-1].at {
		return report("outside", nil), nil
	}

	// A full segment adds an integer to twice its exact area. Only the
	// first and last clipped segment can introduce additional denominators.
	var fullTwice, width, sumValues, part big.Int
	var partial, contribution, factor big.Rat
	for i := 1; i < len(samples); i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		a, b := samples[i-1], samples[i]
		left, right := max(start, a.at), min(end, b.at)
		if left >= right {
			continue
		}
		if linearRationalSpan(a.at, b.at) > gap {
			return report("gap", nil), nil
		}
		width.SetUint64(linearRationalSpan(left, right))
		if left == a.at && right == b.at {
			sumValues.SetInt64(a.value)
			part.SetInt64(b.value)
			sumValues.Add(&sumValues, &part)
			part.Mul(&sumValues, &width)
			fullTwice.Add(&fullTwice, &part)
		} else {
			contribution.Add(linearRationalValue(a, b, left), linearRationalValue(a, b, right))
			factor.SetInt(&width)
			contribution.Mul(&contribution, &factor)
			factor.SetInt64(2)
			contribution.Quo(&contribution, &factor)
			partial.Add(&partial, &contribution)
		}
	}
	factor.SetFrac(&fullTwice, big.NewInt(2))
	partial.Add(&partial, &factor)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return report("covered", linearRationalWire(&partial)), nil
}
