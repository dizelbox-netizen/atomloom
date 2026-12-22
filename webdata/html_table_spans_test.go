package webdata

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestHTMLSpanTable(t *testing.T) {
	var r al.Registry
	if e := registerHTMLDocument(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	invoke := func(src string, idx int64) (any, error) {
		return c.Invoke(context.Background(), "html.table_grid_spans@1.0.0", al.Inputs{"html": src, "index": idx}, al.Limits{})
	}
	read := func(file string) al.Inputs {
		b, e := os.ReadFile("../examples/merged-html-table/" + file)
		if e != nil {
			t.Fatal(e)
		}
		v, e := al.Decode(b)
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	in, want := read("input.json"), read("expected.json")["matrix"]
	got, e := invoke(in["html"].(string), in["index"].(int64))
	if e != nil || !reflect.DeepEqual(got, want) {
		b, _ := json.Marshal(got)
		t.Fatalf("merged table does not match golden: %s %v", b, e)
	}
	plain := "<table><tr><th>H</th></tr><tr><td>A</td></tr></table>"
	for _, tc := range []struct {
		name, src string
		index     int64
		code      al.Code
	}{
		{"overlap", "<table><tr><td>a</td><td rowspan='2'>b</td><td>c</td></tr><tr><td colspan='2'>d</td></tr></table>", 0, al.Invalid},
		{"cross row group", "<table><thead><tr><th rowspan='2'>a</th></tr></thead><tbody><tr><td>b</td></tr></tbody></table>", 0, al.Invalid},
		{"beyond final row", "<table><tr><td rowspan='2'>a</td></tr></table>", 0, al.Invalid},
		{"ragged", "<table><tr><td colspan='2'>a</td></tr><tr><td>b</td></tr></table>", 0, al.Invalid},
		{"nested", "<table><tr><td>a<table><tr><td>b</td></tr></table></td></tr></table>", 0, al.Invalid},
		{"zero span", "<table><tr><td rowspan='0'>a</td></tr></table>", 0, al.Invalid},
		{"padded", "<table><tr><td colspan='01'>a</td></tr></table>", 0, al.Invalid},
		{"nonnumeric", "<table><tr><td colspan='2x'>a</td></tr></table>", 0, al.Invalid},
		{"span limit", "<table><tr><td colspan='33'>a</td></tr></table>", 0, al.Limit},
		{"width limit", "<table><tr>" + strings.Repeat("<td colspan='32'>a</td>", 3) + "</tr></table>", 0, al.Limit},
		{"row limit", "<table>" + strings.Repeat("<tr><td>a</td></tr>", spanTableRows+1) + "</table>", 0, al.Limit},
		{"slot limit", "<table>" + strings.Repeat("<tr><td colspan='32'>a</td><td colspan='32'>b</td></tr>", spanTableSlots/64+1) + "</table>", 0, al.Limit},
		{"encoded limit", "<table>" + strings.Repeat("<tr><td>"+strings.Repeat("&lt;", 6000)+"</td></tr>", 15) + "</table>", 0, al.Limit},
		{"index missing", plain, 1, al.Invalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if v, e := invoke(tc.src, tc.index); v != nil || !al.Is(e, tc.code) {
				t.Fatalf("want %s: %#v %v", tc.code, v, e)
			}
		})
	}
	got, e = invoke(plain+plain, 1)
	if e != nil || !reflect.DeepEqual(got.(al.Inputs)["owners"], []any{[]any{int64(0)}, []any{int64(1)}}) {
		t.Fatalf("plain table: %#v %v", got, e)
	}
}
