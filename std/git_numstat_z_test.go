package std

import (
	"context"
	"encoding/base64"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSavedGitNumstatZ(t *testing.T) {
	const name = "git.decode_numstat_z@1.0.0"
	c := al.Compiler{Atoms: Registry().Snapshot()}
	spec, ok := c.Atoms.Lookup(name)
	if !ok || spec.Effect != al.Pure || len(spec.Capabilities) != 0 ||
		spec.Output != al.Records || !reflect.DeepEqual(spec.Inputs, al.Ports{"data": al.String}) {
		t.Fatal("unexpected numstat contract")
	}
	call := func(ctx context.Context, raw string) (any, error) {
		return c.Invoke(ctx, name, al.Inputs{"data": base64.StdEncoding.EncodeToString([]byte(raw))}, al.Limits{})
	}
	row := func(p string, o, a, d any, bin bool) any {
		return al.Inputs{"path": p, "original_path": o, "added_lines": a, "deleted_lines": d, "binary": bin}
	}
	raw := "0\t0\t\x00old\tx\x00new\ny\x00-\t-\tx.bin\x00-\t-\t\x00a.dir/x\x00b.dir/y\x009223372036854775807\t1\tтест\t\r\n.txt\x00"
	got, err := call(t.Context(), raw)
	want := []any{row("new\ny", "old\tx", int64(0), int64(0), false), row("x.bin", nil, nil, nil, true),
		row("b.dir/y", "a.dir/x", nil, nil, true), row("тест\t\r\n.txt", nil, int64(math.MaxInt64), int64(1), false)}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v %v, want %#v", got, err, want)
	}
	if value, err := call(t.Context(), ""); err != nil || !reflect.DeepEqual(value, []any{}) {
		t.Fatalf("empty: %#v %v", value, err)
	}
	check := func(ctx context.Context, raw string, code al.Code) {
		t.Helper()
		got, err := call(ctx, raw)
		if got != nil || !al.Is(err, code) || strings.Contains(err.Error(), "private-marker") {
			t.Fatalf("expected atomic %s, got %#v %v", code, got, err)
		}
	}
	for _, raw := range []string{
		"0\t0\tprivate-marker", "0\t\tmissing\x00", "-\t0\tpartial\x00", "1\t-\tpartial\x00",
		"01\t2\tx\x00", "+1\t2\tx\x00", "١\t2\tx\x00", "1\t2\t/absolute\x00",
		"0\t0\tparent/../t\x00", "0\t0\tdot/./t\x00", "0\t0\ttail/\x00", "0\t0\ta//b\x00",
		"0\t0\t\x00old\x00", "0\t0\t\x00\x00new\x00", "0\t0\t\x00old\x00old\x00",
		"0\t0\tunknown\xff\x00", "0\t0\tname\x01\x00", "0\t0\tx\x00x",
	} {
		check(t.Context(), "0\t0\tvalid\x00"+raw, al.Invalid)
	}
	check(t.Context(), "9223372036854775808\t1\tx\x00", al.Limit)
	check(t.Context(), "1\t9223372036854775808\tx\x00", al.Limit)
	check(t.Context(), "0\t1\t"+strings.Repeat("x", 4097)+"\x00", al.Limit)
	check(t.Context(), strings.Repeat("0\t0\tx\x00", 2049), al.Limit)
	check(t.Context(), strings.Repeat("0\t0\t"+strings.Repeat("<", 4096)+"\x00", 22), al.Limit)
	check(t.Context(), strings.Repeat("x", (256<<10)+1), al.Limit)
	if out, err := call(t.Context(), strings.Repeat("0\t0\tx\x00", 2048)); err != nil || len(out.([]any)) != 2048 {
		t.Fatalf("at row limit: %v", err)
	}
	if out, err := c.Invoke(t.Context(), name, al.Inputs{"data": "MA==\n"}, al.Limits{}); out != nil || !al.Is(err, al.Invalid) {
		t.Fatalf("noncanonical Base64: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	check(ctx, raw, al.Canceled)
}
