package std

import (
	"cmp"
	"encoding/json"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const maxPresenceRows = 4096

type presenceKey struct{ scope, key string }

func registerScopedPresence(r *al.Registry) error {
	return add(r, "records.scoped_presence", al.Ports{"before": al.Records, "observed": al.Records, "coverage": al.Records, "scope_field": al.String, "key_field": al.String}, al.Records, scopedPresence)
}

func scopedPresence(in al.Inputs) (any, error) {
	before, observed, coverage := in["before"].([]any), in["observed"].([]any), in["coverage"].([]any)
	if len(before)+len(observed) > maxPresenceRows || len(coverage) > maxPresenceRows {
		return nil, al.Reject(al.Limit)
	}
	scopeField, keyField := in["scope_field"].(string), in["key_field"].(string)
	if scopeField == "" || keyField == "" || scopeField == keyField || len(scopeField) > 128 || len(keyField) > 128 {
		return nil, al.Reject(al.Invalid)
	}
	known := make(map[string]bool, len(coverage))
	for _, raw := range coverage {
		row := raw.(al.Inputs)
		scope, sOK := row["scope"].(string)
		complete, cOK := row["complete"].(bool)
		if len(row) != 2 || !sOK || !cOK || scope == "" || len(scope) > 128 {
			return nil, al.Reject(al.Invalid)
		}
		if _, dupe := known[scope]; dupe {
			return nil, al.Reject(al.Conflict)
		}
		known[scope] = complete
	}
	const prior, current = uint8(1), uint8(2)
	keys := make([]presenceKey, 0, len(before)+len(observed))
	membership := make(map[presenceKey]uint8, len(before)+len(observed))
	index := func(rows []any, bit uint8) error {
		for _, raw := range rows {
			row := raw.(al.Inputs)
			s, sOK := row[scopeField].(string)
			k, kOK := row[keyField].(string)
			if !sOK || !kOK || s == "" || k == "" || len(s) > 128 || len(k) > 256 {
				return al.Reject(al.Invalid)
			}
			pk := presenceKey{s, k}
			present := membership[pk]
			if present&bit != 0 {
				return al.Reject(al.Conflict)
			}
			if present == 0 {
				keys = append(keys, pk)
			}
			membership[pk] = present | bit
		}
		return nil
	}
	if e := index(before, prior); e != nil {
		return nil, e
	}
	if e := index(observed, current); e != nil {
		return nil, e
	}
	slices.SortFunc(keys, func(a, b presenceKey) int {
		if c := cmp.Compare(a.scope, b.scope); c != 0 {
			return c
		}
		return cmp.Compare(a.key, b.key)
	})
	out := make([]any, 0, len(keys))
	outputBytes := 2
	for _, pk := range keys {
		state := "unverified"
		switch membership[pk] {
		case current:
			state = "new"
		case prior | current:
			state = "observed"
		case prior:
			if known[pk.scope] {
				state = "not_observed_in_complete_scope"
			}
		}
		row := al.Inputs{"scope": pk.scope, "key": pk.key, "state": state}
		data, e := json.Marshal(row)
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		outputBytes += len(data)
		if len(out) != 0 {
			outputBytes++
		}
		if outputBytes > 1<<20 {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, row)
	}
	return out, nil
}
