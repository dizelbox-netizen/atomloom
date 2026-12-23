package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedContainerWriters(t *testing.T) {
	b64 := func(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
	bin := func(b []byte) al.Inputs { return al.Inputs{"bytes_base64": b64(b)} }
	bm := []byte{0, 0, 0, 9, 'f', 'r', 'e', 'e', 'A', 0, 0, 0, 1, 'm', 'd', 'a', 't', 0, 0, 0, 0, 0, 0, 0, 17, 'B', 0, 0, 0, 0, 'f', 'r', 'e', 'e'}
	br := []any{al.Inputs{"type": "free", "size_mode": "32", "data_base64": "QQ=="}, al.Inputs{"type": "mdat", "size_mode": "64", "data_base64": "Qg=="}, al.Inputs{"type": "free", "size_mode": "rest", "data_base64": ""}}
	eb := []byte{0x81, 0x81, 'A', 0x42, 0x86, 0x40, 0x02, 0, 255}
	er := []any{al.Inputs{"id_hex": "81", "size_bytes": int64(1), "data_base64": "QQ=="}, al.Inputs{"id_hex": "4286", "size_bytes": int64(2), "data_base64": "AP8="}}
	// Independent big-endian SHB, IDB, EPB with one opaque byte and maximum raw tick.
	pc := []byte{}
	for _, v := range []uint32{0x0a0d0d0a, 28, 0x1a2b3c4d, 0x00010000, 0xffffffff, 0xffffffff, 28, 1, 20, 0x00010000, 64, 20, 6, 36, 0, 0xffffffff, 0xffffffff, 1, 2, 0x41000000, 36} {
		pc = binary.BigEndian.AppendUint32(pc, v)
	}
	capture := al.Inputs{"endian": "big", "interfaces": []any{al.Inputs{"link_type": int64(1), "snap_length": int64(64)}}, "packets": []any{al.Inputs{"interface": int64(0), "timestamp_ticks": "18446744073709551615", "original_length": int64(2), "data_base64": "QQ=="}}}
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  []al.Inputs
	}{
		{"bmff read", savedBMFFRead, bin(bm), br, []al.Inputs{bin(bm[:len(bm)-1]), bin([]byte{0, 0, 0, 7, 'f', 'r', 'e', 'e'})}},
		{"bmff write", savedBMFFWrite, al.Inputs{"records": br}, b64(bm), []al.Inputs{al.Inputs{"records": []any{br[2], br[0]}}}},
		{"ebml read", savedEBMLRead, bin(eb), er, []al.Inputs{bin([]byte{0x81, 0xff}), bin(eb[:len(eb)-1]), bin([]byte{0x80, 0x80})}},
		{"ebml write", savedEBMLWrite, al.Inputs{"records": er}, b64(eb), []al.Inputs{al.Inputs{"records": []any{al.Inputs{"id_hex": "80", "size_bytes": int64(1), "data_base64": ""}}}}},
		{"pcapng read", savedPCAPNGRead, bin(pc), capture, []al.Inputs{bin(pc[:len(pc)-1]), bin(append(append([]byte{}, pc...), 0))}},
		{"pcapng write", savedPCAPNGWrite, al.Inputs{"capture": capture}, b64(pc), []al.Inputs{al.Inputs{"capture": al.Inputs{"endian": "big", "interfaces": []any{}, "packets": capture["packets"]}}}},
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
