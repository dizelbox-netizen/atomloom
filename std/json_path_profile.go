package std

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strconv"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	jsonProfilePathCap     = 512
	jsonProfileKeyBytes    = 256
	jsonProfileResultBytes = 256 << 10
)

func registerJSONPathProfile(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "json.profile_paths", Version: "1.0.0",
			Inputs: al.Ports{"text": al.String}, Output: al.Records, Effect: al.Pure},
		Apply: profileJSONPaths,
	})
}

// The generic decoder replaces invalid escaped surrogate code units. Do not
// synthesize replacement characters in an inventory of caller-declared keys.
func profileJSONUnicode(ctx context.Context, text string) error {
	inString := false
	for i := 0; i < len(text); i++ {
		if i&1023 == 0 && ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if text[i] == '"' {
			inString = !inString
			continue
		}
		if !inString || text[i] != '\\' || i+1 >= len(text) {
			continue
		}
		i++
		if text[i] != 'u' {
			continue
		}
		if i+4 >= len(text) {
			return al.Reject(al.Invalid)
		}
		u, err := strconv.ParseUint(text[i+1:i+5], 16, 16)
		if err != nil {
			return al.Reject(al.Invalid)
		}
		i += 4
		switch {
		case u >= 0xdc00 && u <= 0xdfff:
			return al.Reject(al.Invalid)
		case u >= 0xd800 && u <= 0xdbff:
			if i+6 >= len(text) || text[i+1:i+3] != "\\u" {
				return al.Reject(al.Invalid)
			}
			lo, err := strconv.ParseUint(text[i+3:i+7], 16, 16)
			if err != nil || lo < 0xdc00 || lo > 0xdfff {
				return al.Reject(al.Invalid)
			}
			i += 6
		}
	}
	return nil
}

func profileJSONPaths(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	text := in["text"].(string)
	if len(text) > jsonIntakeMaxInput {
		return nil, al.Reject(al.Limit)
	}
	if err := profileJSONUnicode(ctx, text); err != nil {
		return nil, err
	}
	value, err := al.Decode([]byte(text))
	if err != nil {
		return nil, err
	}
	type pathKey struct {
		parent    int64
		edge, key string
	}
	type pathRow struct {
		path  pathKey
		total int64
		kinds map[al.Kind]int64
	}
	seen := make(map[pathKey]int64)
	rows := make([]pathRow, 0)
	nodes := 0
	var walk func(any, pathKey, int) error
	walk = func(v any, p pathKey, depth int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if depth > jsonIntakeMaxDepth || nodes >= jsonIntakeMaxNodes || len(p.key) > jsonProfileKeyBytes {
			return al.Reject(al.Limit)
		}
		nodes++
		i, ok := seen[p]
		if !ok {
			if len(rows) >= jsonProfilePathCap {
				return al.Reject(al.Limit)
			}
			i = int64(len(rows)) + 1
			seen[p] = i
			rows = append(rows, pathRow{path: p, kinds: make(map[al.Kind]int64)})
		}
		row := &rows[i-1]
		row.total++
		row.kinds[al.KindOf(v)]++
		switch x := v.(type) {
		case al.Inputs:
			for _, key := range slices.Sorted(maps.Keys(x)) {
				if err := walk(x[key], pathKey{parent: i, edge: "member", key: key}, depth+1); err != nil {
					return err
				}
			}
		case []any:
			for _, value := range x {
				if err := walk(value, pathKey{parent: i, edge: "item"}, depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(value, pathKey{edge: "root"}, 1); err != nil {
		return nil, err
	}
	out := make([]any, 0, len(rows))
	size := 2
	for i, row := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		counts := al.Inputs{}
		for _, kind := range [...]al.Kind{al.Object, al.Array, al.Null, al.String, al.Int, al.Bool} {
			counts[string(kind)] = row.kinds[kind]
		}
		var key any
		if row.path.edge == "member" {
			key = row.path.key
		}
		record := al.Inputs{"index": int64(i) + 1, "parent": row.path.parent, "edge": row.path.edge, "key": key, "occurrences": row.total, "kinds": counts}
		b, err := json.Marshal(record)
		if err != nil {
			return nil, al.Reject(al.Invalid)
		}
		if i != 0 {
			size++
		}
		size += len(b)
		if size > jsonProfileResultBytes {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, record)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}
