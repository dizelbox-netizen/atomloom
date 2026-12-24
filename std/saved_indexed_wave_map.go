package std

import (
	"context"
	"encoding/binary"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerSavedIndexedWaveMap(r *al.Registry) error {
	for _, p := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"image.decode_bmp_indexed8", al.Ports{"data": al.String}, al.Object, savedBMP8Read},
		{"image.encode_bmp_indexed8", al.Ports{"image": al.Object}, al.String, savedBMP8Write},
		{"file.decode_wave_pcm8_samples", al.Ports{"data": al.String}, al.Object, savedWAVE8Read},
		{"file.encode_wave_pcm8_samples", al.Ports{"audio": al.Object}, al.String, savedWAVE8Write},
		{"file.decode_sourcemap_vlq_mappings", al.Ports{"mappings": al.String}, al.Object, savedMapVLQRead},
		{"file.encode_sourcemap_vlq_mappings", al.Ports{"document": al.Object}, al.String, savedMapVLQWrite},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: p.name, Version: "1.0.0", Inputs: p.ports, Output: p.out, Effect: al.Pure}, Apply: p.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedBMP8Read(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, bad
	}
	b, e := savedLegacyWriterBytes(in["data"])
	if e != nil {
		return nil, e
	}
	if len(b) < 54 || string(b[:2]) != "BM" {
		return nil, bad
	}
	le := binary.LittleEndian
	if le.Uint32(b[2:]) != uint32(len(b)) || le.Uint32(b[6:]) != 0 || le.Uint32(b[14:]) != 40 || le.Uint16(b[26:]) != 1 || le.Uint16(b[28:]) != 8 || le.Uint32(b[30:]) != 0 {
		return nil, bad
	}
	w, h := int64(int32(le.Uint32(b[18:]))), int64(int32(le.Uint32(b[22:])))
	n := int64(le.Uint32(b[46:]))
	if n == 0 {
		n = 256
	}
	if w < 1 || h < 1 || w > 32768/h || n < 1 || n > 256 {
		return nil, bad
	}
	stride := (w + 3) &^ 3
	size := stride * h
	off := 54 + 4*n
	if int64(le.Uint32(b[10:])) != off || int64(len(b)) != off+size || le.Uint32(b[34:]) != 0 && int64(le.Uint32(b[34:])) != size || le.Uint32(b[50:]) > uint32(n) {
		return nil, bad
	}
	palette := []any{}
	for i := int64(0); i < n; i++ {
		p := b[54+i*4 : 58+i*4]
		if p[3] != 0 {
			return nil, bad
		}
		palette = append(palette, al.Inputs{"r": int64(p[2]), "g": int64(p[1]), "b": int64(p[0])})
	}
	indices := make([]any, 0, w*h)
	for y := h - 1; y >= 0; y-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := b[off+y*stride : off+(y+1)*stride]
		for _, p := range row[:w] {
			if int64(p) >= n {
				return nil, bad
			}
			indices = append(indices, int64(p))
		}
	}
	return savedLegacyWriterOut(ctx, al.Inputs{"width": w, "height": h, "palette": palette, "indices": indices})
}
func savedBMP8Write(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	m, ok := in["image"].(al.Inputs)
	if !ok || len(in) != 1 || len(m) != 4 {
		return nil, bad
	}
	w, wok := m["width"].(int64)
	h, hok := m["height"].(int64)
	palette, pok := m["palette"].([]any)
	indices, iok := m["indices"].([]any)
	if !wok || !hok || !pok || !iok || w < 1 || h < 1 || w > 32768/h || len(palette) < 1 || len(palette) > 256 || int64(len(indices)) != w*h {
		return nil, bad
	}
	stride := (w + 3) &^ 3
	size := stride * h
	off := 54 + 4*len(palette)
	b := make([]byte, int64(off)+size)
	copy(b, "BM")
	le := binary.LittleEndian
	le.PutUint32(b[2:], uint32(len(b)))
	le.PutUint32(b[10:], uint32(off))
	le.PutUint32(b[14:], 40)
	le.PutUint32(b[18:], uint32(w))
	le.PutUint32(b[22:], uint32(h))
	le.PutUint16(b[26:], 1)
	le.PutUint16(b[28:], 8)
	le.PutUint32(b[34:], uint32(size))
	le.PutUint32(b[46:], uint32(len(palette)))
	for i, raw := range palette {
		p, ok := raw.(al.Inputs)
		if !ok || len(p) != 3 {
			return nil, bad
		}
		for j, k := range []string{"b", "g", "r"} {
			v, ok := p[k].(int64)
			if !ok || v < 0 || v > 255 {
				return nil, bad
			}
			b[54+i*4+j] = byte(v)
		}
	}
	for y := int64(0); y < h; y++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for x := int64(0); x < w; x++ {
			p, ok := indices[y*w+x].(int64)
			if !ok || p < 0 || p >= int64(len(palette)) {
				return nil, bad
			}
			b[int64(off)+(h-1-y)*stride+x] = byte(p)
		}
	}
	return savedLegacyWriterEncoded(ctx, b)
}
func savedWAVE8Read(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, bad
	}
	b, e := savedLegacyWriterBytes(in["data"])
	if e != nil {
		return nil, e
	}
	if len(b) < 44 {
		return nil, bad
	}
	le := binary.LittleEndian
	if string(b[:4]) != "RIFF" || le.Uint32(b[4:]) != uint32(len(b)-8) || string(b[8:16]) != "WAVEfmt " || le.Uint32(b[16:]) != 16 || le.Uint16(b[20:]) != 1 || le.Uint16(b[34:]) != 8 || string(b[36:40]) != "data" {
		return nil, bad
	}
	ch, rate, n := int64(le.Uint16(b[22:])), int64(le.Uint32(b[24:])), int64(le.Uint32(b[40:]))
	if ch != 1 && ch != 2 || rate < 1 || rate > 384000 || int64(le.Uint32(b[28:])) != rate*ch || int64(le.Uint16(b[32:])) != ch || n%ch != 0 || n > 65536 || int64(len(b)) != 44+n+n%2 || n%2 == 1 && b[len(b)-1] != 0 {
		return nil, bad
	}
	samples := make([]any, 0, n)
	for _, v := range b[44 : 44+n] {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		samples = append(samples, int64(v))
	}
	return savedLegacyWriterOut(ctx, al.Inputs{"channels": ch, "sample_rate": rate, "samples": samples})
}
func savedWAVE8Write(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	m, ok := in["audio"].(al.Inputs)
	if !ok || len(in) != 1 || len(m) != 3 {
		return nil, bad
	}
	ch, cok := m["channels"].(int64)
	rate, rok := m["sample_rate"].(int64)
	samples, sok := m["samples"].([]any)
	if !cok || !rok || !sok || ch != 1 && ch != 2 || rate < 1 || rate > 384000 || len(samples) > 65536 || int64(len(samples))%ch != 0 {
		return nil, bad
	}
	n := len(samples)
	b := make([]byte, 44+n+n%2)
	le := binary.LittleEndian
	copy(b, "RIFF")
	le.PutUint32(b[4:], uint32(len(b)-8))
	copy(b[8:], "WAVEfmt ")
	le.PutUint32(b[16:], 16)
	le.PutUint16(b[20:], 1)
	le.PutUint16(b[22:], uint16(ch))
	le.PutUint32(b[24:], uint32(rate))
	le.PutUint32(b[28:], uint32(rate*ch))
	le.PutUint16(b[32:], uint16(ch))
	le.PutUint16(b[34:], 8)
	copy(b[36:], "data")
	le.PutUint32(b[40:], uint32(n))
	for i, raw := range samples {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v, ok := raw.(int64)
		if !ok || v < 0 || v > 255 {
			return nil, bad
		}
		b[44+i] = byte(v)
	}
	return savedLegacyWriterEncoded(ctx, b)
}

const savedMapAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
const savedMapMax = 2147483647

func savedMapVLQReadGroup(s string) ([]int64, bool) {
	vals := []int64{}
	for len(s) > 0 {
		var u uint64
		shift := uint(0)
		count := 0
		for {
			if len(s) == 0 || count >= 7 {
				return nil, false
			}
			v := strings.IndexByte(savedMapAlphabet, s[0])
			if v < 0 {
				return nil, false
			}
			s = s[1:]
			u |= uint64(v&31) << shift
			shift += 5
			count++
			if v&32 == 0 {
				if count > 1 && v&31 == 0 {
					return nil, false
				}
				break
			}
		}
		if u > 2*savedMapMax+1 || u == 1 {
			return nil, false
		}
		n := int64(u >> 1)
		if u&1 != 0 {
			n = -n
		}
		vals = append(vals, n)
		if len(vals) > 5 {
			return nil, false
		}
	}
	return vals, len(vals) == 1 || len(vals) == 4 || len(vals) == 5
}
func savedMapVLQEmit(b *strings.Builder, n int64) {
	u := uint64(n) * 2
	if n < 0 {
		u = uint64(-n)*2 + 1
	}
	for {
		v := u & 31
		u >>= 5
		if u != 0 {
			v |= 32
		}
		b.WriteByte(savedMapAlphabet[v])
		if u == 0 {
			break
		}
	}
}
func savedMapVLQRead(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	s, ok := in["mappings"].(string)
	if !ok || len(in) != 1 {
		return nil, bad
	}
	if len(s) > savedLegacyWriterCap {
		return nil, al.Reject(al.Limit)
	}
	lines := strings.Split(s, ";")
	if len(lines) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	records := []any{}
	var source, ol, oc, name int64
	for i, line := range lines {
		if line == "" {
			continue
		}
		var col int64
		for j, seg := range strings.Split(line, ",") {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if len(records) >= 4096 {
				return nil, al.Reject(al.Limit)
			}
			v, ok := savedMapVLQReadGroup(seg)
			if !ok || v[0] < 0 || j > 0 && v[0] == 0 {
				return nil, bad
			}
			col += v[0]
			if col > savedMapMax {
				return nil, bad
			}
			row := al.Inputs{"generated_line": int64(i), "generated_column": col, "source": nil, "original_line": nil, "original_column": nil, "name": nil}
			if len(v) > 1 {
				source += v[1]
				ol += v[2]
				oc += v[3]
				if source < 0 || source > savedMapMax || ol < 0 || ol > savedMapMax || oc < 0 || oc > savedMapMax {
					return nil, bad
				}
				row["source"], row["original_line"], row["original_column"] = source, ol, oc
				if len(v) == 5 {
					name += v[4]
					if name < 0 || name > savedMapMax {
						return nil, bad
					}
					row["name"] = name
				}
			}
			records = append(records, row)
		}
	}
	return savedLegacyWriterOut(ctx, al.Inputs{"line_count": int64(len(lines)), "records": records})
}
func savedMapVLQWrite(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	m, ok := in["document"].(al.Inputs)
	if !ok || len(in) != 1 || len(m) != 2 {
		return nil, bad
	}
	lines, lok := m["line_count"].(int64)
	rows, rok := m["records"].([]any)
	if !lok || !rok || lines < 1 || lines > 4096 || len(rows) > 4096 {
		return nil, bad
	}
	var b strings.Builder
	var line, col, source, ol, oc, name int64
	seen := false
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != 6 {
			return nil, bad
		}
		gl, gok := row["generated_line"].(int64)
		gc, cok := row["generated_column"].(int64)
		if !gok || !cok || gl < line || gl >= lines || gc < 0 || gc > savedMapMax || gl == line && seen && gc <= col {
			return nil, bad
		}
		for line < gl {
			b.WriteByte(';')
			line++
			col = 0
			seen = false
		}
		if seen {
			b.WriteByte(',')
		}
		savedMapVLQEmit(&b, gc-col)
		col = gc
		seen = true
		for _, k := range []string{"source", "original_line", "original_column", "name"} {
			if _, ok := row[k]; !ok {
				return nil, bad
			}
		}
		if row["source"] == nil {
			if row["original_line"] != nil || row["original_column"] != nil || row["name"] != nil {
				return nil, bad
			}
			continue
		}
		s, sok := row["source"].(int64)
		l, lok := row["original_line"].(int64)
		c, cok := row["original_column"].(int64)
		if !sok || !lok || !cok || s < 0 || s > savedMapMax || l < 0 || l > savedMapMax || c < 0 || c > savedMapMax {
			return nil, bad
		}
		savedMapVLQEmit(&b, s-source)
		savedMapVLQEmit(&b, l-ol)
		savedMapVLQEmit(&b, c-oc)
		source, ol, oc = s, l, c
		if row["name"] != nil {
			n, ok := row["name"].(int64)
			if !ok || n < 0 || n > savedMapMax {
				return nil, bad
			}
			savedMapVLQEmit(&b, n-name)
			name = n
		}
	}
	for line < lines-1 {
		b.WriteByte(';')
		line++
	}
	return savedLegacyWriterText(ctx, b.String())
}
