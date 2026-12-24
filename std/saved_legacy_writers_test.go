package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedLegacyWriters(t *testing.T) {
	b64 := func(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
	fields := []any{al.Inputs{"name": "x", "type": "N", "width": int64(20), "decimals": int64(0)}}
	rows := []any{al.Inputs{"ordinal": int64(0), "deleted": false, "values": al.Inputs{"x": int64(-9223372036854775808)}}}
	dbf := make([]byte, 65)
	dbf[0], dbf[1], dbf[2], dbf[3] = 3, 126, 1, 1
	binary.LittleEndian.PutUint32(dbf[4:8], 1)
	binary.LittleEndian.PutUint16(dbf[8:10], 65)
	binary.LittleEndian.PutUint16(dbf[10:12], 21)
	dbf[32] = 'x'
	dbf[43] = 'N'
	binary.LittleEndian.PutUint32(dbf[44:48], 1)
	dbf[48] = 20
	dbf[64] = 13
	dbf = append(dbf, " -9223372036854775808"...)
	dbf = append(dbf, 26)
	sylk := []any{al.Inputs{"row": int64(1), "column": int64(2), "value": "A\"B;C"}, al.Inputs{"row": int64(2), "column": int64(1), "value": true}}
	srec := al.Inputs{"segments": []any{al.Inputs{"address": int64(65536), "bytes": int64(1), "data_base64": "QQ=="}}, "entry_address": int64(65536)}
	sf := []byte{}
	sf = binary.BigEndian.AppendUint32(sf, 65536)
	for _, v := range []uint16{1, 16, 0, 0} {
		sf = binary.BigEndian.AppendUint16(sf, v)
	}
	sf = append(sf, "test"...)
	for _, v := range []uint32{0x41000000, 28, 1} {
		sf = binary.BigEndian.AppendUint32(sf, v)
	}
	sf = append(sf, 'A', 0, 0, 0)
	font := al.Inputs{"format": "truetype", "tables": []any{al.Inputs{"tag": "test", "data_base64": "QQ=="}}}
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  []al.Inputs
	}{
		{"dbf", savedDBFWrite, al.Inputs{"fields": fields, "records": rows, "updated_date": "2026-01-01"}, b64(dbf), []al.Inputs{al.Inputs{"fields": fields, "records": rows, "updated_date": "2026-02-29"}}},
		{"sylk", savedSYLKWrite, al.Inputs{"records": sylk}, "ID;P\nC;X2;Y1;K\"A\"\"B;C\"\nC;X1;Y2;KTRUE\nE\n", []al.Inputs{al.Inputs{"records": []any{sylk[0], sylk[0]}}}},
		{"rtf", savedRTFWrite, al.Inputs{"text": "A{Ω}\n\t"}, "{\\rtf1\\ansi A\\{\\u937?\\}\\par \\tab }", []al.Inputs{al.Inputs{"text": "a\r"}}},
		{"srec", savedSRECWrite, al.Inputs{"document": srec}, "S20501000041B8\nS5030001FB\nS804010000FA\n", []al.Inputs{al.Inputs{"document": al.Inputs{"segments": []any{}, "entry_address": int64(0)}}}},
		{"sfnt read", savedSFNTPayloadRead, al.Inputs{"bytes_base64": b64(sf)}, font, []al.Inputs{al.Inputs{"bytes_base64": b64(sf[:len(sf)-1])}}},
		{"sfnt write", savedSFNTPayloadWrite, al.Inputs{"font": font}, b64(sf), []al.Inputs{al.Inputs{"font": al.Inputs{"format": "truetype", "tables": []any{al.Inputs{"tag": "head", "data_base64": "QQ=="}}}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v, e := tc.fn(t.Context(), tc.in)
			if e != nil || !reflect.DeepEqual(v, tc.want) {
				t.Fatalf("got %#v err %v wanted %#v", v, e, tc.want)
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
