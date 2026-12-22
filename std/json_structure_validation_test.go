package std

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestJSONStructureValidationAtom(t *testing.T) {
	var r al.Registry
	if e := registerJSONStructureValidation(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(text string, schema al.Inputs) (any, error) {
		return c.Invoke(context.Background(), "json.validate_structure@1.0.0", al.Inputs{"text": text, "schema": schema}, al.Limits{Bytes: 4 << 20})
	}
	primitive := func(kind string) al.Inputs { return al.Inputs{"type": kind} }
	object := func(fields al.Inputs, required []any, extra bool) al.Inputs {
		return al.Inputs{"type": "object", "fields": fields, "required": required, "allow_extra": extra}
	}
	array := func(items al.Inputs) al.Inputs { return al.Inputs{"type": "array", "items": items} }
	diagnostic := func(path []any, code, expected, actual string) al.Inputs {
		return al.Inputs{"path": path, "code": code, "expected": expected, "actual": actual}
	}
	schema := object(al.Inputs{
		"items": array(object(al.Inputs{"id": primitive("int64"), "note": al.Inputs{"type": "string", "nullable": true}}, []any{"id"}, false)),
		"meta":  object(al.Inputs{"count": primitive("int64"), "created": primitive("string")}, []any{"created", "count"}, false),
	}, []any{"items", "meta"}, false)
	const invalid = `{"items":[{"id":"marker-do-not-echo"},{"id":9223372036854775807,"note":null},{"id":5}],"meta":{"count":null,"extra":true}}`
	want := []any{
		diagnostic([]any{"items", int64(0), "id"}, "type_mismatch", "int64", "string"),
		diagnostic([]any{"meta", "count"}, "type_mismatch", "int64", "null"),
		diagnostic([]any{"meta", "created"}, "missing_field", "string", "missing"),
		diagnostic([]any{"meta", "extra"}, "unexpected_field", "absent", "bool"),
	}
	got, e := call(invalid, schema)
	if e != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, e)
	}
	const valid = `{"items":[{"id":9223372036854775807,"note":null},{"id":-9223372036854775808}],"meta":{"created":"value","count":2}}`
	empty := []any{}
	for _, tc := range []struct {
		text   string
		schema al.Inputs
		want   []any
		code   al.Code
	}{
		{valid, schema, empty, ""},
		{`null`, primitive("null"), empty, ""},
		{`{}`, object(al.Inputs{"x": al.Inputs{"type": "null"}}, empty, false), empty, ""},
		{`{"x":null}`, object(al.Inputs{"x": al.Inputs{"type": "null"}}, []any{"x"}, false), empty, ""},
		{`{"x":null,"spare":{}}`, object(al.Inputs{"x": al.Inputs{"type": "null"}}, []any{"x"}, true), empty, ""},
		{`{"weird/~/":true}`, object(al.Inputs{}, empty, false), []any{diagnostic([]any{"weird/~/"}, "unexpected_field", "absent", "bool")}, ""},
		{`{"":null}`, object(al.Inputs{"": primitive("null")}, []any{""}, false), empty, ""},
		{`{}`, object(al.Inputs{"x": al.Inputs{"type": "null"}}, []any{"x"}, false), []any{diagnostic([]any{"x"}, "missing_field", "null", "missing")}, ""},
		{`"not-an-object"`, schema, []any{diagnostic(empty, "type_mismatch", "object", "string")}, ""},
		{`{"items":{},"meta":{"count":1,"created":"ok"}}`, schema, []any{diagnostic([]any{"items"}, "type_mismatch", "array", "object")}, ""},
		{`[]`, array(al.Inputs{"type": "string", "pattern": ".*"}), nil, al.Invalid},
		{`{}`, object(al.Inputs{"unused": al.Inputs{"$ref": "https://ignored.invalid/test", "type": "string"}}, empty, true), nil, al.Invalid},
		{`{}`, object(al.Inputs{"a": primitive("string")}, []any{"missing"}, true), nil, al.Invalid},
		{`{}`, object(al.Inputs{"a": primitive("string")}, []any{"a", "a"}, true), nil, al.Invalid},
		{`null`, al.Inputs{"type": "int64", "nullable": "yes"}, nil, al.Invalid},
		{`null`, al.Inputs{"type": "object", "nullable": true}, nil, al.Invalid},
		{`{"x":1,"x":2}`, object(al.Inputs{}, empty, true), nil, al.Invalid},
		{`1e0`, primitive("int64"), nil, al.Invalid},
		{`9223372036854775808`, primitive("int64"), nil, al.Invalid},
		{"[" + strings.Repeat("null,", jsonStructureMaxDiagnostics) + "null]", array(primitive("int64")), nil, al.Limit},
		{`{"` + strings.Repeat("a", jsonStructureDiagnosticPathBytes) + `":true}`, object(al.Inputs{}, empty, false), nil, al.Limit},
		{strings.Repeat(" ", jsonIntakeMaxInput+1), primitive("int64"), nil, al.Limit},
		{`null`, al.Inputs{"type": strings.Repeat("x", jsonStructureSchemaBytes)}, nil, al.Limit},
	} {
		got, e := call(tc.text, tc.schema)
		if tc.code != "" {
			if got != nil || !al.Is(e, tc.code) {
				t.Fatalf("want %s got %T (%v)", tc.code, got, e)
			}
		} else if e != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("want %v got %v (%v)", tc.want, got, e)
		}
	}
	deep := primitive("int64")
	for i := 0; i < jsonStructureSchemaDepth; i++ {
		deep = array(deep)
	}
	if x, e := call(`[]`, deep); x != nil || !al.Is(e, al.Limit) {
		t.Fatal(x, e)
	}
	tooManyRules := al.Inputs{}
	for i := 0; i < jsonStructureSchemaNodes; i++ {
		tooManyRules[fmt.Sprintf("f%d", i)] = primitive("int64")
	}
	if out, e := call(`{}`, object(tooManyRules, empty, false)); out != nil || !al.Is(e, al.Limit) {
		t.Fatal(out, e)
	}
	if out, e := call("["+strings.Repeat("null,", jsonStructureMaxDiagnostics-1)+"null]", array(primitive("int64"))); e != nil || len(out.([]any)) != jsonStructureMaxDiagnostics {
		t.Fatal(e)
	}

}
