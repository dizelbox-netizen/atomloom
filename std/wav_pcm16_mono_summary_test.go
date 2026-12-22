package std

import (
	"encoding/base64"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestWAVPCM16MonoSummary(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	enc := base64.StdEncoding.EncodeToString
	run := func(s string) (any, error) {
		return c.Invoke(t.Context(), "audio.wav_pcm16_mono_summary@1.0.0", al.Inputs{"data": s}, al.Limits{})
	}
	shape := func(rate, n, peak, sum, neg, pos int64, first, last, low, high any) al.Inputs {
		return al.Inputs{"rate_hz": rate, "sample_count": n, "duration_seconds": al.Inputs{"numerator": n, "denominator": rate},
			"peak_abs": peak, "sample_sum": sum, "negative_full_scale_count": neg, "positive_full_scale_count": pos,
			"first_sample": first, "last_sample": last, "min_sample": low, "max_sample": high}
	}
	for _, tc := range []struct {
		samples []int16
		rate    int
		want    al.Inputs
	}{
		{[]int16{7, -32768, -32768, 32767, -14}, 44100, shape(44100, 5, 32768, -32776, 2, 1, int64(7), int64(-14), int64(-32768), int64(32767))},
		{nil, 8000, shape(8000, 0, 0, 0, 0, 0, nil, nil, nil, nil)},
		{[]int16{-32768}, 192000, shape(192000, 1, 32768, -32768, 1, 0, int64(-32768), int64(-32768), int64(-32768), int64(-32768))},
	} {
		if got, e := run(enc(wavTestPCM16(1, int(tc.rate), tc.samples))); e != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatal(got, e, tc.want)
		}
	}
	valid := wavTestPCM16(1, 48000, []int16{7})
	oddSize := append([]byte(nil), valid[:len(valid)-1]...)
	oddSize[4]--
	oddSize[40]--
	invalidAlign := append([]byte(nil), valid...)
	invalidAlign[32] = 4
	for _, s := range []string{enc(wavTestPCM16(2, 48000, []int16{1, 2})),
		enc(oddSize), enc(invalidAlign), enc(append(valid, 0)), enc(valid) + "\n",
	} {
		if got, e := run(s); got != nil || !al.Is(e, al.Invalid) {
			t.Fatal(got, e)
		}
	}
	oversize := make([]int16, (wavPCM16MaxBytes-wavPCM16HeaderBytes)/2+1)
	if got, e := run(enc(wavTestPCM16(1, 48000, oversize))); got != nil || !al.Is(e, al.Limit) {
		t.Fatal(got, e)
	}
}
