package std

import al "github.com/dizelbox-netizen/atomloom"

func registerJoinPreflight(r *al.Registry) error {
	ports := al.Ports{"left": al.Records, "right": al.Records, "left_keys": al.Array, "right_keys": al.Array}
	if err := add(r, "quality.join_coverage", ports, al.Object, joinPreflight(false)); err != nil {
		return err
	}
	return add(r, "quality.join_expansion", ports, al.Object, joinPreflight(true))
}

func joinPreflight(expansion bool) handler {
	return func(in al.Inputs) (any, error) {
		left, right := in["left"].([]any), in["right"].([]any)
		if len(left) > recordJoinMaxRows || len(right) > recordJoinMaxRows {
			return nil, al.Reject(al.Limit)
		}
		lkeys, err := recordJoinFields(in["left_keys"].([]any))
		if err != nil {
			return nil, err
		}
		rkeys, err := recordJoinFields(in["right_keys"].([]any))
		if err != nil {
			return nil, err
		}
		if len(lkeys) != len(rkeys) {
			return bad()
		}
		inputBytes := 4
		lrows, err := recordJoinRows(left, lkeys, &inputBytes)
		if err != nil {
			return nil, err
		}
		rrows, err := recordJoinRows(right, rkeys, &inputBytes)
		if err != nil {
			return nil, err
		}
		type pair struct{ l, r int64 }
		counts := make(map[recordJoinKey]pair, len(lrows)+len(rrows))
		for _, row := range lrows {
			count := counts[row.key]
			count.l++
			counts[row.key] = count
		}
		for _, row := range rrows {
			count := counts[row.key]
			count.r++
			counts[row.key] = count
		}
		var matchedL, matchedR, matchedKeys, leftOnlyKeys, rightOnlyKeys, inner, peak int64
		for _, count := range counts {
			switch {
			case count.r == 0:
				leftOnlyKeys++
			case count.l == 0:
				rightOnlyKeys++
			default:
				matchedL += count.l
				matchedR += count.r
				matchedKeys++
				// With 4096 rows per side, even total pair multiplicity is
				// at most 4096². No expanded row values are materialized.
				product := count.l * count.r
				inner += product
				peak = max(peak, product)
			}
		}
		l, r := int64(len(left)), int64(len(right))
		if expansion {
			leftJoin := inner + l - matchedL
			return al.Inputs{"inner_rows": inner, "left_join_rows": leftJoin, "full_join_rows": leftJoin + r - matchedR, "largest_key_product": peak}, nil
		}
		return al.Inputs{"left_rows": l, "right_rows": r, "matched_left_rows": matchedL, "matched_right_rows": matchedR,
			"left_only_keys": leftOnlyKeys, "right_only_keys": rightOnlyKeys, "matched_keys": matchedKeys}, nil
	}
}
