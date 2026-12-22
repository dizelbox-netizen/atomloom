package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func wavTestPCM16(channels, rate int, samples []int16) []byte {
	b := make([]byte, 44+len(samples)*2)
	copy(b, "RIFF")
	copy(b[8:], "WAVEfmt ")
	copy(b[36:], "data")
	u32 := func(i, v int) { binary.LittleEndian.PutUint32(b[i:], uint32(v)) }
	u16 := func(i, v int) { binary.LittleEndian.PutUint16(b[i:], uint16(v)) }
	u32(4, len(b)-8)
	u32(16, 16)
	u16(20, 1)
	u16(22, channels)
	u32(24, rate)
	u32(28, rate*channels*2)
	u16(32, channels*2)
	u16(34, 16)
	u32(40, len(samples)*2)
	for i, n := range samples {
		u16(44+i*2, int(n))
	}
	return b
}

func TestWAVPCM16(t *testing.T) {
	r := new(al.Registry)
	if e := registerWAVPCM16(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	encode := base64.StdEncoding.EncodeToString
	info := func(text string) (any, error) {
		return c.Invoke(context.Background(), "audio.wav_pcm16_info@1.0.0", al.Inputs{"data": text}, al.Limits{})
	}
	clip := func(text string, start, end int64) (any, error) {
		return c.Invoke(context.Background(), "audio.wav_pcm16_clip@1.0.0", al.Inputs{"data": text, "start_frame": start, "end_frame": end}, al.Limits{})
	}
	for _, ch := range []int{1, 2} {
		samples := []int16{-32768, 32767, -500, 0, 12, -12}
		data := wavTestPCM16(ch, 48000, samples)
		text := encode(data)
		want := al.Inputs{"channels": int64(ch), "rate_hz": int64(48000), "frames": int64(len(samples) / ch), "bits_per_sample": int64(16)}
		got, e := info(text)
		if e != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("info = %v / %v", got, e)
		}
		got, e = clip(text, 1, 2)
		if e != nil || got != encode(wavTestPCM16(ch, 48000, samples[ch:2*ch])) {
			t.Fatalf("clip = %v / %v", got, e)
		}
		got, e = clip(text, 0, int64(len(samples)/ch))
		if e != nil || got != text {
			t.Fatalf("full clip altered data: %v", e)
		}
		for _, bad := range [][2]int64{{-1, 1}, {1, 1}, {2, 1}, {0, 1<<63 - 1}} {
			if v, e := clip(text, bad[0], bad[1]); v != nil || !al.Is(e, al.Invalid) {
				t.Fatalf("range %v: %v / %v", bad, v, e)
			}
		}
	}
	blank := encode(wavTestPCM16(1, 8000, nil))
	if v, e := info(blank); e != nil || v.(al.Inputs)["frames"] != int64(0) {
		t.Fatalf("blank info %v / %v", v, e)
	}
	if v, e := clip(blank, 0, 1); v != nil || !al.Is(e, al.Invalid) {
		t.Fatalf("blank clip %v / %v", v, e)
	}
	valid := wavTestPCM16(1, 8000, []int16{1, 2})
	corrupt := func(at int, b byte) string { out := append([]byte{}, valid...); out[at] = b; return encode(out) }
	for _, bad := range []string{
		encode(valid[:43]), encode(valid[:len(valid)-1]), encode(append(append([]byte{}, valid...), 0)),
		corrupt(0, 'R'+1), corrupt(4, 0), corrupt(8, 'U'), corrupt(12, 'J'), corrupt(16, 18),
		corrupt(20, 3), corrupt(22, 0), corrupt(28, 0), corrupt(32, 3), corrupt(34, 8),
		corrupt(36, 'L'), corrupt(40, 3), encode(valid) + "\n",
		encode(wavTestPCM16(2, 48000, []int16{1})), encode(wavTestPCM16(1, 7999, []int16{1})),
	} {
		if v, e := info(bad); v != nil || !al.Is(e, al.Invalid) {
			t.Fatalf("malformed input has result %v / %v", v, e)
		}
	}
	exact := wavTestPCM16(1, 192000, make([]int16, (wavPCM16MaxBytes-44)/2))
	if w, e := parseWAVPCM16(encode(exact)); e != nil || len(w.raw) != wavPCM16MaxBytes {
		t.Fatalf("exact size limit: %v", e)
	}
	if _, e := parseWAVPCM16(encode(append(exact, 0, 0))); !al.Is(e, al.Limit) {
		t.Fatalf("size limit: %v", e)
	}
}
