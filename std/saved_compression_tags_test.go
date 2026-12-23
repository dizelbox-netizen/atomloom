package std

import (
	"context"
	"encoding/base64"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"strings"
	"testing"
)

func TestSavedCompressionTags(t *testing.T) {
	b64 := func(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
	bin := func(b []byte) al.Inputs { return al.Inputs{"bytes_base64": b64(b)} }
	raw := []byte(strings.Repeat("A", 20))
	snappy := []byte{20, 0, 'A', 74, 1, 0}
	pb := []byte{byte(0xed), 'A'} // control -19, repeat 20
	id := []byte("TAG")
	id = append(id, []byte{'C', 'a', 'f', 0xe9}...)
	id = append(id, make([]byte, 26)...)
	id = append(id, make([]byte, 60)...)
	id = append(id, "2026"...)
	id = append(id, 'x')
	id = append(id, make([]byte, 27)...)
	id = append(id, 0, 7, 255)
	tag := al.Inputs{"title": "Café", "artist": "", "album": "", "year": "2026", "comment": "x", "track": int64(7), "genre": int64(255)}
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  []al.Inputs
	}{
		{"snappy read", savedSnappyRead, bin(snappy), b64(raw), []al.Inputs{bin(snappy[:len(snappy)-1]), bin([]byte{4, 2, 0, 0}), bin([]byte{0x80, 0})}},
		{"snappy write", savedSnappyWrite, bin(raw), b64(snappy), []al.Inputs{al.Inputs{"bytes_base64": "AA="}}},
		{"packbits read", savedPackBitsRead, al.Inputs{"bytes_base64": b64(pb), "expected_size": int64(20)}, b64(raw), []al.Inputs{al.Inputs{"bytes_base64": b64(pb), "expected_size": int64(19)}, al.Inputs{"bytes_base64": "AA==", "expected_size": int64(1)}}},
		{"packbits write", savedPackBitsWrite, bin(raw), b64(pb), []al.Inputs{al.Inputs{"bytes_base64": "AA="}}},
		{"id3 read", savedID3v1Read, bin(id), tag, []al.Inputs{bin(id[:len(id)-1]), bin(append(append([]byte{}, id...), 0))}},
		{"id3 write", savedID3v1Write, al.Inputs{"tag": tag}, b64(id), []al.Inputs{al.Inputs{"tag": al.Inputs{"title": "Ω", "artist": "", "album": "", "year": "", "comment": "", "track": nil, "genre": int64(1)}}}},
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
