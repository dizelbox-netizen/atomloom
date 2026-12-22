package std

import (
	"context"
	"encoding/base64"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestWAVPCM16WindowLevels(t *testing.T) {
	r := new(al.Registry)
	if e := registerWAVPCM16Levels(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(raw string, w int64) (any, error) {
		return c.Invoke(context.Background(), "audio.wav_pcm16_window_levels@1.0.0", al.Inputs{"data": raw, "window_frames": w}, al.Limits{})
	}
	encode := base64.StdEncoding.EncodeToString
	row := func(lo, hi, p, n, e int64) al.Inputs {
		return al.Inputs{"start_frame": lo, "end_frame": hi, "peak_abs": p, "sample_count": n, "sum_squares": e}
	}
	sample := encode(wavTestPCM16(2, 48000, []int16{0, 0, 0, 0, -32768, 32767, 3, -4, -5, 0}))
	wants := []any{row(0, 2, 0, 4, 0), row(2, 4, 32768, 4, 2147418138), row(4, 5, 5, 2, 25)}
	if got, e := call(sample, 2); e != nil || !reflect.DeepEqual(got, wants) {
		t.Fatalf("got %v/%v expected %v", got, e, wants)
	}
	if got, e := call(encode(wavTestPCM16(1, 8000, nil)), 1); e != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatalf("empty %v/%v", got, e)
	}
	for _, width := range []int64{-1, 0, 524267, 1<<63 - 1} {
		if got, e := call(sample, width); got != nil || !al.Is(e, al.Invalid) {
			t.Fatalf("invalid width %d: %v/%v", width, got, e)
		}
	}
	if got, e := call(sample+"\n", 2); got != nil || !al.Is(e, al.Invalid) {
		t.Fatalf("invalid source %v/%v", got, e)
	}
	many := make([]int16, 4097)
	if got, e := call(encode(wavTestPCM16(1, 8000, many[:4096])), 1); e != nil || len(got.([]any)) != 4096 {
		t.Fatalf("at limit %v", e)
	}
	if got, e := call(encode(wavTestPCM16(1, 8000, many)), 1); got != nil || !al.Is(e, al.Limit) {
		t.Fatalf("over limit %v/%v", got, e)
	}
	if got, e := call(sample, 524266); e != nil || !reflect.DeepEqual(got, []any{row(0, 5, 32768, 10, 2147418163)}) {
		t.Fatalf("wide %v/%v", got, e)
	}
}
