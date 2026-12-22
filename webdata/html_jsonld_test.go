package webdata

import (
	"context"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestJSONLDBlocksExactAndOffline(t *testing.T) {
	r := new(al.Registry)
	if err := Register(r); err != nil {
		t.Fatal(err)
	}
	invoke := func(html string) (any, error) {
		return (al.Compiler{Atoms: r.Snapshot()}).Invoke(context.Background(), "html.jsonld_blocks@1.0.0", al.Inputs{"html": html}, al.Limits{})
	}
	const open = `<script type="application/ld+json">`
	const end = "</script>"
	const one = `{"@context":"https://example.invalid/context", "value":9223372036854775807, "latitude":58.725705}`
	const two = `[{"x":1e-20}]`
	html := `<script>alert("ignore")</script><script type="application/ld+json" src="https://example.invalid/file">ignored</script><template>` + open + "bad" + end + "</template>" + open + " " + one + " " + end + open + two + end
	got, err := invoke(html)
	want := []any{al.Inputs{"index": int64(0), "json": one}, al.Inputs{"index": int64(1), "json": two}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, err)
	}
	for _, tc := range []struct {
		html string
		code al.Code
	}{
		{open + "42" + end, al.Invalid}, {open + "{bad}" + end, al.Invalid},
		{strings.Repeat(open+"{}"+end, 25), al.Limit},
		{open + `{"x":"` + strings.Repeat("x", 65000) + `"}` + end + open + `{"y":"` + strings.Repeat("y", 70000) + `"}` + end, al.Limit},
	} {
		out, e := invoke(tc.html)
		if out != nil || !al.Is(e, tc.code) {
			t.Fatal(out, e)
		}
	}
}
