package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedRecordBatch(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString
	data := func(b []byte) al.Inputs { return al.Inputs{"data": b64(b)} }
	bson := []byte{0, 0, 0, 0, 0x10, 'a', 0, 0xff, 0xff, 0xff, 0xff, 0x12, 'b', 0, 0, 0, 0, 0, 0, 0, 0, 0x80, 5, 'c', 0, 1, 0, 0, 0, 0, 255, 0}
	binary.LittleEndian.PutUint32(bson[:4], uint32(len(bson)))
	doc := al.Inputs{"document": []any{al.Inputs{"key": "a", "value": al.Inputs{"int32": int64(-1)}}, al.Inputs{"key": "b", "value": al.Inputs{"int64": int64(-1 << 63)}}, al.Inputs{"key": "c", "value": al.Inputs{"bytes_base64": "/w=="}}}}
	xdr := make([]byte, 12)
	binary.BigEndian.PutUint64(xdr[:8], ^uint64(0))
	binary.BigEndian.PutUint32(xdr[8:], 1)
	xdr = append(xdr, 'x', 0, 0, 0)
	xs := []any{al.Inputs{"field": "n", "kind": "uint64"}, al.Inputs{"field": "s", "kind": "string"}}
	avro := []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 1, 2, 255, 1}
	as := []any{al.Inputs{"field": "n", "kind": "long"}, al.Inputs{"field": "b", "kind": "bytes"}, al.Inputs{"field": "ok", "kind": "bool"}}
	sqlite := []byte{5, 1, 13, 14, 9, 255, 0xff}
	resp := []byte("*3\r\n:-9223372036854775808\r\n$2\r\n\x00\xff\r\n$-1\r\n")
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  []al.Inputs
	}{
		{"bson-decode", savedBSONDecode, data(bson), doc, []al.Inputs{data(bson[:len(bson)-1]), data(append(append([]byte(nil), bson...), 0))}},
		{"bson-encode", savedBSONEncode, al.Inputs{"document": doc}, b64(bson), []al.Inputs{{"document": al.Inputs{"document": []any{al.Inputs{"key": "x", "value": int64(1)}}}}, {"document": al.Inputs{"document": []any{al.Inputs{"key": "x", "value": nil}, al.Inputs{"key": "x", "value": true}}}}}},
		{"xdr", savedXDRRecord, al.Inputs{"data": b64(xdr), "schema": xs}, al.Inputs{"n": "18446744073709551615", "s": "x"}, []al.Inputs{{"data": b64(append(append([]byte(nil), xdr[:len(xdr)-1]...), 1)), "schema": xs}}},
		{"avro", savedAvroRecord, al.Inputs{"data": b64(avro), "schema": as}, al.Inputs{"n": int64(-1 << 63), "b": "/w==", "ok": true}, []al.Inputs{{"data": b64(avro[:len(avro)-1]), "schema": as}, {"data": b64([]byte{0x80, 0, 0, 1}), "schema": as}}},
		{"sqlite", savedSQLiteRecord, data(sqlite), al.Inputs{"fields": []any{al.Inputs{"serial": int64(1), "kind": "integer", "value": int64(-1)}, al.Inputs{"serial": int64(13), "kind": "text", "value": ""}, al.Inputs{"serial": int64(14), "kind": "blob", "value": "/w=="}, al.Inputs{"serial": int64(9), "kind": "integer", "value": int64(1)}}}, []al.Inputs{data(sqlite[:len(sqlite)-1]), data([]byte{2, 10}), data([]byte{0x80, 2, 8})}},
		{"resp", savedRESP2, data(resp), al.Inputs{"value": al.Inputs{"array": []any{int64(-1 << 63), al.Inputs{"bulk": "AP8="}, al.Inputs{"bulk": nil}}}}, []al.Inputs{data(resp[:len(resp)-1]), data([]byte("$-2\r\n")), data([]byte(":01\r\n"))}},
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
