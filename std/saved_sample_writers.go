package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"math/big"
	"strings"
	"unicode/utf8"
)

func registerSavedSampleWriters(r *al.Registry) error {
	for _, x := range []struct {
		name, port string
		fn         func(context.Context, al.Inputs) (any, error)
	}{
		{"file.encode_safetensors_integer_tensor", "tensor", savedSafeTensorWrite},
		{"file.encode_mat_v4_integer_matrix", "matrix", savedMAT4Write},
		{"image.encode_netpbm_raw_samples", "image", savedNetpbmWrite},
		{"image.encode_pbm_bitmap", "image", savedPBMWrite},
		{"file.encode_au_pcm16_samples", "audio", savedAUWrite},
		{"file.encode_stl_binary_triangles", "mesh", savedSTLWrite},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: al.Ports{x.port: al.Object}, Output: al.String, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedSampleWriterInput(ctx context.Context, in al.Inputs, port string, n int) (al.Inputs, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	v, ok := in[port].(al.Inputs)
	if len(in) != 1 || !ok || len(v) != n {
		return nil, al.Reject(al.Invalid)
	}
	return v, nil
}
func savedSampleWriterOutput(ctx context.Context, b []byte) (any, error) {
	if len(b) > savedSampleCap {
		return nil, al.Reject(al.Limit)
	}
	return savedSampleOutput(ctx, base64.StdEncoding.EncodeToString(b))
}
func savedSampleWriterInts(ctx context.Context, values []any, width int, signed bool, order binary.ByteOrder) ([]byte, error) {
	if len(values) > savedSampleElements || len(values)*width > savedSampleCap {
		return nil, al.Reject(al.Limit)
	}
	out := make([]byte, 0, len(values)*width)
	bad := al.Reject(al.Invalid)
	for _, raw := range values {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v, ok := raw.(int64)
		if !ok {
			return nil, bad
		}
		if signed && width < 8 {
			max := int64(1) << (8*width - 1)
			if v < -max || v >= max {
				return nil, bad
			}
		}
		if !signed && (v < 0 || width < 8 && uint64(v) >= (uint64(1)<<(8*width))) {
			return nil, bad
		}
		var a [8]byte
		switch width {
		case 1:
			a[0] = byte(v)
		case 2:
			order.PutUint16(a[:], uint16(v))
		case 4:
			order.PutUint32(a[:], uint32(v))
		case 8:
			order.PutUint64(a[:], uint64(v))
		default:
			return nil, bad
		}
		out = append(out, a[:width]...)
	}
	return out, nil
}
func savedSafeTensorWrite(ctx context.Context, in al.Inputs) (any, error) {
	t, e := savedSampleWriterInput(ctx, in, "tensor", 4)
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	name, nok := t["name"].(string)
	dtype, dok := t["dtype"].(string)
	shape, sok := t["shape"].([]any)
	values, vok := t["values"].([]any)
	if !nok || !dok || !sok || !vok || name == "" || name == "__metadata__" || len(name) > 256 || !utf8.ValidString(name) || strings.ContainsRune(name, utf8.RuneError) {
		return nil, bad
	}
	if len(shape) > 8 {
		return nil, al.Reject(al.Limit)
	}
	widths := map[string]int{"U8": 1, "I8": 1, "U16": 2, "I16": 2, "U32": 4, "I32": 4, "U64": 8, "I64": 8}
	width, ok := widths[dtype]
	if !ok {
		return nil, bad
	}
	zero := false
	for _, raw := range shape {
		n, ok := raw.(int64)
		if !ok || n < 0 {
			return nil, bad
		}
		if n == 0 {
			zero = true
		}
	}
	elements := int64(1)
	if zero {
		elements = 0
	} else {
		for _, raw := range shape {
			n := raw.(int64)
			if n > savedSampleElements/elements {
				return nil, al.Reject(al.Limit)
			}
			elements *= n
		}
	}
	if int64(len(values)) != elements {
		return nil, bad
	}
	data, e := savedSampleWriterInts(ctx, values, width, dtype[0] == 'I', binary.LittleEndian)
	if e != nil {
		return nil, e
	}
	header, e := json.Marshal(al.Inputs{name: al.Inputs{"dtype": dtype, "shape": shape, "data_offsets": []any{int64(0), int64(len(data))}}})
	if e != nil {
		return nil, bad
	}
	for len(header)%8 != 0 {
		header = append(header, ' ')
	}
	out := binary.LittleEndian.AppendUint64(nil, uint64(len(header)))
	out = append(out, header...)
	out = append(out, data...)
	return savedSampleWriterOutput(ctx, out)
}
func savedMAT4Write(ctx context.Context, in al.Inputs) (any, error) {
	m, e := savedSampleWriterInput(ctx, in, "matrix", 6)
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	name, nok := m["name"].(string)
	kind, kok := m["kind"].(string)
	endian, eok := m["endian"].(string)
	rows, rok := m["rows"].(int64)
	cols, cok := m["columns"].(int64)
	values, vok := m["values"].([]any)
	if !nok || !kok || !eok || !rok || !cok || !vok || name == "" || len(name) > 256 || rows < 1 || cols < 1 {
		return nil, bad
	}
	for i, c := range []byte(name) {
		alpha := c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z'
		if !alpha && (i == 0 || !(c >= '0' && c <= '9' || c == '_')) {
			return nil, bad
		}
	}
	if rows > savedSampleElements/cols {
		return nil, al.Reject(al.Limit)
	}
	if int64(len(values)) != rows*cols {
		return nil, bad
	}
	var order binary.ByteOrder
	var mopt uint32
	switch endian {
	case "little":
		order = binary.LittleEndian
	case "big":
		order = binary.BigEndian
		mopt = 1000
	default:
		return nil, bad
	}
	width, signed := 0, false
	switch kind {
	case "int32":
		width, signed = 4, true
		mopt += 20
	case "int16":
		width, signed = 2, true
		mopt += 30
	case "uint16":
		width = 2
		mopt += 40
	case "uint8":
		width = 1
		mopt += 50
	default:
		return nil, bad
	}
	data, e := savedSampleWriterInts(ctx, values, width, signed, order)
	if e != nil {
		return nil, e
	}
	out := make([]byte, 20)
	for i, v := range []uint32{mopt, uint32(rows), uint32(cols), 0, uint32(len(name) + 1)} {
		order.PutUint32(out[i*4:], v)
	}
	out = append(out, name...)
	out = append(out, 0)
	out = append(out, data...)
	return savedSampleWriterOutput(ctx, out)
}
func savedNetpbmWrite(ctx context.Context, in al.Inputs) (any, error) {
	m, e := savedSampleWriterInput(ctx, in, "image", 5)
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	w, wok := m["width"].(int64)
	h, hok := m["height"].(int64)
	ch, cok := m["channels"].(int64)
	max, mok := m["max_sample"].(int64)
	values, vok := m["samples"].([]any)
	if !wok || !hok || !cok || !mok || !vok || w < 1 || h < 1 || (ch != 1 && ch != 3) || max < 1 || max > 65535 {
		return nil, bad
	}
	if w > savedSampleElements/h || w*h > savedSampleElements/ch {
		return nil, al.Reject(al.Limit)
	}
	if int64(len(values)) != w*h*ch {
		return nil, bad
	}
	magic := "P5"
	if ch == 3 {
		magic = "P6"
	}
	out := []byte(fmt.Sprintf("%s\n%d %d\n%d\n", magic, w, h, max))
	for _, raw := range values {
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
	return savedSampleWriterOutput(ctx, out)
}
func savedPBMWrite(ctx context.Context, in al.Inputs) (any, error) {
	m, e := savedSampleWriterInput(ctx, in, "image", 3)
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	w, wok := m["width"].(int64)
	h, hok := m["height"].(int64)
	values, vok := m["bits"].([]any)
	if !wok || !hok || !vok || w < 1 || h < 1 {
		return nil, bad
	}
	if w > 65536/h {
		return nil, al.Reject(al.Limit)
	}
	if int64(len(values)) != w*h {
		return nil, bad
	}
	out := []byte(fmt.Sprintf("P4\n%d %d\n", w, h))
	for y := int64(0); y < h; y++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var b byte
		for x := int64(0); x < w; x++ {
			v, ok := values[y*w+x].(int64)
			if !ok || (v != 0 && v != 1) {
				return nil, bad
			}
			b |= byte(v) << uint(7-x%8)
			if x%8 == 7 || x == w-1 {
				out = append(out, b)
				b = 0
			}
		}
	}
	return savedSampleWriterOutput(ctx, out)
}
func savedAUWrite(ctx context.Context, in al.Inputs) (any, error) {
	a, e := savedSampleWriterInput(ctx, in, "audio", 3)
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	rate, rok := a["rate_hz"].(int64)
	ch, cok := a["channels"].(int64)
	frames, fok := a["frames"].([]any)
	if !rok || !cok || !fok || rate < 1 || rate > 384000 || ch < 1 || ch > 8 {
		return nil, bad
	}
	if len(frames) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	out := []byte(".snd")
	for _, v := range []uint32{24, uint32(int64(len(frames)) * ch * 2), 3, uint32(rate), uint32(ch)} {
		out = binary.BigEndian.AppendUint32(out, v)
	}
	for _, raw := range frames {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		f, ok := raw.([]any)
		if !ok || int64(len(f)) != ch {
			return nil, bad
		}
		for _, raw := range f {
			v, ok := raw.(int64)
			if !ok || v < -32768 || v > 32767 {
				return nil, bad
			}
			out = binary.BigEndian.AppendUint16(out, uint16(int16(v)))
		}
	}
	return savedSampleWriterOutput(ctx, out)
}
func savedSTLWriterPoint(raw any) ([]byte, error) {
	bad := al.Reject(al.Invalid)
	p, ok := raw.([]any)
	if !ok || len(p) != 3 {
		return nil, bad
	}
	out := []byte{}
	for _, raw := range p {
		v, ok := raw.(al.Inputs)
		if !ok || len(v) != 3 {
			return nil, bad
		}
		s, sok := v["bits_hex"].(string)
		num, nok := v["numerator"].(string)
		den, dok := v["denominator"].(string)
		if !sok || !nok || !dok || len(s) != 8 || len(num) > 128 || len(den) > 128 {
			return nil, bad
		}
		b, e := hex.DecodeString(s)
		if e != nil || hex.EncodeToString(b) != s {
			return nil, bad
		}
		bits := binary.BigEndian.Uint32(b)
		r := new(big.Rat).SetFloat64(float64(math.Float32frombits(bits)))
		if r == nil || r.Num().String() != num || r.Denom().String() != den {
			return nil, bad
		}
		out = binary.LittleEndian.AppendUint32(out, bits)
	}
	return out, nil
}
func savedSTLWrite(ctx context.Context, in al.Inputs) (any, error) {
	m, e := savedSampleWriterInput(ctx, in, "mesh", 1)
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	triangles, ok := m["triangles"].([]any)
	if !ok {
		return nil, bad
	}
	if len(triangles) > 512 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]byte, 80)
	out = binary.LittleEndian.AppendUint32(out, uint32(len(triangles)))
	for i, raw := range triangles {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 4 {
			return nil, bad
		}
		ordinal, ook := r["ordinal"].(int64)
		attr, aok := r["attribute"].(int64)
		vertices, vok := r["vertices"].([]any)
		if !ook || !aok || !vok || ordinal != int64(i) || attr < 0 || attr > 65535 || len(vertices) != 3 {
			return nil, bad
		}
		normal, e := savedSTLWriterPoint(r["normal"])
		if e != nil {
			return nil, e
		}
		out = append(out, normal...)
		for _, p := range vertices {
			b, e := savedSTLWriterPoint(p)
			if e != nil {
				return nil, e
			}
			out = append(out, b...)
		}
		out = binary.LittleEndian.AppendUint16(out, uint16(attr))
	}
	return savedSampleWriterOutput(ctx, out)
}
