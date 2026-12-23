package std

import (
	"context"
	"encoding/base64"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"strings"
	"testing"
)

func TestSavedCompressionArmor(t *testing.T) {
	b64 := func(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
	raw := b64([]byte("A"))
	def := b64([]byte{1, 1, 0, 0xfe, 0xff, 'A'})
	lz := b64([]byte{0, 131, 4, 4}) // 9-bit LSB clear, A, EOI
	armor := "-----BEGIN PGP MESSAGE-----\n\nQQ==\n=/ob6\n-----END PGP MESSAGE-----\n"
	doc := al.Inputs{"label": "PGP MESSAGE", "headers": []any{}, "body_base64": "QQ=="}
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  []al.Inputs
	}{
		{"deflate read", savedDeflateRead, al.Inputs{"bytes_base64": def, "expected_size": int64(1)}, raw, []al.Inputs{al.Inputs{"bytes_base64": def, "expected_size": int64(0)}, al.Inputs{"bytes_base64": b64([]byte{1, 1, 0, 0xfe, 0xff, 'A', 0}), "expected_size": int64(1)}}},
		{"lzw read", savedLZWRead, al.Inputs{"bytes_base64": lz, "expected_size": int64(1), "bit_order": "lsb", "literal_width": int64(8)}, raw, []al.Inputs{al.Inputs{"bytes_base64": lz, "expected_size": int64(2), "bit_order": "lsb", "literal_width": int64(8)}}},
		{"lzw write", savedLZWWrite, al.Inputs{"bytes_base64": raw, "bit_order": "lsb", "literal_width": int64(8)}, lz, []al.Inputs{al.Inputs{"bytes_base64": raw, "bit_order": "lsb", "literal_width": int64(2)}}},
		{"armor read", savedPGPArmorRead, al.Inputs{"text": armor}, doc, []al.Inputs{al.Inputs{"text": strings.Replace(armor, "QQ==", "Qg==", 1)}, al.Inputs{"text": strings.ReplaceAll(armor, "PGP MESSAGE", "PGP PRIVATE KEY BLOCK")}}},
		{"armor write", savedPGPArmorWrite, al.Inputs{"document": doc}, armor, []al.Inputs{al.Inputs{"document": al.Inputs{"label": "PGP PRIVATE KEY BLOCK", "headers": []any{}, "body_base64": "QQ=="}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v, e := tc.fn(t.Context(), tc.in)
			if e != nil || !reflect.DeepEqual(v, tc.want) {
				t.Fatalf("got %#v err %v wanted %#v", v, e, tc.want)
			}
			for _, bad := range append(tc.bad, al.Inputs{}) {
				if v, e := tc.fn(t.Context(), bad); e == nil || v != nil {
					t.Fatal("invalid accepted")
				}
			}
			c, cancel := context.WithCancel(t.Context())
			cancel()
			if v, e := tc.fn(c, tc.in); e == nil || v != nil {
				t.Fatal("cancel accepted")
			}
		})
	}
	v, e := savedDeflateWrite(t.Context(), al.Inputs{"bytes_base64": raw, "level": int64(0)})
	if e != nil {
		t.Fatal(e)
	}
	decoded, e := savedDeflateRead(t.Context(), al.Inputs{"bytes_base64": v, "expected_size": int64(1)})
	if e != nil || decoded != raw {
		t.Fatal("deflate writer roundtrip")
	}
	if v, e := savedDeflateWrite(t.Context(), al.Inputs{"bytes_base64": raw, "level": int64(10)}); e == nil || v != nil {
		t.Fatal("invalid level accepted")
	}
	c, cancel := context.WithCancel(t.Context())
	cancel()
	if v, e := savedDeflateWrite(c, al.Inputs{"bytes_base64": raw, "level": int64(0)}); e == nil || v != nil {
		t.Fatal("cancel accepted")
	}
}
