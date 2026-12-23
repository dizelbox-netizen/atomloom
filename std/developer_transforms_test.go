package std

import (
	"context"
	"encoding/base64"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestDeveloperTransformsGoldens(t *testing.T) {
	i := func(n int64) int64 { return n }
	field := func(off, w int64, s bool) al.Inputs { return al.Inputs{"offset": off, "width": w, "signed": s} }
	// Hand-built wire: 0, 300 (AC 02), and unsigned max (nine FF + 01).
	b := []byte{0, 0xac, 2, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 1}
	c := al.Compiler{Atoms: Registry().Snapshot()}
	for _, tc := range []struct {
		name                 string
		input, invalid, over al.Inputs
		want                 string
	}{
		{"version.order_saved_semver", al.Inputs{"versions": []any{"1.0.0+build", "1.0.0-alpha.10", "1.0.0-alpha.2", "1.0.0", "999999999999999999999999.0.0", "1.0.0-9"}},
			al.Inputs{"versions": []any{"1.0.0", "1.0.0-01"}}, al.Inputs{"versions": make([]any, 513)},
			`[{"ordinal":5,"precedence_group":0},{"ordinal":2,"precedence_group":1},{"ordinal":1,"precedence_group":2},{"ordinal":0,"precedence_group":3},{"ordinal":3,"precedence_group":3},{"ordinal":4,"precedence_group":4}]`},
		{"units.parse_byte_quantity", al.Inputs{"text": "1.125 KiB"}, al.Inputs{"text": "0.1 B"}, al.Inputs{"text": "8 EiB"}, `1152`},
		{"text.utf16_offsets_to_utf8", al.Inputs{"text": "a😀я", "offsets": []any{i(4), i(0), i(3), i(1), i(3)}},
			al.Inputs{"text": "a😀", "offsets": []any{i(1), i(2)}}, al.Inputs{"text": "x", "offsets": make([]any, 513)},
			`[{"utf16":4,"utf8":7},{"utf16":0,"utf8":0},{"utf16":3,"utf8":5},{"utf16":1,"utf8":1},{"utf16":3,"utf8":5}]`},
		{"text.line_byte_spans", al.Inputs{"text": "а\r\n\rZ\n"}, nil, al.Inputs{"text": strings.Repeat("\n", 512)},
			`[{"start":0,"end":2,"terminator_bytes":2},{"start":4,"end":4,"terminator_bytes":1},{"start":5,"end":6,"terminator_bytes":1},{"start":7,"end":7,"terminator_bytes":0}]`},
		{"binary.decode_uvarint_stream", al.Inputs{"data": base64.StdEncoding.EncodeToString(b)}, al.Inputs{"data": "AIAA"}, al.Inputs{"data": base64.StdEncoding.EncodeToString(make([]byte, 513))},
			`[{"start":0,"bytes":1,"value_decimal":"0"},{"start":1,"bytes":2,"value_decimal":"300"},{"start":3,"bytes":10,"value_decimal":"18446744073709551615"}]`},
		{"binary.extract_bit_fields_u64", al.Inputs{"value": "9223372036854775815", "fields": []any{field(0, 3, true), field(63, 1, false), field(0, 64, true), field(0, 64, false)}},
			al.Inputs{"value": "7", "fields": []any{field(0, 3, true), field(63, 2, false)}}, al.Inputs{"value": "7", "fields": func() []any {
				r := make([]any, 65)
				for j := range r {
					r[j] = field(0, 1, false)
				}
				return r
			}()},
			`[{"ordinal":0,"value_decimal":"-1"},{"ordinal":1,"value_decimal":"1"},{"ordinal":2,"value_decimal":"-9223372036854775801"},{"ordinal":3,"value_decimal":"9223372036854775815"}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			call := func(ctx context.Context, in al.Inputs) (any, error) {
				return c.Invoke(ctx, tc.name+"@1.0.0", in, al.Limits{Steps: 2, Bytes: 2 << 20})
			}
			want, e := al.Decode([]byte(tc.want))
			if e != nil {
				t.Fatal(e)
			}
			got, e := call(t.Context(), tc.input)
			if e != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("got %#v, want %#v, err %v", got, want, e)
			}
			if tc.invalid != nil {
				if got, e := call(t.Context(), tc.invalid); got != nil || !al.Is(e, al.Invalid) {
					t.Fatalf("invalid accepted: %v %v", got, e)
				}
			}
			if got, e := call(t.Context(), tc.over); got != nil || !al.Is(e, al.Limit) {
				t.Fatalf("over cap accepted: %v %v", got, e)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if got, e := call(ctx, tc.input); got != nil || !al.Is(e, al.Canceled) {
				t.Fatalf("canceled yielded: %v %v", got, e)
			}
		})
	}
}

func TestDeveloperTransformsNarrowEdges(t *testing.T) {
	ctx := t.Context()
	for _, s := range []string{"1 KB", "01 B", "-1 B", "1.0000000001 KiB", "1.1 KiB"} {
		if v, e := parseByteQuantity(ctx, al.Inputs{"text": s}); v != nil || !al.Is(e, al.Invalid) {
			t.Fatalf("accepted %q: %v %v", s, v, e)
		}
	}
	if v, e := parseByteQuantity(ctx, al.Inputs{"text": "9223372036854775807 B"}); e != nil || v != int64(9223372036854775807) {
		t.Fatal("max signed bytes refused")
	}
	for _, b := range [][]byte{{0x80}, {0x81, 0}, {0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 2}} {
		if v, e := decodeUvarintStream(ctx, al.Inputs{"data": base64.StdEncoding.EncodeToString(b)}); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal("accepted malformed varint stream")
		}
	}
}
