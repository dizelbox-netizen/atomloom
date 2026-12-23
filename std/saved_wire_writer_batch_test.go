package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedWireWriterBatch(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString
	xdr := make([]byte, 12)
	binary.BigEndian.PutUint64(xdr[:8], ^uint64(0))
	binary.BigEndian.PutUint32(xdr[8:], 1)
	xdr = append(xdr, 'x', 0, 0, 0)
	xs := []any{al.Inputs{"field": "n", "kind": "uint64"}, al.Inputs{"field": "s", "kind": "string"}}
	avro := []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 1, 2, 255, 1}
	as := []any{al.Inputs{"field": "n", "kind": "long"}, al.Inputs{"field": "b", "kind": "bytes"}, al.Inputs{"field": "ok", "kind": "bool"}}
	resp := []byte("*3\r\n:-9223372036854775808\r\n$2\r\n\x00\xff\r\n$-1\r\n")
	serials := []any{al.Inputs{"serial": int64(1), "kind": "integer", "value": int64(-1)}, al.Inputs{"serial": int64(13), "kind": "text", "value": ""}, al.Inputs{"serial": int64(14), "kind": "blob", "value": "/w=="}, al.Inputs{"serial": int64(9), "kind": "integer", "value": int64(1)}}
	pg := append(append([]byte(nil), savedPGSig...), make([]byte, 8)...)
	pg = binary.BigEndian.AppendUint16(pg, 2)
	pg = binary.BigEndian.AppendUint32(pg, 2)
	pg = append(pg, 0, 255)
	pg = binary.BigEndian.AppendUint32(pg, 0xffffffff)
	pg = binary.BigEndian.AppendUint16(pg, 0xffff)
	rows := []any{[]any{"AP8=", nil}}
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  []al.Inputs
	}{
		{"xdr", savedXDREncode, al.Inputs{"schema": xs, "values": al.Inputs{"n": "18446744073709551615", "s": "x"}}, b64(xdr), []al.Inputs{{"schema": xs, "values": al.Inputs{"n": "18446744073709551616", "s": "x"}}}},
		{"avro", savedAvroEncode, al.Inputs{"schema": as, "values": al.Inputs{"n": int64(-1 << 63), "b": "/w==", "ok": true}}, b64(avro), []al.Inputs{{"schema": as, "values": al.Inputs{"n": "1", "b": "/w==", "ok": true}}}},
		{"resp", savedRESPEncode, al.Inputs{"document": al.Inputs{"value": al.Inputs{"array": []any{int64(-1 << 63), al.Inputs{"bulk": "AP8="}, al.Inputs{"bulk": nil}}}}}, b64(resp), []al.Inputs{{"document": al.Inputs{"value": al.Inputs{"simple_base64": "DQo="}}}, {"document": al.Inputs{"value": true}}}},
		{"sqlite", savedSQLiteEncode, al.Inputs{"fields": serials}, b64([]byte{5, 1, 13, 14, 9, 255, 255}), []al.Inputs{{"fields": []any{al.Inputs{"serial": int64(1), "kind": "integer", "value": int64(128)}}}, {"fields": []any{al.Inputs{"serial": int64(10), "kind": "integer", "value": int64(0)}}}}},
		{"pg-decode", savedPGCopyDecode, al.Inputs{"columns": int64(2), "data": b64(pg)}, al.Inputs{"columns": int64(2), "rows": rows}, []al.Inputs{{"columns": int64(1), "data": b64(pg)}, {"columns": int64(2), "data": b64(pg[:len(pg)-1])}}},
		{"pg-encode", savedPGCopyEncode, al.Inputs{"columns": int64(2), "rows": rows}, b64(pg), []al.Inputs{{"columns": int64(2), "rows": []any{[]any{"AA=="}}}, {"columns": int64(1), "rows": []any{[]any{"!"}}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, e := tc.fn(t.Context(), tc.in)
			if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v err %v want %#v", got, e, tc.want)
			}
			for _, bad := range tc.bad {
				if got, e := tc.fn(t.Context(), bad); e == nil || got != nil {
					t.Fatalf("bad accepted %#v", got)
				}
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if got, e := tc.fn(ctx, tc.in); e == nil || got != nil {
				t.Fatal("canceled accepted")
			}
		})
	}
}
