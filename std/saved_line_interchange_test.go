package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"strings"
	"testing"
)

func TestSavedLineInterchange(t *testing.T) {
	digest := strings.Repeat("a", 64)
	for _, tc := range []struct {
		profile int
		text    string
		rows    []any
		bad     string
		badRows []any
	}{
		{0, "\x1e{\"n\":9223372036854775807,\"n\":1}\n\x1e[\ntrue]\n", []any{al.Inputs{"json": "{\"n\":9223372036854775807,\"n\":1}"}, al.Inputs{"json": "[\ntrue]"}}, "\x1e{}\n\x1e[\n", []any{al.Inputs{"json": "NaN"}}},
		{1, digest + " *Ω filename\n" + digest + "  second\n", []any{al.Inputs{"sha256": digest, "binary": true, "filename": "Ω filename"}, al.Inputs{"sha256": digest, "binary": false, "filename": "second"}}, digest + "  bad\\name\n", []any{al.Inputs{"sha256": digest, "binary": "true", "filename": "x"}}},
		{2, "a=b=c Ω\nx=\n", []any{al.Inputs{"key": "a", "value": "b=c Ω"}, al.Inputs{"key": "x", "value": ""}}, "a=x\na=y\n", []any{al.Inputs{"key": "a", "value": " leading"}}},
	} {
		for _, parse := range []bool{true, false} {
			in, bad := al.Inputs{"records": tc.rows}, al.Inputs{"records": tc.badRows}
			var want any = tc.text
			if parse {
				in, bad = al.Inputs{"text": tc.text}, al.Inputs{"text": tc.bad}
				want = tc.rows
			}
			got, e := savedLineInterchange(t.Context(), in, tc.profile, parse)
			if e != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("profile %d parse %v got %#v %v want %#v", tc.profile, parse, got, e, want)
			}
			if v, e := savedLineInterchange(t.Context(), bad, tc.profile, parse); e == nil || v != nil {
				t.Fatalf("accepted invalid %#v", v)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if v, e := savedLineInterchange(ctx, in, tc.profile, parse); e == nil || v != nil {
				t.Fatal("cancel accepted")
			}
		}
	}
	for _, s := range []string{"{}\n", "\x1e{}", "\x1e\n", "\x1e1\n\x1e\n", strings.Repeat(" ", savedLineInterchangeCap+1)} {
		if v, e := savedLineInterchange(t.Context(), al.Inputs{"text": s}, 0, true); e == nil || v != nil {
			t.Fatal("bad framing accepted")
		}
	}
}
