package std

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerSavedCUEY4M(r *al.Registry) error {
	for _, p := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"encoding.base45_encode_bytes", al.Ports{"data": al.String}, al.String, savedBase45Encode},
		{"encoding.base45_decode_bytes", al.Ports{"text": al.String}, al.String, savedBase45Decode},
		{"file.decode_cue_audio_sheet", al.Ports{"text": al.String}, al.Object, savedCUERead},
		{"file.encode_cue_audio_sheet", al.Ports{"sheet": al.Object}, al.String, savedCUEWrite},
		{"file.decode_y4m_420_frames", al.Ports{"data": al.String}, al.Object, savedY4MRead},
		{"file.encode_y4m_420_frames", al.Ports{"video": al.Object}, al.String, savedY4MWrite},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: p.name, Version: "1.0.0", Inputs: p.ports, Output: p.out, Effect: al.Pure}, Apply: p.fn}); e != nil {
			return e
		}
	}
	return nil
}

const savedBase45Alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ $%*+-./:"

func savedBase45Encode(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	b, e := savedLegacyWriterBytes(in["data"])
	if e != nil {
		return nil, e
	}
	var out strings.Builder
	out.Grow((len(b)/2)*3 + 2*(len(b)%2))
	for len(b) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n := int(b[0])
		count := 2
		if len(b) > 1 {
			n = n*256 + int(b[1])
			count = 3
			b = b[2:]
		} else {
			b = b[1:]
		}
		for i := 0; i < count; i++ {
			out.WriteByte(savedBase45Alphabet[n%45])
			n /= 45
		}
	}
	return savedLegacyWriterOut(ctx, out.String())
}
func savedBase45Decode(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	s, ok := in["text"].(string)
	if !ok || len(in) != 1 || len(s)%3 == 1 {
		return nil, bad
	}
	if len(s) > savedLegacyWriterCap/2*3 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]byte, 0, len(s)/3*2+1)
	for len(s) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		count := 3
		if len(s) == 2 {
			count = 2
		}
		n, m := 0, 1
		for i := 0; i < count; i++ {
			v := strings.IndexByte(savedBase45Alphabet, s[i])
			if v < 0 {
				return nil, bad
			}
			n += v * m
			m *= 45
		}
		if count == 3 {
			if n > 65535 {
				return nil, bad
			}
			out = append(out, byte(n>>8), byte(n))
		} else {
			if n > 255 {
				return nil, bad
			}
			out = append(out, byte(n))
		}
		s = s[count:]
	}
	return savedLegacyWriterEncoded(ctx, out)
}
func savedCUEName(s string) bool {
	if s == "" || len(s) > 4096 || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if r < 32 || r == 127 || r == '"' || r == '\uFFFD' {
			return false
		}
	}
	return true
}
func savedCUEType(s string) bool { return s == "WAVE" || s == "MP3" || s == "AIFF" }
func savedCUETwo(s string) (int64, bool) {
	if len(s) != 2 || s[0] < '0' || s[0] > '9' || s[1] < '0' || s[1] > '9' {
		return 0, false
	}
	return int64(s[0]-'0')*10 + int64(s[1]-'0'), true
}
func savedCUERead(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	s, ok := in["text"].(string)
	if !ok || len(in) != 1 {
		return nil, bad
	}
	if len(s) > savedLegacyWriterCap {
		return nil, al.Reject(al.Limit)
	}
	if !strings.HasSuffix(s, "\n") {
		return nil, bad
	}
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	if len(lines) < 3 || len(lines)%2 == 0 || len(lines) > 199 {
		return nil, bad
	}
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	file := lines[0]
	if !strings.HasPrefix(file, "FILE \"") {
		return nil, bad
	}
	name, typ, ok := strings.Cut(file[6:], "\" ")
	if !ok || !savedCUEName(name) || !savedCUEType(typ) {
		return nil, bad
	}
	rows := []any{}
	prev := int64(-1)
	for i := 1; i < len(lines); i += 2 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		t := strings.TrimLeft(lines[i], " \t")
		if !strings.HasPrefix(t, "TRACK ") || !strings.HasSuffix(t, " AUDIO") || len(t) != 14 {
			return nil, bad
		}
		track, ok := savedCUETwo(t[6:8])
		if !ok || track != int64(len(rows)+1) {
			return nil, bad
		}
		ix := strings.TrimLeft(lines[i+1], " \t")
		if len(ix) != 17 || !strings.HasPrefix(ix, "INDEX 01 ") || ix[11] != ':' || ix[14] != ':' {
			return nil, bad
		}
		mm, a := savedCUETwo(ix[9:11])
		ss, b := savedCUETwo(ix[12:14])
		ff, c := savedCUETwo(ix[15:17])
		frame := (mm*60+ss)*75 + ff
		if !a || !b || !c || ss >= 60 || ff >= 75 || frame <= prev {
			return nil, bad
		}
		prev = frame
		rows = append(rows, al.Inputs{"track": track, "start_frame": frame})
	}
	return savedLegacyWriterOut(ctx, al.Inputs{"filename": name, "file_type": typ, "tracks": rows})
}
func savedCUEWrite(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	m, ok := in["sheet"].(al.Inputs)
	if !ok || len(in) != 1 || len(m) != 3 {
		return nil, bad
	}
	name, nok := m["filename"].(string)
	typ, tok := m["file_type"].(string)
	rows, rok := m["tracks"].([]any)
	if !nok || !tok || !rok || !savedCUEName(name) || !savedCUEType(typ) || len(rows) < 1 || len(rows) > 99 {
		return nil, bad
	}
	var b strings.Builder
	fmt.Fprintf(&b, "FILE \"%s\" %s\n", name, typ)
	prev := int64(-1)
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != 2 {
			return nil, bad
		}
		t, tok := row["track"].(int64)
		f, fok := row["start_frame"].(int64)
		if !tok || !fok || t != int64(i+1) || f <= prev || f >= 100*60*75 {
			return nil, bad
		}
		prev = f
		fmt.Fprintf(&b, "  TRACK %02d AUDIO\n    INDEX 01 %02d:%02d:%02d\n", t, f/(60*75), (f/75)%60, f%75)
	}
	return savedLegacyWriterText(ctx, b.String())
}
func savedY4MNumber(s string) (int64, bool) {
	n, e := strconv.ParseInt(s, 10, 64)
	return n, e == nil && n >= 0 && n <= 1000000 && strconv.FormatInt(n, 10) == s
}
func savedY4MRatio(s string) (int64, int64, bool) {
	a, b, ok := strings.Cut(s, ":")
	x, xok := savedY4MNumber(a)
	y, yok := savedY4MNumber(b)
	return x, y, ok && xok && yok
}
func savedY4MDims(w, h int64) (int, bool) {
	if w < 2 || h < 2 || w%2 != 0 || h%2 != 0 || w > savedLegacyWriterCap/h || w*h > savedLegacyWriterCap/3*2 {
		return 0, false
	}
	return int(w * h), true
}
func savedY4MRead(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, bad
	}
	data, e := savedLegacyWriterBytes(in["data"])
	if e != nil {
		return nil, e
	}
	i := bytes.IndexByte(data, '\n')
	if i < 0 || i > 256 {
		return nil, bad
	}
	head := strings.Split(string(data[:i]), " ")
	data = data[i+1:]
	if len(head) != 7 || head[0] != "YUV4MPEG2" {
		return nil, bad
	}
	tags := map[byte]string{}
	for _, s := range head[1:] {
		if len(s) < 2 {
			return nil, bad
		}
		if _, ok := tags[s[0]]; ok {
			return nil, bad
		}
		tags[s[0]] = s[1:]
	}
	if tags['I'] != "p" || tags['C'] != "420jpeg" {
		return nil, bad
	}
	w, wok := savedY4MNumber(tags['W'])
	h, hok := savedY4MNumber(tags['H'])
	fn, fd, fok := savedY4MRatio(tags['F'])
	an, ad, aok := savedY4MRatio(tags['A'])
	if !wok || !hok || !fok || !aok || fn == 0 || fd == 0 || (an == 0) != (ad == 0) {
		return nil, bad
	}
	y, ok := savedY4MDims(w, h)
	if !ok {
		return nil, bad
	}
	frames := []any{}
	c := y / 4
	for len(data) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(frames) >= 1024 {
			return nil, al.Reject(al.Limit)
		}
		if !bytes.HasPrefix(data, []byte("FRAME\n")) || len(data) < 6+y+2*c {
			return nil, bad
		}
		data = data[6:]
		frames = append(frames, al.Inputs{"y_base64": base64.StdEncoding.EncodeToString(data[:y]), "u_base64": base64.StdEncoding.EncodeToString(data[y : y+c]), "v_base64": base64.StdEncoding.EncodeToString(data[y+c : y+2*c])})
		data = data[y+2*c:]
	}
	return savedLegacyWriterOut(ctx, al.Inputs{"width": w, "height": h, "frame_rate_numerator": fn, "frame_rate_denominator": fd, "aspect_numerator": an, "aspect_denominator": ad, "frames": frames})
}
func savedY4MWrite(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	m, ok := in["video"].(al.Inputs)
	if !ok || len(in) != 1 || len(m) != 7 {
		return nil, bad
	}
	w, wok := m["width"].(int64)
	h, hok := m["height"].(int64)
	fn, fok := m["frame_rate_numerator"].(int64)
	fd, dok := m["frame_rate_denominator"].(int64)
	an, aok := m["aspect_numerator"].(int64)
	ad, adok := m["aspect_denominator"].(int64)
	frames, rok := m["frames"].([]any)
	if !wok || !hok || !fok || !dok || !aok || !adok || !rok || fn < 1 || fn > 1000000 || fd < 1 || fd > 1000000 || an < 0 || an > 1000000 || ad < 0 || ad > 1000000 || (an == 0) != (ad == 0) || len(frames) > 1024 {
		return nil, bad
	}
	y, ok := savedY4MDims(w, h)
	if !ok {
		return nil, bad
	}
	c := y / 4
	b := []byte(fmt.Sprintf("YUV4MPEG2 W%d H%d F%d:%d Ip A%d:%d C420jpeg\n", w, h, fn, fd, an, ad))
	for _, raw := range frames {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != 3 {
			return nil, bad
		}
		if len(b)+6+y+2*c > savedLegacyWriterCap {
			return nil, al.Reject(al.Limit)
		}
		b = append(b, "FRAME\n"...)
		for i, k := range []string{"y_base64", "u_base64", "v_base64"} {
			v, e := savedLegacyWriterBytes(row[k])
			if e != nil {
				return nil, e
			}
			n := c
			if i == 0 {
				n = y
			}
			if len(v) != n {
				return nil, bad
			}
			b = append(b, v...)
		}
	}
	return savedLegacyWriterEncoded(ctx, b)
}
