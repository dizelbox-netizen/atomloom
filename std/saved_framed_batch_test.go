package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedFramedBatch(t *testing.T) {
	b64 := func(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
	bin := func(b []byte) al.Inputs { return al.Inputs{"bytes_base64": b64(b)} }
	mb := []byte("From fixture date\nSubject: x\n\n>From x\n>>From y\n")
	messages := []any{al.Inputs{"envelope": "From fixture date", "message_base64": b64([]byte("Subject: x\n\nFrom x\n>From y\n"))}}
	a := []byte("FORM")
	a = binary.BigEndian.AppendUint32(a, 50)
	a = append(a, "AIFFCOMM"...)
	a = binary.BigEndian.AppendUint32(a, 18)
	a = binary.BigEndian.AppendUint16(a, 2)
	a = binary.BigEndian.AppendUint32(a, 1)
	a = binary.BigEndian.AppendUint16(a, 16)
	a = binary.BigEndian.AppendUint16(a, 16395)
	a = binary.BigEndian.AppendUint64(a, uint64(8000)<<51)
	a = append(a, "SSND"...)
	a = binary.BigEndian.AppendUint32(a, 12)
	a = binary.BigEndian.AppendUint64(a, 0)
	a = append(a, 0x80, 0, 0x7f, 0xff)
	audio := al.Inputs{"channels": int64(2), "frames": int64(1), "sample_rate": int64(8000), "samples": []any{int64(-32768), int64(32767)}}
	n := []byte{'0', ':', ',', '3', ':', 0, ',', 255, ','}
	items := []any{"", b64([]byte{0, ',', 255})}
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  []al.Inputs
	}{
		{"mbox read", savedMBoxRead, bin(mb), messages, []al.Inputs{bin(mb[:len(mb)-1]), bin([]byte("Subject: x\n")), bin([]byte("From x\nbody\n"))}},
		{"mbox write", savedMBoxWrite, al.Inputs{"records": messages}, b64(mb), []al.Inputs{al.Inputs{"records": []any{al.Inputs{"envelope": "From x date\nFrom y", "message_base64": "eAo="}}}, al.Inputs{"records": []any{al.Inputs{"envelope": "From x date", "message_base64": "eA=="}}}}},
		{"aiff read", savedAIFFRead, bin(a), audio, []al.Inputs{bin(a[:len(a)-1]), bin(append(append([]byte{}, a...), 0))}},
		{"aiff write", savedAIFFWrite, al.Inputs{"audio": audio}, b64(a), []al.Inputs{al.Inputs{"audio": al.Inputs{"channels": int64(1), "frames": int64(1), "sample_rate": int64(8000), "samples": []any{int64(32768)}}}, al.Inputs{"audio": al.Inputs{"channels": int64(2), "frames": int64(1), "sample_rate": int64(8000), "samples": []any{int64(1)}}}}},
		{"netstrings read", savedNetstringsRead, bin(n), items, []al.Inputs{bin([]byte("01:x,")), bin([]byte("1:x")), bin([]byte("1:x,0:"))}},
		{"netstrings write", savedNetstringsWrite, al.Inputs{"items": items}, b64(n), []al.Inputs{al.Inputs{"items": []any{"AA="}}, al.Inputs{"items": []any{int64(1)}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v, e := tc.fn(t.Context(), tc.in)
			if e != nil || !reflect.DeepEqual(v, tc.want) {
				t.Fatalf("got %#v error %v wanted %#v", v, e, tc.want)
			}
			for _, bad := range append(tc.bad, al.Inputs{}) {
				if v, e := tc.fn(t.Context(), bad); e == nil || v != nil {
					t.Fatalf("invalid accepted %#v", v)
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
