package std

import (
	"context"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestScalarExtractBoundaries(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	scenarios := []struct {
		atom string
		in   al.Inputs
		want any
		fail bool
	}{
		{"text.regex_capture", al.Inputs{"text": "a 45 ₽", "pattern": "([0-9]+) ₽", "group": int64(1)}, "45", false},
		{"text.regex_capture", al.Inputs{"text": "b", "pattern": "(a)?b", "group": int64(1)}, nil, true},
		{"text.regex_capture", al.Inputs{"text": "ab", "pattern": "(a)b", "group": int64(2)}, nil, true},
		{"text.truncate_runes", al.Inputs{"text": "я🧪A", "limit": int64(2)}, "я🧪", false},
		{"text.truncate_runes", al.Inputs{"text": "я", "limit": int64(2)}, "я", false},
		{"integer.parse_decimal", al.Inputs{"text": "-9223372036854775808"}, int64(-9223372036854775808), false},
		{"integer.parse_decimal", al.Inputs{"text": "9223372036854775808"}, nil, true},
		{"number.round_scaled", al.Inputs{"text": "-58.7257055", "scale": int64(1000000), "max_abs": int64(90)}, int64(-58725706), false},
		{"number.round_scaled", al.Inputs{"text": "90.0000001", "scale": int64(1000000), "max_abs": int64(90)}, nil, true},
		{"number.round_scaled", al.Inputs{"text": "NaN", "scale": int64(1000000), "max_abs": int64(90)}, nil, true},
		{"array.prefix_strings", al.Inputs{"items": []any{"a", "b"}, "prefix": "p/"}, []any{"p/a", "p/b"}, false},
		{"array.prefix_strings", al.Inputs{"items": []any{"a", int64(1)}, "prefix": "p/"}, nil, true},
		{"records.where_pointer_byte_limit", al.Inputs{"rows": []any{al.Inputs{"p": "ё"}, al.Inputs{"p": "a"}, al.Inputs{}}, "pointer": "/p", "max_bytes": int64(1)}, []any{al.Inputs{"p": "a"}}, false},
	}
	for _, s := range scenarios {
		v, e := c.Invoke(context.Background(), s.atom+"@1.0.0", s.in, al.Limits{})
		if s.fail {
			if !al.Is(e, al.Invalid) {
				t.Fatalf("%s: expected invalid; got %v", s.atom, e)
			}
			continue
		}
		if e != nil || !reflect.DeepEqual(v, s.want) {
			t.Fatalf("%s: %#v %v != %#v", s.atom, v, e, s.want)
		}
	}
}
