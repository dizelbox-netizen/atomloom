package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedMeshBatch(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString
	bmp := make([]byte, 62)
	le := binary.LittleEndian
	copy(bmp, "BM")
	le.PutUint32(bmp[2:6], 62)
	le.PutUint32(bmp[10:14], 54)
	le.PutUint32(bmp[14:18], 40)
	le.PutUint32(bmp[18:22], 1)
	le.PutUint32(bmp[22:26], 2)
	le.PutUint16(bmp[26:28], 1)
	le.PutUint16(bmp[28:30], 24)
	le.PutUint32(bmp[34:38], 8)
	copy(bmp[54:], []byte{6, 5, 4, 0, 3, 2, 1, 0})
	tga := make([]byte, 18)
	tga[2] = 10
	tga[12] = 3
	tga[14] = 1
	tga[16] = 32
	tga[17] = 0x28
	tga = append(tga, 0x81, 3, 2, 1, 4, 0, 7, 6, 5, 8)
	q := func(a, b string) al.Inputs { return al.Inputs{"numerator": a, "denominator": b} }
	z := q("0", "1")
	one := q("1", "1")
	half := q("1", "2")
	geom := al.Inputs{"vertices": []any{[]any{z, z, z}, []any{one, z, z}, []any{z, half, z}}, "faces": []any{[]any{int64(0), int64(1), int64(2)}}}
	ply := "ply\nformat ascii 1.0\nelement vertex 3\nproperty float x\nproperty float y\nproperty float z\nelement face 1\nproperty list uchar int vertex_indices\nend_header\n0 0 0\n1 0 0\n0 5e-1 0\n3 0 1 2\n"
	cases := []struct {
		name string
		f    func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  []al.Inputs
	}{
		{"bmp", savedBMPEncode, al.Inputs{"width": int64(1), "height": int64(2), "rgb_base64": b64([]byte{1, 2, 3, 4, 5, 6})}, b64(bmp), []al.Inputs{{"width": int64(1), "height": int64(2), "rgb_base64": "AQID"}, {"width": int64(65537), "height": int64(1), "rgb_base64": ""}}},
		{"tga", savedTGAEncode, al.Inputs{"width": int64(3), "height": int64(1), "rgba_base64": b64([]byte{1, 2, 3, 4, 1, 2, 3, 4, 5, 6, 7, 8})}, b64(tga), []al.Inputs{{"width": int64(3), "height": int64(1), "rgba_base64": "AQIDBA=="}}},
		{"bencode", savedBencodeEncode, al.Inputs{"document": al.Inputs{"value": al.Inputs{"dictionary": []any{al.Inputs{"key_base64": "Yg==", "value": int64(-1)}, al.Inputs{"key_base64": "YQ==", "value": al.Inputs{"bytes_base64": "/w=="}}}}}}, b64([]byte("d1:a1:\xff1:bi-1ee")), []al.Inputs{{"document": al.Inputs{"value": nil}}, {"document": al.Inputs{"value": al.Inputs{"dictionary": []any{al.Inputs{"key_base64": "", "value": int64(1)}, al.Inputs{"key_base64": "", "value": int64(2)}}}}}}},
		{"msgpack", savedMessagePackEncode, al.Inputs{"document": al.Inputs{"value": []any{int64(-33), int64(256), al.Inputs{"bytes_base64": "/w=="}, true, nil}}}, b64([]byte{0x95, 0xd0, 0xdf, 0xcd, 1, 0, 0xc4, 1, 255, 0xc3, 0xc0}), []al.Inputs{{"document": al.Inputs{"value": al.Inputs{"bad": true}}}, {"document": al.Inputs{"value": al.Inputs{"map": []any{al.Inputs{"key": "a", "value": nil}, al.Inputs{"key": "a", "value": true}}}}}}},
		{"obj", savedOBJMesh, al.Inputs{"text": "# fixture\nv 0 0 0\nv 1 0 0\nv 0 .5 0\nf -3 -2 -1\n"}, geom, []al.Inputs{{"text": "mtllib forbidden\n"}, {"text": "v 0 0 0\nf 1 2 1"}, {"text": "v 1e100 0 0"}}},
		{"ply", savedPLYMesh, al.Inputs{"text": ply}, geom, []al.Inputs{{"text": ply + "extra"}, {"text": "ply\nformat binary_little_endian 1.0\n"}}},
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
