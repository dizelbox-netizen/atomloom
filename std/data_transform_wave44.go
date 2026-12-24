package std

import (
	"context"
	"math/bits"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerDataTransformWave44(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.compare_multilabel_prediction_rows_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "vocabulary": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: compareMultilabelPredictionRows},
		{Descriptor: al.Spec{Name: "records.group_multilabel_confusion_counts_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "vocabulary": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: groupMultilabelConfusionCounts},
		{Descriptor: al.Spec{Name: "records.group_multilabel_error_patterns_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "vocabulary": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: groupMultilabelErrorPatterns},
		{Descriptor: al.Spec{Name: "records.group_multilabel_cardinality_profiles_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "vocabulary": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: groupMultilabelCardinalityProfiles},
		{Descriptor: al.Spec{Name: "records.group_multilabel_pair_cooccurrence_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "vocabulary": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: groupMultilabelPairCooccurrence},
		{Descriptor: al.Spec{Name: "records.audit_multilabel_exclusivity_constraints_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "vocabulary": al.Array, "constraints": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: auditMultilabelExclusivityConstraints},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}

type wave44Row struct {
	id                string
	actual, predicted uint64
}
type wave44Labels struct {
	vocabulary []string
	index      map[string]uint64
	rows       []wave44Row
}

func wave44Mask(v any, index map[string]uint64) (uint64, error) {
	ns, e := wave12Names(v, 64, true)
	if e != nil {
		return 0, e
	}
	var mask uint64
	for _, n := range ns {
		b, ok := index[n]
		if !ok {
			return 0, al.Reject(al.Invalid)
		}
		mask |= b
	}
	return mask, nil
}
func wave44Read(ctx context.Context, in al.Inputs, withConstraints bool) (wave44Labels, error) {
	var result wave44Labels
	if ctx.Err() != nil {
		return result, al.Reject(al.Canceled)
	}
	want := 2
	if withConstraints {
		want = 3
	}
	if len(in) != want {
		return result, al.Reject(al.Invalid)
	}
	if e := wave12Cap(in); e != nil {
		return result, e
	}
	names, e := wave12Names(in["vocabulary"], 64, true)
	if e != nil {
		return result, e
	}
	result.vocabulary = names
	result.index = make(map[string]uint64, len(names))
	for i, n := range names {
		result.index[n] = uint64(1) << uint(i)
	}
	raw, e := wave12Rows(in["rows"])
	if e != nil {
		return result, e
	}
	if len(raw) > 512 {
		return result, al.Reject(al.Limit)
	}
	result.rows = make([]wave44Row, 0, len(raw))
	seen := map[string]bool{}
	for _, x := range raw {
		if ctx.Err() != nil {
			return result, al.Reject(al.Canceled)
		}
		m := x.(al.Inputs)
		if len(m) != 3 {
			return result, al.Reject(al.Invalid)
		}
		id, e := wave12Text(m["id"])
		if e != nil {
			return result, e
		}
		if seen[id] {
			return result, al.Reject(al.Conflict)
		}
		seen[id] = true
		actual, e := wave44Mask(m["actual"], result.index)
		if e != nil {
			return result, e
		}
		predicted, e := wave44Mask(m["predicted"], result.index)
		if e != nil {
			return result, e
		}
		result.rows = append(result.rows, wave44Row{id, actual, predicted})
	}
	return result, nil
}
func (v wave44Labels) labels(mask uint64) []any {
	out := make([]any, 0, bits.OnesCount64(mask))
	for i, n := range v.vocabulary {
		if mask&(uint64(1)<<uint(i)) != 0 {
			out = append(out, n)
		}
	}
	return out
}
func wave44Count(mask uint64) int64 { return int64(bits.OnesCount64(mask)) }
func compareMultilabelPredictionRows(ctx context.Context, in al.Inputs) (any, error) {
	v, e := wave44Read(ctx, in, false)
	if e != nil {
		return nil, e
	}
	out := wave12New()
	for _, r := range v.rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		missed, extra := r.actual&^r.predicted, r.predicted&^r.actual
		if e := out.add(al.Inputs{"id": r.id, "correct_labels": v.labels(r.actual & r.predicted), "missing_labels": v.labels(missed), "spurious_labels": v.labels(extra), "actual_count": wave44Count(r.actual), "predicted_count": wave44Count(r.predicted), "exact_match": missed|extra == 0}); e != nil {
			return nil, e
		}
	}
	return wave12Finish(ctx, out.rows)
}
func groupMultilabelConfusionCounts(ctx context.Context, in al.Inputs) (any, error) {
	v, e := wave44Read(ctx, in, false)
	if e != nil {
		return nil, e
	}
	out := wave12New()
	for i, label := range v.vocabulary {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		b := uint64(1) << uint(i)
		var tp, fp, fn, tn int64
		for _, r := range v.rows {
			switch {
			case r.actual&b != 0 && r.predicted&b != 0:
				tp++
			case r.predicted&b != 0:
				fp++
			case r.actual&b != 0:
				fn++
			default:
				tn++
			}
		}
		if e := out.add(al.Inputs{"label": label, "true_positive": tp, "false_positive": fp, "false_negative": fn, "true_negative": tn}); e != nil {
			return nil, e
		}
	}
	return wave12Finish(ctx, out.rows)
}

type wave44Pattern struct{ missing, spurious uint64 }

func groupMultilabelErrorPatterns(ctx context.Context, in al.Inputs) (any, error) {
	v, e := wave44Read(ctx, in, false)
	if e != nil {
		return nil, e
	}
	counts := map[wave44Pattern]int64{}
	order := make([]wave44Pattern, 0)
	for _, r := range v.rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		k := wave44Pattern{r.actual &^ r.predicted, r.predicted &^ r.actual}
		if counts[k] == 0 {
			order = append(order, k)
		}
		counts[k]++
	}
	out := wave12New()
	for _, k := range order {
		if e := out.add(al.Inputs{"missing_labels": v.labels(k.missing), "spurious_labels": v.labels(k.spurious), "count": counts[k]}); e != nil {
			return nil, e
		}
	}
	return wave12Finish(ctx, out.rows)
}

type wave44Cardinality struct{ actual, predicted int64 }

func groupMultilabelCardinalityProfiles(ctx context.Context, in al.Inputs) (any, error) {
	v, e := wave44Read(ctx, in, false)
	if e != nil {
		return nil, e
	}
	groups := map[wave44Cardinality]int64{}
	order := make([]wave44Cardinality, 0)
	for _, r := range v.rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		k := wave44Cardinality{wave44Count(r.actual), wave44Count(r.predicted)}
		if groups[k] == 0 {
			order = append(order, k)
		}
		groups[k]++
	}
	out := wave12New()
	for _, k := range order {
		if e := out.add(al.Inputs{"actual_count": k.actual, "predicted_count": k.predicted, "count": groups[k]}); e != nil {
			return nil, e
		}
	}
	return wave12Finish(ctx, out.rows)
}
func groupMultilabelPairCooccurrence(ctx context.Context, in al.Inputs) (any, error) {
	v, e := wave44Read(ctx, in, false)
	if e != nil {
		return nil, e
	}
	out := wave12New()
	for i, left := range v.vocabulary {
		for j := i + 1; j < len(v.vocabulary); j++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			mask := (uint64(1) << uint(i)) | (uint64(1) << uint(j))
			var actual, predicted, both int64
			for _, r := range v.rows {
				a, p := r.actual&mask == mask, r.predicted&mask == mask
				if a {
					actual++
				}
				if p {
					predicted++
				}
				if a && p {
					both++
				}
			}
			if e := out.add(al.Inputs{"left": left, "right": v.vocabulary[j], "actual_rows": actual, "predicted_rows": predicted, "both_rows": both}); e != nil {
				return nil, e
			}
		}
	}
	return wave12Finish(ctx, out.rows)
}

type wave44Constraint struct {
	left, right string
	mask        uint64
}

func auditMultilabelExclusivityConstraints(ctx context.Context, in al.Inputs) (any, error) {
	v, e := wave44Read(ctx, in, true)
	if e != nil {
		return nil, e
	}
	raw, e := wave12Rows(in["constraints"])
	if e != nil {
		return nil, e
	}
	if len(raw) > 2016 {
		return nil, al.Reject(al.Limit)
	}
	cons := make([]wave44Constraint, 0, len(raw))
	seen := map[uint64]bool{}
	for _, x := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		m := x.(al.Inputs)
		if len(m) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		left, e := wave12Text(m["left"])
		if e != nil {
			return nil, e
		}
		right, e := wave12Text(m["right"])
		if e != nil {
			return nil, e
		}
		a, ok := v.index[left]
		b, ok2 := v.index[right]
		if !ok || !ok2 || a == b {
			return nil, al.Reject(al.Invalid)
		}
		mask := a | b
		if seen[mask] {
			return nil, al.Reject(al.Conflict)
		}
		seen[mask] = true
		cons = append(cons, wave44Constraint{left, right, mask})
	}
	out := wave12New()
	for _, r := range v.rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, c := range cons {
			a, p := r.actual&c.mask == c.mask, r.predicted&c.mask == c.mask
			if !a && !p {
				continue
			}
			if e := out.add(al.Inputs{"id": r.id, "left": c.left, "right": c.right, "actual_violation": a, "predicted_violation": p}); e != nil {
				return nil, e
			}
		}
	}
	return wave12Finish(ctx, out.rows)
}
