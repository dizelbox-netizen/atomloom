package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"strings"
	"testing"
)

func jsonlAuditTestSchema() al.Inputs {
	return al.Inputs{"type": "object", "fields": al.Inputs{"n": al.Inputs{"type": "int64"}, "tags": al.Inputs{"type": "array", "items": al.Inputs{"type": "string", "nullable": true}}}, "required": []any{"n"}, "allow_extra": false}
}
func TestJSONLAuditPrivacyAndOrder(t *testing.T) {
	lines := []string{
		"{\"n\":9223372036854775807,\"tags\":[null,\"private-token\"]}",
		"{\"n\":-9223372036854775808}",
		"{\"n\":true}", "{\"n\":1,\"private-key\":2}", "{}", "{\"n\":1,\"tags\":[3]}",
		"{\"n\":1,\"\\u006e\":2}", "{\"n\":1,\"tags\":[\"\\ud800\"]}",
		"{\"n\":1,\"tags\":[\"\\ufffd\"]}", "{\"n\":1e0}", "{\"n\":9223372036854775808}",
		"[]", "null", " \t", "{broken", "{\"n\":1}\r \t",
	}
	want := []string{"conforming", "conforming", "nonconforming", "nonconforming", "nonconforming", "nonconforming", "malformed", "malformed", "malformed", "malformed", "malformed", "wrong_root", "wrong_root", "blank", "malformed", "malformed"}
	input := al.Inputs{"schema": jsonlAuditTestSchema(), "text": strings.Join(lines, "\r\n") + "\n"}
	got, e := auditJSONLStructure(t.Context(), input)
	if e != nil {
		t.Fatal(e)
	}
	v := got.(al.Inputs)
	rows := []any{}
	for i, state := range want {
		rows = append(rows, al.Inputs{"line": int64(i + 1), "state": state})
	}
	if v["line_count"] != int64(len(want)) || !reflect.DeepEqual(v["rows"], rows) || !reflect.DeepEqual(v["counts"], al.Inputs{"conforming": int64(2), "nonconforming": int64(4), "malformed": int64(7), "wrong_root": int64(2), "blank": int64(1)}) {
		t.Fatal("unexpected counts or rows", v)
	}
	b, e := json.Marshal(v)
	if e != nil || strings.Contains(string(b), "private") || strings.Contains(string(b), "922337") {
		t.Fatal("receipt disclosure", e)
	}
}
func TestJSONLAuditCaps(t *testing.T) {
	check := func(s string) (any, error) {
		return auditJSONLStructure(t.Context(), al.Inputs{"schema": jsonlAuditTestSchema(), "text": s})
	}
	at := strings.Repeat(" ", 16<<10)
	for _, s := range []string{at, strings.Repeat("\n", 256), strings.Repeat(at+"\n", 15) + strings.Repeat(" ", (16<<10)-15)} {
		if v, e := check(s); v == nil || e != nil {
			t.Fatal("exact cap", e)
		}
	}
	for _, s := range []string{at + " ", strings.Repeat("\n", 257), strings.Repeat(at+"\n", 16)} {
		if v, e := check(s); v != nil || !al.Is(e, al.Limit) {
			t.Fatal("over cap", e)
		}
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if v, e := auditJSONLStructure(ctx, al.Inputs{}); v != nil || !al.Is(e, al.Canceled) {
		t.Fatal("cancel", e)
	}
	if v, e := auditJSONLStructure(t.Context(), al.Inputs{"schema": al.Inputs{"type": "int64"}, "text": "1"}); v != nil || !al.Is(e, al.Invalid) {
		t.Fatal("nonobject schema", e)
	}
}

func TestJSONLAuditRejectsAmbiguousSchema(t *testing.T) {
	for _, raw := range []string{
		`{"type":"object","fields":{"\ud800":{"type":"int64"}},"required":[],"allow_extra":false}`,
		`{"type":"object","fields":{"�":{"type":"int64"}},"required":["�"],"allow_extra":false}`,
		`{"type":"object","fields":{"�":{"type":"string"}},"required":["\udfff"],"allow_extra":false}`,
	} {
		v, e := al.Decode([]byte(raw))
		if e != nil {
			t.Fatal("fixture must exercise the decoded object check")
		}
		n := 0
		if _, e := compileJSONStructure(v.(al.Inputs), 1, &n); e != nil {
			t.Fatal("fixture must pass structural compilation without ambiguity guard", e)
		}
		got, e := auditJSONLStructure(t.Context(), al.Inputs{"schema": v, "text": "{}"})
		if got != nil || !al.Is(e, al.Invalid) {
			t.Fatal("ambiguous schema did not refuse")
		}
	}
	key := string([]byte{0xff})
	bad := al.Inputs{"type": "object", "fields": al.Inputs{key: al.Inputs{"type": "int64"}}, "required": []any{key}, "allow_extra": false}
	n := 0
	if _, e := compileJSONStructure(bad, 1, &n); e != nil {
		t.Fatal("direct fixture must pass structural compilation without ambiguity guard", e)
	}
	if got, e := auditJSONLStructure(t.Context(), al.Inputs{"schema": bad, "text": "{}"}); got != nil || !al.Is(e, al.Invalid) {
		t.Fatal("invalid UTF-8 in direct schema did not refuse")
	}
}
