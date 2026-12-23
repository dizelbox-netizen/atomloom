package std

import (
	"context"
	"encoding/base64"
	al "github.com/dizelbox-netizen/atomloom"
	"testing"
)

func TestSavedGeometryWriters(t *testing.T) {
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	z, o, h := rat("0", "1"), rat("1", "1"), rat("1", "2")
	mesh := al.Inputs{"vertices": []any{[]any{z, z, z}, []any{o, z, z}, []any{z, h, z}}, "faces": []any{[]any{int64(0), int64(1), int64(2)}}}
	badMesh := al.Inputs{"vertices": []any{[]any{rat("1", "3"), z, z}}, "faces": []any{}}
	obj := "v 0 0 0\nv 1 0 0\nv 0 0.5 0\nf 1 2 3\n"
	ply := "ply\nformat ascii 1.0\nelement vertex 3\nproperty double x\nproperty double y\nproperty double z\nelement face 1\nproperty list uchar int vertex_indices\nend_header\n0 0 0\n1 0 0\n0 0.5 0\n3 0 1 2\n"
	vtk := "# vtk DataFile Version 3.0\nAtomLoom saved mesh\nASCII\nDATASET POLYDATA\nPOINTS 3 double\n0 0 0\n1 0 0\n0 0.5 0\nPOLYGONS 1 4\n3 0 1 2\n"
	pfm := al.Inputs{"width": int64(1), "height": int64(2), "channels": int64(1), "endian": "little", "scale": h, "samples": []any{al.Inputs{"bits_hex": "3f800000", "numerator": "1", "denominator": "2"}, al.Inputs{"bits_hex": "40000000", "numerator": "1", "denominator": "1"}}}
	pfmb := append([]byte("Pf\n1 2\n-0.5\n"), 0, 0, 0, 0x40, 0, 0, 0x80, 0x3f)
	nmea := []any{al.Inputs{"ordinal": int64(0), "talker": "GP", "sentence": "TXT", "fields": []any{"fixture"}}}
	intel := al.Inputs{"segments": []any{al.Inputs{"address": int64(65535), "bytes": int64(2), "data_base64": "QUI="}}, "entry": nil}
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want string
		bad  []al.Inputs
	}{
		{"obj", savedOBJWrite, al.Inputs{"mesh": mesh}, obj, []al.Inputs{al.Inputs{"mesh": badMesh}}},
		{"ply", savedPLYWrite, al.Inputs{"mesh": mesh}, ply, []al.Inputs{al.Inputs{"mesh": badMesh}}},
		{"vtk", savedVTKWrite, al.Inputs{"mesh": mesh}, vtk, []al.Inputs{al.Inputs{"mesh": badMesh}}},
		{"pfm", savedPFMWrite, al.Inputs{"image": pfm}, base64.StdEncoding.EncodeToString(pfmb), []al.Inputs{al.Inputs{"image": al.Inputs{"width": int64(1), "height": int64(1), "channels": int64(1), "endian": "big", "scale": o, "samples": []any{al.Inputs{"bits_hex": "7f800000", "numerator": "0", "denominator": "1"}}}}}},
		{"nmea", savedNMEAWrite, al.Inputs{"records": nmea}, "$GPTXT,fixture*02\n", []al.Inputs{al.Inputs{"records": []any{al.Inputs{"ordinal": int64(0), "talker": "GP", "sentence": "TXT", "fields": []any{"x,y"}}}}}},
		{"intel", savedIntelWrite, al.Inputs{"document": intel}, ":01FFFF0041C0\n:020000040001F9\n:0100000042BD\n:00000001FF\n", []al.Inputs{al.Inputs{"document": al.Inputs{"segments": []any{al.Inputs{"address": int64(4294967295), "bytes": int64(2), "data_base64": "QUI="}}, "entry": nil}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v, e := tc.fn(t.Context(), tc.in)
			if e != nil || v != tc.want {
				t.Fatalf("got %q err %v wanted %q", v, e, tc.want)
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
