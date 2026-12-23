package std

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	al "github.com/dizelbox-netizen/atomloom"
	"regexp"
	"strconv"
	"strings"
)

const savedRasterProfileCap = 256 << 10

func registerSavedRasterProfiles(r *al.Registry) error {
	for _, x := range []struct {
		name, port string
		kind, out  al.Kind
		fn         func(context.Context, al.Inputs) (any, error)
	}{
		{"image.decode_pam_raw_samples", "bytes_base64", al.String, al.Object, savedPAMRead},
		{"image.encode_pam_raw_samples", "image", al.Object, al.String, savedPAMWrite},
		{"image.decode_xbm_bitmap", "text", al.String, al.Object, savedXBMRead},
		{"image.encode_xbm_bitmap", "image", al.Object, al.String, savedXBMWrite},
		{"image.decode_sgi_raw_samples", "bytes_base64", al.String, al.Object, savedSGIRawRead},
		{"image.encode_sgi_raw_samples", "image", al.Object, al.String, savedSGIRawWrite},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: al.Ports{x.port: x.kind}, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedRasterProfileBytes(v any) ([]byte, error) {
	s, ok := v.(string)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > base64.StdEncoding.EncodedLen(savedRasterProfileCap) {
		return nil, al.Reject(al.Limit)
	}
	b, e := base64.StdEncoding.Strict().DecodeString(s)
	if e != nil || base64.StdEncoding.EncodeToString(b) != s {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > savedRasterProfileCap {
		return nil, al.Reject(al.Limit)
	}
	return b, nil
}
func savedRasterProfileOut(ctx context.Context, v any) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	b, e := json.Marshal(v)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > 1<<20 {
		return nil, al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return v, nil
}
func savedRasterProfileEncoded(ctx context.Context, b []byte) (any, error) {
	if len(b) > savedRasterProfileCap {
		return nil, al.Reject(al.Limit)
	}
	return savedRasterProfileOut(ctx, base64.StdEncoding.EncodeToString(b))
}
func savedRasterProfileNum(s string) (int64, bool) {
	n, e := strconv.ParseInt(s, 10, 64)
	return n, e == nil && strconv.FormatInt(n, 10) == s
}
func savedPAMTuple(s string, ch, max int64) bool {
	switch s {
	case "BLACKANDWHITE":
		return ch == 1 && max == 1
	case "BLACKANDWHITE_ALPHA":
		return ch == 2 && max == 1
	case "GRAYSCALE":
		return ch == 1
	case "GRAYSCALE_ALPHA":
		return ch == 2
	case "RGB":
		return ch == 3
	case "RGB_ALPHA":
		return ch == 4
	}
	return false
}
func savedPAMRead(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	if len(in) != 1 {
		return nil, bad
	}
	b, e := savedRasterProfileBytes(in["bytes_base64"])
	if e != nil {
		return nil, e
	}
	at := 0
	line := func() (string, bool) {
		if at >= len(b) {
			return "", false
		}
		n := bytes.IndexByte(b[at:], '\n')
		if n < 0 || n > 4096 {
			return "", false
		}
		s := strings.TrimSuffix(string(b[at:at+n]), "\r")
		at += n + 1
		for _, c := range []byte(s) {
			if c != '\t' && (c < 32 || c > 126) {
				return "", false
			}
		}
		return s, true
	}
	s, ok := line()
	if !ok || s != "P7" {
		return nil, bad
	}
	fields := map[string]string{}
	for i := 0; ; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if i > 64 {
			return nil, al.Reject(al.Limit)
		}
		s, ok := line()
		if !ok {
			return nil, bad
		}
		s, _, _ = strings.Cut(s, "#")
		s = strings.TrimSpace(s)
		if s == "ENDHDR" {
			break
		}
		if s == "" {
			continue
		}
		f := strings.Fields(s)
		if len(f) != 2 {
			return nil, bad
		}
		k, v := f[0], f[1]
		switch k {
		case "WIDTH", "HEIGHT", "DEPTH", "MAXVAL", "TUPLTYPE":
		default:
			return nil, bad
		}
		if _, p := fields[k]; p {
			return nil, bad
		}
		fields[k] = v
	}
	if len(fields) != 5 {
		return nil, bad
	}
	w, wok := savedRasterProfileNum(fields["WIDTH"])
	h, hok := savedRasterProfileNum(fields["HEIGHT"])
	ch, cok := savedRasterProfileNum(fields["DEPTH"])
	max, mok := savedRasterProfileNum(fields["MAXVAL"])
	tuple := fields["TUPLTYPE"]
	if !wok || !hok || !cok || !mok || w < 1 || h < 1 || ch < 1 || ch > 4 || max < 1 || max > 65535 || !savedPAMTuple(tuple, ch, max) {
		return nil, bad
	}
	if w > 65536/h || w*h > 65536/ch {
		return nil, al.Reject(al.Limit)
	}
	width := int64(1)
	if max > 255 {
		width = 2
	}
	if int64(len(b)-at) != w*h*ch*width {
		return nil, bad
	}
	samples := []any{}
	for i := at; i < len(b); i += int(width) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v := int64(b[i])
		if width == 2 {
			v = int64(binary.BigEndian.Uint16(b[i : i+2]))
		}
		if v > max {
			return nil, bad
		}
		samples = append(samples, v)
	}
	return savedRasterProfileOut(ctx, al.Inputs{"width": w, "height": h, "channels": ch, "max_sample": max, "tuple_type": tuple, "samples": samples})
}
func savedPAMWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	im, ok := in["image"].(al.Inputs)
	if !ok || len(in) != 1 || len(im) != 6 {
		return nil, bad
	}
	w, wok := im["width"].(int64)
	h, hok := im["height"].(int64)
	ch, cok := im["channels"].(int64)
	max, mok := im["max_sample"].(int64)
	tuple, tok := im["tuple_type"].(string)
	samples, sok := im["samples"].([]any)
	if !wok || !hok || !cok || !mok || !tok || !sok || w < 1 || h < 1 || ch < 1 || ch > 4 || max < 1 || max > 65535 || !savedPAMTuple(tuple, ch, max) {
		return nil, bad
	}
	if w > 65536/h || w*h > 65536/ch {
		return nil, al.Reject(al.Limit)
	}
	if int64(len(samples)) != w*h*ch {
		return nil, bad
	}
	out := []byte(fmt.Sprintf("P7\nWIDTH %d\nHEIGHT %d\nDEPTH %d\nMAXVAL %d\nTUPLTYPE %s\nENDHDR\n", w, h, ch, max, tuple))
	for _, raw := range samples {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v, ok := raw.(int64)
		if !ok || v < 0 || v > max {
			return nil, bad
		}
		if max <= 255 {
			out = append(out, byte(v))
		} else {
			out = binary.BigEndian.AppendUint16(out, uint16(v))
		}
	}
	return savedRasterProfileEncoded(ctx, out)
}

