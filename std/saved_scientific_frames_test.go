package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"strings"
	"testing"
)

func TestSavedScientificFrames(t *testing.T) {
	b64 := func(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
	bin := func(b []byte) al.Inputs { return al.Inputs{"bytes_base64": b64(b)} }
	fits := []byte{}
	for _, p := range [][2]string{{"SIMPLE", "T"}, {"BITPIX", "16"}, {"NAXIS", "1"}, {"NAXIS1", "2"}} {
		s := fmt.Sprintf("%-8s= %20s", p[0], p[1])
		fits = append(fits, s+strings.Repeat(" ", 80-len(s))...)
	}
	fits = append(fits, "END"+strings.Repeat(" ", 77)...)
	fits = append(fits, strings.Repeat(" ", 2880-len(fits))...)
	fits = append(fits, 0x80, 0, 0x7f, 0xff)
	fits = append(fits, make([]byte, 2880-4)...)
	image := al.Inputs{"bitpix": int64(16), "shape": []any{int64(2)}, "values": []any{int64(-32768), int64(32767)}}
	nc := []byte("CDF\x01")
	put := func(v uint32) { nc = binary.BigEndian.AppendUint32(nc, v) }
	for _, v := range []uint32{0, 10, 1, 1} {
		put(v)
	}
	nc = append(nc, 'x', 0, 0, 0)
	for _, v := range []uint32{2, 0, 0, 11, 1, 1} {
		put(v)
	}
	nc = append(nc, 'v', 0, 0, 0)
	for _, v := range []uint32{1, 0, 0, 0, 3, 4} {
		put(v)
	}
	put(uint32(len(nc) + 4))
	nc = append(nc, 0x80, 0, 0x7f, 0xff)
	variable := al.Inputs{"name": "v", "dimensions": []any{al.Inputs{"name": "x", "length": int64(2)}}, "kind": "int16", "values": []any{int64(-32768), int64(32767)}}
	sun := []byte{}
	for _, v := range []uint32{0x59a66a95, 1, 1, 24, 4, 1, 0, 0} {
		sun = binary.BigEndian.AppendUint32(sun, v)
	}
	sun = append(sun, 3, 2, 1, 0)
	rgb := al.Inputs{"width": int64(1), "height": int64(1), "order": "bgr", "rgb_base64": "AQID"}
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  []al.Inputs
	}{
		{"fits read", savedFITSRead, bin(fits), image, []al.Inputs{bin(fits[:len(fits)-1]), bin(append(append([]byte{}, fits...), 0))}},
		{"fits write", savedFITSWrite, al.Inputs{"image": image}, b64(fits), []al.Inputs{al.Inputs{"image": al.Inputs{"bitpix": int64(8), "shape": []any{int64(1)}, "values": []any{int64(-1)}}}}},
		{"nc read", savedNCRead, bin(nc), variable, []al.Inputs{bin(nc[:len(nc)-1]), bin(append(append([]byte{}, nc...), 0))}},
		{"nc write", savedNCWrite, al.Inputs{"variable": variable}, b64(nc), []al.Inputs{al.Inputs{"variable": al.Inputs{"name": "v", "dimensions": []any{al.Inputs{"name": "x", "length": int64(0)}}, "kind": "int16", "values": []any{int64(1)}}}}},
		{"sun read", savedSunRasterRead, bin(sun), rgb, []al.Inputs{bin(sun[:len(sun)-1]), bin(append(append([]byte{}, sun...), 0))}},
		{"sun write", savedSunRasterWrite, al.Inputs{"image": rgb}, b64(sun), []al.Inputs{al.Inputs{"image": al.Inputs{"width": int64(1), "height": int64(1), "order": "bgr", "rgb_base64": "QQ=="}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v, e := tc.fn(t.Context(), tc.in)
			if e != nil || !reflect.DeepEqual(v, tc.want) {
				t.Fatalf("got %#v err %v wanted %#v", v, e, tc.want)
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
