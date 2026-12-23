package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"sort"
)

const savedRasterAudioCap = 256 << 10

func registerSavedRasterAudio(r *al.Registry) error {
	for _, x := range []struct {
		name, port string
		kind, out  al.Kind
		fn         func(context.Context, al.Inputs) (any, error)
	}{
		{"image.decode_pcx_rgb24", "bytes_base64", al.String, al.Object, savedPCXRead},
		{"image.encode_pcx_rgb24", "image", al.Object, al.String, savedPCXWrite},
		{"image.decode_tiff_uncompressed_samples", "bytes_base64", al.String, al.Object, savedTIFFRead},
		{"image.encode_tiff_uncompressed_samples", "image", al.Object, al.String, savedTIFFWrite},
		{"file.decode_caf_pcm16_samples", "bytes_base64", al.String, al.Object, savedCAFRead},
		{"file.encode_caf_pcm16_samples", "audio", al.Object, al.String, savedCAFWrite},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: al.Ports{x.port: x.kind}, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedRasterAudioBytes(v any) ([]byte, error) {
	s, ok := v.(string)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > base64.StdEncoding.EncodedLen(savedRasterAudioCap) {
		return nil, al.Reject(al.Limit)
	}
	b, e := base64.StdEncoding.Strict().DecodeString(s)
	if e != nil || base64.StdEncoding.EncodeToString(b) != s {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > savedRasterAudioCap {
		return nil, al.Reject(al.Limit)
	}
	return b, nil
}
func savedRasterAudioOut(ctx context.Context, v any) (any, error) {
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
func savedRasterAudioEncoded(ctx context.Context, b []byte) (any, error) {
	if len(b) > savedRasterAudioCap {
		return nil, al.Reject(al.Limit)
	}
	return savedRasterAudioOut(ctx, base64.StdEncoding.EncodeToString(b))
}
func savedPCXRead(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	if len(in) != 1 {
		return nil, bad
	}
	b, e := savedRasterAudioBytes(in["bytes_base64"])
	if e != nil {
		return nil, e
	}
	if len(b) < 128 || b[0] != 10 || b[1] != 5 || b[2] != 1 || b[3] != 8 || b[65] != 3 {
		return nil, bad
	}
	u := binary.LittleEndian.Uint16
	x0, y0, x1, y1 := int64(u(b[4:6])), int64(u(b[6:8])), int64(u(b[8:10])), int64(u(b[10:12]))
	w, h := x1-x0+1, y1-y0+1
	stride := int64(u(b[66:68]))
	if w < 1 || h < 1 || stride < w || stride%2 != 0 {
		return nil, bad
	}
	if w > 65536/h || w*h > 65536/3 || stride > savedRasterAudioCap/(h*3) {
		return nil, al.Reject(al.Limit)
	}
	data := b[128:]
	out := make([]byte, w*h*3)
	for y := int64(0); y < h; y++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for p := int64(0); p < 3; p++ {
			for x := int64(0); x < stride; {
				if len(data) == 0 {
					return nil, bad
				}
				v := data[0]
				data = data[1:]
				count := int64(1)
				if v >= 0xc0 {
					count = int64(v & 0x3f)
					if count == 0 || len(data) == 0 {
						return nil, bad
					}
					v = data[0]
					data = data[1:]
				}
				if count > stride-x {
					return nil, bad
				}
				for j := int64(0); j < count; j++ {
					if x+j < w {
						out[(y*w+x+j)*3+p] = v
					}
				}
				x += count
			}
		}
	}
	if len(data) != 0 {
		return nil, bad
	}
	return savedRasterAudioOut(ctx, al.Inputs{"width": w, "height": h, "rgb_base64": base64.StdEncoding.EncodeToString(out)})
}
func savedPCXWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	im, ok := in["image"].(al.Inputs)
	if !ok || len(in) != 1 || len(im) != 3 {
		return nil, bad
	}
	w, wok := im["width"].(int64)
	h, hok := im["height"].(int64)
	if !wok || !hok || w < 1 || h < 1 {
		return nil, bad
	}
	if w > 65536/h || w*h > 65536/3 {
		return nil, al.Reject(al.Limit)
	}
	rgb, e := savedRasterAudioBytes(im["rgb_base64"])
	if e != nil {
		return nil, e
	}
	if int64(len(rgb)) != w*h*3 {
		return nil, bad
	}
	stride := (w + 1) &^ int64(1)
	out := make([]byte, 128)
	out[0], out[1], out[2], out[3], out[65] = 10, 5, 1, 8, 3
	u := binary.LittleEndian.PutUint16
	u(out[8:10], uint16(w-1))
	u(out[10:12], uint16(h-1))
	u(out[66:68], uint16(stride))
	u(out[68:70], 1)
	for y := int64(0); y < h; y++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for p := int64(0); p < 3; p++ {
			val := func(x int64) byte {
				if x >= w {
					return 0
				}
				return rgb[(y*w+x)*3+p]
			}
			for x := int64(0); x < stride; {
				v := val(x)
				n := int64(1)
				for x+n < stride && n < 63 && val(x+n) == v {
					n++
				}
				if n > 1 || v >= 0xc0 {
					out = append(out, 0xc0|byte(n))
				}
				out = append(out, v)
				x += n
			}
		}
		if len(out) > savedRasterAudioCap {
			return nil, al.Reject(al.Limit)
		}
	}
	return savedRasterAudioEncoded(ctx, out)
}

type savedRasterSpan struct{ a, b uint64 }

func savedTIFFRead(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	if len(in) != 1 {
		return nil, bad
	}
	b, e := savedRasterAudioBytes(in["bytes_base64"])
	if e != nil {
		return nil, e
	}
	if len(b) < 14 {
		return nil, bad
	}
	var order binary.ByteOrder
	endian := "little"
	switch string(b[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
		endian = "big"
	default:
		return nil, bad
	}
	if order.Uint16(b[2:4]) != 42 {
		return nil, bad
	}
	off := uint64(order.Uint32(b[4:8]))
	if off < 8 || off+2 > uint64(len(b)) || off%2 != 0 {
		return nil, bad
	}
	n := uint64(order.Uint16(b[off : off+2]))
	end := off + 2 + 12*n + 4
	if n < 9 || n > 10 || end > uint64(len(b)) || order.Uint32(b[end-4:end]) != 0 {
		return nil, bad
	}
	spans := []savedRasterSpan{{0, 8}, {off, end}}
	vals := map[uint16]uint64{}
	bits := []uint64{}
	seen := map[uint16]bool{}
	for i := uint64(0); i < n; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p := off + 2 + 12*i
		r := b[p : p+12]
		tag, typ, count := order.Uint16(r[:2]), order.Uint16(r[2:4]), order.Uint32(r[4:8])
		if seen[tag] {
			return nil, bad
		}
		seen[tag] = true
		if tag == 258 {
			if typ != 3 || (count != 1 && count != 3) {
				return nil, bad
			}
			if count == 1 {
				bits = append(bits, uint64(order.Uint16(r[8:10])))
				if r[10] != 0 || r[11] != 0 {
					return nil, bad
				}
			} else {
				bo := uint64(order.Uint32(r[8:12]))
				if bo < 8 || bo%2 != 0 || bo+6 > uint64(len(b)) {
					return nil, bad
				}
				spans = append(spans, savedRasterSpan{bo, bo + 6})
				for j := uint64(0); j < 6; j += 2 {
					bits = append(bits, uint64(order.Uint16(b[bo+j:bo+j+2])))
				}
			}
			continue
		}
		switch tag {
		case 256, 257, 259, 262, 273, 277, 278, 279, 284:
		default:
			return nil, bad
		}
		if count != 1 {
			return nil, bad
		}
		switch typ {
		case 3:
			if r[10] != 0 || r[11] != 0 {
				return nil, bad
			}
			vals[tag] = uint64(order.Uint16(r[8:10]))
		case 4:
			vals[tag] = uint64(order.Uint32(r[8:12]))
		default:
			return nil, bad
		}
	}
	for _, tag := range []uint16{256, 257, 258, 259, 262, 273, 277, 278, 279} {
		if !seen[tag] {
			return nil, bad
		}
	}
	w, h, ch := vals[256], vals[257], vals[277]
	if w == 0 || h == 0 || (ch != 1 && ch != 3) || vals[259] != 1 || ch == 1 && vals[262] != 1 || ch == 3 && vals[262] != 2 || vals[278] < h || seen[284] && vals[284] != 1 || uint64(len(bits)) != ch {
		return nil, bad
	}
	for _, v := range bits {
		if v != 8 {
			return nil, bad
		}
	}
	if w > 65536/h || w*h > 65536/ch {
		return nil, al.Reject(al.Limit)
	}
	size := w * h * ch
	start := vals[273]
	if vals[279] != size || start < 8 || start+size > uint64(len(b)) {
		return nil, bad
	}
	spans = append(spans, savedRasterSpan{start, start + size})
	sort.Slice(spans, func(i, j int) bool { return spans[i].a < spans[j].a })
	at := uint64(0)
	for _, s := range spans {
		if s.a < at {
			return nil, bad
		}
		for _, c := range b[at:s.a] {
			if c != 0 {
				return nil, bad
			}
		}
		at = s.b
	}
	for _, c := range b[at:] {
		if c != 0 {
			return nil, bad
		}
	}
	return savedRasterAudioOut(ctx, al.Inputs{"width": int64(w), "height": int64(h), "channels": int64(ch), "endian": endian, "samples_base64": base64.StdEncoding.EncodeToString(b[start : start+size])})
}
func savedTIFFWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	im, ok := in["image"].(al.Inputs)
	if len(in) != 1 || !ok || len(im) != 5 {
		return nil, bad
	}
	w, wok := im["width"].(int64)
	h, hok := im["height"].(int64)
	ch, cok := im["channels"].(int64)
	endian, eok := im["endian"].(string)
	if !wok || !hok || !cok || !eok || w < 1 || h < 1 || (ch != 1 && ch != 3) {
		return nil, bad
	}
	if w > 65536/h || w*h > 65536/ch {
		return nil, al.Reject(al.Limit)
	}
	samples, e := savedRasterAudioBytes(im["samples_base64"])
	if e != nil {
		return nil, e
	}
	if int64(len(samples)) != w*h*ch {
		return nil, bad
	}
	var order binary.ByteOrder
	magic := "II"
	switch endian {
	case "little":
		order = binary.LittleEndian
	case "big":
		order = binary.BigEndian
		magic = "MM"
	default:
		return nil, bad
	}
	const ifdEnd = 8 + 2 + 10*12 + 4
	start := ifdEnd
	photo := uint32(1)
	if ch == 3 {
		start += 6
		photo = 2
	}
	out := make([]byte, start)
	copy(out, magic)
	order.PutUint16(out[2:4], 42)
	order.PutUint32(out[4:8], 8)
	order.PutUint16(out[8:10], 10)
	type entry struct {
		tag, typ     uint16
		count, value uint32
	}
	entries := []entry{{256, 4, 1, uint32(w)}, {257, 4, 1, uint32(h)}, {258, 3, uint32(ch), 8}, {259, 3, 1, 1}, {262, 3, 1, photo}, {273, 4, 1, uint32(start)}, {277, 3, 1, uint32(ch)}, {278, 4, 1, uint32(h)}, {279, 4, 1, uint32(len(samples))}, {284, 3, 1, 1}}
	if ch == 3 {
		entries[2].value = ifdEnd
		for i := ifdEnd; i < start; i += 2 {
			order.PutUint16(out[i:i+2], 8)
		}
	}
	for i, r := range entries {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p := 10 + 12*i
		order.PutUint16(out[p:p+2], r.tag)
		order.PutUint16(out[p+2:p+4], r.typ)
		order.PutUint32(out[p+4:p+8], r.count)
		if r.typ == 3 && r.count == 1 {
			order.PutUint16(out[p+8:p+10], uint16(r.value))
		} else {
			order.PutUint32(out[p+8:p+12], r.value)
		}
	}
	out = append(out, samples...)
	return savedRasterAudioEncoded(ctx, out)
}
func savedCAFRead(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	if len(in) != 1 {
		return nil, bad
	}
	b, e := savedRasterAudioBytes(in["bytes_base64"])
	if e != nil {
		return nil, e
	}
	if len(b) < 68 || string(b[:4]) != "caff" || binary.BigEndian.Uint16(b[4:6]) != 1 || binary.BigEndian.Uint16(b[6:8]) != 0 || string(b[8:12]) != "desc" || binary.BigEndian.Uint64(b[12:20]) != 32 || string(b[28:32]) != "lpcm" || string(b[52:56]) != "data" {
		return nil, bad
	}
	rate := math.Float64frombits(binary.BigEndian.Uint64(b[20:28]))
	if math.IsNaN(rate) || math.IsInf(rate, 0) || rate < 1 || rate > 384000 || rate != math.Trunc(rate) {
		return nil, bad
	}
	flags := binary.BigEndian.Uint32(b[32:36])
	var order binary.ByteOrder
	endian := "big"
	switch flags {
	case 0:
		order = binary.BigEndian
	case 2:
		order = binary.LittleEndian
		endian = "little"
	default:
		return nil, bad
	}
	ch := uint64(binary.BigEndian.Uint32(b[44:48]))
	size := binary.BigEndian.Uint64(b[56:64])
	if ch < 1 || ch > 8 || uint64(binary.BigEndian.Uint32(b[36:40])) != 2*ch || binary.BigEndian.Uint32(b[40:44]) != 1 || binary.BigEndian.Uint32(b[48:52]) != 16 || size < 4 || size != uint64(len(b)-64) || binary.BigEndian.Uint32(b[64:68]) != 0 || (size-4)%(2*ch) != 0 {
		return nil, bad
	}
	frames := (size - 4) / (2 * ch)
	if frames*ch > 16384 {
		return nil, al.Reject(al.Limit)
	}
	samples := []any{}
	for i := 68; i < len(b); i += 2 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		samples = append(samples, int64(int16(order.Uint16(b[i:i+2]))))
	}
	return savedRasterAudioOut(ctx, al.Inputs{"endian": endian, "channels": int64(ch), "frames": int64(frames), "sample_rate": int64(rate), "samples": samples})
}
func savedCAFWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	a, ok := in["audio"].(al.Inputs)
	if !ok || len(in) != 1 || len(a) != 5 {
		return nil, bad
	}
	endian, eok := a["endian"].(string)
	ch, cok := a["channels"].(int64)
	frames, fok := a["frames"].(int64)
	rate, rok := a["sample_rate"].(int64)
	samples, sok := a["samples"].([]any)
	if !eok || !cok || !fok || !rok || !sok || ch < 1 || ch > 8 || frames < 0 || rate < 1 || rate > 384000 {
		return nil, bad
	}
	if frames > 16384 || len(samples) > 16384 {
		return nil, al.Reject(al.Limit)
	}
	if int64(len(samples)) != frames*ch {
		return nil, bad
	}
	var order binary.ByteOrder
	flags := uint32(0)
	switch endian {
	case "big":
		order = binary.BigEndian
	case "little":
		order = binary.LittleEndian
		flags = 2
	default:
		return nil, bad
	}
	out := []byte("caff")
	out = binary.BigEndian.AppendUint16(out, 1)
	out = binary.BigEndian.AppendUint16(out, 0)
	out = append(out, "desc"...)
	out = binary.BigEndian.AppendUint64(out, 32)
	out = binary.BigEndian.AppendUint64(out, math.Float64bits(float64(rate)))
	out = append(out, "lpcm"...)
	for _, v := range []uint32{flags, uint32(ch * 2), 1, uint32(ch), 16} {
		out = binary.BigEndian.AppendUint32(out, v)
	}
	out = append(out, "data"...)
	out = binary.BigEndian.AppendUint64(out, uint64(4+2*len(samples)))
	out = binary.BigEndian.AppendUint32(out, 0)
	for _, raw := range samples {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v, ok := raw.(int64)
		if !ok || v < -32768 || v > 32767 {
			return nil, bad
		}
		var b [2]byte
		order.PutUint16(b[:], uint16(int16(v)))
		out = append(out, b[:]...)
	}
	return savedRasterAudioEncoded(ctx, out)
}
