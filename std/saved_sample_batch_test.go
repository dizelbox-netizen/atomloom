package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedSampleBatch(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString
	header := "{\"x\":{\"dtype\":\"I16\",\"shape\":[2],\"data_offsets\":[0,4]}}"
	safe := make([]byte, 8)
	binary.LittleEndian.PutUint64(safe, uint64(len(header)))
	safe = append(append(safe, header...), 0, 0x80, 0xff, 0x7f)
	mat := make([]byte, 22)
	be := binary.BigEndian
	be.PutUint32(mat[:4], 1030)
	be.PutUint32(mat[4:8], 2)
	be.PutUint32(mat[8:12], 1)
	be.PutUint32(mat[16:20], 2)
	mat[20] = 'x'
	mat = append(mat, 0x80, 0, 0x7f, 0xff)
	idx := []byte{0, 0, 11, 1, 0, 0, 0, 2, 0x80, 0, 0x7f, 0xff}
	ff := []byte("farbfeld\x00\x00\x00\x01\x00\x00\x00\x01\x00\x00\x00\x01\x80\x00\xff\xff")
	pnm := append([]byte("P6\n# saved\n1 1\n65535\n"), 0, 0, 0x80, 0, 0xff, 0xff)
	cases := []struct {
		name string
		f    func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  []al.Inputs
	}{
		{"safe", savedSafeTensorValues, al.Inputs{"data": b64(safe), "name": "x"}, al.Inputs{"name": "x", "dtype": "I16", "shape": []any{int64(2)}, "values": []any{int64(-32768), int64(32767)}}, []al.Inputs{{"data": b64(safe), "name": "y"}, {"data": b64(safe[:len(safe)-1]), "name": "x"}}},
		{"mat", savedMAT4, al.Inputs{"data": b64(mat)}, al.Inputs{"name": "x", "kind": "int16", "endian": "big", "rows": int64(2), "columns": int64(1), "values": []any{int64(-32768), int64(32767)}}, []al.Inputs{{"data": b64(mat[:len(mat)-1])}}},
		{"idx", savedIDXEncode, al.Inputs{"kind": "int16", "shape": []any{int64(2)}, "values": []any{int64(-32768), int64(32767)}}, b64(idx), []al.Inputs{{"kind": "uint8", "shape": []any{int64(1)}, "values": []any{int64(-1)}}}},
		{"ff", savedFarbfeldEncode, al.Inputs{"width": int64(1), "height": int64(1), "rgba16": []any{int64(0), int64(1), int64(32768), int64(65535)}}, b64(ff), []al.Inputs{{"width": int64(1), "height": int64(1), "rgba16": []any{int64(0), int64(1), int64(2), int64(65536)}}}},
		{"xpm", savedXPM2Encode, al.Inputs{"width": int64(2), "height": int64(1), "rgba_base64": b64([]byte{1, 2, 3, 255, 0, 0, 0, 0})}, "! XPM2\n2 1 2 2\nAA c #010203\nAB c None\nAAAB\n", []al.Inputs{{"width": int64(1), "height": int64(1), "rgba_base64": b64([]byte{1, 0, 0, 0})}}},
		{"pnm", savedNetpbmSamples, al.Inputs{"data": b64(pnm)}, al.Inputs{"width": int64(1), "height": int64(1), "channels": int64(3), "max_sample": int64(65535), "samples": []any{int64(0), int64(32768), int64(65535)}}, []al.Inputs{{"data": b64(pnm[:len(pnm)-1])}, {"data": b64(append([]byte("P5\n1 1\n1\n"), 2))}}},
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
