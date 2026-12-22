package atomloom

import (
	"context"
	"strconv"
)

// MaxTransformItems bounds one TRANSFORM collection before any row calls.
const MaxTransformItems = 4096

// MaxTransformOutputBytes bounds TRANSFORM's normalized JSON array, including separators.
const MaxTransformOutputBytes = 1 << 20

func (r *execution) runTransform(ctx context.Context, t target, path string, in Inputs) (any, error) {
	items := in["items"].([]any)
	if len(items) > MaxTransformItems {
		return nil, Reject(Limit)
	}
	delete(in, "items")
	out := make([]any, 0, len(items))
	used := 2
	for i, item := range items {
		if ctx.Err() != nil {
			return nil, Reject(Canceled)
		}
		in["item"] = item
		v, err := r.call(ctx, t, path+"["+strconv.Itoa(i)+"]", in)
		if err != nil {
			return nil, err
		}
		if t.plan != nil {
			envelope, ok := v.(Inputs)
			if !ok || len(envelope) != 1 {
				return nil, Reject(Invalid)
			}
			for _, value := range envelope {
				v = value
			}
		}
		if _, ok := v.(Inputs); !ok {
			return nil, Reject(Invalid)
		}
		snapshot, n, err := copyValue(v)
		if err != nil {
			return nil, err
		}
		if i != 0 {
			n++
		}
		if n > MaxTransformOutputBytes-used {
			return nil, Reject(Limit)
		}
		used += n
		out = append(out, snapshot)
	}
	if ctx.Err() != nil {
		return nil, Reject(Canceled)
	}
	return out, nil
}
