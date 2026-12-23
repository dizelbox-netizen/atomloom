package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedRDFFontBatch(t *testing.T) {
	text := func(s string) al.Inputs { return al.Inputs{"text": s} }
	bin := func(b []byte) al.Inputs { return al.Inputs{"bytes_base64": base64.StdEncoding.EncodeToString(b)} }
	nt := []any{al.Inputs{"subject": al.Inputs{"kind": "blank", "value": "x"}, "predicate": al.Inputs{"kind": "iri", "value": "urn:p"}, "object": al.Inputs{"kind": "literal", "value": "Ω\n", "language": "el"}}}
	nts := "_:x <urn:p> \"Ω\\n\"@el .\n"
	m3u := []any{al.Inputs{"duration_seconds": int64(-1), "location": "literal:item", "title": "A,B"}}
	ms := "#EXTM3U\n#EXTINF:-1,A,B\nliteral:item\n"
	font := al.Inputs{"flavor": int64(65536), "major": int64(2), "minor": int64(1), "tables": []any{al.Inputs{"tag": "test", "data_base64": "QQ=="}}}
	b := make([]byte, 68)
	copy(b, "wOFF")
	u := binary.BigEndian.PutUint32
	h := binary.BigEndian.PutUint16
	u(b[4:8], 65536)
	u(b[8:12], 68)
	h(b[12:14], 1)
	u(b[16:20], 32)
	h(b[20:22], 2)
	h(b[22:24], 1)
	copy(b[44:48], "test")
	u(b[48:52], 64)
	u(b[52:56], 1)
	u(b[56:60], 1)
	u(b[60:64], 0x41000000)
	b[64] = 'A'
	badFont := append([]byte{}, b...)
	badFont[64] = 'B'
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  []al.Inputs
	}{
		{"nt read", savedNTRead, text(nts), nt, []al.Inputs{text("<urn:s> _:p \"x\" ."), text("<urn:s> <urn:p> \"\\ud800\" ."), text("<urn:s> <urn:p> \"x\"@en^^<urn:d> .")}},
		{"nt write", savedNTWrite, al.Inputs{"records": nt}, nts, []al.Inputs{al.Inputs{"records": []any{al.Inputs{"subject": al.Inputs{"kind": "literal", "value": "x"}, "predicate": al.Inputs{"kind": "iri", "value": "urn:p"}, "object": al.Inputs{"kind": "iri", "value": "urn:o"}}}}}},
		{"m3u read", savedM3URead, text(ms), m3u, []al.Inputs{text("#EXTM3U\n#EXT-X-VERSION:3\n"), text("#EXTM3U\n#EXTINF:1,x\n"), text("#EXTM3U\n#EXTINF:-2,x\nitem\n")}},
		{"m3u write", savedM3UWrite, al.Inputs{"records": m3u}, ms, []al.Inputs{al.Inputs{"records": []any{al.Inputs{"duration_seconds": int64(1), "title": "x", "location": "#EXT-X-ENDLIST"}}}}},
		{"woff read", savedWOFFRead, bin(b), font, []al.Inputs{bin(badFont), bin(b[:67])}},
		{"woff write", savedWOFFWrite, al.Inputs{"font": font}, base64.StdEncoding.EncodeToString(b), []al.Inputs{al.Inputs{"font": al.Inputs{"flavor": int64(65536), "major": int64(1), "minor": int64(0), "tables": []any{al.Inputs{"tag": "head", "data_base64": "QQ=="}}}}}},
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
}
