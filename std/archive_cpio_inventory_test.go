package std

import (
	"context"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestCPIONewcInventoryAndBytes(t *testing.T) {
	r := new(al.Registry)
	if err := registerCPIONewc(r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	file := func(n, s string) string { return cpioTestMember(n, cpioModeRegular|0600, 1, s) }
	tail := cpioTestMember(cpioTrailer, 0, 1, "")
	body := cpioTestMember("batch", cpioModeDir|0755, 2, "") + file("batch/meta", "\x00\xff\x80") + file("batch/empty", "") + file("batch/note", "Привет")
	run := func(op, data, path string) (any, error) {
		in := al.Inputs{"data": data}
		if op != "list" {
			in["path"] = path
		}
		return c.Invoke(t.Context(), "archive.cpio_newc_"+op+"@1.0.0", in, al.Limits{})
	}
	rec := func(n, k string, b int64) any { return al.Inputs{"path": n, "kind": k, "bytes": b} }
	want := []any{rec("batch", "directory", 0), rec("batch/meta", "file", 3), rec("batch/empty", "file", 0), rec("batch/note", "file", 12)}
	wire := cpioTestWire(body + tail)
	if got, err := run("list", wire, ""); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("inventory: %v / %v", got, err)
	}
	if got, err := run("list", cpioTestWire(tail), ""); err != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatalf("empty list: %v / %v", got, err)
	}
	if got, err := run("read_bytes", wire, "batch/meta"); err != nil || got != "AP+A" {
		t.Fatalf("selected bytes: %v / %v", got, err)
	}
	if got, err := run("read_bytes", wire, "batch/empty"); err != nil || got != "" {
		t.Fatalf("selected empty: %v / %v", got, err)
	}
	if got, err := run("read_bytes", wire, "missing"); got != nil || !al.Is(err, al.Unavailable) {
		t.Fatalf("missing not unavailable: %v / %v", got, err)
	}
	if got, err := run("read_bytes", wire, "batch"); got != nil || !al.Is(err, al.Invalid) {
		t.Fatalf("directory not denied: %v / %v", got, err)
	}
	if got, err := run("read_text", wire, "batch/meta"); got != nil || !al.Is(err, al.Invalid) {
		t.Fatalf("legacy UTF-8 not required: %v / %v", got, err)
	}
	if got, err := run("read_text", wire, "batch/note"); err != nil || got != "Привет" {
		t.Fatalf("legacy text changed: %v / %v", got, err)
	}
	for _, test := range []struct {
		wire string
		code al.Code
	}{
		{cpioTestWire(body + tail + "x"), al.Invalid}, {cpioTestWire(body + tail[:len(tail)-1]), al.Invalid},
		{cpioTestWire(body + file("batch/meta", "") + tail), al.Conflict},
		{cpioTestWire(body + cpioTestMember("link", 0120777, 1, "a") + tail), al.Invalid},
		{wire + "\n", al.Invalid},
	} {
		for _, op := range []string{"list", "read_bytes", "read_text"} {
			if got, err := run(op, test.wire, "batch/note"); got != nil || !al.Is(err, test.code) {
				t.Fatalf("whole scan %s: %v / %v", op, got, err)
			}
		}
	}
	wide := cpioTestWire(file("large", strings.Repeat("\xff", cpioMaxText+1)) + tail)
	if got, err := run("read_bytes", wide, "large"); got != nil || !al.Is(err, al.Limit) {
		t.Fatalf("selected cap: %v / %v", got, err)
	}
	if got, err := run("list", wide, ""); err != nil || !reflect.DeepEqual(got, []any{rec("large", "file", cpioMaxText+1)}) {
		t.Fatalf("list must not read text: %v / %v", got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := cpioNewcList(ctx, al.Inputs{"data": wire}); got != nil || !al.Is(err, al.Canceled) {
		t.Fatalf("cancellation: %v / %v", got, err)
	}
}
