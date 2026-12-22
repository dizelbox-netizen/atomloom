package std

import (
	"context"
	"encoding/base64"
	"fmt"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestCPIONewcCreateBytes(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	entry := func(path, kind, data string) any { return al.Inputs{"path": path, "kind": kind, "data": data} }
	create := func(rows []any) (any, error) {
		return c.Invoke(t.Context(), "archive.cpio_newc_create_bytes@1.0.0", al.Inputs{"entries": rows}, al.Limits{})
	}
	rows := []any{entry("d/bytes", "file", "AP+A"), entry("d", "directory", ""), entry("d/empty", "file", "")}
	a, e := create(rows)
	b, e2 := create(rows)
	if e != nil || e2 != nil || a != b || a == "" {
		t.Fatalf("not deterministic: %v / %v", e, e2)
	}
	inv, e := c.Invoke(t.Context(), "archive.cpio_newc_list@1.0.0", al.Inputs{"data": a}, al.Limits{})
	want := []any{al.Inputs{"path": "d/bytes", "kind": "file", "bytes": int64(3)},
		al.Inputs{"path": "d", "kind": "directory", "bytes": int64(0)}, al.Inputs{"path": "d/empty", "kind": "file", "bytes": int64(0)}}
	if e != nil || !reflect.DeepEqual(inv, want) {
		t.Fatalf("left reader profile: %v / %v", inv, e)
	}
	for path, wire := range map[string]string{"d/bytes": "AP+A", "d/empty": ""} {
		got, e := c.Invoke(t.Context(), "archive.cpio_newc_read_bytes@1.0.0", al.Inputs{"data": a, "path": path}, al.Limits{})
		if e != nil || got != wire {
			t.Fatalf("round trip: %v / %v", got, e)
		}
	}
	if empty, e := create([]any{}); e != nil {
		t.Fatal(e)
	} else {
		got, e := c.Invoke(t.Context(), "archive.cpio_newc_list@1.0.0", al.Inputs{"data": empty}, al.Limits{})
		if e != nil || !reflect.DeepEqual(got, []any{}) {
			t.Fatalf("empty archive: %v / %v", got, e)
		}
	}
	for _, test := range []struct {
		rows []any
		code al.Code
	}{
		{[]any{entry("x", "file", ""), entry("x", "directory", "")}, al.Conflict},
		{[]any{entry("x", "file", ""), entry("x/y", "file", "")}, al.Conflict},
		{[]any{entry("x/y", "file", ""), entry("x", "file", "")}, al.Conflict},
		{[]any{entry("x", "directory", "AA==")}, al.Invalid},
		{[]any{entry("x/", "directory", "")}, al.Invalid},
		{[]any{entry("TRAILER!!!", "file", "")}, al.Invalid},
		{[]any{entry("x", "link", "")}, al.Invalid},
		{[]any{entry("x", "file", "AB==")}, al.Invalid},
		{[]any{entry("x", "file", "AA==\n")}, al.Invalid},
		{[]any{entry(strings.Repeat("a", zipMaxName+1), "file", "")}, al.Limit},
	} {
		if got, err := create(test.rows); got != nil || !al.Is(err, test.code) {
			t.Fatalf("wrong refusal: %v / %v", got, err)
		}
	}
	packed := base64.StdEncoding.EncodeToString(make([]byte, cpioMaxText))
	tooMuch := []any{}
	for i := 0; i < 4; i++ {
		tooMuch = append(tooMuch, entry(fmt.Sprintf("item%d", i), "file", packed))
	}
	if got, err := create(tooMuch[:3]); err != nil || got == nil {
		t.Fatalf("within total: %v", err)
	}
	if got, err := create(tooMuch); got != nil || !al.Is(err, al.Limit) {
		t.Fatalf("total header+payload limit: %v / %v", got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := cpioNewcCreateBytes(ctx, al.Inputs{}); got != nil || !al.Is(err, al.Canceled) {
		t.Fatalf("cancel: %v / %v", got, err)
	}
}
