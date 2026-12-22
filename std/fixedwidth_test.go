package std

import (
	"context"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestFixedWidthAtoms(t *testing.T) {
	var r al.Registry
	if err := registerFixedWidth(&r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	field := func(n string, a, b int64) al.Inputs { return al.Inputs{"name": n, "start_byte": a, "end_byte": b} }
	fields := []any{field("site", 0, 2), field("sign", 2, 5), field("qty", 5, 8)}
	f1 := []any{field("split", 0, 1), field("rest", 1, 8)}
	okRows := []any{al.Inputs{"site": "Å", "sign": "-07", "qty": " 12"}, al.Inputs{"site": "B2", "sign": "+03", "qty": " 09"}}
	call := func(o, text string, width int64, f []any, w any, code al.Code) {
		t.Helper()
		got, err := c.Invoke(context.Background(), "fixedwidth."+o+"@1.0.0", al.Inputs{"text": text, "width": width, "fields": f}, al.Limits{Bytes: 4 << 20})
		if code != "" {
			if got != nil || !al.Is(err, code) {
				t.Fatalf("%s wanted %s and nil; got %T (%v)", o, code, got, err)
			}
		} else if err != nil || !reflect.DeepEqual(got, w) {
			t.Fatalf("%s wanted %v; got %v (%v)", o, w, got, err)
		}
	}
	call("decode", "Å-07 12\nB2+03 09", 8, fields, okRows, "")
	call("decode", "Å-07 12\r\nB2+03 09\r\n", 8, fields, okRows, "")
	call("inspect", "Å-07 12\r\nB2+03 09\r\n", 8, fields, []any{}, "")
	call("decode", "", 8, fields, []any{}, "")
	call("inspect", "\n", 8, fields, []any{al.Inputs{"line": int64(1), "reason": "width_mismatch"}}, "")
	call("inspect", "Å-07 12\nB2", 8, f1, []any{
		al.Inputs{"line": int64(1), "reason": "split_utf8", "field": "split"},
		al.Inputs{"line": int64(1), "reason": "split_utf8", "field": "rest"},
		al.Inputs{"line": int64(2), "reason": "width_mismatch"},
	}, "")
	call("decode", "B2+03 09\nÅ-07 12", 8, f1, nil, al.Invalid)
	call("decode", "B2+03 09\nB2", 8, fields, nil, al.Invalid)
	for _, o := range []string{"inspect", "decode"} {
		call(o, "B2+03 09\nB2+03 09\r\n", 8, fields, nil, al.Invalid)
		call(o, "B2+03 09\r", 8, fields, nil, al.Invalid)
		call(o, "", 8, []any{field("site", 0, 2), field("site", 2, 5)}, nil, al.Invalid)
		call(o, "", 8, []any{field("site", 0, 2), field("sign", 1, 5)}, nil, al.Invalid)
		call(o, "", fixedWidthMaxWidth+1, fields, nil, al.Limit)
		call(o, strings.Repeat("a", fixedWidthInputBytes+1), 8, fields, nil, al.Limit)
		call(o, strings.Repeat("B2+03 09\n", fixedWidthMaxRows+1), 8, fields, nil, al.Limit)
	}
	call("inspect", strings.Repeat("Å-07 12\n", fixedWidthMaxIssues/2+1), 8, f1, nil, al.Limit)
	call("decode", strings.Repeat("B2+03 09\n", fixedWidthMaxRows), 8, []any{
		field(strings.Repeat("x", 128), 0, 2), field(strings.Repeat("y", 128), 2, 8),
	}, nil, al.Limit)
	if _, err := fixedWidthLines(string([]byte{255})); !al.Is(err, al.Invalid) {
		t.Fatal(err)
	}
}
