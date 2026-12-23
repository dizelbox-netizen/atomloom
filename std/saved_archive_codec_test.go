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

func TestSavedArchiveCodec(t *testing.T) {
	b64 := func(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
	bin := func(b []byte) al.Inputs { return al.Inputs{"bytes_base64": b64(b)} }
	ar := []byte("!<arch>\n" + fmt.Sprintf("%-16s%-12d%-6d%-6d%-8o%-10d`\n", "x/", 0, 1, 2, 420, 1) + "A\n")
	rows := []any{al.Inputs{"name": "x", "mtime": int64(0), "uid": int64(1), "gid": int64(2), "mode": int64(420), "data_base64": "QQ=="}}
	psd := make([]byte, 40)
	copy(psd, "8BPS")
	binary.BigEndian.PutUint16(psd[4:6], 1)
	binary.BigEndian.PutUint16(psd[12:14], 3)
	binary.BigEndian.PutUint32(psd[14:18], 1)
	binary.BigEndian.PutUint32(psd[18:22], 2)
	binary.BigEndian.PutUint16(psd[22:24], 8)
	binary.BigEndian.PutUint16(psd[24:26], 3)
	psd = append(psd, 1, 4, 2, 5, 3, 6)
	im := al.Inputs{"width": int64(2), "height": int64(1), "channels": int64(3), "samples_base64": b64([]byte{1, 2, 3, 4, 5, 6})}
	raw := []byte(strings.Repeat("A", 20))
	lz := append([]byte{0x1a, 'A', 1, 0, 0x50}, []byte("AAAAA")...)
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  []al.Inputs
	}{
		{"ar read", savedARDataRead, bin(ar), rows, []al.Inputs{bin(ar[:len(ar)-1]), bin(append(append([]byte{}, ar...), 0))}},
		{"ar write", savedARDataWrite, al.Inputs{"records": rows}, b64(ar), []al.Inputs{al.Inputs{"records": []any{al.Inputs{"name": "../x", "mtime": int64(0), "uid": int64(0), "gid": int64(0), "mode": int64(420), "data_base64": "QQ=="}}}}},
		{"psd read", savedPSDRawRead, bin(psd), im, []al.Inputs{bin(psd[:len(psd)-1]), bin(append(append([]byte{}, psd...), 0))}},
		{"psd write", savedPSDRawWrite, al.Inputs{"image": im}, b64(psd), []al.Inputs{al.Inputs{"image": al.Inputs{"width": int64(2), "height": int64(1), "channels": int64(3), "samples_base64": "QQ=="}}}},
		{"lz4 read", savedLZ4Read, al.Inputs{"bytes_base64": b64(lz), "expected_size": int64(20)}, b64(raw), []al.Inputs{al.Inputs{"bytes_base64": b64(lz), "expected_size": int64(19)}, al.Inputs{"bytes_base64": b64([]byte{0, 0, 0}), "expected_size": int64(4)}}},
		{"lz4 write", savedLZ4Write, bin(raw), b64(lz), []al.Inputs{al.Inputs{"bytes_base64": "AA="}}},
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
