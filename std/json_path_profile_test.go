package std

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestJSONPathProfile(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	run := func(src string) (any, error) {
		return c.Invoke(t.Context(), "json.profile_paths@1.0.0", al.Inputs{"text": src}, al.Limits{})
	}
	src := `{"z":[null,{"":false,"*":9223372036854775807},{"*":"sentinel"},[],[false]],"":{},"*":0}`
	rec := func(i, p int64, e string, key any, n, o, a, nu, st, it, b int64) any {
		return al.Inputs{"index": i, "parent": p, "edge": e, "key": key, "occurrences": n, "kinds": al.Inputs{"object": o, "array": a, "null": nu, "string": st, "int64": it, "bool": b}}
	}
	want := []any{rec(1, 0, "root", nil, 1, 1, 0, 0, 0, 0, 0), rec(2, 1, "member", "", 1, 1, 0, 0, 0, 0, 0),
		rec(3, 1, "member", "*", 1, 0, 0, 0, 0, 1, 0), rec(4, 1, "member", "z", 1, 0, 1, 0, 0, 0, 0),
		rec(5, 4, "item", nil, 5, 2, 2, 1, 0, 0, 0), rec(6, 5, "member", "", 1, 0, 0, 0, 0, 0, 1),
		rec(7, 5, "member", "*", 2, 0, 0, 0, 1, 1, 0), rec(8, 5, "item", nil, 1, 0, 0, 0, 0, 0, 1)}
	if got, err := run(src); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("profile mismatch: %v / %v", got, err)
	}
	for _, src := range []string{`{"\ud83d\ude03":"\\ud800","é":"a\"b"}`, `null`, `[]`, `-9223372036854775808`} {
		if _, err := run(src); err != nil {
			t.Fatalf("valid profile refused: %v", err)
		}
	}
	for _, src := range []string{`{"a":0,"\u0061":1}`, `{"head":true,"tail":[1,{"x":1,"x":2}]}`, `{"x":1.0}`, `[1e2]`, `[9223372036854775808]`, `{"\ud800":0}`, `["\ud800x"]`, `["\udc00"]`, `["\ud800\u0123"]`, `true false`} {
		if got, err := run(src); got != nil || !al.Is(err, al.Invalid) {
			t.Fatalf("invalid accepted: %v / %v", got, err)
		}
	}
	var paths strings.Builder
	paths.WriteString("{")
	for i := 0; i < jsonProfilePathCap-1; i++ {
		fmt.Fprintf(&paths, "%q:0,", "key"+fmt.Sprint(i))
	}
	withComma := paths.String()
	if got, err := run(strings.TrimSuffix(withComma, ",") + "}"); err != nil || len(got.([]any)) != jsonProfilePathCap {
		t.Fatalf("at path cap: %v", err)
	}
	var wide strings.Builder
	wide.WriteString("{")
	for i := 0; i < 400; i++ {
		fmt.Fprintf(&wide, "\"%s%03d\":0,", strings.Repeat(`\u0000`, 253), i)
	}
	for _, src := range []string{
		withComma + `"over":0}`, `{"` + strings.Repeat("é", 129) + `":0}`,
		strings.Repeat("[", 48) + "0" + strings.Repeat("]", 48),
		"[" + strings.Repeat("0,", 32767) + "0]",
		strings.TrimSuffix(wide.String(), ",") + "}",
		strings.Repeat(" ", jsonIntakeMaxInput+1),
	} {
		if got, err := run(src); got != nil || !al.Is(err, al.Limit) {
			t.Fatalf("cap not enforced: %v / %v", got, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := profileJSONPaths(ctx, al.Inputs{"text": src}); got != nil || !al.Is(err, al.Canceled) {
		t.Fatalf("cancel: %v / %v", got, err)
	}
}
