package std

import (
	"sort"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerRecordsKnownAsOf(r *al.Registry) error {
	return add(r, "records.join_known_asof_keyed", al.Ports{
		"left": al.Records, "right": al.Records, "left_key": al.String, "right_key": al.String,
		"left_decision": al.String, "right_observed": al.String, "right_available": al.String, "max_age": al.Int,
	}, al.Records, joinRecordsKnownAsOf)
}

type knownAsOfRelease struct {
	value               recordJoinRow
	observed, available int64
}
type knownAsOfIdentity struct {
	key                 recordJoinKey
	observed, available int64
}

func joinRecordsKnownAsOf(in al.Inputs) (any, error) {
	leftInput, rightInput := in["left"].([]any), in["right"].([]any)
	if len(leftInput) > recordJoinMaxRows || len(rightInput) > recordJoinMaxRows {
		return nil, al.Reject(al.Limit)
	}
	lk, rk := in["left_key"].(string), in["right_key"].(string)
	decisionKey, observedKey, availableKey := in["left_decision"].(string), in["right_observed"].(string), in["right_available"].(string)
	for _, field := range []string{lk, rk, decisionKey, observedKey, availableKey} {
		if field == "" {
			return nil, al.Reject(al.Invalid)
		}
		if len(field) > recordJoinMaxField {
			return nil, al.Reject(al.Limit)
		}
	}
	maxAge := in["max_age"].(int64)
	if lk == decisionKey || rk == observedKey || rk == availableKey || observedKey == availableKey || maxAge < 0 {
		return nil, al.Reject(al.Invalid)
	}
	size := 4
	left, err := recordJoinRows(leftInput, []string{lk}, &size)
	if err != nil {
		return nil, err
	}
	right, err := recordJoinRows(rightInput, []string{rk}, &size)
	if err != nil {
		return nil, err
	}
	decisions := make([]int64, len(left))
	order := make([]int, len(left))
	for j, row := range left {
		at, valid := row.row[decisionKey].(int64)
		if !valid {
			return nil, al.Reject(al.Invalid)
		}
		decisions[j], order[j] = at, j
	}
	releases := make([]knownAsOfRelease, len(right))
	seen := make(map[knownAsOfIdentity]struct{}, len(right))
	for j, row := range right {
		observed, gotObserved := row.row[observedKey].(int64)
		available, gotAvailable := row.row[availableKey].(int64)
		if !gotObserved || !gotAvailable || available < observed {
			return nil, al.Reject(al.Invalid)
		}
		id := knownAsOfIdentity{row.key, observed, available}
		if _, duplicate := seen[id]; duplicate {
			return nil, al.Reject(al.Conflict)
		}
		seen[id] = struct{}{}
		releases[j] = knownAsOfRelease{row, observed, available}
	}
	sort.Slice(order, func(a, b int) bool { return decisions[order[a]] < decisions[order[b]] })
	sort.Slice(releases, func(a, b int) bool { return releases[a].available < releases[b].available })
	best := make(map[recordJoinKey]int, len(releases))
	cursor := 0
	out := make([]any, len(left))
	size = 2
	for _, j := range order {
		at, row := decisions[j], left[j]
		for cursor < len(releases) && releases[cursor].available <= at {
			r := releases[cursor]
			idx, found := best[r.value.key]
			if !found || releases[idx].observed < r.observed ||
				(releases[idx].observed == r.observed && releases[idx].available < r.available) {
				best[r.value.key] = cursor
			}
			cursor++
		}
		var match any
		bytes := len("null")
		if idx, found := best[row.key]; found {
			r := releases[idx]
			// We know observed <= available <= at. Unsigned subtraction
			// therefore represents the exact nonnegative signed tick difference.
			if uint64(at)-uint64(r.observed) <= uint64(maxAge) {
				match, bytes = r.value.row, r.value.bytes
			}
		}
		size += len(`{"left":,"right":}`) + row.bytes + bytes
		if j > 0 {
			size++
		}
		if size > recordJoinMaxBytes {
			return nil, al.Reject(al.Limit)
		}
		out[j] = al.Inputs{"left": row.row, "right": match}
	}
	return out, nil
}
