package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedPacketIcon(t *testing.T) {
	b64 := func(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
	bin := func(b []byte) al.Inputs { return al.Inputs{"bytes_base64": b64(b)} }
	og := []byte("OggS")
	og = append(og, 0, 6)
	og = binary.LittleEndian.AppendUint64(og, 0)
	og = binary.LittleEndian.AppendUint32(og, 1)
	og = binary.LittleEndian.AppendUint32(og, 0)
	og = binary.LittleEndian.AppendUint32(og, 0x60154534)
	og = append(og, 1, 1, 'A')
	stream := al.Inputs{"serial": int64(1), "packets": []any{al.Inputs{"data_base64": "QQ==", "granule_position": "0"}}}
	pc := make([]byte, 24)
	binary.BigEndian.PutUint32(pc[:4], 0xa1b23c4d)
	binary.BigEndian.PutUint16(pc[4:6], 2)
	binary.BigEndian.PutUint16(pc[6:8], 4)
	binary.BigEndian.PutUint32(pc[16:20], 64)
	binary.BigEndian.PutUint32(pc[20:24], 1)
	for _, v := range []uint32{0xffffffff, 999999999, 2, 3} {
		pc = binary.BigEndian.AppendUint32(pc, v)
	}
	pc = append(pc, 0, 255)
	capture := al.Inputs{"endian": "big", "resolution": "nanoseconds", "snaplen": int64(64), "link_type": int64(1), "packets": []any{al.Inputs{"seconds": int64(0xffffffff), "fraction": int64(999999999), "original_length": int64(3), "data_base64": "AP8="}}}
	ico := make([]byte, 62)
	u := binary.LittleEndian.PutUint16
	U := binary.LittleEndian.PutUint32
	u(ico[2:4], 1)
	u(ico[4:6], 1)
	ico[6], ico[7] = 1, 1
	u(ico[10:12], 1)
	u(ico[12:14], 32)
	U(ico[14:18], 48)
	U(ico[18:22], 22)
	U(ico[22:26], 40)
	U(ico[26:30], 1)
	U(ico[30:34], 2)
	u(ico[34:36], 1)
	u(ico[36:38], 32)
	U(ico[42:46], 4)
	ico = append(ico, 3, 2, 1, 255, 0x80, 0, 0, 0)
	image := al.Inputs{"width": int64(1), "height": int64(1), "rgba_base64": "AQID/w==", "and_mask_base64": "gAAAAA=="}
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  []al.Inputs
	}{
		{"ogg read", savedOggPacketRead, bin(og), stream, []al.Inputs{bin(og[:len(og)-1]), bin(append(append([]byte{}, og...), 0))}},
		{"ogg write", savedOggPacketWrite, al.Inputs{"stream": stream}, b64(og), []al.Inputs{al.Inputs{"stream": al.Inputs{"serial": int64(1), "packets": []any{al.Inputs{"data_base64": "QQ==", "granule_position": "18446744073709551615"}}}}}},
		{"pcap read", savedPCAPDataRead, bin(pc), capture, []al.Inputs{bin(pc[:len(pc)-1]), bin(append(append([]byte{}, pc...), 0))}},
		{"pcap write", savedPCAPDataWrite, al.Inputs{"capture": capture}, b64(pc), []al.Inputs{al.Inputs{"capture": al.Inputs{"endian": "big", "resolution": "nanoseconds", "snaplen": int64(1), "link_type": int64(1), "packets": capture["packets"]}}}},
		{"ico read", savedICO32Read, bin(ico), image, []al.Inputs{bin(ico[:len(ico)-1]), bin(append(append([]byte{}, ico...), 0))}},
		{"ico write", savedICO32Write, al.Inputs{"image": image}, b64(ico), []al.Inputs{al.Inputs{"image": al.Inputs{"width": int64(1), "height": int64(1), "rgba_base64": "AQID/w==", "and_mask_base64": "QQAAAA=="}}}},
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
