package std

import (
	"context"
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerJSONStructureComparison(r *al.Registry) error {
	return r.Register(al.Func{Descriptor: al.Spec{Name: "json.compare_structure_contracts", Version: "1.0.0", Inputs: al.Ports{"before": al.Object, "after": al.Object}, Output: al.Object, Effect: al.Pure}, Apply: compareJSONStructures})
}

func compareJSONStructures(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	rules := [2]*jsonStructureRule{}
	for i, key := range []string{"before", "after"} {
		raw, ok := in[key].(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		budget := jsonStructureSchemaBytes
		if e := jsonlAuditUnambiguous(ctx, raw, 0, &budget); e != nil {
			return nil, e
		}
		encoded, e := json.Marshal(raw)
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		if len(encoded) > jsonStructureSchemaBytes {
			return nil, al.Reject(al.Limit)
		}
		n := 0
		rule, e := compileJSONStructure(raw, 1, &n)
		if e != nil {
			return nil, e
		}
		if rule.kind != al.Object {
			return nil, al.Reject(al.Invalid)
		}
		rules[i] = rule
	}
	left := jsonStructureIncludes(ctx, rules[0], rules[1])
	right := jsonStructureIncludes(ctx, rules[1], rules[0])
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"before_in_after": left, "after_in_before": right}, nil
}

// A nil rule denotes any value; forbidden fields are checked by their caller.
func jsonStructureIncludes(ctx context.Context, source, target *jsonStructureRule) bool {
	if ctx.Err() != nil {
		return false
	}
	if target == nil {
		return true
	}
	if source == nil {
		return false
	}
	if (source.kind == al.Null || source.nullable) && target.kind != al.Null && !target.nullable {
		return false
	}
	if source.kind == al.Null {
		return true
	}
	if source.kind != target.kind {
		return false
	}
	switch source.kind {
	case al.Array:
		return jsonStructureIncludes(ctx, source.items, target.items)
	case al.Object:
		if source.allowExtra && !target.allowExtra {
			return false
		}
		for name := range target.required {
			if ctx.Err() != nil || !source.required[name] {
				return false
			}
		}
		for name, s := range source.fields {
			t := target.fields[name]
			if (t == nil && !target.allowExtra) || !jsonStructureIncludes(ctx, s, t) {
				return false
			}
		}
		if source.allowExtra {
			for name := range target.fields {
				if ctx.Err() != nil || source.fields[name] == nil {
					return false
				}
			}
		}
	}
	return true
}
