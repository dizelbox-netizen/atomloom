package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	al "github.com/dizelbox-netizen/atomloom"
	"testing"
)

func TestSavedSampleWriters(t *testing.T) {
	b64 := func(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
	tensor := al.Inputs{"name": "x", "dtype": "I16", "shape": []any{int64(2)}, "values": []any{int64(-32768), int64(32767)}}
	header := []byte(`{"x":{"data_offsets":[0,4],"dtype":"I16","shape":[2]}}`)
	for len(header)%8 != 0 {
		header = append(header, ' ')
	}
	safe := binary.LittleEndian.AppendUint64(nil, uint64(len(header)))
	safe = append(safe, header...)
	safe = append(safe, 0, 128, 255, 127)
	mat := al.Inputs{"name": "x", "kind": "int16", "endian": "big", "rows": int64(1), "columns": int64(2), "values": []any{int64(-32768), int64(32767)}}
	mb := []byte{}
	for _, v := range []uint32{1030, 1, 2, 0, 2} {
		mb = binary.BigEndian.AppendUint32(mb, v)
	}
	mb = append(mb, 'x', 0, 128, 0, 127, 255)
	net := al.Inputs{"width": int64(2), "height": int64(1), "channels": int64(1), "max_sample": int64(65535), "samples": []any{int64(35), int64(65535)}}
	pbm := al.Inputs{"width": int64(3), "height": int64(2), "bits": []any{int64(1), int64(0), int64(1), int64(0), int64(1), int64(0)}}
	au := al.Inputs{"rate_hz": int64(8000), "channels": int64(2), "frames": []any{[]any{int64(-32768), int64(32767)}}}
	ab := []byte(".snd")
	for _, v := range []uint32{24, 4, 3, 8000, 2} {
		ab = binary.BigEndian.AppendUint32(ab, v)
	}
	ab = append(ab, 128, 0, 127, 255)
	z := al.Inputs{"bits_hex": "00000000", "numerator": "0", "denominator": "1"}
	one := al.Inputs{"bits_hex": "3f800000", "numerator": "1", "denominator": "1"}
	normal := []any{z, z, one}
	vertices := []any{[]any{z, z, z}, []any{one, z, z}, []any{z, one, z}}
	mesh := al.Inputs{"triangles": []any{al.Inputs{"ordinal": int64(0), "attribute": int64(7), "normal": normal, "vertices": vertices}}}
	stl := make([]byte, 80)
	stl = binary.LittleEndian.AppendUint32(stl, 1)
	for _, v := range []uint32{0, 0, 0x3f800000, 0, 0, 0, 0x3f800000, 0, 0, 0, 0x3f800000, 0} {
		stl = binary.LittleEndian.AppendUint32(stl, v)
	}
	stl = binary.LittleEndian.AppendUint16(stl, 7)
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want string
		bad  []al.Inputs
	}{
		{"safe", savedSafeTensorWrite, al.Inputs{"tensor": tensor}, b64(safe), []al.Inputs{al.Inputs{"tensor": al.Inputs{"name": "x", "dtype": "U8", "shape": []any{int64(1)}, "values": []any{int64(-1)}}}}},
		{"mat", savedMAT4Write, al.Inputs{"matrix": mat}, b64(mb), []al.Inputs{al.Inputs{"matrix": al.Inputs{"name": "x", "kind": "int16", "endian": "big", "rows": int64(1), "columns": int64(1), "values": []any{int64(32768)}}}}},
		{"net", savedNetpbmWrite, al.Inputs{"image": net}, b64(append([]byte("P5\n2 1\n65535\n"), 0, 35, 255, 255)), []al.Inputs{al.Inputs{"image": al.Inputs{"width": int64(1), "height": int64(1), "channels": int64(1), "max_sample": int64(10), "samples": []any{int64(11)}}}}},
		{"pbm", savedPBMWrite, al.Inputs{"image": pbm}, b64(append([]byte("P4\n3 2\n"), 0xa0, 0x40)), []al.Inputs{al.Inputs{"image": al.Inputs{"width": int64(1), "height": int64(1), "bits": []any{int64(2)}}}}},
		{"au", savedAUWrite, al.Inputs{"audio": au}, b64(ab), []al.Inputs{al.Inputs{"audio": al.Inputs{"rate_hz": int64(8000), "channels": int64(2), "frames": []any{[]any{int64(1)}}}}}},
		{"stl", savedSTLWrite, al.Inputs{"mesh": mesh}, b64(stl), []al.Inputs{al.Inputs{"mesh": al.Inputs{"triangles": []any{al.Inputs{"ordinal": int64(0), "attribute": int64(7), "normal": []any{al.Inputs{"bits_hex": "7f800000", "numerator": "0", "denominator": "1"}, z, z}, "vertices": vertices}}}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v, e := tc.fn(t.Context(), tc.in)
			if e != nil || v != tc.want {
				t.Fatalf("got %q error %v wanted %q", v, e, tc.want)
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
