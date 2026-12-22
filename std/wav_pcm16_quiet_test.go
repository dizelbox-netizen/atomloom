package std

import (
	"context"
	"encoding/base64"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestWAVPCM16QuietRuns(t *testing.T) {
	const name = "audio.wav_pcm16_quiet_runs@1.0.0"
	c := al.Compiler{Atoms: Registry().Snapshot()}
	spec, ok := c.Atoms.Lookup(name)
	if !ok || spec.Effect != al.Pure || len(spec.Capabilities) != 0 || spec.Output != al.Records ||
		!reflect.DeepEqual(spec.Inputs, al.Ports{"data": al.String, "threshold_abs": al.Int, "min_frames": al.Int}) {
		t.Fatal("unexpected PCM16 quiet run descriptor")
	}
	call := func(ctx context.Context, raw []byte, threshold, minFrames int64) (any, error) {
		return c.Invoke(ctx, name, al.Inputs{"data": base64.StdEncoding.EncodeToString(raw), "threshold_abs": threshold, "min_frames": minFrames}, al.Limits{})
	}
	row := func(lo, hi, peak int64) any { return al.Inputs{"start_frame": lo, "end_frame": hi, "peak_abs": peak} }
	raw := wavTestPCM16(2, 8000, []int16{0, 0, -4, 4, 0, -32768, 0, 0, 5, 0, -4, 3, 0, 0, 4, 4, 0, 5, -4, 0, 0, 0, 0, -4})
	for _, tc := range []struct {
		wav                  []byte
		threshold, minFrames int64
		want                 []any
	}{
		{raw, 4, 2, []any{row(0, 2, 4), row(5, 8, 4), row(9, 12, 4)}},
		{raw, 32768, 1, []any{row(0, 12, 32768)}},
		{raw, 32767, 1, []any{row(0, 2, 4), row(3, 12, 5)}},
		{raw, 0, 2, []any{}},
		{wavTestPCM16(1, 8000, []int16{0, 1, 0, 0, -1, 0, 0}), 0, 2, []any{row(2, 4, 0), row(5, 7, 0)}},
		{wavTestPCM16(1, 8000, nil), 0, 1, []any{}},
		{wavTestPCM16(1, 8000, []int16{0}), 0, (wavPCM16MaxBytes - wavPCM16HeaderBytes) / 2, []any{}},
	} {
		got, err := call(t.Context(), tc.wav, tc.threshold, tc.minFrames)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("got %#v %v; want %#v", got, err, tc.want)
		}
	}
	refuse := func(ctx context.Context, wav []byte, threshold, minFrames int64, code al.Code) {
		t.Helper()
		got, err := call(ctx, wav, threshold, minFrames)
		if got != nil || !al.Is(err, code) {
			t.Fatalf("expected atomic %s, got %#v %v", code, got, err)
		}
	}
	refuse(t.Context(), raw, -1, 1, al.Invalid)
	refuse(t.Context(), raw, 32769, 1, al.Invalid)
	refuse(t.Context(), raw, 0, 0, al.Invalid)
	refuse(t.Context(), raw, 0, (wavPCM16MaxBytes-wavPCM16HeaderBytes)/2+1, al.Invalid)
	refuse(t.Context(), raw[:len(raw)-1], 4, 2, al.Invalid)
	refuse(t.Context(), wavTestPCM16(3, 8000, []int16{0, 0, 0}), 4, 2, al.Invalid)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	refuse(ctx, raw, 4, 2, al.Canceled)
	many := make([]int16, 2*(wavPCM16QuietMaxRuns+1))
	for i := 1; i < len(many); i += 2 {
		many[i] = 5
	}
	got, err := call(t.Context(), wavTestPCM16(1, 8000, many[:len(many)-2]), 0, 1)
	if err != nil || len(got.([]any)) != wavPCM16QuietMaxRuns {
		t.Fatalf("at-limit result: %v", err)
	}
	refuse(t.Context(), wavTestPCM16(1, 8000, many), 0, 1, al.Limit)
	// Dropped runs do not consume the reported-run limit.
	got, err = call(t.Context(), wavTestPCM16(1, 8000, many), 0, 2)
	if err != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatalf("short runs: %v", err)
	}
}
