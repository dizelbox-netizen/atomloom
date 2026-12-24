package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedIndexedWaveMap(t *testing.T) {
	b64 := func(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
	bmp := make([]byte, 62)
	copy(bmp, "BM")
	le := binary.LittleEndian
	le.PutUint32(bmp[2:], 62)
	le.PutUint32(bmp[10:], 58)
	le.PutUint32(bmp[14:], 40)
	le.PutUint32(bmp[18:], 1)
	le.PutUint32(bmp[22:], 1)
	le.PutUint16(bmp[26:], 1)
	le.PutUint16(bmp[28:], 8)
	le.PutUint32(bmp[34:], 4)
	le.PutUint32(bmp[46:], 1)
	copy(bmp[54:], []byte{3, 2, 1, 0})
	image := al.Inputs{"width": int64(1), "height": int64(1), "palette": []any{al.Inputs{"r": int64(1), "g": int64(2), "b": int64(3)}}, "indices": []any{int64(0)}}
	wave := []byte("RIFF\x26\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\x40\x1f\x00\x00\x40\x1f\x00\x00\x01\x00\x08\x00data\x01\x00\x00\x00\x80\x00")
	audio := al.Inputs{"channels": int64(1), "sample_rate": int64(8000), "samples": []any{int64(128)}}
	doc := al.Inputs{"line_count": int64(3), "records": []any{al.Inputs{"generated_line": int64(0), "generated_column": int64(0), "source": int64(0), "original_line": int64(0), "original_column": int64(0), "name": nil}, al.Inputs{"generated_line": int64(1), "generated_column": int64(1), "source": nil, "original_line": nil, "original_column": nil, "name": nil}}}
	for _, tc := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  al.Inputs
	}{
		{savedBMP8Read, al.Inputs{"data": b64(bmp)}, image, al.Inputs{"data": b64(bmp[:61])}},
		{savedBMP8Write, al.Inputs{"image": image}, b64(bmp), al.Inputs{"image": al.Inputs{}}},
		{savedWAVE8Read, al.Inputs{"data": b64(wave)}, audio, al.Inputs{"data": b64(wave[:45])}},
		{savedWAVE8Write, al.Inputs{"audio": audio}, b64(wave), al.Inputs{"audio": al.Inputs{"channels": int64(2), "sample_rate": int64(8000), "samples": []any{int64(1)}}}},
		{savedMapVLQRead, al.Inputs{"mappings": "AAAA;C;"}, doc, al.Inputs{"mappings": "AAAA,A"}},
		{savedMapVLQWrite, al.Inputs{"document": doc}, "AAAA;C;", al.Inputs{"document": al.Inputs{"line_count": int64(0), "records": []any{}}}},
	} {
		got, e := tc.fn(t.Context(), tc.in)
		if e != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("got %#v %v want %#v", got, e, tc.want)
		}
		for _, bad := range []al.Inputs{tc.bad, {}} {
			if v, e := tc.fn(t.Context(), bad); e == nil || v != nil {
				t.Fatalf("accepted %#v", v)
			}
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if v, e := tc.fn(ctx, tc.in); e == nil || v != nil {
			t.Fatal("cancel accepted")
		}
	}
	for _, s := range []string{"B", "gA", "AAAA,", "AA", "A;D", "ggggggggA"} {
		if v, e := savedMapVLQRead(t.Context(), al.Inputs{"mappings": s}); e == nil || v != nil {
			t.Fatalf("accepted %q", s)
		}
	}
}
