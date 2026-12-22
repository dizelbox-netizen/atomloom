package std

import (
	"context"
	"encoding/binary"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerWAVPCM16StereoBalance(r *al.Registry) error {
	return r.Register(al.Func{Descriptor: al.Spec{
		Name: "audio.wav_pcm16_stereo_balance_windows", Version: "1.0.0",
		Inputs: al.Ports{"data": al.String, "window_frames": al.Int}, Output: al.Records, Effect: al.Pure,
	}, Apply: wavPCM16StereoBalance})
}

type pcm16ChannelBalance struct {
	peak, squares, negative, positive int64
}

func (c *pcm16ChannelBalance) add(s int64) {
	c.peak = max(c.peak, s, -s)
	c.squares += s * s
	if s == -32768 {
		c.negative++
	}
	if s == 32767 {
		c.positive++
	}
}

func (c pcm16ChannelBalance) output() al.Inputs {
	return al.Inputs{"peak_abs": c.peak, "sum_squares": c.squares,
		"negative_full_scale_count": c.negative, "positive_full_scale_count": c.positive}
}

func wavPCM16StereoBalance(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	width := in["window_frames"].(int64)
	if width < 1 || width > (wavPCM16MaxBytes-wavPCM16HeaderBytes)/4 {
		return nil, al.Reject(al.Invalid)
	}
	w, e := parseWAVPCM16(in["data"].(string))
	if e != nil {
		return nil, e
	}
	if w.channels != 2 {
		return nil, al.Reject(al.Invalid)
	}
	n := (w.frames + width - 1) / width
	if n > wavPCM16MaxWindows {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, n)
	for start := int64(0); start < w.frames; start += width {
		end := min(start+width, w.frames)
		var first, second pcm16ChannelBalance
		var sumSquares int64
		for i := start; i < end; i++ {
			if i == start || i%1024 == 0 {
				if ctx.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
			}
			at := wavPCM16HeaderBytes + 4*i
			l := int64(int16(binary.LittleEndian.Uint16(w.raw[at : at+2])))
			r := int64(int16(binary.LittleEndian.Uint16(w.raw[at+2 : at+4])))
			first.add(l)
			second.add(r)
			sum := l + r
			// At most 262133 frames from the shared cap; each square is at most 2^32.
			sumSquares += sum * sum
		}
		out = append(out, al.Inputs{"start_frame": start, "end_frame": end,
			"channels": []any{first.output(), second.output()}, "sum_signal_squares": sumSquares})
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}
