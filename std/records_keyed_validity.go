package std

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const keyedValidityRows = 4096
const keyedValidityArity = 8
const keyedValidityStringBytes = 256
const keyedValidityKeyBytes = 4096
const keyedValidityOutput = 1 << 20

func registerKeyedValidity(r *al.Registry) error {
	return r.Register(al.Func{Descriptor: al.Spec{Name: "records.match_keyed_validity_int", Version: "1.0.0", Inputs: al.Ports{"events": al.Records, "intervals": al.Records, "key_kinds": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: matchKeyedValidity})
}

type keyedValidityInterval struct {
	ordinal    int64
	start, end int64
}
type keyedValidityEvent struct {
	key string
	at  int64
}

func keyedValidityKey(raw any, kinds []al.Kind) (string, error) {
	parts, ok := raw.([]any)
	if !ok || len(parts) != len(kinds) {
		return "", al.Reject(al.Invalid)
	}
	for i, v := range parts {
		if !al.Matches(kinds[i], v) {
			return "", al.Reject(al.Invalid)
		}
		if s, ok := v.(string); ok {
			if s == "" || !utf8.ValidString(s) || strings.ContainsRune(s, '\uFFFD') {
				return "", al.Reject(al.Invalid)
			}
			if len(s) > keyedValidityStringBytes {
				return "", al.Reject(al.Limit)
			}
		}
	}
	// JSON array framing is unambiguous after exact scalar type validation.
	wire, e := json.Marshal(parts)
	if e != nil {
		return "", al.Reject(al.Failed)
	}
	if len(wire) > keyedValidityKeyBytes {
		return "", al.Reject(al.Limit)
	}
	return string(wire), nil
}
func matchKeyedValidity(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rawKinds, kok := in["key_kinds"].([]any)
	events, eok := in["events"].([]any)
	intervals, iok := in["intervals"].([]any)
	if len(in) != 3 || !kok || !eok || !iok || len(rawKinds) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rawKinds) > keyedValidityArity || len(events) > keyedValidityRows || len(intervals) > keyedValidityRows {
		return nil, al.Reject(al.Limit)
	}
	kinds := make([]al.Kind, len(rawKinds))
	for i, raw := range rawKinds {
		s, ok := raw.(string)
		k := al.Kind(s)
		if !ok || (k != al.String && k != al.Int && k != al.Bool) {
			return nil, al.Reject(al.Invalid)
		}
		kinds[i] = k
	}
	groups := map[string][]keyedValidityInterval{}
	for i, raw := range intervals {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		start, sok := row["start"].(int64)
		end, eok := row["end"].(int64)
		if !sok || !eok || start >= end {
			return nil, al.Reject(al.Invalid)
		}
		key, e := keyedValidityKey(row["key"], kinds)
		if e != nil {
			return nil, e
		}
		groups[key] = append(groups[key], keyedValidityInterval{int64(i), start, end})
	}
	checked := make([]keyedValidityEvent, len(events))
	for i, raw := range events {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		at, ok := row["at"].(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		key, e := keyedValidityKey(row["key"], kinds)
		if e != nil {
			return nil, e
		}
		checked[i] = keyedValidityEvent{key, at}
	}
	// Reject overlapping ranges for every supplied key, even unqueried ones.
	for _, g := range groups {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		sort.Slice(g, func(i, j int) bool { return g[i].start < g[j].start })
		for i := 1; i < len(g); i++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if g[i].start < g[i-1].end {
				return nil, al.Reject(al.Conflict)
			}
		}
	}
	out := make([]any, 0, len(checked))
	size := 2
	for i, q := range checked {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		state := "unknown_key"
		var matchOrdinal, start, end any
		if g, exists := groups[q.key]; exists {
			state = "gap"
			j := sort.Search(len(g), func(j int) bool { return g[j].start > q.at }) - 1
			if j >= 0 && q.at < g[j].end {
				state = "matched"
				matchOrdinal, start, end = g[j].ordinal, g[j].start, g[j].end
			}
		}
		row := al.Inputs{"event_ordinal": int64(i), "state": state, "interval_ordinal": matchOrdinal, "start": start, "end": end}
		wire, e := json.Marshal(row)
		if e != nil {
			return nil, al.Reject(al.Failed)
		}
		size += len(wire)
		if i > 0 {
			size++
		}
		if size > keyedValidityOutput {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, row)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}
