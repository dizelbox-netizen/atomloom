package std_test

import (
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func TestRequestDataAtoms(t *testing.T) {
	r := std.Registry()
	if err := webdata.Register(r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	run := func(key string, in al.Inputs, want any, code al.Code) {
		t.Helper()
		got, err := c.Invoke(t.Context(), key+"@1.0.0", in, al.Limits{})
		if code != "" {
			if !al.Is(err, code) {
				t.Fatalf("%s: got %v, expected %v", key, err, code)
			}
			return
		}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: %v %v, expected %v", key, got, err, want)
		}
	}
	a, b := al.Inputs{"id": int64(7)}, al.Inputs{"nested": []any{"ok"}}
	for flag, want := range map[bool]al.Inputs{true: a, false: b} {
		run("logic.choose_object", al.Inputs{"condition": flag, "yes": a, "no": b}, want, "")
	}
	rows := []any{al.Inputs{"id": "7", "state": "active", "note": nil}, al.Inputs{"id": int64(7), "state": "inactive", "data": b}}
	for _, tc := range []struct {
		fields al.Inputs
		want   bool
	}{
		{al.Inputs{"id": "7", "state": "inactive"}, false},
		{al.Inputs{"id": int64(7), "data": b}, true},
		{al.Inputs{"id": int64(7), "note": nil}, false},
		{al.Inputs{"id": "7", "note": nil}, true},
	} {
		run("records.contains_fields", al.Inputs{"rows": rows, "fields": tc.fields}, tc.want, "")
	}
	run("records.contains_fields", al.Inputs{"rows": []any{}, "fields": a}, false, "")
	run("records.contains_fields", al.Inputs{"rows": rows, "fields": al.Inputs{}}, nil, al.Invalid)
	run("url.encode_path_segment", al.Inputs{"segment": "a/b #?%2F"}, "a%2Fb%20%23%3F%252F", "")
	for _, s := range []string{"", ".", "..", "a\nb"} {
		run("url.encode_path_segment", al.Inputs{"segment": s}, nil, al.Invalid)
	}
	run("url.encode_path_segment", al.Inputs{"segment": strings.Repeat("a", 4097)}, nil, al.Limit)
}
