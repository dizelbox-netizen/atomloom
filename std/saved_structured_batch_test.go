package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedStructuredBatch(t *testing.T) {
	text := func(s string) al.Inputs { return al.Inputs{"text": s} }
	bin := func(b []byte) al.Inputs { return al.Inputs{"bytes_base64": base64.StdEncoding.EncodeToString(b)} }
	// Independent fixed one-object binary plist string x, one-byte offsets/reference.
	b := []byte("bplist00")
	b = append(b, 0x51, 'x', 8, 0, 0, 0, 0, 0, 0, 1, 1)
	b = binary.BigEndian.AppendUint64(b, 1)
	b = binary.BigEndian.AppendUint64(b, 0)
	b = binary.BigEndian.AppendUint64(b, 10)
	node := al.Inputs{"kind": "string", "value": "x"}
	// Writer uses fixed four-byte object offsets/references.
	enc := []byte("bplist00")
	enc = append(enc, 0x51, 'x', 0, 0, 0, 8, 0, 0, 0, 0, 0, 0, 4, 4)
	enc = binary.BigEndian.AppendUint64(enc, 1)
	enc = binary.BigEndian.AppendUint64(enc, 0)
	enc = binary.BigEndian.AppendUint64(enc, 10)
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  []al.Inputs
	}{
		{"plist read", savedBPDecode, bin(b), node, []al.Inputs{bin(b[:len(b)-1]), bin(append([]byte("x"), b...))}},
		{"plist write", savedBPEncode, al.Inputs{"value": node}, base64.StdEncoding.EncodeToString(enc), []al.Inputs{al.Inputs{"value": al.Inputs{"kind": "int", "value": "1"}}, al.Inputs{"value": al.Inputs{"kind": "dict", "value": []any{al.Inputs{"key": "k", "value": node}, al.Inputs{"key": "k", "value": node}}}}}},
		{"bibtex", savedBibTeX, text("@Book{demo,Title={A {Nested} Title},author=\"A and B\",}"), []any{al.Inputs{"type": "book", "key": "demo", "fields": []any{al.Inputs{"name": "title", "value": "A {Nested} Title"}, al.Inputs{"name": "author", "value": "A and B"}}}}, []al.Inputs{text("@string{x=\"y\"}"), text("@book{a,title={x},title={y}}"), text("@book{a,title={x} # {y}}")}},
		{"dxf", savedDXF, text("  0\nSECTION\n2\nHEADER\n0\nENDSEC\n0\nEOF\n"), []any{al.Inputs{"code": int64(0), "value": "SECTION"}, al.Inputs{"code": int64(2), "value": "HEADER"}, al.Inputs{"code": int64(0), "value": "ENDSEC"}, al.Inputs{"code": int64(0), "value": "EOF"}}, []al.Inputs{text("0\nSECTION\n0\nEOF\n"), text("0\nEOF\n1\nx\n"), text("0\n")}},
		{"s2p", savedS2P, text("# MHz S RI R 50\n1 0 0 1 -1\n2 -2 3 -3\n"), al.Inputs{"unit": "MHZ", "parameter": "S", "format": "RI", "reference_ohms": "50", "rows": []any{al.Inputs{"frequency": "1", "s11": []any{"0", "0"}, "s21": []any{"1", "-1"}, "s12": []any{"2", "-2"}, "s22": []any{"3", "-3"}}}}, []al.Inputs{text("# MHz S RI R 50\n1 0 0 1\n"), text("# MHz Y RI R 50\n1 0 0 1 0 1 0 0 0\n")}},
		{"sdp", savedSDP, text("v=0\no=fixture\ns=test\nt=0 0\nm=audio 0 RTP/AVP 0\na=inactive\n"), al.Inputs{"session": []any{al.Inputs{"field": "v", "value": "0"}, al.Inputs{"field": "o", "value": "fixture"}, al.Inputs{"field": "s", "value": "test"}, al.Inputs{"field": "t", "value": "0 0"}}, "media": []any{al.Inputs{"description": "audio 0 RTP/AVP 0", "fields": []any{al.Inputs{"field": "a", "value": "inactive"}}}}}, []al.Inputs{text("v=0\ns=test\nt=0 0\n"), text("v=0\no=x\ns=x\nt=0 0\nm=audio 0 RTP/AVP 0\nv=0\n")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, e := tc.fn(t.Context(), tc.in)
			if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v err %v wanted %#v", got, e, tc.want)
			}
			for _, bad := range append(tc.bad, al.Inputs{}) {
				if got, e := tc.fn(t.Context(), bad); e == nil || got != nil {
					t.Fatalf("invalid accepted %#v", got)
				}
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if got, e := tc.fn(ctx, tc.in); e == nil || got != nil {
				t.Fatal("cancel accepted")
			}
		})
	}
	// Exercise multiple nested nodes, signed extremes, Unicode surrogate pair and opaque bytes.
	tree := al.Inputs{"kind": "dict", "value": []any{al.Inputs{"key": "a", "value": al.Inputs{"kind": "array", "value": []any{al.Inputs{"kind": "int", "value": int64(-9223372036854775808)}, al.Inputs{"kind": "string", "value": "🌍"}, al.Inputs{"kind": "data", "value": "AP8="}, al.Inputs{"kind": "bool", "value": true}, al.Inputs{"kind": "null", "value": nil}}}}}}
	v, e := savedBPEncode(t.Context(), al.Inputs{"value": tree})
	if e != nil {
		t.Fatal(e)
	}
	got, e := savedBPDecode(t.Context(), al.Inputs{"bytes_base64": v})
	if e != nil || !reflect.DeepEqual(got, tree) {
		t.Fatalf("roundtrip %#v %v", got, e)
	}
}
