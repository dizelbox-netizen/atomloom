package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"strings"
	"testing"
)

func TestSavedEncodingWriters(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	run := func(ctx context.Context, name string, in al.Inputs) (any, error) {
		return c.Invoke(ctx, "encoding."+name+"@1.0.0", in, al.Limits{Steps: 2, Bytes: 2 << 20})
	}
	text := func(s string) al.Inputs { return al.Inputs{"text": s} }
	data := func(s string) al.Inputs { return al.Inputs{"data": s} }
	for _, x := range []struct {
		name      string
		good, bad al.Inputs
		want      string
	}{
		{"utf32_encode", al.Inputs{"text": "A😀", "endian": "little"}, al.Inputs{"text": "A", "endian": "native"}, "//4AAEEAAAAA9gEA"},
		{"windows1251_encode", text("Ёж\x00"), text("Ё😀"), "qOYA"},
		{"ascii85_encode_bytes", data("AAAAAP8="), data("AAAAAP9="), "<~zrr~>"},
		{"hex_encode_bytes", data("AP89Cg=="), data("AP89Cg=\n="), "00ff3d0a"},
		{"hex_decode_bytes", text("00ff3d0a"), text("00ff3d0A"), "AP89Cg=="},
	} {
		t.Run(x.name, func(t *testing.T) {
			if got, e := run(t.Context(), x.name, x.good); e != nil || got != x.want {
				t.Fatalf("got %v want %s err=%v", got, x.want, e)
			}
			if got, e := run(t.Context(), x.name, x.bad); got != nil || !al.Is(e, al.Invalid) {
				t.Fatalf("invalid produced %v %v", got, e)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if got, e := run(ctx, x.name, x.good); got != nil || !al.Is(e, al.Canceled) {
				t.Fatalf("canceled produced %v %v", got, e)
			}
		})
	}
	if got, e := run(t.Context(), "utf32_encode", al.Inputs{"text": "", "endian": "big"}); e != nil || got != "AAD+/w==" {
		t.Fatalf("empty BOM: %v %v", got, e)
	}
	if got, e := run(t.Context(), "utf32_encode", al.Inputs{"text": strings.Repeat("A", 16384), "endian": "little"}); got != nil || !al.Is(e, al.Limit) {
		t.Fatalf("utf32 cap %v %v", got, e)
	}
	if got, e := run(t.Context(), "hex_decode_bytes", text(strings.Repeat("a", 2*savedWriterBytes+2))); got != nil || !al.Is(e, al.Limit) {
		t.Fatalf("hex cap %v %v", got, e)
	}
}
