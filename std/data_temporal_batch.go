package std

import (
	"context"
	"encoding/json"
	"math/big"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const dataBatchRows = 4096
const dataBatchWire = 1 << 20

func registerDataTemporalBatch(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.audit_arrival_order_int", Version: "1.0.0", Inputs: al.Ports{"ticks": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: auditArrivalOrder},
		{Descriptor: al.Spec{Name: "records.audit_append_prefix", Version: "1.0.0", Inputs: al.Ports{"before": al.Records, "after": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: auditAppendPrefix},
		{Descriptor: al.Spec{Name: "time.interval_depth_histogram_int", Version: "1.0.0", Inputs: al.Ports{"period": al.Object, "intervals": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: intervalDepthHistogram},
		{Descriptor: al.Spec{Name: "records.audit_idempotent_batch", Version: "1.0.0", Inputs: al.Ports{"baseline": al.Records, "batch": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: auditIdempotentBatch},
		{Descriptor: al.Spec{Name: "records.audit_revision_forks_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: auditRevisionForks},
		{Descriptor: al.Spec{Name: "records.partition_value_runs", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "field": al.String, "kind": al.String}, Output: al.Records, Effect: al.Pure}, Apply: partitionValueRuns},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func dataBatchRecordCap(rows []any) error {
	if len(rows) > dataBatchRows {
		return al.Reject(al.Limit)
	}
	return nil
}
func dataBatchWireCap(v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return al.Reject(al.Invalid)
	}
	if len(b) > dataBatchWire {
		return al.Reject(al.Limit)
	}
	return nil
}
func dataBatchResult(ctx context.Context, v any) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if e := dataBatchWireCap(v); e != nil {
		return nil, e
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return v, nil
}
func dataBatchString(v any, empty bool, limit int) (string, error) {
	s, ok := v.(string)
	if !ok || (!empty && s == "") || !utf8.ValidString(s) || strings.ContainsRune(s, '\uFFFD') {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > limit {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}

// Counts order defects by ordinal, not by inferred observation timestamp.
func auditArrivalOrder(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw, ok := in["ticks"].([]any)
	if !ok || len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > 2048 {
		return nil, al.Reject(al.Limit)
	}
	ticks := make([]int64, len(raw))
	for i, v := range raw {
		n, ok := v.(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		ticks[i] = n
	}
	var inv, tied, late int64
	var first any
	var high int64
	for i, t := range ticks {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if i > 0 && t < high {
			late++
		}
		if i == 0 || t > high {
			high = t
		}
		for j := 0; j < i; j++ {
			if ticks[j] > t {
				inv++
				if first == nil {
					first = al.Inputs{"earlier": int64(j), "later": int64(i)}
				}
			} else if ticks[j] == t {
				tied++
			}
		}
	}
	return dataBatchResult(ctx, al.Inputs{"count": int64(len(ticks)), "inversions": inv, "tied_pairs": tied, "late_to_highwater": late, "first_inversion": first})
}

// Structural append-only audit: order and multiplicity matter.
func auditAppendPrefix(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	a, ok := in["before"].([]any)
	b, bok := in["after"].([]any)
	if !ok || !bok || len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	for _, rows := range [][]any{a, b} {
		if e := dataBatchRecordCap(rows); e != nil {
			return nil, e
		}
		for _, raw := range rows {
			if _, ok := raw.(al.Inputs); !ok {
				return nil, al.Reject(al.Invalid)
			}
		}
	}
	if e := dataBatchWireCap([]any{a, b}); e != nil {
		return nil, e
	}
	p := 0
	for p < len(a) && p < len(b) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if !reflect.DeepEqual(a[p], b[p]) {
			break
		}
		p++
	}
	state := "mutated"
	var added int64
	var mismatch any
	switch {
	case p == len(a) && p == len(b):
		state = "unchanged"
	case p == len(a):
		state = "appended"
		added = int64(len(b) - p)
	case p == len(b):
		state = "truncated"
		mismatch = int64(p)
	default:
		mismatch = int64(p)
	}
	return dataBatchResult(ctx, al.Inputs{"state": state, "common_prefix": int64(p), "before_count": int64(len(a)), "after_count": int64(len(b)), "appended_count": added, "first_changed_or_missing": mismatch})
}

// Exact signed wide duration per concurrency depth, clipped to period.
func intervalDepthHistogram(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	p, pok := in["period"].(al.Inputs)
	rows, ok := in["intervals"].([]any)
	if !pok || !ok || len(in) != 2 || len(p) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	low, lok := p["start"].(int64)
	high, hok := p["end"].(int64)
	if !lok || !hok || low >= high {
		return nil, al.Reject(al.Invalid)
	}
	if e := dataBatchRecordCap(rows); e != nil {
		return nil, e
	}
	changes := map[int64]int64{low: 0, high: 0}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		a, aok := r["start"].(int64)
		b, bok := r["end"].(int64)
		if !aok || !bok || a >= b {
			return nil, al.Reject(al.Invalid)
		}
		a = max(a, low)
		b = min(b, high)
		if a < b {
			changes[a]++
			changes[b]--
		}
	}
	points := make([]int64, 0, len(changes))
	for x := range changes {
		points = append(points, x)
	}
	slices.Sort(points)
	totals := map[int64]*big.Int{}
	var depth int64
	for i := 0; i < len(points)-1; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		x, y := points[i], points[i+1]
		depth += changes[x]
		if totals[depth] == nil {
			totals[depth] = new(big.Int)
		}
		totals[depth].Add(totals[depth], new(big.Int).Sub(big.NewInt(y), big.NewInt(x)))
	}
	levels := make([]int64, 0, len(totals))
	for d := range totals {
		levels = append(levels, d)
	}
	slices.Sort(levels)
	out := make([]any, 0, len(levels))
	for _, d := range levels {
		out = append(out, al.Inputs{"depth": d, "duration": totals[d].String()})
	}
	return dataBatchResult(ctx, out)
}

// Compare later occurrences against baseline or the first new occurrence,
// never replacing a conflicting value.
func auditIdempotentBatch(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	baseline, bok := in["baseline"].([]any)
	batch, ok := in["batch"].([]any)
	if !bok || !ok || len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	for _, rows := range [][]any{baseline, batch} {
		if e := dataBatchRecordCap(rows); e != nil {
			return nil, e
		}
	}
	if e := dataBatchWireCap([]any{baseline, batch}); e != nil {
		return nil, e
	}
	type item struct {
		id      string
		payload any
	}
	parse := func(rows []any) ([]item, error) {
		out := make([]item, 0, len(rows))
		for _, raw := range rows {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			r, ok := raw.(al.Inputs)
			if !ok || len(r) != 2 {
				return nil, al.Reject(al.Invalid)
			}
			id, e := dataBatchString(r["id"], false, 256)
			if e != nil {
				return nil, e
			}
			v, ok := r["payload"]
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			out = append(out, item{id, v})
		}
		return out, nil
	}
	a, e := parse(baseline)
	if e != nil {
		return nil, e
	}
	b, e := parse(batch)
	if e != nil {
		return nil, e
	}
	known := map[string]any{}
	for _, x := range a {
		if _, ok := known[x.id]; ok {
			return nil, al.Reject(al.Conflict)
		}
		known[x.id] = x.payload
	}
	var fresh, replayed, conflict int64
	rows := make([]any, 0, len(b))
	for i, x := range b {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		old, exists := known[x.id]
		status := "new"
		if !exists {
			fresh++
			known[x.id] = x.payload
		} else if reflect.DeepEqual(old, x.payload) {
			replayed++
			status = "replayed"
		} else {
			conflict++
			status = "conflicting"
		}
		rows = append(rows, al.Inputs{"ordinal": int64(i), "status": status})
	}
	return dataBatchResult(ctx, al.Inputs{"new": fresh, "replayed": replayed, "conflicting": conflict, "rows": rows})
}
func auditRevisionForks(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, ok := in["rows"].([]any)
	if !ok || len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	if e := dataBatchRecordCap(rows); e != nil {
		return nil, e
	}
	type identity struct {
		key     string
		version int64
	}
	type revision struct {
		id       identity
		previous any
	}
	values := make([]revision, 0, len(rows))
	known := map[identity]int64{}
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		key, e := dataBatchString(r["key"], false, 256)
		if e != nil {
			return nil, e
		}
		v, vok := r["version"].(int64)
		p, pok := r["previous"]
		_, prevInt := p.(int64)
		if !vok || !pok || p != nil && !prevInt {
			return nil, al.Reject(al.Invalid)
		}
		id := identity{key, v}
		if _, exists := known[id]; exists {
			return nil, al.Reject(al.Conflict)
		}
		known[id] = int64(i)
		values = append(values, revision{id, p})
	}
	children := map[identity]int64{}
	states := make([]string, len(values))
	parents := make([]any, len(values))
	for i, v := range values {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if v.previous == nil {
			states[i] = "root"
			continue
		}
		p := v.previous.(int64)
		id := identity{v.id.key, p}
		if p >= v.id.version {
			states[i] = "nonincreasing"
			continue
		}
		ordinal, ok := known[id]
		if !ok {
			states[i] = "missing_predecessor"
			continue
		}
		states[i] = "linked"
		parents[i] = ordinal
		children[id]++
	}
	out := make([]any, 0, len(values))
	for i, v := range values {
		n := children[v.id]
		out = append(out, al.Inputs{"ordinal": int64(i), "state": states[i], "predecessor_ordinal": parents[i], "successor_count": n, "fork": n > 1})
	}
	return dataBatchResult(ctx, out)
}

// Run-length segmentation of an ordered nullable scalar field.
func partitionValueRuns(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, ok := in["rows"].([]any)
	if !ok || len(in) != 3 {
		return nil, al.Reject(al.Invalid)
	}
	if e := dataBatchRecordCap(rows); e != nil {
		return nil, e
	}
	field, e := dataBatchString(in["field"], false, 128)
	if e != nil {
		return nil, e
	}
	raw, ok := in["kind"].(string)
	k := al.Kind(raw)
	if !ok || (k != al.String && k != al.Int && k != al.Bool) {
		return nil, al.Reject(al.Invalid)
	}
	type cell struct {
		present bool
		value   any
	}
	cells := make([]cell, len(rows))
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := v.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		value, exists := row[field]
		if value != nil {
			if !al.Matches(k, value) {
				return nil, al.Reject(al.Invalid)
			}
			if k == al.String {
				if _, e := dataBatchString(value, true, 4096); e != nil {
					return nil, e
				}
			}
		}
		cells[i] = cell{exists, value}
	}
	out := make([]any, 0)
	size := 2
	for i := 0; i < len(cells); {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		c := cells[i]
		j := i + 1
		for j < len(cells) && cells[j] == c {
			j++
		}
		state := "missing"
		if c.present {
			state = "null"
			if c.value != nil {
				state = "value"
			}
		}
		row := al.Inputs{"first": int64(i), "end": int64(j), "count": int64(j - i), "state": state, "value": c.value}
		b, e := json.Marshal(row)
		if e != nil {
			return nil, al.Reject(al.Failed)
		}
		size += len(b)
		if len(out) > 0 {
			size++
		}
		if size > dataBatchWire {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, row)
		i = j
	}
	return dataBatchResult(ctx, out)
}
