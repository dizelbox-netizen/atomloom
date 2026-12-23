package std

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	pairedClassificationMaxRows      = 4096
	pairedClassificationMaxClasses   = 16
	pairedClassificationMaxLabel     = 64
	pairedClassificationMaxID        = 128
	pairedClassificationMaxWitnesses = 64
)

func registerPairedClassificationTransitions(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "metrics.paired_classification_transitions", Version: "1.0.0",
			Inputs: al.Ports{"classes": al.Array, "rows": al.Records, "witness_limit": al.Int},
			Output: al.Object, Effect: al.Pure},
		Apply: pairedClassificationTransitions,
	})
}

type pairedClassificationCounts struct {
	total, bothCorrect, baselineOnly, candidateOnly, bothWrong, bothWrongChanged int64
}

func (c *pairedClassificationCounts) add(baselineCorrect, candidateCorrect, changed bool) {
	c.total++
	switch {
	case baselineCorrect && candidateCorrect:
		c.bothCorrect++
	case baselineCorrect:
		c.baselineOnly++
	case candidateCorrect:
		c.candidateOnly++
	default:
		c.bothWrong++
		if changed {
			c.bothWrongChanged++
		}
	}
}

func (c pairedClassificationCounts) value() al.Inputs {
	return al.Inputs{"total": c.total, "both_correct": c.bothCorrect,
		"baseline_only_correct": c.baselineOnly, "candidate_only_correct": c.candidateOnly,
		"both_wrong": c.bothWrong, "both_wrong_changed": c.bothWrongChanged}
}

func validPairedClassificationString(v string, maxBytes int) bool {
	return len(v) > 0 && len(v) <= maxBytes && utf8.ValidString(v) &&
		strings.TrimSpace(v) != "" && strings.IndexFunc(v, unicode.IsControl) < 0
}

func pairedClassificationTransitions(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	classes, rows := in["classes"].([]any), in["rows"].([]any)
	limit := in["witness_limit"].(int64)
	if len(classes) > pairedClassificationMaxClasses || len(rows) > pairedClassificationMaxRows ||
		limit > pairedClassificationMaxWitnesses {
		return nil, al.Reject(al.Limit)
	}
	if len(classes) < 2 || limit < 0 {
		return bad()
	}
	idx := make(map[string]int, len(classes))
	for i, value := range classes {
		label, ok := value.(string)
		if !ok || !validPairedClassificationString(label, pairedClassificationMaxLabel) {
			return bad()
		}
		if _, exists := idx[label]; exists {
			return bad()
		}
		idx[label] = i
	}
	seen := make(map[string]struct{}, len(rows))
	witnesses := make([]any, 0, int(limit))
	var global pairedClassificationCounts
	counts := make([]pairedClassificationCounts, len(classes))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != 4 {
			return bad()
		}
		id, idOK := row["id"].(string)
		actual, actualOK := row["actual"].(string)
		base, baseOK := row["baseline"].(string)
		cand, candOK := row["candidate"].(string)
		if !idOK || !actualOK || !baseOK || !candOK ||
			!validPairedClassificationString(id, pairedClassificationMaxID) {
			return bad()
		}
		if _, exists := seen[id]; exists {
			return bad()
		}
		a, knownA := idx[actual]
		b, knownB := idx[base]
		c, knownC := idx[cand]
		if !knownA || !knownB || !knownC {
			return bad()
		}
		seen[id] = struct{}{}
		different := b != c
		global.add(a == b, a == c, different)
		counts[a].add(a == b, a == c, different)
		if different && len(witnesses) < int(limit) {
			witnesses = append(witnesses, int64(i))
		}
	}
	perClass := make([]any, 0, len(classes))
	for i, label := range classes {
		row := counts[i].value()
		row["class"] = label
		perClass = append(perClass, row)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"counts": global.value(), "per_class": perClass, "witness_ordinals": witnesses}, nil
}
