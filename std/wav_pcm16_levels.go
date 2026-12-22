package std

import (
	"encoding/binary"

	al "github.com/dizelbox-netizen/atomloom"
)

const wavPCM16MaxWindows = 4096

func registerWAVPCM16Levels(r *al.Registry) error {
	return add(r, "audio.wav_pcm16_window_levels", al.Ports{"data": al.String, "window_frames": al.Int}, al.Records, wavPCM16WindowLevels)
}

func wavPCM16WindowLevels(in al.Inputs) (any, error) {
	width := in["window_frames"].(int64)
	if width < 1 || width > int64((wavPCM16MaxBytes-wavPCM16HeaderBytes)/2) {
		return nil, al.Reject(al.Invalid)
	}
	w, e := parseWAVPCM16(in["data"].(string))
	if e != nil {
		return nil, e
	}
	windows := (w.frames + width - 1) / width
	if windows > wavPCM16MaxWindows {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, int(windows))
	for start := int64(0); start < w.frames; start += width {
		end := min(start+width, w.frames)
		n := (end - start) * w.channels
		var peak, energy int64
		for at := wavPCM16HeaderBytes + 2*start*w.channels; at < wavPCM16HeaderBytes+2*end*w.channels; at += 2 {
			amplitude := int64(int16(binary.LittleEndian.Uint16(w.raw[at : at+2])))
			energy += amplitude * amplitude
			peak = max(peak, amplitude, -amplitude)
		}
		out = append(out, al.Inputs{"start_frame": start, "end_frame": end, "peak_abs": peak, "sample_count": n, "sum_squares": energy})
	}
	return out, nil
}
