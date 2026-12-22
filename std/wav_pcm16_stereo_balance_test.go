package std

import (
	"context"
	"encoding/base64"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestWAVPCM16StereoBalance(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	enc := base64.StdEncoding.EncodeToString
	input := func(ch int, samples []int16, width int64) al.Inputs {
		return al.Inputs{"data": enc(wavTestPCM16(ch, 48000, samples)), "window_frames": width}
	}
	run := func(in al.Inputs) (any, error) {
		return c.Invoke(t.Context(), "audio.wav_pcm16_stereo_balance_windows@1.0.0", in, al.Limits{})
	}
	ch := func(peak, sq, neg, pos int64) al.Inputs {
		return al.Inputs{"peak_abs": peak, "sum_squares": sq, "negative_full_scale_count": neg, "positive_full_scale_count": pos}
	}
	window := func(start, end, sum int64, a, b al.Inputs) al.Inputs {
		return al.Inputs{"start_frame": start, "end_frame": end, "sum_signal_squares": sum, "channels": []any{a, b}}
	}
	data := input(2, []int16{-32768, -32768, 7, -7, 0, 32767}, 2)
	want := []any{
		window(0, 2, 4294967296, ch(32768, 1073741873, 1, 0), ch(32768, 1073741873, 1, 0)),
		window(2, 3, 1073676289, ch(0, 0, 0, 0), ch(32767, 1073676289, 0, 1)),
	}
	if got, e := run(data); e != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, e, want)
	}
	if got, e := run(input(2, nil, 1)); e != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatal(got, e)
	}
	maxFrames := (wavPCM16MaxBytes - wavPCM16HeaderBytes) / 4
	full := make([]int16, maxFrames*2+2)
	for i := range full {
		full[i] = -32768
	}
	if got, e := run(input(2, full[:len(full)-2], int64(maxFrames))); e != nil ||
		!reflect.DeepEqual(got, []any{window(0, int64(maxFrames), int64(maxFrames)<<32,
			ch(32768, int64(maxFrames)<<30, int64(maxFrames), 0), ch(32768, int64(maxFrames)<<30, int64(maxFrames), 0))}) {
		t.Fatal(got, e)
	}
	if got, e := run(input(2, make([]int16, 2*wavPCM16MaxWindows), 1)); e != nil || len(got.([]any)) != wavPCM16MaxWindows {
		t.Fatal(e)
	}
	malformed := input(2, nil, 1)
	malformed["data"] = enc(append(wavTestPCM16(2, 48000, nil), 0))
	for _, tc := range []struct {
		in   al.Inputs
		code al.Code
	}{
		{input(1, nil, 1), al.Invalid}, {input(2, nil, 0), al.Invalid},
		{input(2, nil, int64(maxFrames)+1), al.Invalid}, {malformed, al.Invalid},
		{input(2, full, 1), al.Limit}, {input(2, make([]int16, 2*(wavPCM16MaxWindows+1)), 1), al.Limit},
	} {
		if got, e := run(tc.in); got != nil || !al.Is(e, tc.code) {
			t.Fatal(got, e, tc.code)
		}
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if got, e := wavPCM16StereoBalance(ctx, data); got != nil || !al.Is(e, al.Canceled) {
		t.Fatal(got, e)
	}
}
