package std

import (
	"context"
	"encoding/binary"

	al "github.com/dizelbox-netizen/atomloom"
)

const wavPCM16QuietMaxRuns = 4096

func registerWAVPCM16Quiet(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "audio.wav_pcm16_quiet_runs", Version: "1.0.0",
			Inputs: al.Ports{"data": al.String, "threshold_abs": al.Int, "min_frames": al.Int},
			Output: al.Records, Effect: al.Pure},
		Apply: wavPCM16QuietRuns,
	})
}

func wavPCM16QuietRuns(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	threshold, minFrames := in["threshold_abs"].(int64), in["min_frames"].(int64)
	if threshold < 0 || threshold > 32768 || minFrames < 1 || minFrames > (wavPCM16MaxBytes-wavPCM16HeaderBytes)/2 {
		return nil, al.Reject(al.Invalid)
	}
	w, err := parseWAVPCM16(in["data"].(string))
	if err != nil {
		return nil, err
	}
	out := make([]any, 0)
	start, peak := int64(-1), int64(0)
	closeRun := func(end int64) error {
		if start >= 0 && end-start >= minFrames {
			if len(out) >= wavPCM16QuietMaxRuns {
				return al.Reject(al.Limit)
			}
			out = append(out, al.Inputs{"start_frame": start, "end_frame": end, "peak_abs": peak})
		}
		start, peak = -1, 0
		return nil
	}
	frameBytes := int(w.channels) * 2
	for frame := int64(0); frame < w.frames; frame++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		at := wavPCM16HeaderBytes + int(frame)*frameBytes
		var framePeak int64
		for off := 0; off < frameBytes; off += 2 {
			sample := int64(int16(binary.LittleEndian.Uint16(w.raw[at+off : at+off+2])))
			framePeak = max(framePeak, sample, -sample)
		}
		if framePeak > threshold {
			if err := closeRun(frame); err != nil {
				return nil, err
			}
			continue
		}
		if start < 0 {
			start = frame
		}
		peak = max(peak, framePeak)
	}
	if err := closeRun(w.frames); err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	// Three bounded integers per row and at most 4096 rows keep the
	// compact JSON response below 512 KiB without measuring it again.
	return out, nil
}
