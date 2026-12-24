package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedFormatsWave45(t *testing.T) {
	riff := "UklGRhAAAABURVNUSlVOSwMAAABhYmMA"
	klv := "Bg4rNAEBAQENAQIBAQEAAANhYmM="
	frames := "AAAADIAAAAEAAAAAAAAAAQ=="
	rf := al.Inputs{"form_type": "TEST", "chunks": []any{al.Inputs{"id": "JUNK", "data_base64": "YWJj"}}}
	kf := []any{al.Inputs{"key_hex": "060e2b34010101010d01020101010000", "data_base64": "YWJj"}}
	ff := []any{al.Inputs{"data_base64": ""}, al.Inputs{"data_base64": "gAAAAQAAAAAAAAAB"}}
	for _, tc := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  al.Inputs
	}{
		{savedWave45RIFFRead, al.Inputs{"data": riff}, rf, al.Inputs{"data": "AA=="}},
		{savedWave45RIFFWrite, al.Inputs{"document": rf}, riff, al.Inputs{"document": al.Inputs{"form_type": "BAD", "chunks": []any{}}}},
		{savedWave45KLVRead, al.Inputs{"data": klv}, kf, al.Inputs{"data": "AA=="}},
		{savedWave45KLVWrite, al.Inputs{"triplets": kf}, klv, al.Inputs{"triplets": []any{al.Inputs{"key_hex": "00", "data_base64": ""}}}},
		{savedWave45FramedRead, al.Inputs{"data": frames}, ff, al.Inputs{"data": "AA=="}},
		{savedWave45FramedWrite, al.Inputs{"frames": ff}, frames, al.Inputs{"frames": []any{al.Inputs{"data_base64": "AA", "other": ""}}}},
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
			t.Fatal("accepted canceled input")
		}
	}
}
