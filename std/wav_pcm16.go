package std

import (
	"encoding/base64"
	"encoding/binary"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	wavPCM16MaxBytes    = 1 << 20
	wavPCM16HeaderBytes = 44
)

var wavPCM16Base64 = base64.StdEncoding.Strict()

type wavPCM16 struct {
	raw                    []byte
	channels, rate, frames int64
}

func registerWAVPCM16(r *al.Registry) error {
	if e := add(r, "audio.wav_pcm16_info", al.Ports{"data": al.String}, al.Object, wavPCM16Info); e != nil {
		return e
	}
	return add(r, "audio.wav_pcm16_clip", al.Ports{"data": al.String, "start_frame": al.Int, "end_frame": al.Int}, al.String, wavPCM16Clip)
}

// This fixed-offset layout is a narrow canonical profile: no unknown
// chunks, fmt extensions, padding, trailing bytes, or metadata.
func parseWAVPCM16(text string) (wavPCM16, error) {
	var bad wavPCM16
	if len(text) > wavPCM16Base64.EncodedLen(wavPCM16MaxBytes) {
		return bad, al.Reject(al.Limit)
	}
	raw, e := wavPCM16Base64.DecodeString(text)
	if e != nil || wavPCM16Base64.EncodeToString(raw) != text {
		return bad, al.Reject(al.Invalid)
	}
	if len(raw) > wavPCM16MaxBytes {
		return bad, al.Reject(al.Limit)
	}
	if len(raw) < wavPCM16HeaderBytes {
		return bad, al.Reject(al.Invalid)
	}
	u32 := func(i int) int64 { return int64(binary.LittleEndian.Uint32(raw[i : i+4])) }
	u16 := func(i int) int64 { return int64(binary.LittleEndian.Uint16(raw[i : i+2])) }
	if string(raw[0:4]) != "RIFF" || u32(4) != int64(len(raw)-8) || string(raw[8:12]) != "WAVE" ||
		string(raw[12:16]) != "fmt " || u32(16) != 16 || u16(20) != 1 || string(raw[36:40]) != "data" ||
		u32(40) != int64(len(raw)-wavPCM16HeaderBytes) {
		return bad, al.Reject(al.Invalid)
	}
	channels, rate := u16(22), u32(24)
	frame := channels * 2
	if (channels != 1 && channels != 2) || rate < 8000 || rate > 192000 ||
		u16(34) != 16 || u16(32) != frame || u32(28) != rate*frame || u32(40)%frame != 0 {
		return bad, al.Reject(al.Invalid)
	}
	return wavPCM16{raw: raw, channels: channels, rate: rate, frames: u32(40) / frame}, nil
}

func wavPCM16Info(in al.Inputs) (any, error) {
	w, e := parseWAVPCM16(in["data"].(string))
	if e != nil {
		return nil, e
	}
	return al.Inputs{"channels": w.channels, "rate_hz": w.rate, "frames": w.frames, "bits_per_sample": int64(16)}, nil
}

func wavPCM16Clip(in al.Inputs) (any, error) {
	w, e := parseWAVPCM16(in["data"].(string))
	if e != nil {
		return nil, e
	}
	start, end := in["start_frame"].(int64), in["end_frame"].(int64)
	if start < 0 || end <= start || end > w.frames {
		return nil, al.Reject(al.Invalid)
	}
	step := int(w.channels) * 2
	lo, hi := wavPCM16HeaderBytes+int(start)*step, wavPCM16HeaderBytes+int(end)*step
	out := make([]byte, wavPCM16HeaderBytes+hi-lo)
	copy(out, w.raw[:wavPCM16HeaderBytes])
	copy(out[wavPCM16HeaderBytes:], w.raw[lo:hi])
	binary.LittleEndian.PutUint32(out[4:8], uint32(len(out)-8))
	binary.LittleEndian.PutUint32(out[40:44], uint32(hi-lo))
	return wavPCM16Base64.EncodeToString(out), nil
}
