package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestSavedFormatsBatch(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString
	text := func(s string) al.Inputs { return al.Inputs{"text": s} }
	data := func(b []byte) al.Inputs { return al.Inputs{"data": b64(b)} }
	nmea := "GPGLL,1,,A"
	var crc byte
	for _, c := range []byte(nmea) {
		crc ^= c
	}
	line := fmt.Sprintf("$%s*%02X\n", nmea, crc)
	pbm := append([]byte("P4\n3 2\n"), 0xa0, 0x40)
	pfm := []byte("Pf\n1 2\n-2.0\n")
	pfm = binary.LittleEndian.AppendUint32(pfm, math.Float32bits(0.5))
	pfm = binary.LittleEndian.AppendUint32(pfm, 0x80000000)
	au := []byte(".snd")
	for _, v := range []uint32{24, 4, 3, 8000, 2} {
		au = binary.BigEndian.AppendUint32(au, v)
	}
	au = append(au, 0x80, 0, 0x7f, 0xff)
	seg := al.Inputs{"address": int64(65536), "bytes": int64(2), "data_base64": "AQI="}
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  []al.Inputs
	}{
		{"hex", savedIntelHex, text(":020000040001F9\n:020000000102FB\n:00000001FF\n"), al.Inputs{"segments": []any{seg}, "entry": nil}, []al.Inputs{text(":020000040001F8\n:00000001FF"), text(":020000000102FB\n:020000000102FB\n:00000001FF"), text(":020000000102FB")}},
		{"srec", savedSrec, text("S2060100000102F5\nS5030001FB\nS804010000FA\n"), al.Inputs{"segments": []any{seg}, "entry_address": int64(65536)}, []al.Inputs{text("S2060100000102F4\nS804010000FA"), text("S2060100000102F5\nS2060100000102F5\nS804010000FA"), text("S2060100000102F5\nS5030002FA\nS804010000FA")}},
		{"nmea", savedNMEA, text(line), []any{al.Inputs{"ordinal": int64(0), "talker": "GP", "sentence": "GLL", "fields": []any{"1", "", "A"}}}, []al.Inputs{text("$GPGLL,1*00"), text("$GPGLL,1")}},
		{"pbm", savedPBM, data(pbm), al.Inputs{"width": int64(3), "height": int64(2), "bits": []any{int64(1), int64(0), int64(1), int64(0), int64(1), int64(0)}}, []al.Inputs{data(pbm[:len(pbm)-1]), data(append(append([]byte(nil), pbm...), 0))}},
		{"pfm", savedPFM, data(pfm), al.Inputs{"width": int64(1), "height": int64(2), "channels": int64(1), "endian": "little", "scale": al.Inputs{"numerator": "2", "denominator": "1"}, "samples": []any{al.Inputs{"bits_hex": "80000000", "numerator": "0", "denominator": "1"}, al.Inputs{"bits_hex": "3f000000", "numerator": "1", "denominator": "1"}}}, []al.Inputs{data(pfm[:len(pfm)-1]), data(append([]byte("Pf\n1 1\n1\n"), 0x7f, 0x80, 0, 0))}},
		{"au", savedAU, data(au), al.Inputs{"rate_hz": int64(8000), "channels": int64(2), "frames": []any{[]any{int64(-32768), int64(32767)}}}, []al.Inputs{data(au[:len(au)-1])}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, e := tc.fn(t.Context(), tc.in)
			if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v err %v want %#v", got, e, tc.want)
			}
			for _, bad := range tc.bad {
				if got, e := tc.fn(t.Context(), bad); e == nil || got != nil {
					t.Fatalf("bad accepted %#v", got)
				}
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if got, e := tc.fn(ctx, tc.in); e == nil || got != nil {
				t.Fatal("canceled accepted")
			}
		})
	}
}
