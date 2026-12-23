package std

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func transformData(b []byte) al.Inputs {
	return al.Inputs{"data": base64.StdEncoding.EncodeToString(b)}
}
func transformDBF() []byte {
	b := make([]byte, 181)
	b[0] = 3
	le := binary.LittleEndian
	le.PutUint32(b[4:8], 1)
	le.PutUint16(b[8:10], 161)
	le.PutUint16(b[10:12], 20)
	for i, f := range []struct {
		name    string
		k, n, d byte
	}{{"TXT", 'C', 4, 0}, {"PRICE", 'N', 6, 2}, {"OK", 'L', 1, 0}, {"DATE", 'D', 8, 0}} {
		at := 32 + 32*i
		copy(b[at:], f.name)
		b[at+11] = f.k
		b[at+16] = f.n
		b[at+17] = f.d
	}
	b[160] = 13
	copy(b[161:], "*A    -1.25T20240229")
	return b
}
func transformWAV() []byte {
	b := make([]byte, 48)
	le := binary.LittleEndian
	copy(b, "RIFF")
	le.PutUint32(b[4:8], 40)
	copy(b[8:], "WAVEfmt ")
	le.PutUint32(b[16:20], 16)
	le.PutUint16(b[20:22], 1)
	le.PutUint16(b[22:24], 2)
	le.PutUint32(b[24:28], 8000)
	le.PutUint32(b[28:32], 32000)
	le.PutUint16(b[32:34], 4)
	le.PutUint16(b[34:36], 16)
	copy(b[36:], "data")
	le.PutUint32(b[40:44], 4)
	le.PutUint16(b[44:46], 0x8000)
	le.PutUint16(b[46:48], 0x7fff)
	return b
}
func transformMIDI(body []byte) []byte {
	b := []byte("MThd\x00\x00\x00\x06\x00\x00\x00\x01\x00\x60MTrk\x00\x00\x00\x00")
	binary.BigEndian.PutUint32(b[18:22], uint32(len(body)))
	return append(b, body...)
}
func TestSavedTransformBatch(t *testing.T) {
	dbf, wav := transformDBF(), transformWAV()
	idx := []byte{0, 0, 11, 2, 0, 0, 0, 1, 0, 0, 0, 2, 0x80, 0, 0x7f, 0xff}
	midi := transformMIDI([]byte{0, 0x91, 60, 127, 0x81, 0, 60, 0, 1, 0xff, 0x2f, 0})
	badDBF := bytes.Clone(dbf)
	badDBF[177] = '9'
	badWAV := bytes.Clone(wav)
	badWAV[44] = 0
	badWAV[40] = 3
	cases := []struct {
		name string
		f    func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  []al.Inputs
	}{
		{"dbf", savedDBFRecords, transformData(dbf), []any{al.Inputs{"ordinal": int64(0), "deleted": true, "values": al.Inputs{"TXT": "A", "PRICE": al.Inputs{"minor": int64(-125), "scale": int64(2)}, "OK": true, "DATE": "2024-02-29"}}}, []al.Inputs{transformData(badDBF), transformData(dbf[:180])}},
		{"wav", savedWAVSamples, transformData(wav), al.Inputs{"channels": int64(2), "rate_hz": int64(8000), "frames": []any{[]any{int64(-32768), int64(32767)}}}, []al.Inputs{transformData(badWAV), transformData(wav[:47])}},
		{"idx", savedIDXTensor, transformData(idx), al.Inputs{"kind": "int16", "shape": []any{int64(1), int64(2)}, "values": []any{int64(-32768), int64(32767)}}, []al.Inputs{transformData(idx[:len(idx)-1]), transformData([]byte{0, 0, 12, 1, 0, 1, 0, 1})}},
		{"qp", savedQuotedPrintable, al.Inputs{"text": "a=00=FF=\r\nb\r\n"}, "YQD/Yg0K", []al.Inputs{{"text": "=ff"}, {"text": "a\n"}, {"text": "a \r\n"}, {"text": "a=\r\n"}}},
		{"uu", savedUUDecode, al.Inputs{"text": "begin 644 ../../ignored\n#86)C\n`\nend\n"}, "YWJj", []al.Inputs{{"text": "begin 644 x\n#86)C\nend"}, {"text": "begin 644 x\n!86)C\n`\nend"}}},
		{"midi", savedMIDINotes, transformData(midi), al.Inputs{"format": int64(0), "timing": al.Inputs{"kind": "ppqn", "ticks_per_quarter": int64(96)}, "events": []any{al.Inputs{"track": int64(0), "event_ordinal": int64(0), "tick": int64(0), "channel": int64(1), "key": int64(60), "velocity": int64(127), "kind": "note_on"}, al.Inputs{"track": int64(0), "event_ordinal": int64(1), "tick": int64(128), "channel": int64(1), "key": int64(60), "velocity": int64(0), "kind": "note_off"}}}, []al.Inputs{transformData(transformMIDI([]byte{0, 60, 1, 0, 0xff, 0x2f, 0})), transformData(transformMIDI([]byte{0, 0x90, 60, 1})), transformData(transformMIDI([]byte{0x80, 0, 0xff, 0x2f, 0}))}},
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
