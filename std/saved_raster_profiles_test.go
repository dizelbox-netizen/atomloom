package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedRasterProfiles(t *testing.T) {
	b64 := func(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
	bin := func(b []byte) al.Inputs { return al.Inputs{"bytes_base64": b64(b)} }
	pam := append([]byte("P7\nWIDTH 1\nHEIGHT 1\nDEPTH 4\nMAXVAL 65535\nTUPLTYPE RGB_ALPHA\nENDHDR\n"), 0, 1, 0, 2, 0, 3, 255, 255)
	pi := al.Inputs{"width": int64(1), "height": int64(1), "channels": int64(4), "max_sample": int64(65535), "tuple_type": "RGB_ALPHA", "samples": []any{int64(1), int64(2), int64(3), int64(65535)}}
	xbm := "#define fixture_width 3\n#define fixture_height 2\nstatic const unsigned char fixture_bits[] = {\n  0x05, 0x02\n};\n"
	xi := al.Inputs{"name": "fixture", "width": int64(3), "height": int64(2), "bits": []any{int64(1), int64(0), int64(1), int64(0), int64(1), int64(0)}}
	sgi := make([]byte, 512)
	u := binary.BigEndian.PutUint16
	U := binary.BigEndian.PutUint32
	u(sgi[:2], 474)
	sgi[3] = 2
	u(sgi[4:6], 3)
	u(sgi[6:8], 1)
	u(sgi[8:10], 2)
	u(sgi[10:12], 2)
	U(sgi[16:20], 65535)
	sgi = append(sgi, 0, 3, 0, 1, 0, 4, 0, 2)
	si := al.Inputs{"width": int64(1), "height": int64(2), "channels": int64(2), "bytes_per_channel": int64(2), "min_sample": int64(0), "max_sample": int64(65535), "samples": []any{int64(1), int64(2), int64(3), int64(4)}}
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  []al.Inputs
	}{
		{"pam read", savedPAMRead, bin(pam), pi, []al.Inputs{bin(pam[:len(pam)-1]), bin(append(append([]byte{}, pam...), 0))}},
		{"pam write", savedPAMWrite, al.Inputs{"image": pi}, b64(pam), []al.Inputs{al.Inputs{"image": al.Inputs{"width": int64(1), "height": int64(1), "channels": int64(1), "max_sample": int64(1), "tuple_type": "BLACKANDWHITE", "samples": []any{int64(2)}}}}},
		{"xbm read", savedXBMRead, al.Inputs{"text": xbm}, xi, []al.Inputs{al.Inputs{"text": "#define x_width 1\n#define x_height 1\nstatic unsigned char x_bits[] = {0xff};"}, al.Inputs{"text": xbm + "int x;"}}},
		{"xbm write", savedXBMWrite, al.Inputs{"image": xi}, xbm, []al.Inputs{al.Inputs{"image": al.Inputs{"name": "bad-name", "width": int64(1), "height": int64(1), "bits": []any{int64(1)}}}}},
		{"sgi read", savedSGIRawRead, bin(sgi), si, []al.Inputs{bin(sgi[:len(sgi)-1]), bin(append(append([]byte{}, sgi...), 0))}},
		{"sgi write", savedSGIRawWrite, al.Inputs{"image": si}, b64(sgi), []al.Inputs{al.Inputs{"image": al.Inputs{"width": int64(1), "height": int64(1), "channels": int64(1), "bytes_per_channel": int64(1), "min_sample": int64(0), "max_sample": int64(255), "samples": []any{int64(256)}}}}},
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
