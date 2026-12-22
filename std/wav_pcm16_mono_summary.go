package std

import (
	"encoding/binary"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerWAVPCM16MonoSummary(r *al.Registry) error {
	return add(r, "audio.wav_pcm16_mono_summary", al.Ports{"data": al.String}, al.Object, wavPCM16MonoSummary)
}

func wavPCM16MonoSummary(in al.Inputs) (any, error) {
	w, e := parseWAVPCM16(in["data"].(string))
	if e != nil {
		return nil, e
	}
	if w.channels != 1 {
		return nil, al.Reject(al.Invalid)
	}
	out := al.Inputs{
		"rate_hz": w.rate, "sample_count": w.frames,
		"duration_seconds": al.Inputs{"numerator": w.frames, "denominator": w.rate},
		"first_sample":     nil, "last_sample": nil, "min_sample": nil, "max_sample": nil,
	}
	var first, last, low, high, sum, peak, negative, positive int64
	for at := wavPCM16HeaderBytes; at < len(w.raw); at += 2 {
		sample := int64(int16(binary.LittleEndian.Uint16(w.raw[at : at+2])))
		if at == wavPCM16HeaderBytes {
			first, low, high = sample, sample, sample
		}
		last = sample
		low, high = min(low, sample), max(high, sample)
		peak = max(peak, sample, -sample)
		sum += sample // The shared 1 MiB WAV cap bounds absolute sum below 2^35.
		if sample == -32768 {
			negative++
		} else if sample == 32767 {
			positive++
		}
	}
	if w.frames != 0 {
		out["first_sample"], out["last_sample"], out["min_sample"], out["max_sample"] = first, last, low, high
	}
	out["peak_abs"], out["sample_sum"] = peak, sum
	out["negative_full_scale_count"], out["positive_full_scale_count"] = negative, positive
	return out, nil
}
