package std

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	leafPathMaxRows   = 4096
	leafPathMaxNodes  = 16384
	leafPathMaxDepth  = 32
	leafPathMaxLength = 2048
	leafPathMaxBytes  = 1 << 20
)

func registerJSONLeafPaths(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{
			Name: "json.leaf_paths", Version: "1.0.0",
			Inputs: al.Ports{"document": al.Object}, Output: al.Records, Effect: al.Pure,
		},
		Apply: jsonLeafPaths,
	})
}

// leafPathChild constructs a concrete RFC 6901 pointer while bounding its
// escaped size before allocating a string. Empty object keys are legal.
func leafPathChild(parent, key string) (string, error) {
	if !utf8.ValidString(key) {
		return "", al.Reject(al.Invalid)
	}
	remaining := leafPathMaxLength - len(parent) - 1
	if len(key) > remaining {
		return "", al.Reject(al.Limit)
	}
	// The remaining unescaped size already fits. Every tilde/slash adds one.
	if strings.Count(key, "~")+strings.Count(key, "/") > remaining-len(key) {
		return "", al.Reject(al.Limit)
	}
	return parent + "/" + strings.ReplaceAll(strings.ReplaceAll(key, "~", "~0"), "/", "~1"), nil
}

// Inventory terminal values of a normalized object. Nonempty containers are
// traversed; empty containers are terminals so absence never becomes null.
// Object names use byte-lexicographic order, arrays use numeric index order.
func jsonLeafPaths(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	document := in["document"].(al.Inputs) // compiler enforces object port
	// The engine normalizes input before Apply; reuse the pointer document
	// byte cap rather than accepting a larger object that pointer_get refuses.
	if b, err := json.Marshal(document); err != nil {
		return nil, al.Reject(al.Invalid)
	} else if len(b) > jsonPointerDataBytes {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0)
	nodes, bytes := 0, 2
	var walk func(any, string, int) error
	walk = func(value any, pointer string, depth int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		nodes++
		if nodes > leafPathMaxNodes || depth > leafPathMaxDepth {
			return al.Reject(al.Limit)
		}
		switch v := value.(type) {
		case al.Inputs:
			if len(v) > leafPathMaxNodes-nodes {
				return al.Reject(al.Limit)
			}
			if len(v) > 0 {
				for _, name := range slices.Sorted(maps.Keys(v)) {
					next, err := leafPathChild(pointer, name)
					if err != nil {
						return err
					}
					if err = walk(v[name], next, depth+1); err != nil {
						return err
					}
				}
				return nil
			}
		case []any:
			if len(v) > leafPathMaxNodes-nodes {
				return al.Reject(al.Limit)
			}
			if len(v) > 0 {
				for i, child := range v {
					next, err := leafPathChild(pointer, strconv.Itoa(i))
					if err != nil {
						return err
					}
					if err = walk(child, next, depth+1); err != nil {
						return err
					}
				}
				return nil
			}
		case nil, bool, int64:
		case string:
			if !utf8.ValidString(v) {
				return al.Reject(al.Invalid)
			}
		default:
			return al.Reject(al.Invalid)
		}
		if len(out) == leafPathMaxRows {
			return al.Reject(al.Limit)
		}
		kind := string(al.KindOf(value))
		// Ensure the same value also fits pointer_get's successful response
		// shape, even for a near-limit single string.
		lookup, err := json.Marshal(al.Inputs{"found": true, "kind": kind, "value": value})
		if err != nil {
			return al.Reject(al.Invalid)
		}
		if len(lookup) > jsonPointerDataBytes {
			return al.Reject(al.Limit)
		}
		row := al.Inputs{"pointer": pointer, "kind": kind, "value": value}
		b, err := json.Marshal(row)
		if err != nil {
			return al.Reject(al.Invalid)
		}
		bytes += len(b)
		if len(out) > 0 {
			bytes++
		}
		if bytes > leafPathMaxBytes {
			return al.Reject(al.Limit)
		}
		out = append(out, row)
		return nil
	}
	if err := walk(document, "", 0); err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}
