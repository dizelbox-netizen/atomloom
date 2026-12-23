package std

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func interchangeData(b []byte) al.Inputs {
	return al.Inputs{"data": base64.StdEncoding.EncodeToString(b)}
}
func TestSavedInterchangeBatch(t *testing.T) {
	proto := []byte{0x08, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 1, 0x12, 2, 0, 255}
	wkb := make([]byte, 21)
	wkb[0] = 1
	binary.LittleEndian.PutUint32(wkb[1:5], 1)
	binary.LittleEndian.PutUint64(wkb[5:13], math.Float64bits(-0.5))
	binary.LittleEndian.PutUint64(wkb[13:21], 0x8000000000000000)
	badWKB := bytes.Clone(wkb)
	binary.LittleEndian.PutUint64(badWKB[5:13], 0x7ff0000000000000)
	nrrd := append([]byte("NRRD0005\ntype: int16\ndimension: 2\nsizes: 1 2\nencoding: raw\nendian: big\n\n"), 0x80, 0, 0x7f, 0xff)
	cases := []struct {
		name string
		f    func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  []al.Inputs
	}{
		{"protobuf", savedProtoWire, interchangeData(proto), []any{al.Inputs{"ordinal": int64(0), "offset": int64(0), "field": int64(1), "kind": "varint", "value": "18446744073709551615"}, al.Inputs{"ordinal": int64(1), "offset": int64(11), "field": int64(2), "kind": "bytes", "value": "AP8="}}, []al.Inputs{interchangeData([]byte{8, 0x80, 0}), interchangeData([]byte{0x0b}), interchangeData(proto[:len(proto)-1])}},
		{"wkb", savedWKBGeometry, interchangeData(wkb), al.Inputs{"type": "Point", "coordinates": []any{al.Inputs{"bits_hex": "bfe0000000000000", "numerator": "-1", "denominator": "2"}, al.Inputs{"bits_hex": "8000000000000000", "numerator": "0", "denominator": "1"}}}, []al.Inputs{interchangeData(badWKB), interchangeData(wkb[:20])}},
		{"rtf", savedRTFPlain, al.Inputs{"text": "{\\rtf1\\ansi {\\b Hello}\\par \\u-10179?\\u-8576? \\'41\\{x\\}}"}, "Hello\n🚀 A{x}", []al.Inputs{{"text": "{\\rtf1\\ansi {\\object x}}"}, {"text": "{\\rtf1\\ansi \\u-10179?}"}, {"text": "{\\rtf1\\ansi x}extra"}}},
		{"nrrd", savedNRRDTensor, interchangeData(nrrd), al.Inputs{"kind": "int16", "shape": []any{int64(1), int64(2)}, "values": []any{int64(-32768), int64(32767)}}, []al.Inputs{interchangeData(nrrd[:len(nrrd)-1]), interchangeData([]byte("NRRD0005\ntype: uint8\ndimension: 1\nsizes: 1\nencoding: raw\ndata file: x\n\nx"))}},
		{"qp", savedQPEncode, interchangeData([]byte("a\x00\xff \r\n=")), "a=00=FF=20=0D=0A=3D", []al.Inputs{{"data": "AA==\n"}, {"data": "!"}}},
		{"uu", savedUUEncode, interchangeData([]byte("abc")), "begin 600 data\n#86)C\n`\nend\n", []al.Inputs{{"data": "AA="}, {"data": "!"}}},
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
