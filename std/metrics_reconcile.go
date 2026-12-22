package std

import (
	"cmp"
	"encoding/json"
	"math/big"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	metricReconcileMaxRows   = 4096
	metricReconcileMaxField  = 256
	metricReconcileMaxOutput = 2 << 20
)

func registerMetricReconciliation(r *al.Registry) error {
	asof := al.Ports{"left": al.Records, "right": al.Records, "left_time": al.String, "right_time": al.String, "tolerance": al.Int}
	if e := add(r, "records.join_asof", asof, al.Records, metricReconcileAsof); e != nil {
		return e
	}
	paired := al.Ports{"rows": al.Records, "actual": al.String, "expected": al.String, "tolerance": al.Int}
	return add(r, "metrics.paired_error_int", paired, al.Object, metricReconcilePaired)
}

func metricReconcileField(field string) error {
	if field == "" {
		return al.Reject(al.Invalid)
	}
	if len(field) > metricReconcileMaxField {
		return al.Reject(al.Limit)
	}
	return nil
}

type metricReconcileTimeRow struct {
	t   int64
	row al.Inputs
}

func metricReconcileTimes(raw []any, field string, ordered bool) ([]metricReconcileTimeRow, error) {
	if e := metricReconcileField(field); e != nil {
		return nil, e
	}
	if len(raw) > metricReconcileMaxRows {
		return nil, al.Reject(al.Limit)
	}
	out := make([]metricReconcileTimeRow, 0, len(raw))
	for i, v := range raw {
		row := v.(al.Inputs)
		t, ok := row[field].(int64)
		if !ok || ordered && i > 0 && out[i-1].t >= t {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, metricReconcileTimeRow{t: t, row: row})
	}
	return out, nil
}

func metricReconcileAsof(in al.Inputs) (any, error) {
	tol := in["tolerance"].(int64)
	if tol < 0 {
		return nil, al.Reject(al.Invalid)
	}
	left, e := metricReconcileTimes(in["left"].([]any), in["left_time"].(string), false)
	if e != nil {
		return nil, e
	}
	right, e := metricReconcileTimes(in["right"].([]any), in["right_time"].(string), true)
	if e != nil {
		return nil, e
	}
	out := make([]any, 0, len(left))
	size := 2
	for _, l := range left {
		row := al.Inputs{"left": l.row, "right": nil, "age": nil}
		i, found := slices.BinarySearchFunc(right, l.t, func(a metricReconcileTimeRow, x int64) int { return cmp.Compare(a.t, x) })
		if !found {
			i--
		}
		if i >= 0 {
			match := right[i]
			// By construction l.t >= match.t; the mathematical difference
			// fits uint64 even if it exceeds the caller's int64 tolerance.
			gap := uint64(l.t) - uint64(match.t)
			if gap <= uint64(tol) {
				row["right"], row["age"] = match.row, int64(gap)
			}
		}
		raw, e := json.Marshal(row)
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		size += len(raw)
		if len(out) > 0 {
			size++
		}
		if size > metricReconcileMaxOutput {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, row)
	}
	return out, nil
}

func metricReconcilePaired(in al.Inputs) (any, error) {
	x, y := in["actual"].(string), in["expected"].(string)
	for _, f := range []string{x, y} {
		if e := metricReconcileField(f); e != nil {
			return nil, e
		}
	}
	tol := in["tolerance"].(int64)
	if tol < 0 {
		return nil, al.Reject(al.Invalid)
	}
	rows := in["rows"].([]any)
	if len(rows) > metricReconcileMaxRows {
		return nil, al.Reject(al.Limit)
	}
	var count, peak int64
	var net, absolute, a, b, d big.Int
	for _, raw := range rows {
		row := raw.(al.Inputs)
		actual, aOK := row[x].(int64)
		expected, bOK := row[y].(int64)
		if !aOK || !bOK {
			return nil, al.Reject(al.Invalid)
		}
		d.Sub(a.SetInt64(actual), b.SetInt64(expected))
		net.Add(&net, &d)
		d.Abs(&d)
		if !d.IsInt64() {
			return nil, al.Reject(al.Invalid)
		}
		absolute.Add(&absolute, &d)
		n := d.Int64()
		if n <= tol {
			count++
		}
		peak = max(peak, n)
	}
	if !net.IsInt64() || !absolute.IsInt64() {
		return nil, al.Reject(al.Invalid)
	}
	return al.Inputs{"count": int64(len(rows)), "within": count, "sum_error": net.Int64(), "sum_abs_error": absolute.Int64(), "max_abs_error": peak}, nil
}
