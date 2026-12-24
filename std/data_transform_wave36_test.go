package std

import (
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestDataTransformWave36Exact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	for _, tc := range []struct {
		name string
		in   al.Inputs
		want any
		bad  bool
	}{
		{"records.discover_minimal_keys", al.Inputs{"rows": []any{al.Inputs{"a": "1", "b": "ё", "c": "ё"}, al.Inputs{"a": nil, "b": int64(0), "c": "1"}, al.Inputs{"a": int64(9223372036854775807), "b": int64(9223372036854775807), "c": false}, al.Inputs{"a": false, "b": "1", "c": int64(-9223372036854775808)}, al.Inputs{"a": "1", "b": true, "c": true}, al.Inputs{"a": nil, "b": nil, "c": nil}, al.Inputs{"a": int64(-9223372036854775808), "b": "1", "c": int64(9223372036854775807)}, al.Inputs{"a": "1", "b": int64(-9223372036854775808), "c": nil}}, "fields": []any{"a", "b", "c"}}, []any{al.Inputs{"fields": []any{"a", "b"}}, al.Inputs{"fields": []any{"a", "c"}}, al.Inputs{"fields": []any{"b", "c"}}}, false},
		{"records.discover_minimal_keys", al.Inputs{"rows": []any{al.Inputs{"a": nil, "b": int64(1), "c": true}}, "fields": []any{"a", "b", "c"}}, []any{al.Inputs{"fields": []any{"a"}}, al.Inputs{"fields": []any{"b"}}, al.Inputs{"fields": []any{"c"}}}, false},
		{"records.discover_minimal_keys", al.Inputs{"rows": []any{}, "fields": []any{"a"}}, nil, true},
		{"records.discover_minimal_determinants", al.Inputs{"rows": []any{al.Inputs{"a": "1", "b": int64(1), "c": int64(1)}, al.Inputs{"a": int64(1), "b": int64(0), "c": int64(1)}}, "fields": []any{"a", "b"}, "target": "c"}, []any{al.Inputs{"fields": []any{}}}, false},
		{"records.discover_minimal_determinants", al.Inputs{"rows": []any{al.Inputs{"a": false, "b": true, "c": "1"}, al.Inputs{"a": "1", "b": "1", "c": int64(0)}, al.Inputs{"a": int64(1), "b": "1", "c": false}, al.Inputs{"a": "ё", "b": int64(1), "c": "ё"}, al.Inputs{"a": int64(0), "b": true, "c": int64(-9223372036854775808)}, al.Inputs{"a": nil, "b": "1", "c": "ё"}, al.Inputs{"a": false, "b": int64(-9223372036854775808), "c": "1"}}, "fields": []any{"a", "b"}, "target": "c"}, []any{al.Inputs{"fields": []any{"a"}}}, false},
		{"records.discover_minimal_determinants", al.Inputs{"rows": []any{al.Inputs{"a": int64(1)}}, "fields": []any{"a"}, "target": "a"}, nil, true},
		{"records.audit_tuple_inclusion", al.Inputs{"left": []any{al.Inputs{"a": false, "b": "ё", "c": int64(0)}, al.Inputs{"a": "1", "b": int64(0), "c": int64(1)}, al.Inputs{"a": "ё", "b": nil, "c": int64(1)}, al.Inputs{"a": true, "b": int64(9223372036854775807), "c": int64(9223372036854775807)}, al.Inputs{"a": "ё", "b": nil, "c": false}, al.Inputs{"a": int64(-9223372036854775808), "b": false, "c": "1"}, al.Inputs{"a": int64(9223372036854775807), "b": int64(1), "c": int64(1)}, al.Inputs{"a": int64(0), "b": int64(0), "c": "ё"}}, "right": []any{al.Inputs{"a": int64(0), "b": nil, "c": nil}, al.Inputs{"a": "1", "b": false, "c": "ё"}, al.Inputs{"a": int64(-9223372036854775808), "b": int64(1), "c": int64(-9223372036854775808)}, al.Inputs{"a": int64(1), "b": int64(1), "c": int64(0)}, al.Inputs{"a": true, "b": int64(1), "c": int64(-9223372036854775808)}, al.Inputs{"a": true, "b": int64(1), "c": "1"}, al.Inputs{"a": int64(9223372036854775807), "b": int64(-9223372036854775808), "c": "ё"}, al.Inputs{"a": nil, "b": int64(-9223372036854775808), "c": int64(9223372036854775807)}, al.Inputs{"a": "ё", "b": "1", "c": nil}}, "left_fields": []any{"a", "b"}, "right_fields": []any{"b", "c"}}, []any{al.Inputs{"tuple": []any{false, "ё"}, "left_count": int64(1), "right_count": int64(1), "included": true}, al.Inputs{"tuple": []any{"1", int64(0)}, "left_count": int64(1), "right_count": int64(0), "included": false}, al.Inputs{"tuple": []any{"ё", nil}, "left_count": int64(2), "right_count": int64(0), "included": false}, al.Inputs{"tuple": []any{true, int64(9223372036854775807)}, "left_count": int64(1), "right_count": int64(0), "included": false}, al.Inputs{"tuple": []any{int64(-9223372036854775808), false}, "left_count": int64(1), "right_count": int64(0), "included": false}, al.Inputs{"tuple": []any{int64(9223372036854775807), int64(1)}, "left_count": int64(1), "right_count": int64(0), "included": false}, al.Inputs{"tuple": []any{int64(0), int64(0)}, "left_count": int64(1), "right_count": int64(0), "included": false}}, false},
		{"records.audit_tuple_inclusion", al.Inputs{"left": []any{}, "right": []any{al.Inputs{"a": int64(1), "b": "ё", "c": "ё"}}, "left_fields": []any{"a", "b"}, "right_fields": []any{"b", "c"}}, []any{}, false},
		{"records.audit_tuple_inclusion", al.Inputs{"left": []any{}, "right": []any{}, "left_fields": []any{"a"}, "right_fields": []any{"a", "b"}}, nil, true},
		{"records.decompose_binary_relation", al.Inputs{"rows": []any{al.Inputs{"a": nil, "b": "1", "c": true}, al.Inputs{"a": "1", "b": false, "c": "1"}, al.Inputs{"a": int64(0), "b": "1", "c": int64(-9223372036854775808)}, al.Inputs{"a": int64(1), "b": nil, "c": false}}, "left_fields": []any{"a"}, "right_fields": []any{"b", "c"}}, al.Inputs{"left": []any{al.Inputs{"a": nil}, al.Inputs{"a": "1"}, al.Inputs{"a": int64(0)}, al.Inputs{"a": int64(1)}}, "right": []any{al.Inputs{"b": "1", "c": true}, al.Inputs{"b": false, "c": "1"}, al.Inputs{"b": "1", "c": int64(-9223372036854775808)}, al.Inputs{"b": nil, "c": false}}, "source_distinct_count": int64(4), "join_distinct_count": int64(16), "spurious_count": int64(12), "lossless": false}, false},
		{"records.decompose_binary_relation", al.Inputs{"rows": []any{al.Inputs{"a": int64(9223372036854775807), "b": int64(-9223372036854775808), "c": false}}, "left_fields": []any{"a", "b"}, "right_fields": []any{"b", "c"}}, al.Inputs{"left": []any{al.Inputs{"a": int64(9223372036854775807), "b": int64(-9223372036854775808)}}, "right": []any{al.Inputs{"b": int64(-9223372036854775808), "c": false}}, "source_distinct_count": int64(1), "join_distinct_count": int64(1), "spurious_count": int64(0), "lossless": true}, false},
		{"records.decompose_binary_relation", al.Inputs{"rows": []any{al.Inputs{"a": int64(1)}}, "left_fields": []any{"a"}, "right_fields": []any{"b"}}, nil, true},
		{"records.compute_attribute_closure", al.Inputs{"fields": []any{"a", "b", "c"}, "rules": []any{al.Inputs{"lhs": []any{"b", "c"}, "rhs": "b"}, al.Inputs{"lhs": []any{}, "rhs": "b"}, al.Inputs{"lhs": []any{"a", "c"}, "rhs": "a"}, al.Inputs{"lhs": []any{"b"}, "rhs": "a"}}, "seed": []any{}}, []any{"a", "b"}, false},
		{"records.compute_attribute_closure", al.Inputs{"fields": []any{"a", "b", "c"}, "rules": []any{al.Inputs{"lhs": []any{"a", "b", "c"}, "rhs": "a"}, al.Inputs{"lhs": []any{"a", "b", "c"}, "rhs": "c"}, al.Inputs{"lhs": []any{"a", "b"}, "rhs": "b"}, al.Inputs{"lhs": []any{"a", "b", "c"}, "rhs": "b"}, al.Inputs{"lhs": []any{"a"}, "rhs": "a"}, al.Inputs{"lhs": []any{"a", "b"}, "rhs": "c"}, al.Inputs{"lhs": []any{"a", "c"}, "rhs": "a"}, al.Inputs{"lhs": []any{"a"}, "rhs": "c"}, al.Inputs{"lhs": []any{}, "rhs": "c"}}, "seed": []any{"a"}}, []any{"a", "c"}, false},
		{"records.compute_attribute_closure", al.Inputs{"fields": []any{"a"}, "rules": []any{}, "seed": []any{"b"}}, nil, true},
		{"records.minimize_functional_dependency_cover", al.Inputs{"fields": []any{"a", "b", "c"}, "rules": []any{al.Inputs{"lhs": []any{"c"}, "rhs": "c"}, al.Inputs{"lhs": []any{"a"}, "rhs": "c"}, al.Inputs{"lhs": []any{}, "rhs": "a"}}}, []any{al.Inputs{"lhs": []any{}, "rhs": "c"}, al.Inputs{"lhs": []any{}, "rhs": "a"}}, false},
		{"records.minimize_functional_dependency_cover", al.Inputs{"fields": []any{"a", "b", "c"}, "rules": []any{al.Inputs{"lhs": []any{"b", "c"}, "rhs": "b"}}}, []any{}, false},
		{"records.minimize_functional_dependency_cover", al.Inputs{"fields": []any{"a"}, "rules": []any{al.Inputs{"lhs": []any{}, "rhs": "b"}}}, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, e := c.Invoke(t.Context(), tc.name+"@1.0.0", tc.in, al.Limits{})
			if tc.bad {
				if e == nil || got != nil {
					t.Fatalf("accepted invalid %#v", got)
				}
				return
			}
			if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tc.want)
			}
		})
	}
}
