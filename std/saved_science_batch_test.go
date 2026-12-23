package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedScienceBatch(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString
	wire := []byte{8, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 1, 0x12, 2, 0, 255}
	zero := al.Inputs{"bits_hex": "8000000000000000", "numerator": "0", "denominator": "1"}
	half := al.Inputs{"bits_hex": "3fe0000000000000", "numerator": "1", "denominator": "2"}
	wkb := []byte{1, 1, 0, 0, 0}
	wkb = binary.LittleEndian.AppendUint64(wkb, 0x8000000000000000)
	wkb = binary.LittleEndian.AppendUint64(wkb, 0x3fe0000000000000)
	nrrd := append([]byte("NRRD0005\ntype: int16\ndimension: 1\nsizes: 2\nencoding: raw\nendian: big\n\n"), 0x80, 0, 0x7f, 0xff)
	ff := []byte("farbfeld\x00\x00\x00\x01\x00\x00\x00\x01\x00\x00\x00\x01\x80\x00\xff\xff")
	r := func(s string) al.Inputs { return al.Inputs{"numerator": s, "denominator": "1"} }
	z, one := r("0"), r("1")
	geometry := al.Inputs{"vertices": []any{[]any{z, z, z}, []any{one, z, z}, []any{z, one, z}}, "faces": []any{[]any{int64(0), int64(1), int64(2)}}}
	vtk := "# vtk DataFile Version 3.0\nfixture\nASCII\nDATASET POLYDATA\nPOINTS 3 float\n0 0 0 1 0 0 0 1 0\nPOLYGONS 1 4\n3 0 1 2\n"
	cases := []struct {
		name string
		f    func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  []al.Inputs
	}{
		{"protobuf", savedProtoEncode, al.Inputs{"fields": []any{al.Inputs{"field": int64(1), "kind": "varint", "value": "18446744073709551615"}, al.Inputs{"field": int64(2), "kind": "bytes", "value": "AP8="}}}, b64(wire), []al.Inputs{{"fields": []any{al.Inputs{"field": int64(0), "kind": "varint", "value": "1"}}}, {"fields": []any{al.Inputs{"field": int64(1), "kind": "fixed32", "value": "4294967296"}}}}},
		{"wkb", savedWKBEncode, al.Inputs{"geometry": al.Inputs{"type": "Point", "coordinates": []any{zero, half}}}, b64(wkb), []al.Inputs{{"geometry": al.Inputs{"type": "Point", "coordinates": []any{zero, al.Inputs{"bits_hex": "3fe0000000000000", "numerator": "2", "denominator": "1"}}}}}},
		{"nrrd", savedNRRDEncode, al.Inputs{"kind": "int16", "shape": []any{int64(2)}, "values": []any{int64(-32768), int64(32767)}, "endian": "big"}, b64(nrrd), []al.Inputs{{"kind": "uint8", "shape": []any{int64(1)}, "values": []any{int64(-1)}, "endian": "none"}}},
		{"xpm", savedXPM2, al.Inputs{"text": "! XPM2\n2 1 2 1\na c #123456\n  c None\na \n"}, al.Inputs{"width": int64(2), "height": int64(1), "rgba_base64": b64([]byte{0x12, 0x34, 0x56, 255, 0, 0, 0, 0})}, []al.Inputs{{"text": "! XPM2\n1 1 1 1\na c #000000\nb"}, {"text": "! XPM2\n1 1 1 1\na c red\na"}}},
		{"farbfeld", savedFarbfeld, al.Inputs{"data": b64(ff)}, al.Inputs{"width": int64(1), "height": int64(1), "rgba16": []any{int64(0), int64(1), int64(32768), int64(65535)}}, []al.Inputs{{"data": b64(ff[:len(ff)-1])}}},
		{"vtk", savedVTKMesh, al.Inputs{"text": vtk}, geometry, []al.Inputs{{"text": vtk + "POINT_DATA 3\n"}, {"text": vtk[:len(vtk)-2] + "3"}}},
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
