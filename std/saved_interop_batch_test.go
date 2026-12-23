package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"strings"
	"testing"
)

func TestSavedInteropBatch(t *testing.T) {
	text := func(s string) al.Inputs { return al.Inputs{"text": s} }
	bin := func(b []byte) al.Inputs { return al.Inputs{"bytes_base64": base64.StdEncoding.EncodeToString(b)} }
	matrix := al.Inputs{"rows": int64(2), "columns": int64(3), "entries": []any{al.Inputs{"row": int64(1), "column": int64(3), "value": int64(-9223372036854775808)}, al.Inputs{"row": int64(1), "column": int64(3), "value": int64(9223372036854775807)}}}
	mt := "%%MatrixMarket matrix coordinate integer general\n2 3 2\n1 3 -9223372036854775808\n1 3 9223372036854775807\n"
	cat := al.Inputs{"endian": "big", "entries": []any{al.Inputs{"id": "a", "translation": "Ω"}}}
	mb := make([]byte, 44)
	for i, n := range []uint32{0x950412de, 0, 1, 28, 36, 0, 0, 1, 44, 2, 46} {
		binary.BigEndian.PutUint32(mb[i*4:], n)
	}
	mb = append(mb, 'a', 0, 0xce, 0xa9, 0)
	headers := []any{al.Inputs{"name": "WARC-Type", "value": "resource"}, al.Inputs{"name": "WARC-Record-ID", "value": "<urn:uuid:fixture>"}, al.Inputs{"name": "WARC-Date", "value": "2026-01-01T00:00:00Z"}, al.Inputs{"name": "Content-Length", "value": "4"}}
	body := []byte{0, 0xff, '\r', '\n'}
	wb := append([]byte("WARC/1.1\r\nWARC-Type: resource\r\nWARC-Record-ID: <urn:uuid:fixture>\r\nWARC-Date: 2026-01-01T00:00:00Z\r\nContent-Length: 4\r\n\r\n"), body...)
	wb = append(wb, []byte("\r\n\r\n")...)
	wr := []any{al.Inputs{"version": "WARC/1.1", "headers": headers, "body_base64": base64.StdEncoding.EncodeToString(body)}}
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  []al.Inputs
	}{
		{"mm read", savedMMDecode, text(mt), matrix, []al.Inputs{text(strings.Replace(mt, "2 3 2", "2 3 3", 1)), text(strings.Replace(mt, "1 3", "1 4", 1)), text(strings.Replace(mt, "integer general", "integer symmetric", 1))}},
		{"mm write", savedMMEncode, al.Inputs{"matrix": matrix}, mt, []al.Inputs{al.Inputs{"matrix": al.Inputs{"rows": int64(1), "columns": int64(1), "entries": []any{al.Inputs{"row": int64(2), "column": int64(1), "value": int64(0)}}}}}},
		{"mo read", savedMODecode, bin(mb), cat, []al.Inputs{bin(mb[:len(mb)-1]), bin(append(append([]byte{}, mb...), 0))}},
		{"mo write", savedMOEncode, al.Inputs{"catalog": cat}, base64.StdEncoding.EncodeToString(mb), []al.Inputs{al.Inputs{"catalog": al.Inputs{"endian": "big", "entries": []any{al.Inputs{"id": "x", "translation": "a\x00b"}}}}, al.Inputs{"catalog": al.Inputs{"endian": "little", "entries": []any{al.Inputs{"id": "x", "translation": "a"}, al.Inputs{"id": "x", "translation": "b"}}}}}},
		{"warc read", savedWARCDecode, bin(wb), wr, []al.Inputs{bin(wb[:len(wb)-1]), bin([]byte(strings.Replace(string(wb), "Content-Length: 4", "Content-Length: 3", 1))), bin([]byte(strings.Replace(string(wb), "Content-Length: 4", "Content-Length: 4\r\ncontent-length: 4", 1)))}},
		{"warc write", savedWARCEncode, al.Inputs{"records": wr}, base64.StdEncoding.EncodeToString(wb), []al.Inputs{al.Inputs{"records": []any{al.Inputs{"version": "WARC/1.1", "headers": headers, "body_base64": "AA=="}}}, al.Inputs{"records": []any{al.Inputs{"version": "WARC/1.1", "headers": []any{}, "body_base64": ""}}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v, e := tc.fn(t.Context(), tc.in)
			if e != nil || !reflect.DeepEqual(v, tc.want) {
				t.Fatalf("got %#v error %v want %#v", v, e, tc.want)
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
}
