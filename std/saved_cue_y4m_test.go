package std

import (
	"context"
	"encoding/base64"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedCUEY4M(t *testing.T) {
	b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	cue := "FILE \"Ω.wav\" WAVE\n  TRACK 01 AUDIO\n    INDEX 01 00:00:00\n  TRACK 02 AUDIO\n    INDEX 01 01:02:03\n"
	sheet := al.Inputs{"filename": "Ω.wav", "file_type": "WAVE", "tracks": []any{al.Inputs{"track": int64(1), "start_frame": int64(0)}, al.Inputs{"track": int64(2), "start_frame": int64(4653)}}}
	y4m := "YUV4MPEG2 W2 H2 F25:1 Ip A0:0 C420jpeg\nFRAME\n123456"
	video := al.Inputs{"width": int64(2), "height": int64(2), "frame_rate_numerator": int64(25), "frame_rate_denominator": int64(1), "aspect_numerator": int64(0), "aspect_denominator": int64(0), "frames": []any{al.Inputs{"y_base64": b64("1234"), "u_base64": b64("5"), "v_base64": b64("6")}}}
	for _, tc := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  al.Inputs
	}{
		{savedBase45Encode, al.Inputs{"data": "QUI="}, "BB8", al.Inputs{"data": "QQ"}},
		{savedBase45Decode, al.Inputs{"text": "BB8"}, "QUI=", al.Inputs{"text": ":::"}},
		{savedCUERead, al.Inputs{"text": cue}, sheet, al.Inputs{"text": "FILE \"x\" WAVE\n TRACK 01 AUDIO\n INDEX 01 00:00:75\n"}},
		{savedCUEWrite, al.Inputs{"sheet": sheet}, cue, al.Inputs{"sheet": al.Inputs{"filename": "x", "file_type": "WAVE", "tracks": []any{}}}},
		{savedY4MRead, al.Inputs{"data": b64(y4m)}, video, al.Inputs{"data": b64(y4m + "x")}},
		{savedY4MWrite, al.Inputs{"video": video}, b64(y4m), al.Inputs{"video": al.Inputs{"width": int64(2)}}},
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
}
