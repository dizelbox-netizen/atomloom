package std

import al "github.com/dizelbox-netizen/atomloom"

const functionalDependencyMaxWitnesses = 128

func registerFunctionalDependency(r *al.Registry) error {
	return add(r, "quality.functional_dependency", al.Ports{
		"rows": al.Records, "determinants": al.Array, "dependents": al.Array, "witness_limit": al.Int,
	}, al.Object, functionalDependency)
}

func functionalDependency(in al.Inputs) (any, error) {
	data := rows(in)
	limit := in["witness_limit"].(int64)
	if len(data) > recordJoinMaxRows || limit > functionalDependencyMaxWitnesses {
		return nil, al.Reject(al.Limit)
	}
	if limit < 0 {
		return nil, al.Reject(al.Invalid)
	}
	keys, err := recordJoinFields(in["determinants"].([]any))
	if err != nil {
		return nil, err
	}
	values, err := recordJoinFields(in["dependents"].([]any))
	if err != nil {
		return nil, err
	}
	for _, k := range keys {
		for _, v := range values {
			if k == v {
				return nil, al.Reject(al.Invalid)
			}
		}
	}
	// Reuse the exact join key profile (strings and signed integers). Each
	// pass checks the original full table against the same cap; no new rows
	// or caller strings are projected into the report.
	keyBytes, valueBytes := 2, 2
	source, err := recordJoinRows(data, keys, &keyBytes)
	if err != nil {
		return nil, err
	}
	observed, err := recordJoinRows(data, values, &valueBytes)
	if err != nil {
		return nil, err
	}
	type bucket struct {
		value               recordJoinKey
		first, differing, n int
	}
	groups := make([]bucket, 0, len(data))
	byKey := make(map[recordJoinKey]int, len(data))
	for i, row := range source {
		at, ok := byKey[row.key]
		if !ok {
			byKey[row.key] = len(groups)
			groups = append(groups, bucket{value: observed[i].key, first: i, differing: -1, n: 1})
			continue
		}
		g := &groups[at]
		g.n++
		if g.differing == -1 && g.value != observed[i].key {
			g.differing = i
		}
	}
	witnesses := make([]any, 0, int(limit))
	var conflict, affected int64
	for _, g := range groups {
		if g.differing < 0 {
			continue
		}
		conflict++
		affected += int64(g.n)
		if int64(len(witnesses)) < limit {
			witnesses = append(witnesses, al.Inputs{"first_row": int64(g.first), "different_row": int64(g.differing)})
		}
	}
	return al.Inputs{"rows": int64(len(data)), "groups": int64(len(groups)), "conflicting_groups": conflict,
		"affected_rows": affected, "witnesses": witnesses, "truncated": conflict > int64(len(witnesses))}, nil
}
