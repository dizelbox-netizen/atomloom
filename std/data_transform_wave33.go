package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
)

func registerDataTransformWave33(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.encode_grouped_integer_deltas_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: encodeGroupedIntegerDeltas},
		{Descriptor: al.Spec{Name: "records.decode_grouped_integer_deltas_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: decodeGroupedIntegerDeltas},
		{Descriptor: al.Spec{Name: "records.pack_integer_reference_blocks_int", Version: "1.0.0", Inputs: al.Ports{"values": al.Array, "block_size": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: packIntegerReferenceBlocks},
		{Descriptor: al.Spec{Name: "records.unpack_integer_reference_blocks_int", Version: "1.0.0", Inputs: al.Ports{"blocks": al.Records}, Output: al.Array, Effect: al.Pure}, Apply: unpackIntegerReferenceBlocks},
		{Descriptor: al.Spec{Name: "records.classify_interval_pairs_int", Version: "1.0.0", Inputs: al.Ports{"pairs": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: classifyIntervalPairs},
		{Descriptor: al.Spec{Name: "records.partition_integer_field_constraints", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "rules": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: partitionIntegerFieldConstraints},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave33Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return wave12Cap(in)
}
func wave33Decimal(v any) (*big.Int, error) {
	s, ok := v.(string)
	if !ok || len(s) == 0 || len(s) > 21 {
		return nil, al.Reject(al.Invalid)
	}
	n, ok := new(big.Int).SetString(s, 10)
	if !ok || n.String() != s {
		return nil, al.Reject(al.Invalid)
	}
	return n, nil
}
func encodeGroupedIntegerDeltas(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave33Start(ctx, in, 1); e != nil {
		return nil, e
	}
	rows, e := wave33Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	prev := map[string]int64{}
	out := make([]any, 0, len(rows))
	for _, row := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		k, e := wave12Text(row["key"])
		v, ok := row["value"].(int64)
		if e != nil {
			return nil, e
		}
		if !ok || len(row) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		d := new(big.Int).Sub(big.NewInt(v), big.NewInt(prev[k]))
		prev[k] = v
		out = append(out, al.Inputs{"key": k, "delta": d.String()})
	}
	return wave12Finish(ctx, out)
}
func decodeGroupedIntegerDeltas(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave33Start(ctx, in, 1); e != nil {
		return nil, e
	}
	rows, e := wave33Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	prev := map[string]int64{}
	out := make([]any, 0, len(rows))
	for _, row := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		k, e := wave12Text(row["key"])
		if e != nil {
			return nil, e
		}
		if len(row) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		d, e := wave33Decimal(row["delta"])
		if e != nil {
			return nil, e
		}
		d.Add(d, big.NewInt(prev[k]))
		if !d.IsInt64() {
			return nil, al.Reject(al.Invalid)
		}
		v := d.Int64()
		prev[k] = v
		out = append(out, al.Inputs{"key": k, "value": v})
	}
	return wave12Finish(ctx, out)
}
func packIntegerReferenceBlocks(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave33Start(ctx, in, 2); e != nil {
		return nil, e
	}
	raw, ok := in["values"].([]any)
	n, ok2 := in["block_size"].(int64)
	if !ok || !ok2 || n < 1 || n > 1024 {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0)
	for i := 0; i < len(raw); i += int(n) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		part := raw[i:min(i+int(n), len(raw))]
		base, ok := part[0].(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		for _, x := range part {
			v, ok := x.(int64)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			base = min(base, v)
		}
		offsets := make([]any, 0, len(part))
		for _, x := range part {
			offsets = append(offsets, new(big.Int).Sub(big.NewInt(x.(int64)), big.NewInt(base)).String())
		}
		out = append(out, al.Inputs{"base": base, "offsets": offsets})
	}
	return wave12Finish(ctx, out)
}
func unpackIntegerReferenceBlocks(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave33Start(ctx, in, 1); e != nil {
		return nil, e
	}
	rows, e := wave33Rows(in["blocks"])
	if e != nil {
		return nil, e
	}
	out := make([]any, 0)
	for _, row := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		b, ok := row["base"].(int64)
		xs, ok2 := row["offsets"].([]any)
		if len(row) != 2 || !ok || !ok2 || len(xs) == 0 || len(xs) > 1024 {
			return nil, al.Reject(al.Invalid)
		}
		if len(out)+len(xs) > 4096 {
			return nil, al.Reject(al.Limit)
		}
		zero := false
		for _, x := range xs {
			d, e := wave33Decimal(x)
			if e != nil {
				return nil, e
			}
			if d.Sign() < 0 {
				return nil, al.Reject(al.Invalid)
			}
			zero = zero || d.Sign() == 0
			d.Add(d, big.NewInt(b))
			if !d.IsInt64() {
				return nil, al.Reject(al.Invalid)
			}
			out = append(out, d.Int64())
		}
		if !zero {
			return nil, al.Reject(al.Invalid)
		}
	}
	return wave12Finish(ctx, out)
}
func classifyIntervalPairs(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave33Start(ctx, in, 1); e != nil {
		return nil, e
	}
	rows, e := wave33Rows(in["pairs"])
	if e != nil {
		return nil, e
	}
	out := make([]any, 0, len(rows))
	for i, row := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		a, ok := row["left_start"].(int64)
		b, ok2 := row["left_end"].(int64)
		c, ok3 := row["right_start"].(int64)
		d, ok4 := row["right_end"].(int64)
		if len(row) != 4 || !ok || !ok2 || !ok3 || !ok4 || a >= b || c >= d {
			return nil, al.Reject(al.Invalid)
		}
		var relation string
		switch {
		case b < c:
			relation = "before"
		case b == c:
			relation = "meets"
		case a > d:
			relation = "after"
		case a == d:
			relation = "met_by"
		case a == c && b == d:
			relation = "equal"
		case a == c && b < d:
			relation = "starts"
		case a == c:
			relation = "started_by"
		case b == d && a > c:
			relation = "finishes"
		case b == d:
			relation = "finished_by"
		case a < c && b > d:
			relation = "contains"
		case a > c && b < d:
			relation = "during"
		case a < c:
			relation = "overlaps"
		default:
			relation = "overlapped_by"
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "relation": relation})
	}
	return wave12Finish(ctx, out)
}
func partitionIntegerFieldConstraints(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave33Start(ctx, in, 2); e != nil {
		return nil, e
	}
	rows, e := wave33Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	rules, e := wave33Rows(in["rules"])
	if e != nil {
		return nil, e
	}
	if len(rules) == 0 || len(rules) > 32 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows)*len(rules) > 32768 {
		return nil, al.Reject(al.Limit)
	}
	type rule struct{ l, r, op string }
	rs := make([]rule, 0, len(rules))
	for _, x := range rules {
		l, e := wave12Text(x["left"])
		if e != nil {
			return nil, e
		}
		r, e := wave12Text(x["right"])
		if e != nil {
			return nil, e
		}
		op, ok := x["op"].(string)
		if len(x) != 3 || !ok {
			return nil, al.Reject(al.Invalid)
		}
		switch op {
		case "lt", "le", "eq", "ne", "ge", "gt":
		default:
			return nil, al.Reject(al.Invalid)
		}
		rs = append(rs, rule{l, r, op})
	}
	accepted, rejected := make([]any, 0), make([]any, 0)
	for i, row := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		failed := make([]any, 0)
		for j, r := range rs {
			l, ok := row[r.l].(int64)
			v, ok2 := row[r.r].(int64)
			if !ok || !ok2 {
				return nil, al.Reject(al.Invalid)
			}
			var yes bool
			switch r.op {
			case "lt":
				yes = l < v
			case "le":
				yes = l <= v
			case "eq":
				yes = l == v
			case "ne":
				yes = l != v
			case "ge":
				yes = l >= v
			case "gt":
				yes = l > v
			}
			if !yes {
				failed = append(failed, int64(j))
			}
		}
		if len(failed) == 0 {
			accepted = append(accepted, row)
		} else {
			rejected = append(rejected, al.Inputs{"ordinal": int64(i), "row": row, "failed_rules": failed})
		}
	}
	return wave12Finish(ctx, al.Inputs{"accepted": accepted, "rejected": rejected})
}

func wave33Rows(v any) ([]al.Inputs, error) {
	rows, e := wave12Rows(v)
	if e != nil {
		return nil, e
	}
	out := make([]al.Inputs, len(rows))
	for i, r := range rows {
		out[i] = r.(al.Inputs)
	}
	return out, nil
}
