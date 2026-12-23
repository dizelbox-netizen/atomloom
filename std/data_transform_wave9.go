package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
	"strings"
	"unicode/utf8"
)

const wave9Limit = 4096
const wave9Wire = 1 << 20

func registerDataTransformWave9(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.allocate_integer_budget_int", Version: "1.0.0", Inputs: al.Ports{"weights": al.Array, "total": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: allocateIntegerBudget},
		{Descriptor: al.Spec{Name: "records.assign_threshold_bins_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "field": al.String, "edges": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: assignThresholdBins},
		{Descriptor: al.Spec{Name: "records.encode_categories", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "field": al.String, "categories": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: encodeCategories},
		{Descriptor: al.Spec{Name: "records.decode_categories", Version: "1.0.0", Inputs: al.Ports{"codes": al.Records, "field": al.String, "categories": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: decodeCategories},
		{Descriptor: al.Spec{Name: "records.rebase_group_values_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "baselines": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: rebaseGroupValues},
		{Descriptor: al.Spec{Name: "records.exact_lag_features_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "lags": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: exactLagFeatures},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave9Text(v any, empty bool) (string, error) {
	s, ok := v.(string)
	if !ok || !empty && s == "" || !utf8.ValidString(s) || strings.ContainsRune(s, '\uFFFD') {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > 256 {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}
func wave9Finish(ctx context.Context, v any) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	b, e := json.Marshal(v)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > wave9Wire {
		return nil, al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return v, nil
}
func wave9Records(v any) ([]any, error) {
	rows, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > wave9Limit {
		return nil, al.Reject(al.Limit)
	}
	for _, r := range rows {
		if _, ok := r.(al.Inputs); !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	return rows, nil
}
func allocateIntegerBudget(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw, ok := in["weights"].([]any)
	total, tok := in["total"].(int64)
	if len(in) != 2 || !ok || !tok || total < 0 || len(raw) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > wave9Limit {
		return nil, al.Reject(al.Limit)
	}
	weights := make([]int64, len(raw))
	den := new(big.Int)
	for i, v := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		w, ok := v.(int64)
		if !ok || w < 0 {
			return nil, al.Reject(al.Invalid)
		}
		weights[i] = w
		den.Add(den, big.NewInt(w))
	}
	if den.Sign() == 0 {
		return nil, al.Reject(al.Invalid)
	}
	type rank struct {
		i   int
		rem *big.Int
	}
	ranks := make([]rank, len(raw))
	alloc := make([]int64, len(raw))
	remaining := total
	for i, w := range weights {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		product := new(big.Int).Mul(big.NewInt(w), big.NewInt(total))
		q, rem := new(big.Int), new(big.Int)
		q.QuoRem(product, den, rem)
		alloc[i] = q.Int64()
		remaining -= alloc[i]
		ranks[i] = rank{i, rem}
	}
	sort.SliceStable(ranks, func(i, j int) bool { return ranks[i].rem.Cmp(ranks[j].rem) > 0 })
	if remaining < 0 || remaining > int64(len(ranks)) {
		return nil, al.Reject(al.Failed)
	}
	for i := int64(0); i < remaining; i++ {
		alloc[ranks[i].i]++
	}
	out := make([]any, len(alloc))
	for i, v := range alloc {
		out[i] = al.Inputs{"ordinal": int64(i), "allocation": v}
	}
	return wave9Finish(ctx, out)
}
func assignThresholdBins(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 3 {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := wave9Records(in["rows"])
	if e != nil {
		return nil, e
	}
	field, e := wave9Text(in["field"], false)
	if e != nil {
		return nil, e
	}
	raw, ok := in["edges"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) >= wave9Limit {
		return nil, al.Reject(al.Limit)
	}
	edges := make([]int64, len(raw))
	for i, v := range raw {
		n, ok := v.(int64)
		if !ok || i > 0 && n <= edges[i-1] {
			return nil, al.Reject(al.Invalid)
		}
		edges[i] = n
	}
	out := make([]any, 0, len(rows))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n, ok := raw.(al.Inputs)[field].(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		j := sort.Search(len(edges), func(j int) bool { return edges[j] > n })
		var a, b any
		if j > 0 {
			a = edges[j-1]
		}
		if j < len(edges) {
			b = edges[j]
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "bin": int64(j), "lower": a, "upper": b})
	}
	return wave9Finish(ctx, out)
}
func wave9Dictionary(raw any) ([]string, map[string]int64, error) {
	a, ok := raw.([]any)
	if !ok {
		return nil, nil, al.Reject(al.Invalid)
	}
	if len(a) > wave9Limit {
		return nil, nil, al.Reject(al.Limit)
	}
	list := make([]string, len(a))
	index := map[string]int64{}
	for i, v := range a {
		s, e := wave9Text(v, true)
		if e != nil {
			return nil, nil, e
		}
		if _, dup := index[s]; dup {
			return nil, nil, al.Reject(al.Conflict)
		}
		list[i] = s
		index[s] = int64(i)
	}
	return list, index, nil
}
func encodeCategories(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 3 {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := wave9Records(in["rows"])
	if e != nil {
		return nil, e
	}
	field, e := wave9Text(in["field"], false)
	if e != nil {
		return nil, e
	}
	_, dict, e := wave9Dictionary(in["categories"])
	if e != nil {
		return nil, e
	}
	out := make([]any, 0, len(rows))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v, ok := raw.(al.Inputs)[field]
		state := "missing"
		var code any
		if ok {
			state = "null"
			if v != nil {
				s, e := wave9Text(v, true)
				if e != nil {
					return nil, e
				}
				j, known := dict[s]
				if !known {
					return nil, al.Reject(al.Invalid)
				}
				state = "value"
				code = j
			}
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "state": state, "code": code})
	}
	return wave9Finish(ctx, out)
}
func decodeCategories(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 3 {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := wave9Records(in["codes"])
	if e != nil {
		return nil, e
	}
	field, e := wave9Text(in["field"], false)
	if e != nil {
		return nil, e
	}
	dict, _, e := wave9Dictionary(in["categories"])
	if e != nil {
		return nil, e
	}
	out := make([]any, 0, len(rows))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		ordinal, ok := r["ordinal"].(int64)
		state, sok := r["state"].(string)
		code, cok := r["code"]
		if !ok || ordinal != int64(i) || !sok || !cok {
			return nil, al.Reject(al.Invalid)
		}
		row := al.Inputs{}
		switch state {
		case "missing":
			if code != nil {
				return nil, al.Reject(al.Invalid)
			}
		case "null":
			if code != nil {
				return nil, al.Reject(al.Invalid)
			}
			row[field] = nil
		case "value":
			j, ok := code.(int64)
			if !ok || j < 0 || j >= int64(len(dict)) {
				return nil, al.Reject(al.Invalid)
			}
			row[field] = dict[j]
		default:
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, row)
	}
	return wave9Finish(ctx, out)
}
func rebaseGroupValues(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := wave9Records(in["rows"])
	if e != nil {
		return nil, e
	}
	bases, e := wave9Records(in["baselines"])
	if e != nil {
		return nil, e
	}
	parse := func(raw any) (string, int64, error) {
		r := raw.(al.Inputs)
		if len(r) != 2 {
			return "", 0, al.Reject(al.Invalid)
		}
		k, e := wave9Text(r["key"], false)
		if e != nil {
			return "", 0, e
		}
		v, ok := r["value"].(int64)
		if !ok {
			return "", 0, al.Reject(al.Invalid)
		}
		return k, v, nil
	}
	baseline := map[string]int64{}
	for _, raw := range bases {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		k, v, e := parse(raw)
		if e != nil {
			return nil, e
		}
		if v == 0 {
			return nil, al.Reject(al.Invalid)
		}
		if _, dup := baseline[k]; dup {
			return nil, al.Reject(al.Conflict)
		}
		baseline[k] = v
	}
	out := make([]any, 0, len(rows))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		k, v, e := parse(raw)
		if e != nil {
			return nil, e
		}
		b, ok := baseline[k]
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		q := new(big.Rat).SetFrac(big.NewInt(v), big.NewInt(b))
		out = append(out, al.Inputs{"ordinal": int64(i), "ratio": al.Inputs{"numerator": q.Num().String(), "denominator": q.Denom().String()}})
	}
	return wave9Finish(ctx, out)
}
func exactLagFeatures(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := wave9Records(in["rows"])
	if e != nil {
		return nil, e
	}
	raw, ok := in["lags"].([]any)
	if !ok || len(raw) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > 32 || len(rows)*len(raw) > 65536 {
		return nil, al.Reject(al.Limit)
	}
	lags := make([]int64, len(raw))
	seen := map[int64]bool{}
	for i, v := range raw {
		n, ok := v.(int64)
		if !ok || n <= 0 {
			return nil, al.Reject(al.Invalid)
		}
		if seen[n] {
			return nil, al.Reject(al.Conflict)
		}
		seen[n] = true
		lags[i] = n
	}
	type id struct {
		key string
		at  int64
	}
	ids := make([]id, len(rows))
	values := map[id]int64{}
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		k, e := wave9Text(r["key"], false)
		if e != nil {
			return nil, e
		}
		at, aok := r["at"].(int64)
		v, vok := r["value"].(int64)
		if !aok || !vok {
			return nil, al.Reject(al.Invalid)
		}
		x := id{k, at}
		if _, dup := values[x]; dup {
			return nil, al.Reject(al.Conflict)
		}
		values[x] = v
		ids[i] = x
	}
	out := make([]any, 0, len(rows))
	size := 2
	for i, x := range ids {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		f := make([]any, 0, len(lags))
		for _, lag := range lags {
			t := new(big.Int).Sub(big.NewInt(x.at), big.NewInt(lag))
			var value any
			if t.IsInt64() {
				if v, ok := values[id{x.key, t.Int64()}]; ok {
					value = v
				}
			}
			f = append(f, al.Inputs{"lag": lag, "value": value})
		}
		r := al.Inputs{"ordinal": int64(i), "features": f}
		b, e := json.Marshal(r)
		if e != nil {
			return nil, al.Reject(al.Failed)
		}
		size += len(b)
		if i > 0 {
			size++
		}
		if size > wave9Wire {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, r)
	}
	return wave9Finish(ctx, out)
}
