package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"sort"
)

const wave45Scale int64 = 1000000

type wave45Row struct {
	id          string
	actual      int
	scores      []int64
	max, second int64
	tied        []any
	possible    bool
}
type wave45Data struct {
	labels []string
	rows   []wave45Row
	cuts   []int64
}

func registerDataTransformWave45(r *al.Registry) error {
	for _, a := range []struct {
		name string
		cuts bool
		f    func(context.Context, al.Inputs) (any, error)
	}{
		{"records.project_multiclass_probability_decisions_int", false, wave45Decisions},
		{"records.project_multiclass_actual_rank_bounds_int", false, wave45Ranks},
		{"records.group_multiclass_top_confidence_calibration_int", true, wave45TopCalibration},
		{"records.group_multiclass_class_calibration_int", true, wave45ClassCalibration},
		{"records.group_multiclass_pairwise_probability_margins_int", false, wave45Margins},
		{"records.audit_multiclass_selective_thresholds_int", true, wave45Selective},
	} {
		p := al.Ports{"rows": al.Records, "vocabulary": al.Array}
		if a.cuts {
			p["cuts"] = al.Array
		}
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: p, Output: al.Records, Effect: al.Pure}, Apply: a.f}); e != nil {
			return e
		}
	}
	return nil
}
func wave45Read(ctx context.Context, in al.Inputs, cuts bool) (wave45Data, error) {
	var d wave45Data
	if ctx.Err() != nil {
		return d, al.Reject(al.Canceled)
	}
	n := 2
	if cuts {
		n++
	}
	if len(in) != n {
		return d, al.Reject(al.Invalid)
	}
	if e := wave12Cap(in); e != nil {
		return d, e
	}
	labels, e := wave12Names(in["vocabulary"], 32, false)
	if e != nil {
		return d, e
	}
	if len(labels) < 2 {
		return d, al.Reject(al.Invalid)
	}
	d.labels = labels
	ix := map[string]int{}
	for i, l := range labels {
		ix[l] = i
	}
	if cuts {
		a, ok := in["cuts"].([]any)
		if !ok || len(a) == 0 {
			return d, al.Reject(al.Invalid)
		}
		if len(a) > 32 {
			return d, al.Reject(al.Limit)
		}
		for i, x := range a {
			v, ok := x.(int64)
			if !ok || v < 0 || v > wave45Scale || i == 0 && v != 0 || i > 0 && v <= d.cuts[i-1] {
				return d, al.Reject(al.Invalid)
			}
			d.cuts = append(d.cuts, v)
		}
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return d, e
	}
	if len(rows) > 512 {
		return d, al.Reject(al.Limit)
	}
	seen := map[string]bool{}
	for _, x := range rows {
		if ctx.Err() != nil {
			return d, al.Reject(al.Canceled)
		}
		m := x.(al.Inputs)
		if len(m) != 3 {
			return d, al.Reject(al.Invalid)
		}
		id, e := wave12Text(m["id"])
		if e != nil {
			return d, e
		}
		if seen[id] {
			return d, al.Reject(al.Conflict)
		}
		seen[id] = true
		a, e := wave12Text(m["actual"])
		if e != nil {
			return d, e
		}
		ai, ok := ix[a]
		if !ok {
			return d, al.Reject(al.Invalid)
		}
		raw, ok := m["scores"].([]any)
		if !ok || len(raw) != len(labels) {
			return d, al.Reject(al.Invalid)
		}
		row := wave45Row{id: id, actual: ai, scores: make([]int64, len(raw)), tied: make([]any, 0), max: -1, second: -1}
		var sum int64
		for i, x := range raw {
			v, ok := x.(int64)
			if !ok || v < 0 || v > wave45Scale {
				return d, al.Reject(al.Invalid)
			}
			row.scores[i] = v
			sum += v
			if v > row.max {
				row.second = row.max
				row.max = v
			} else if v > row.second {
				row.second = v
			}
		}
		if sum != wave45Scale {
			return d, al.Reject(al.Invalid)
		}
		for i, v := range row.scores {
			if v == row.max {
				row.tied = append(row.tied, labels[i])
			}
		}
		row.possible = row.scores[ai] == row.max
		d.rows = append(d.rows, row)
	}
	return d, nil
}
func wave45Decisions(ctx context.Context, in al.Inputs) (any, error) {
	d, e := wave45Read(ctx, in, false)
	if e != nil {
		return nil, e
	}
	out := wave12New()
	for _, r := range d.rows {
		if e = out.add(al.Inputs{"id": r.id, "top_labels": r.tied, "confidence": r.max, "margin": r.max - r.second, "certain_correct": r.possible && len(r.tied) == 1, "possible_correct": r.possible}); e != nil {
			return nil, e
		}
	}
	return wave12Finish(ctx, out.rows)
}
func wave45Ranks(ctx context.Context, in al.Inputs) (any, error) {
	d, e := wave45Read(ctx, in, false)
	if e != nil {
		return nil, e
	}
	out := wave12New()
	for _, r := range d.rows {
		var gt, ge int64
		v := r.scores[r.actual]
		for _, s := range r.scores {
			if s > v {
				gt++
			}
			if s >= v {
				ge++
			}
		}
		if e = out.add(al.Inputs{"id": r.id, "actual": d.labels[r.actual], "actual_score": v, "best_rank": gt + 1, "worst_rank": ge}); e != nil {
			return nil, e
		}
	}
	return wave12Finish(ctx, out.rows)
}
func wave45Bin(cuts []int64, v int64) int {
	return sort.Search(len(cuts), func(i int) bool { return cuts[i] > v }) - 1
}

