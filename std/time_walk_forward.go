package std

import (
	"context"
	"math/big"

	al "github.com/dizelbox-netizen/atomloom"
)

const walkForwardCap = 2048

func registerWalkForward(r *al.Registry) error {
	return r.Register(al.Func{Descriptor: al.Spec{Name: "time.walk_forward_windows_int", Version: "1.0.0", Inputs: al.Ports{
		"start": al.Int, "end": al.Int, "train_width": al.Int, "validation_width": al.Int, "step": al.Int, "gap": al.Int, "expanding": al.Bool,
	}, Output: al.Records, Effect: al.Pure}, Apply: walkForwardWindows})
}
func walkForwardWindows(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	start, sok := in["start"].(int64)
	end, eok := in["end"].(int64)
	train, tok := in["train_width"].(int64)
	valid, vok := in["validation_width"].(int64)
	step, stepOK := in["step"].(int64)
	gap, gok := in["gap"].(int64)
	expanding, xok := in["expanding"].(bool)
	if !sok || !eok || !tok || !vok || !stepOK || !gok || !xok || start >= end || train <= 0 || valid <= 0 || step < valid || gap < 0 {
		return nil, al.Reject(al.Invalid)
	}
	// Preflight the exact number of full folds before allocating. Signed
	// endpoints may span more than MaxInt64, as may intermediate sums.
	origin, bound := big.NewInt(start), big.NewInt(end)
	trainWidth, validWidth, shift, gapWidth := big.NewInt(train), big.NewInt(valid), big.NewInt(step), big.NewInt(gap)
	te := new(big.Int).Add(origin, trainWidth)
	vs := new(big.Int).Add(te, gapWidth)
	ve := new(big.Int).Add(vs, validWidth)
	if ve.Cmp(bound) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		return []any{}, nil
	}
	count := new(big.Int).Sub(bound, ve)
	count.Quo(count, shift).Add(count, big.NewInt(1))
	if count.Cmp(big.NewInt(walkForwardCap)) > 0 {
		return nil, al.Reject(al.Limit)
	}
	n := int(count.Int64())
	out := make([]any, 0, n)
	ts := new(big.Int).Set(origin)
	for i := 0; i < n; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		// Complete folds all lie inside caller's signed global range.
		if !ts.IsInt64() || !te.IsInt64() || !vs.IsInt64() || !ve.IsInt64() {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, al.Inputs{"fold": int64(i), "train_start": ts.Int64(), "train_end": te.Int64(), "validation_start": vs.Int64(), "validation_end": ve.Int64()})
		if !expanding {
			ts.Add(ts, shift)
		}
		te.Add(te, shift)
		vs.Add(vs, shift)
		ve.Add(ve, shift)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}
