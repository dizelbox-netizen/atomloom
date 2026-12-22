package std

import (
	"context"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const aliasChainMaxRows = 512
const aliasChainMaxKeyBytes = 128

func registerAliasChains(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{
			Name: "records.resolve_alias_chains", Version: "1.0.0",
			Inputs: al.Ports{"aliases": al.Records},
			Output: al.Records, Effect: al.Pure,
		},
		Apply: resolveAliasChains,
	})
}

func validateAliasChainKey(v any) error {
	switch key := v.(type) {
	case int64:
		return nil
	case string:
		if len(key) > aliasChainMaxKeyBytes {
			return al.Reject(al.Limit)
		}
		if key != "" && utf8.ValidString(key) {
			return nil
		}
	}
	return al.Reject(al.Invalid)
}

func resolveAliasChains(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows := in["aliases"].([]any)
	if len(rows) > aliasChainMaxRows {
		return nil, al.Reject(al.Limit)
	}
	keys := make([]any, 0, len(rows))
	edges := make(map[any]any, len(rows))
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := raw.(al.Inputs)
		from, fromOK := row["from"]
		to, toOK := row["to"]
		if len(row) != 2 || !fromOK || !toOK {
			return nil, al.Reject(al.Invalid)
		}
		if err := validateAliasChainKey(from); err != nil {
			return nil, err
		}
		if err := validateAliasChainKey(to); err != nil {
			return nil, err
		}
		if _, duplicate := edges[from]; duplicate {
			return nil, al.Reject(al.Conflict)
		}
		edges[from] = to
		keys = append(keys, from)
	}

	type resolution struct {
		terminal any
		hops     int64
	}
	done := make(map[any]resolution, len(rows))
	active := make(map[any]bool, len(rows))
	path := make([]any, 0, len(rows))
	out := make([]any, 0, len(rows))
	for _, key := range keys {
		path = path[:0]
		current := key
		var resolved resolution
		for {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if known, ok := done[current]; ok {
				resolved = known
				break
			}
			if active[current] {
				return nil, al.Reject(al.Conflict)
			}
			next, ok := edges[current]
			if !ok {
				resolved = resolution{terminal: current}
				break
			}
			active[current] = true
			path = append(path, current)
			current = next
		}
		for idx := len(path) - 1; idx >= 0; idx-- {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			resolved.hops++
			done[path[idx]] = resolved
			delete(active, path[idx])
		}
		out = append(out, al.Inputs{"from": key, "to": resolved.terminal, "hops": resolved.hops})
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}
