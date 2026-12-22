package std

import (
	"context"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	compoundReferenceRowCap     = 2048
	compoundReferenceKeyCap     = 8
	compoundReferenceNameCap    = 128
	compoundReferenceValueCap   = 512
	compoundReferenceWitnessCap = 64
)

type compoundReferenceKey struct {
	child, reference string
	kind             al.Kind
}

type compoundReferenceCell struct {
	kind   al.Kind
	text   string
	number int64
	flag   bool
}

// Fixed array + typed cells make tuple equality exact without delimiter,
// stringify or JSON encoder assumptions. Unused cells are zero-initialized.
type compoundReferenceTuple [compoundReferenceKeyCap]compoundReferenceCell

func registerCompoundReferenceAudit(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "quality.audit_compound_reference", Version: "1.0.0",
			Inputs: al.Ports{"children": al.Records, "references": al.Records, "keys": al.Records, "witness_limit": al.Int},
			Output: al.Object, Effect: al.Pure},
		Apply: auditCompoundReference,
	})
}

func compoundReferenceKeys(raw []any) ([]compoundReferenceKey, error) {
	if len(raw) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > compoundReferenceKeyCap {
		return nil, al.Reject(al.Limit)
	}
	childNames, referenceNames := map[string]bool{}, map[string]bool{}
	keys := make([]compoundReferenceKey, 0, len(raw))
	for _, item := range raw {
		row := item.(al.Inputs)
		child, cOK := row["child"].(string)
		reference, rOK := row["reference"].(string)
		kind, kOK := row["kind"].(string)
		if len(row) != 3 || !cOK || !rOK || !kOK || child == "" || reference == "" ||
			!utf8.ValidString(child) || !utf8.ValidString(reference) ||
			childNames[child] || referenceNames[reference] {
			return nil, al.Reject(al.Invalid)
		}
		if len(child) > compoundReferenceNameCap || len(reference) > compoundReferenceNameCap {
			return nil, al.Reject(al.Limit)
		}
		k := al.Kind(kind)
		if k != al.String && k != al.Int && k != al.Bool {
			return nil, al.Reject(al.Invalid)
		}
		childNames[child], referenceNames[reference] = true, true
		keys = append(keys, compoundReferenceKey{child, reference, k})
	}
	return keys, nil
}

func compoundReferenceRow(row al.Inputs, keys []compoundReferenceKey, reference bool) (compoundReferenceTuple, string, int, error) {
	var tuple compoundReferenceTuple
	var first string
	position := 0
	for i, key := range keys {
		name := key.child
		if reference {
			name = key.reference
		}
		value, present := row[name]
		if text, ok := value.(string); ok && len(text) > compoundReferenceValueCap {
			return tuple, "", 0, al.Reject(al.Limit)
		}
		issue := ""
		if !present {
			issue = "missing_field"
		} else if value == nil {
			issue = "null_field"
		} else {
			switch x := value.(type) {
			case string:
				if !utf8.ValidString(x) {
					issue = "invalid_value"
				} else {
					tuple[i] = compoundReferenceCell{kind: al.String, text: x}
				}
			case int64:
				tuple[i] = compoundReferenceCell{kind: al.Int, number: x}
			case bool:
				tuple[i] = compoundReferenceCell{kind: al.Bool, flag: x}
			default:
				issue = "invalid_value"
			}
			if issue == "" && tuple[i].kind != key.kind {
				issue = "type_mismatch"
			}
		}
		if first == "" && issue != "" {
			first, position = issue, i+1
		}
	}
	return tuple, first, position, nil
}

func auditCompoundReference(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	children, references := in["children"].([]any), in["references"].([]any)
	limit := in["witness_limit"].(int64)
	if len(children) > compoundReferenceRowCap || len(references) > compoundReferenceRowCap || limit > compoundReferenceWitnessCap {
		return nil, al.Reject(al.Limit)
	}
	if limit < 0 {
		return nil, al.Reject(al.Invalid)
	}
	keys, err := compoundReferenceKeys(in["keys"].([]any))
	if err != nil {
		return nil, err
	}
	childCounts := map[string]int64{"missing_field": 0, "null_field": 0, "type_mismatch": 0, "invalid_value": 0,
		"no_match": 0, "unique_match": 0, "duplicate_match": 0}
	referenceCounts := map[string]int64{"missing_field": 0, "null_field": 0, "type_mismatch": 0, "invalid_value": 0, "valid": 0}
	index := make(map[compoundReferenceTuple]int64, len(references))
	var groups, total int64
	witnesses := make([]any, 0, int(limit))
	add := func(side string, i int, issue string, keyIndex, matchCount any) {
		total++
		if int64(len(witnesses)) < limit {
			witnesses = append(witnesses, al.Inputs{"side": side, "row": int64(i + 1), "status": issue, "key_index": keyIndex, "match_count": matchCount})
		}
	}
	for i, row := range references {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		tuple, issue, keyIndex, err := compoundReferenceRow(row.(al.Inputs), keys, true)
		if err != nil {
			return nil, err
		}
		if issue != "" {
			referenceCounts[issue]++
			add("reference", i, issue, int64(keyIndex), nil)
			continue
		}
		referenceCounts["valid"]++
		index[tuple]++
		if index[tuple] == 2 {
			groups++
		}
	}
	for i, row := range children {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		tuple, issue, keyIndex, err := compoundReferenceRow(row.(al.Inputs), keys, false)
		if err != nil {
			return nil, err
		}
		if issue != "" {
			childCounts[issue]++
			add("child", i, issue, int64(keyIndex), nil)
			continue
		}
		matches := index[tuple]
		switch matches {
		case 0:
			issue = "no_match"
		case 1:
			issue = "unique_match"
		default:
			issue = "duplicate_match"
		}
		childCounts[issue]++
		add("child", i, issue, nil, matches)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	asInputs := func(in map[string]int64) al.Inputs {
		out := al.Inputs{}
		for name, value := range in {
			out[name] = value
		}
		return out
	}
	return al.Inputs{"child_counts": asInputs(childCounts), "reference_counts": asInputs(referenceCounts),
		"duplicate_reference_groups": groups, "witness_total": total, "witnesses": witnesses, "truncated": int64(len(witnesses)) < total}, nil
}