var savedXBMName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)
var savedXBMHeader = regexp.MustCompile(`^#define[ \t]+([A-Za-z_][A-Za-z0-9_]{0,127})_width[ \t]+([1-9][0-9]*)[ \t]*\n#define[ \t]+([A-Za-z_][A-Za-z0-9_]{0,127})_height[ \t]+([1-9][0-9]*)[ \t]*\nstatic[ \t]+(?:const[ \t]+)?unsigned[ \t]+char[ \t]+([A-Za-z_][A-Za-z0-9_]{0,127})_bits[ \t]*\[[ \t]*\][ \t]*=[ \t\n]*\{`)
var savedXBMByte = regexp.MustCompile(`^0[xX][0-9A-Fa-f]{2}$`)

func savedXBMRead(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	s, ok := in["text"].(string)
	if !ok || len(in) != 1 {
		return nil, bad
	}
	if len(s) > savedRasterProfileCap {
		return nil, al.Reject(al.Limit)
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	for _, c := range []byte(s) {
		if c != '\n' && c != '\t' && (c < 32 || c > 126) {
			return nil, bad
		}
	}
	s = strings.TrimSpace(s)
	m := savedXBMHeader.FindStringSubmatch(s)
	if len(m) != 6 || m[1] != m[3] || m[1] != m[5] {
		return nil, bad
	}
	w, wok := savedRasterProfileNum(m[2])
	h, hok := savedRasterProfileNum(m[4])
	if !wok || !hok || w < 1 || h < 1 {
		return nil, bad
	}
	if w > 65536/h {
		return nil, al.Reject(al.Limit)
	}
	rest := strings.TrimSpace(s[len(m[0]):])
	if !strings.HasSuffix(rest, "};") {
		return nil, bad
	}
	rest = strings.TrimSpace(strings.TrimSuffix(rest, "};"))
	rest = strings.TrimSpace(strings.TrimSuffix(rest, ","))
	parts := strings.Split(rest, ",")
	stride := (w + 7) / 8
	if int64(len(parts)) != stride*h {
		return nil, bad
	}
	data := []byte{}
	for _, raw := range parts {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v := strings.TrimSpace(raw)
		if !savedXBMByte.MatchString(v) {
			return nil, bad
		}
		n, e := strconv.ParseUint(v[2:], 16, 8)
		if e != nil {
			return nil, bad
		}
		data = append(data, byte(n))
	}
	bits := []any{}
	for y := int64(0); y < h; y++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for x := int64(0); x < w; x++ {
			bits = append(bits, int64(data[y*stride+x/8]>>uint(x%8)&1))
		}
		if w%8 != 0 && data[y*stride+stride-1]>>uint(w%8) != 0 {
			return nil, bad
		}
	}
	return savedRasterProfileOut(ctx, al.Inputs{"name": m[1], "width": w, "height": h, "bits": bits})
}
func savedXBMWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	im, ok := in["image"].(al.Inputs)
	if !ok || len(in) != 1 || len(im) != 4 {
		return nil, bad
	}
	name, nok := im["name"].(string)
	w, wok := im["width"].(int64)
	h, hok := im["height"].(int64)
	bits, bok := im["bits"].([]any)
	if !nok || !wok || !hok || !bok || !savedXBMName.MatchString(name) || w < 1 || h < 1 {
		return nil, bad
	}
	if w > 65536/h {
		return nil, al.Reject(al.Limit)
	}
	if int64(len(bits)) != w*h {
		return nil, bad
	}
	data := []byte{}
	for y := int64(0); y < h; y++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var b byte
		for x := int64(0); x < w; x++ {
			n, ok := bits[y*w+x].(int64)
			if !ok || (n != 0 && n != 1) {
				return nil, bad
			}
			b |= byte(n) << uint(x%8)
			if x%8 == 7 || x == w-1 {
				data = append(data, b)
				b = 0
			}
		}
	}
	var out strings.Builder
	fmt.Fprintf(&out, "#define %s_width %d\n#define %s_height %d\nstatic const unsigned char %s_bits[] = {\n", name, w, name, h, name)
	for i, b := range data {
		if i > 0 {
			out.WriteString(",")
		}
		if i%12 == 0 {
			if i > 0 {
				out.WriteByte('\n')
			}
			out.WriteString("  ")
		} else {
			out.WriteByte(' ')
		}
		fmt.Fprintf(&out, "0x%02x", b)
	}
	out.WriteString("\n};\n")
	if out.Len() > savedRasterProfileCap {
		return nil, al.Reject(al.Limit)
	}
	return savedRasterProfileOut(ctx, out.String())
}
func savedSGIRawRead(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	if len(in) != 1 {
		return nil, bad
	}
	b, e := savedRasterProfileBytes(in["bytes_base64"])
	if e != nil {
		return nil, e
	}
	if len(b) < 512 || binary.BigEndian.Uint16(b[:2]) != 474 || b[2] != 0 || (b[3] != 1 && b[3] != 2) {
		return nil, bad
	}
	width := int64(b[3])
	u := binary.BigEndian.Uint16
	U := binary.BigEndian.Uint32
	dim, w, h, ch := u(b[4:6]), int64(u(b[6:8])), int64(u(b[8:10])), int64(u(b[10:12]))
	min, max := int64(U(b[12:16])), int64(U(b[16:20]))
	if w < 1 || h < 1 || ch < 1 || ch > 4 || ch == 1 && dim != 2 || ch > 1 && dim != 3 || min < 0 || max < min || max >= 1<<uint(8*width) || U(b[20:24]) != 0 || U(b[104:108]) != 0 {
		return nil, bad
	}
	for _, v := range b[108:512] {
		if v != 0 {
			return nil, bad
		}
	}
	if w > 65536/h || w*h > 65536/ch {
		return nil, al.Reject(al.Limit)
	}
	if int64(len(b)-512) != w*h*ch*width {
		return nil, bad
	}
	out := make([]any, w*h*ch)
	at := 512
	for c := int64(0); c < ch; c++ {
		for y := h - 1; y >= 0; y-- {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			for x := int64(0); x < w; x++ {
				v := int64(b[at])
				if width == 2 {
					v = int64(u(b[at : at+2]))
				}
				at += int(width)
				if v < min || v > max {
					return nil, bad
				}
				out[(y*w+x)*ch+c] = v
			}
		}
	}
	return savedRasterProfileOut(ctx, al.Inputs{"width": w, "height": h, "channels": ch, "bytes_per_channel": width, "min_sample": min, "max_sample": max, "samples": out})
}
func savedSGIRawWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	im, ok := in["image"].(al.Inputs)
	if !ok || len(in) != 1 || len(im) != 7 {
		return nil, bad
	}
	w, wok := im["width"].(int64)
	h, hok := im["height"].(int64)
	ch, cok := im["channels"].(int64)
	width, bok := im["bytes_per_channel"].(int64)
	min, mok := im["min_sample"].(int64)
	max, xok := im["max_sample"].(int64)
	samples, sok := im["samples"].([]any)
	if !wok || !hok || !cok || !bok || !mok || !xok || !sok || w < 1 || w > 65535 || h < 1 || h > 65535 || ch < 1 || ch > 4 || (width != 1 && width != 2) || min < 0 || max < min || max >= 1<<uint(8*width) {
		return nil, bad
	}
	if w > 65536/h || w*h > 65536/ch {
		return nil, al.Reject(al.Limit)
	}
	if int64(len(samples)) != w*h*ch {
		return nil, bad
	}
	out := make([]byte, 512)
	u := binary.BigEndian.PutUint16
	U := binary.BigEndian.PutUint32
	u(out[:2], 474)
	out[3] = byte(width)
	dim := uint16(3)
	if ch == 1 {
		dim = 2
	}
	u(out[4:6], dim)
	u(out[6:8], uint16(w))
	u(out[8:10], uint16(h))
	u(out[10:12], uint16(ch))
	U(out[12:16], uint32(min))
	U(out[16:20], uint32(max))
	for c := int64(0); c < ch; c++ {
		for y := h - 1; y >= 0; y-- {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			for x := int64(0); x < w; x++ {
				v, ok := samples[(y*w+x)*ch+c].(int64)
				if !ok || v < min || v > max {
					return nil, bad
				}
				if width == 1 {
					out = append(out, byte(v))
				} else {
					out = binary.BigEndian.AppendUint16(out, uint16(v))
				}
			}
		}
	}
	return savedRasterProfileEncoded(ctx, out)
}
