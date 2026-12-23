package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestSavedRasterAudio(t *testing.T) {
	b64 := func(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
	bin := func(b []byte) al.Inputs { return al.Inputs{"bytes_base64": b64(b)} }
	pc := make([]byte, 128)
	pc[0], pc[1], pc[2], pc[3], pc[65] = 10, 5, 1, 8, 3
	binary.LittleEndian.PutUint16(pc[66:68], 2)
	binary.LittleEndian.PutUint16(pc[68:70], 1)
	pc = append(pc, 0xc1, 0xc0, 0, 2, 0, 3, 0)
	pi := al.Inputs{"width": int64(1), "height": int64(1), "rgb_base64": b64([]byte{192, 2, 3})}
	ti := al.Inputs{"width": int64(1), "height": int64(1), "channels": int64(1), "endian": "big", "samples_base64": "QQ=="}
	tb := []byte("MM")
	tb = binary.BigEndian.AppendUint16(tb, 42)
	tb = binary.BigEndian.AppendUint32(tb, 8)
	tb = binary.BigEndian.AppendUint16(tb, 10)
	for _, r := range [][4]uint32{{256, 4, 1, 1}, {257, 4, 1, 1}, {258, 3, 1, 8}, {259, 3, 1, 1}, {262, 3, 1, 1}, {273, 4, 1, 134}, {277, 3, 1, 1}, {278, 4, 1, 1}, {279, 4, 1, 1}, {284, 3, 1, 1}} {
		tb = binary.BigEndian.AppendUint16(tb, uint16(r[0]))
		tb = binary.BigEndian.AppendUint16(tb, uint16(r[1]))
		tb = binary.BigEndian.AppendUint32(tb, r[2])
		if r[1] == 3 {
			tb = binary.BigEndian.AppendUint16(tb, uint16(r[3]))
			tb = binary.BigEndian.AppendUint16(tb, 0)
		} else {
			tb = binary.BigEndian.AppendUint32(tb, r[3])
		}
	}
	tb = binary.BigEndian.AppendUint32(tb, 0)
	tb = append(tb, 'A')
	au := al.Inputs{"endian": "little", "channels": int64(2), "frames": int64(1), "sample_rate": int64(44100), "samples": []any{int64(-32768), int64(32767)}}
	cb := []byte("caff")
	cb = binary.BigEndian.AppendUint16(cb, 1)
	cb = binary.BigEndian.AppendUint16(cb, 0)
	cb = append(cb, "desc"...)
	cb = binary.BigEndian.AppendUint64(cb, 32)
	cb = binary.BigEndian.AppendUint64(cb, math.Float64bits(44100))
	cb = append(cb, "lpcm"...)
	for _, v := range []uint32{2, 4, 1, 2, 16} {
		cb = binary.BigEndian.AppendUint32(cb, v)
	}
	cb = append(cb, "data"...)
	cb = binary.BigEndian.AppendUint64(cb, 8)
	cb = binary.BigEndian.AppendUint32(cb, 0)
	cb = append(cb, 0, 128, 255, 127)
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  []al.Inputs
	}{
		{"pcx read", savedPCXRead, bin(pc), pi, []al.Inputs{bin(pc[:len(pc)-1]), bin(append(append([]byte{}, pc...), 0))}},
		{"pcx write", savedPCXWrite, al.Inputs{"image": pi}, b64(pc), []al.Inputs{al.Inputs{"image": al.Inputs{"width": int64(1), "height": int64(1), "rgb_base64": "QQ=="}}}},
		{"tiff read", savedTIFFRead, bin(tb), ti, []al.Inputs{bin(tb[:len(tb)-1]), bin(append(append([]byte{}, tb...), 1))}},
		{"tiff write", savedTIFFWrite, al.Inputs{"image": ti}, b64(tb), []al.Inputs{al.Inputs{"image": al.Inputs{"width": int64(1), "height": int64(1), "channels": int64(3), "endian": "big", "samples_base64": "QQ=="}}}},
		{"caf read", savedCAFRead, bin(cb), au, []al.Inputs{bin(cb[:len(cb)-1]), bin(append(append([]byte{}, cb...), 0))}},
		{"caf write", savedCAFWrite, al.Inputs{"audio": au}, b64(cb), []al.Inputs{al.Inputs{"audio": al.Inputs{"endian": "little", "channels": int64(1), "frames": int64(1), "sample_rate": int64(44100), "samples": []any{int64(32768)}}}}},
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
