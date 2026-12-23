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

func binaryInput(b []byte) al.Inputs { return al.Inputs{"data": base64.StdEncoding.EncodeToString(b)} }
func binaryNPY(desc, shape string, raw []byte) []byte {
	h := "{'descr': '" + desc + "', 'fortran_order': False, 'shape': (" + shape + "), }"
	h += strings.Repeat(" ", (16-(10+len(h)+1)%16)%16) + "\n"
	out := []byte("\x93NUMPY\x01\x00\x00\x00")
	binary.LittleEndian.PutUint16(out[8:], uint16(len(h)))
	return append(append(out, []byte(h)...), raw...)
}
func binaryQOI() []byte {
	b := []byte("qoif\x00\x00\x00\x05\x00\x00\x00\x01\x04\x00")
	// RGBA, DIFF(+1,0,-1), LUMA(g+1,dR=0,dB=1), one run, INDEX first color.
	b = append(b, 0xff, 1, 2, 3, 255, 0x79, 0xa1, 0x89, 0xc0, byte((3+10+21+255*11)%64))
	return append(b, 0, 0, 0, 0, 0, 0, 0, 1)
}
func binaryBMP() []byte {
	b := make([]byte, 62)
	le := binary.LittleEndian
	copy(b, "BM")
	le.PutUint32(b[2:6], 62)
	le.PutUint32(b[10:14], 54)
	le.PutUint32(b[14:18], 40)
	le.PutUint32(b[18:22], 1)
	le.PutUint32(b[22:26], 2)
	le.PutUint16(b[26:28], 1)
	le.PutUint16(b[28:30], 24)
	le.PutUint32(b[34:38], 8)
	copy(b[54:], []byte{3, 2, 1, 99, 6, 5, 4, 88})
	return b
}
func TestSavedBinaryBatch(t *testing.T) {
	npy := binaryNPY(">i2", "2,", []byte{0x80, 0, 0x7f, 0xff})
	qoi := binaryQOI()
	bmp := binaryBMP()
	bencode := []byte("d1:ai-9223372036854775808e1:bl1:\xffi0eee")
	msg := []byte{0x82, 0xa1, 'a', 0xd3, 0x80, 0, 0, 0, 0, 0, 0, 0, 0xa1, 'b', 0x92, 0xc4, 1, 255, 0xc3}
	cbor := []byte{0xa2, 0x61, 'a', 0x3b, 0x7f, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x61, 'b', 0x82, 0x41, 255, 0xf5}
	blob := al.Inputs{"bytes_base64": "/w=="}
	mapWant := al.Inputs{"value": al.Inputs{"map": []any{al.Inputs{"key": "a", "value": int64(-1 << 63)}, al.Inputs{"key": "b", "value": []any{blob, true}}}}}
	qoiWant := base64.StdEncoding.EncodeToString([]byte{1, 2, 3, 255, 2, 2, 2, 255, 3, 3, 4, 255, 3, 3, 4, 255, 1, 2, 3, 255})
	cases := []struct {
		name string
		f    func(context.Context, al.Inputs) (any, error)
		raw  []byte
		want any
		bad  [][]byte
	}{
		{"npy", savedNPYTensor, npy, al.Inputs{"descr": ">i2", "shape": []any{int64(2)}, "values": []any{int64(-32768), int64(32767)}}, [][]byte{npy[:len(npy)-1], binaryNPY("<u8", "1,", bytes.Repeat([]byte{255}, 8)), binaryNPY("|u1", "0,", nil)}},
		{"qoi", savedQOI, qoi, al.Inputs{"width": int64(5), "height": int64(1), "channels": int64(4), "colorspace": int64(0), "rgba_base64": qoiWant}, [][]byte{qoi[:len(qoi)-1], append(bytes.Clone(qoi), 0)}},
		{"bmp", savedBMP, bmp, al.Inputs{"width": int64(1), "height": int64(2), "rgb_base64": base64.StdEncoding.EncodeToString([]byte{4, 5, 6, 1, 2, 3})}, [][]byte{bmp[:61], append(bytes.Clone(bmp), 0)}},
		{"bencode", savedBencode, bencode, al.Inputs{"value": al.Inputs{"dictionary": []any{al.Inputs{"key_base64": "YQ==", "value": int64(-1 << 63)}, al.Inputs{"key_base64": "Yg==", "value": []any{blob, int64(0)}}}}}, [][]byte{[]byte("i-0e"), []byte("d1:bi0e1:ai1ee"), []byte("d1:ai0e1:ai1ee"), []byte("01:a")}},
		{"msgpack", savedMessagePack, msg, mapWant, [][]byte{{0x82, 0xa1, 'a', 0xc0, 0xa1, 'a', 0xc0}, {0xcf, 255, 255, 255, 255, 255, 255, 255, 255}, {0xa1, 255}, {0xcb, 0, 0, 0, 0, 0, 0, 0, 0}}},
		{"cbor", savedCBOR, cbor, mapWant, [][]byte{{0xa2, 0x61, 'a', 0xf6, 0x61, 'a', 0xf6}, {0x18, 1}, {0x9f, 0xff}, {0x61, 255}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, e := tc.f(t.Context(), binaryInput(tc.raw))
			if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v err %v want %#v", got, e, tc.want)
			}
			for _, bad := range tc.bad {
				if got, e := tc.f(t.Context(), binaryInput(bad)); e == nil || got != nil {
					t.Fatalf("bad accepted %#v", got)
				}
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if got, e := tc.f(ctx, binaryInput(tc.raw)); e == nil || got != nil {
				t.Fatal("canceled accepted")
			}
		})
	}
}