type wave45Count struct{ n, mass, certain, possible int64 }

func wave45TopCalibration(ctx context.Context, in al.Inputs) (any, error) {
	d, e := wave45Read(ctx, in, true)
	if e != nil {
		return nil, e
	}
	out := wave12New()
	counts := make([]wave45Count, len(d.cuts))
	for _, r := range d.rows {
		i := wave45Bin(d.cuts, r.max)
		c := &counts[i]
		c.n++
		c.mass += r.max
		if r.possible {
			c.possible++
			if len(r.tied) == 1 {
				c.certain++
			}
		}
	}
	for i, c := range counts {
		if e = out.add(al.Inputs{"lower": d.cuts[i], "count": c.n, "confidence_sum": c.mass, "certain_correct": c.certain, "possible_correct": c.possible}); e != nil {
			return nil, e
		}
	}
	return wave12Finish(ctx, out.rows)
}
func wave45ClassCalibration(ctx context.Context, in al.Inputs) (any, error) {
	d, e := wave45Read(ctx, in, true)
	if e != nil {
		return nil, e
	}
	out := wave12New()
	for j, label := range d.labels {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		counts := make([]wave45Count, len(d.cuts))
		for _, r := range d.rows {
			v := r.scores[j]
			c := &counts[wave45Bin(d.cuts, v)]
			c.n++
			c.mass += v
			if r.actual == j {
				c.certain++
			}
		}
		for i, c := range counts {
			if e = out.add(al.Inputs{"label": label, "lower": d.cuts[i], "count": c.n, "score_sum": c.mass, "actual_count": c.certain}); e != nil {
				return nil, e
			}
		}
	}
	return wave12Finish(ctx, out.rows)
}
func wave45Margins(ctx context.Context, in al.Inputs) (any, error) {
	d, e := wave45Read(ctx, in, false)
	if e != nil {
		return nil, e
	}
	out := wave12New()
	for i, l := range d.labels {
		for j := i + 1; j < len(d.labels); j++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			var left, right, tied, correct, incorrect, margin int64
			for _, r := range d.rows {
				if r.actual != i && r.actual != j {
					continue
				}
				v := r.scores[i] - r.scores[j]
				switch {
				case v > 0:
					left++
					margin += v
					if r.actual == i {
						correct++
					} else {
						incorrect++
					}
				case v < 0:
					right++
					margin -= v
					if r.actual == j {
						correct++
					} else {
						incorrect++
					}
				default:
					tied++
				}
			}
			if e = out.add(al.Inputs{"left": l, "right": d.labels[j], "left_higher": left, "right_higher": right, "equal": tied, "certain_correct": correct, "certain_incorrect": incorrect, "absolute_margin_sum": margin}); e != nil {
				return nil, e
			}
		}
	}
	return wave12Finish(ctx, out.rows)
}
func wave45Selective(ctx context.Context, in al.Inputs) (any, error) {
	d, e := wave45Read(ctx, in, true)
	if e != nil {
		return nil, e
	}
	out := wave12New()
	for _, cut := range d.cuts {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var accepted, minErr, maxErr int64
		for _, r := range d.rows {
			if r.max < cut {
				continue
			}
			accepted++
			if !r.possible {
				minErr++
			}
			if !r.possible || len(r.tied) != 1 {
				maxErr++
			}
		}
		if e = out.add(al.Inputs{"threshold": cut, "accepted": accepted, "abstained": int64(len(d.rows)) - accepted, "minimum_errors": minErr, "maximum_errors": maxErr}); e != nil {
			return nil, e
		}
	}
	return wave12Finish(ctx, out.rows)
}
