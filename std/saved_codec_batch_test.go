package std

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"strings"
	"testing"
)

func codecData(b []byte) al.Inputs { return al.Inputs{"data": base64.StdEncoding.EncodeToString(b)} }
func codecSafe(h string, p []byte) []byte {
	b := make([]byte, 8)
	binary.LittleEndian.PutUint64(b, uint64(len(h)))
	return append(append(b, h...), p...)
}
func TestSavedCodecBatch(t *testing.T) {
	rgba := []byte{0, 0, 0, 255, 0, 0, 0, 255, 1, 0, 0, 255}
	qoi := []byte("qoif\x00\x00\x00\x03\x00\x00\x00\x01\x04\x00")
	qoi = append(qoi, 0xc1, 0x7a, 0, 0, 0, 0, 0, 0, 0, 1)
	h := "{'descr': '>i2', 'fortran_order': False, 'shape': (2,), }"
	h += strings.Repeat(" ", (16-(10+len(h)+1)%16)%16) + "\n"
	npy := []byte("\x93NUMPY\x01\x00\x00\x00")
	binary.LittleEndian.PutUint16(npy[8:], uint16(len(h)))
	npy = append(append(npy, h...), 0x80, 0, 0x7f, 0xff)
	cbor := []byte{0xa1, 0x61, 'a', 0x82, 0x3b, 0x7f, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x41, 0xff}
	tga := make([]byte, 18)
	tga[2] = 10
	tga[12] = 2
	tga[14] = 1
	tga[16] = 24
	tga[17] = 0x30
	tga = append(tga, 0, 3, 2, 1, 0x80, 6, 5, 4) // right-origin
	safe := codecSafe("{\"a\":{\"dtype\":\"I16\",\"shape\":[2],\"data_offsets\":[0,4]}}", []byte{1, 2, 3, 4})
	safeWant := al.Inputs{"header_bytes": int64(len(safe) - 12), "payload_bytes": int64(4), "tensors": []any{al.Inputs{"name": "a", "dtype": "I16", "shape": []any{int64(2)}, "offset": int64(0), "bytes": int64(4)}}}
	stl := make([]byte, 134)
	binary.LittleEndian.PutUint32(stl[80:84], 1)
	binary.LittleEndian.PutUint32(stl[84:88], 0x3f000000)
	binary.LittleEndian.PutUint32(stl[88:92], 0x80000000)
	zero := al.Inputs{"bits_hex": "00000000", "numerator": "0", "denominator": "1"}
	point := []any{zero, zero, zero}
	stlWant := al.Inputs{"triangles": []any{al.Inputs{"ordinal": int64(0), "normal": []any{al.Inputs{"bits_hex": "3f000000", "numerator": "1", "denominator": "2"}, al.Inputs{"bits_hex": "80000000", "numerator": "0", "denominator": "1"}, zero}, "vertices": []any{point, point, point}, "attribute": int64(0)}}}
	badSTL := bytes.Clone(stl)
	binary.LittleEndian.PutUint32(badSTL[84:88], 0x7f800000)
	cases := []struct {
		name string
		f    func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  []al.Inputs
	}{
		{"qoi", savedQOIEncode, al.Inputs{"width": int64(3), "height": int64(1), "rgba_base64": base64.StdEncoding.EncodeToString(rgba)}, base64.StdEncoding.EncodeToString(qoi), []al.Inputs{{"width": int64(1), "height": int64(1), "rgba_base64": "AA=="}, {"width": int64(65537), "height": int64(1), "rgba_base64": ""}}},
		{"npy", savedNPYEncode, al.Inputs{"descr": ">i2", "shape": []any{int64(2)}, "values": []any{int64(-32768), int64(32767)}}, base64.StdEncoding.EncodeToString(npy), []al.Inputs{{"descr": "|u1", "shape": []any{int64(1)}, "values": []any{int64(256)}}, {"descr": "<i2", "shape": []any{int64(2)}, "values": []any{int64(0)}}}},
		{"cbor", savedCBOREncode, al.Inputs{"document": al.Inputs{"value": al.Inputs{"map": []any{al.Inputs{"key": "a", "value": []any{int64(-1 << 63), al.Inputs{"bytes_base64": "/w=="}}}}}}}, base64.StdEncoding.EncodeToString(cbor), []al.Inputs{{"document": al.Inputs{"value": al.Inputs{"unknown": true}}}, {"document": al.Inputs{"value": al.Inputs{"map": []any{al.Inputs{"key": "a", "value": nil}, al.Inputs{"key": "a", "value": true}}}}}}},
		{"tga", savedTGADecode, codecData(tga), al.Inputs{"width": int64(2), "height": int64(1), "rgba_base64": base64.StdEncoding.EncodeToString([]byte{4, 5, 6, 255, 1, 2, 3, 255})}, []al.Inputs{codecData(tga[:len(tga)-1]), codecData(append(bytes.Clone(tga), 0))}},
		{"safetensor", savedSafeTensorManifest, codecData(safe), safeWant, []al.Inputs{codecData(safe[:len(safe)-1]), codecData(codecSafe("{\"a\":{\"dtype\":\"I16\",\"shape\":[2],\"data_offsets\":[0,4]},\"b\":{\"dtype\":\"I16\",\"shape\":[2],\"data_offsets\":[0,4]}}", []byte{1, 2, 3, 4}))}},
		{"stl", savedSTLTriangles, codecData(stl), stlWant, []al.Inputs{codecData(badSTL), codecData(stl[:len(stl)-1])}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, e := tc.f(t.Context(), tc.in)
			if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v err %v want %#v", got, e, tc.want)
			}
			for _, bad := range tc.bad {
				if got, e := tc.f(t.Context(), bad); e == nil || got != nil {
					t.Fatalf("bad accepted %#v", got)
				}
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if got, e := tc.f(ctx, tc.in); e == nil || got != nil {
				t.Fatal("canceled accepted")
			}
		})
	}
}
