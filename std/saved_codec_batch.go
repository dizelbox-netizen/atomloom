package std

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

const savedCodecCap = 256 << 10
const savedCodecPixels = 65536

func registerSavedCodecBatch(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"image.encode_qoi_rgba", al.Ports{"rgba_base64": al.String, "width": al.Int, "height": al.Int}, al.String, savedQOIEncode},
		{"file.encode_npy_integer_tensor", al.Ports{"descr": al.String, "shape": al.Array, "values": al.Array}, al.String, savedNPYEncode},
		{"file.encode_cbor_value", al.Ports{"document": al.Object}, al.String, savedCBOREncode},
		{"image.decode_tga_rgba", al.Ports{"data": al.String}, al.Object, savedTGADecode},
		{"file.inspect_safetensors_manifest", al.Ports{"data": al.String}, al.Object, savedSafeTensorManifest},
		{"file.decode_stl_binary_triangles", al.Ports{"data": al.String}, al.Object, savedSTLTriangles},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedCodecBytes(v any) ([]byte, error) {
	s, ok := v.(string)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > base64.StdEncoding.EncodedLen(savedCodecCap) {
		return nil, al.Reject(al.Limit)
	}
	b, e := base64.StdEncoding.Strict().DecodeString(s)
	if e != nil || base64.StdEncoding.EncodeToString(b) != s {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > savedCodecCap {
		return nil, al.Reject(al.Limit)
	}
	return b, nil
}
func savedCodecData(ctx context.Context, in al.Inputs) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	return savedCodecBytes(in["data"])
}
func savedCodecOutput(ctx context.Context, v any) (any, error) {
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
func savedQOIEncode(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	w, wok := in["width"].(int64)
	h, hok := in["height"].(int64)
	if len(in) != 3 || !wok || !hok || w < 1 || h < 1 {
		return nil, al.Reject(al.Invalid)
	}
	if w > savedCodecPixels/h {
		return nil, al.Reject(al.Limit)
	}
	raw, e := savedCodecBytes(in["rgba_base64"])
	if e != nil {
		return nil, e
	}
	if int64(len(raw)) != w*h*4 {
		return nil, al.Reject(al.Invalid)
	}
	out := make([]byte, 14)
	copy(out, "qoif")
	binary.BigEndian.PutUint32(out[4:8], uint32(w))
	binary.BigEndian.PutUint32(out[8:12], uint32(h))
	out[12] = 4
	var index [64][4]byte
	prev := [4]byte{0, 0, 0, 255}
	run := 0
	flush := func() {
		if run > 0 {
			out = append(out, 0xc0|byte(run-1))
			run = 0
		}
	}
	for i := 0; i < len(raw); i += 4 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		px := [4]byte{raw[i], raw[i+1], raw[i+2], raw[i+3]}
		if px == prev {
			run++
			if run == 62 {
				flush()
			}
			continue
		}
		flush()
		hash := (int(px[0])*3 + int(px[1])*5 + int(px[2])*7 + int(px[3])*11) % 64
		if index[hash] == px {
			out = append(out, byte(hash))
		} else {
			index[hash] = px
			if px[3] != prev[3] {
				out = append(out, 0xff, px[0], px[1], px[2], px[3])
			} else {
				dr, dg, db := int(int8(px[0]-prev[0])), int(int8(px[1]-prev[1])), int(int8(px[2]-prev[2]))
				if dr >= -2 && dr <= 1 && dg >= -2 && dg <= 1 && db >= -2 && db <= 1 {
					out = append(out, 0x40|byte(dr+2)<<4|byte(dg+2)<<2|byte(db+2))
				} else {
					rg, bg := dr-dg, db-dg
					if dg >= -32 && dg <= 31 && rg >= -8 && rg <= 7 && bg >= -8 && bg <= 7 {
						out = append(out, 0x80|byte(dg+32), byte(rg+8)<<4|byte(bg+8))
					} else {
						out = append(out, 0xfe, px[0], px[1], px[2])
					}
				}
			}
		}
		prev = px
	}
	flush()
	out = append(out, 0, 0, 0, 0, 0, 0, 0, 1)
	return savedCodecOutput(ctx, base64.StdEncoding.EncodeToString(out))
}
func savedNPYEncode(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	invalid := al.Reject(al.Invalid)
	desc, ok := in["descr"].(string)
	shape, sok := in["shape"].([]any)
	values, vok := in["values"].([]any)
	if len(in) != 3 || !ok || !sok || !vok || len(desc) != 3 || desc[1] != 'i' && desc[1] != 'u' || len(shape) < 1 || len(shape) > 4 {
		return nil, invalid
	}
	sz := int(desc[2] - '0')
	if sz != 1 && sz != 2 && sz != 4 && sz != 8 || sz == 1 && desc[0] != '|' || sz > 1 && desc[0] != '<' && desc[0] != '>' {
		return nil, invalid
	}
	count := int64(1)
	dims := make([]string, len(shape))
	for i, raw := range shape {
		n, ok := raw.(int64)
		if !ok || n < 1 {
			return nil, invalid
		}
		if n > 65536/count {
			return nil, al.Reject(al.Limit)
		}
		count *= n
		dims[i] = strconv.FormatInt(n, 10)
	}
	if int64(len(values)) != count {
		return nil, invalid
	}
	if count*int64(sz) > savedCodecCap {
		return nil, al.Reject(al.Limit)
	}
	tuple := strings.Join(dims, ", ")
	if len(dims) == 1 {
		tuple += ","
	}
	header := "{'descr': '" + desc + "', 'fortran_order': False, 'shape': (" + tuple + "), }"
	header += strings.Repeat(" ", (16-(10+len(header)+1)%16)%16) + "\n"
	out := []byte("\x93NUMPY\x01\x00\x00\x00")
	binary.LittleEndian.PutUint16(out[8:10], uint16(len(header)))
	out = append(out, header...)
	var order binary.ByteOrder = binary.LittleEndian
	if desc[0] == '>' {
		order = binary.BigEndian
	}
	for _, raw := range values {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v, ok := raw.(int64)
		if !ok {
			return nil, invalid
		}
		if desc[1] == 'u' {
			if v < 0 || sz < 8 && uint64(v) > ((uint64(1)<<uint(sz*8))-1) {
				return nil, invalid
			}
		} else if sz < 8 {
			n := int64(1) << uint(sz*8-1)
			if v < -n || v >= n {
				return nil, invalid
			}
		}
		var word [8]byte
		switch sz {
		case 1:
			word[0] = byte(v)
		case 2:
			order.PutUint16(word[:], uint16(v))
		case 4:
			order.PutUint32(word[:], uint32(v))
		case 8:
			order.PutUint64(word[:], uint64(v))
		}
		out = append(out, word[:sz]...)
	}
	if len(out) > savedCodecCap {
		return nil, al.Reject(al.Limit)
	}
	return savedCodecOutput(ctx, base64.StdEncoding.EncodeToString(out))
}
func savedCBOREncode(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	invalid := al.Reject(al.Invalid)
	doc, ok := in["document"].(al.Inputs)
	if len(in) != 1 || !ok || len(doc) != 1 {
		return nil, invalid
	}
	v, present := doc["value"]
	if !present {
		return nil, invalid
	}
	out := make([]byte, 0)
	nodes := 0
	head := func(kind byte, n uint64) {
		var b [8]byte
		switch {
		case n < 24:
			out = append(out, kind<<5|byte(n))
		case n <= 255:
			out = append(out, kind<<5|24, byte(n))
		case n <= 65535:
			binary.BigEndian.PutUint16(b[:], uint16(n))
			out = append(out, kind<<5|25)
			out = append(out, b[:2]...)
		case n <= math.MaxUint32:
			binary.BigEndian.PutUint32(b[:], uint32(n))
			out = append(out, kind<<5|26)
			out = append(out, b[:4]...)
		default:
			binary.BigEndian.PutUint64(b[:], n)
			out = append(out, kind<<5|27)
			out = append(out, b[:]...)
		}
	}
	var encode func(any, int) error
	encode = func(v any, depth int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		nodes++
		if depth > 32 || nodes > 4096 {
			return al.Reject(al.Limit)
		}
		switch x := v.(type) {
		case nil:
			out = append(out, 0xf6)
		case bool:
			if x {
				out = append(out, 0xf5)
			} else {
				out = append(out, 0xf4)
			}
		case int64:
			if x >= 0 {
				head(0, uint64(x))
			} else {
				head(1, uint64(-(x + 1)))
			}
		case string:
			if !utf8.ValidString(x) {
				return invalid
			}
			if len(x) > savedCodecCap-len(out) {
				return al.Reject(al.Limit)
			}
			head(3, uint64(len(x)))
			out = append(out, x...)
		case []any:
			if len(x) > 4096 {
				return al.Reject(al.Limit)
			}
			head(4, uint64(len(x)))
			for _, a := range x {
				if e := encode(a, depth+1); e != nil {
					return e
				}
			}
		case al.Inputs:
			if len(x) != 1 {
				return invalid
			}
			if raw, ok := x["bytes_base64"]; ok {
				b, e := savedCodecBytes(raw)
				if e != nil {
					return e
				}
				if len(b) > savedCodecCap-len(out) {
					return al.Reject(al.Limit)
				}
				head(2, uint64(len(b)))
				out = append(out, b...)
			} else {
				entries, ok := x["map"].([]any)
				if !ok {
					return invalid
				}
				if len(entries) > 2048 {
					return al.Reject(al.Limit)
				}
				head(5, uint64(len(entries)))
				seen := map[string]bool{}
				for _, raw := range entries {
					r, ok := raw.(al.Inputs)
					if !ok || len(r) != 2 {
						return invalid
					}
					k, kok := r["key"].(string)
					val, vok := r["value"]
					if !kok || !vok || seen[k] {
						return invalid
					}
					seen[k] = true
					if e := encode(k, depth+1); e != nil {
						return e
					}
					if e := encode(val, depth+1); e != nil {
						return e
					}
				}
			}
		default:
			return invalid
		}
		if len(out) > savedCodecCap {
			return al.Reject(al.Limit)
		}
		return nil
	}
	if e := encode(v, 0); e != nil {
		return nil, e
	}
	return savedCodecOutput(ctx, base64.StdEncoding.EncodeToString(out))
}
func savedTGADecode(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedCodecData(ctx, in)
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	le := binary.LittleEndian
	if len(b) < 18 || b[1] != 0 || b[2] != 2 && b[2] != 10 || !bytes.Equal(b[3:8], make([]byte, 5)) {
		return nil, invalid
	}
	w, h := int64(le.Uint16(b[12:14])), int64(le.Uint16(b[14:16]))
	depth, flags := int(b[16]), b[17]
	if w < 1 || h < 1 || depth != 24 && depth != 32 || flags&0xc0 != 0 || depth == 24 && flags&15 != 0 || depth == 32 && flags&15 != 8 {
		return nil, invalid
	}
	if w > savedCodecPixels/h {
		return nil, al.Reject(al.Limit)
	}
	count := int(w * h)
	step := depth / 8
	at := 18 + int(b[0])
	if at > len(b) {
		return nil, invalid
	}
	out := make([]byte, count*4)
	read := func() ([4]byte, bool) {
		var px [4]byte
		if len(b)-at < step {
			return px, false
		}
		px = [4]byte{b[at+2], b[at+1], b[at], 255}
		if step == 4 {
			px[3] = b[at+3]
		}
		at += step
		return px, true
	}
	store := func(i int, px [4]byte) {
		x, y := i%int(w), i/int(w)
		if flags&16 != 0 {
			x = int(w) - 1 - x
		}
		if flags&32 == 0 {
			y = int(h) - 1 - y
		}
		copy(out[(y*int(w)+x)*4:], px[:])
	}
	for i := 0; i < count; {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n := 1
		rle := false
		if b[2] == 10 {
			if at >= len(b) {
				return nil, invalid
			}
			header := b[at]
			at++
			n = int(header&127) + 1
			rle = header&128 != 0
		}
		if n > count-i {
			return nil, invalid
		}
		if rle {
			px, ok := read()
			if !ok {
				return nil, invalid
			}
			for j := 0; j < n; j++ {
				store(i+j, px)
			}
		} else {
			for j := 0; j < n; j++ {
				px, ok := read()
				if !ok {
					return nil, invalid
				}
				store(i+j, px)
			}
		}
		i += n
	}
	if at != len(b) {
		return nil, invalid
	}
	return savedCodecOutput(ctx, al.Inputs{"width": w, "height": h, "rgba_base64": base64.StdEncoding.EncodeToString(out)})
}
func savedSafeTensorManifest(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedCodecData(ctx, in)
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	if len(b) < 10 {
		return nil, invalid
	}
	n := binary.LittleEndian.Uint64(b[:8])
	if n < 2 || n > 65536 || n > uint64(len(b)-8) || b[8] != '{' {
		return nil, invalid
	}
	raw := b[8 : 8+n]
	v, e := al.Decode(raw)
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	m, ok := v.(al.Inputs)
	if !ok {
		return nil, invalid
	}
	if len(m) > 129 {
		return nil, al.Reject(al.Limit)
	}
	validText := func(s string) bool { return utf8.ValidString(s) && !strings.ContainsRune(s, '\uFFFD') }
	if x, ok := m["__metadata__"]; ok {
		meta, ok := x.(al.Inputs)
		if !ok || len(meta) > 128 {
			return nil, invalid
		}
		for k, x := range meta {
			s, ok := x.(string)
			if !ok || !validText(k) || !validText(s) {
				return nil, invalid
			}
		}
	}
	payload := int64(len(b)) - 8 - int64(n)
	out := make([]any, 0)
	type span struct{ a, b int64 }
	spans := make([]span, 0)
	for name, raw := range m {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if name == "__metadata__" {
			continue
		}
		if name == "" || len(name) > 256 || !validText(name) {
			return nil, invalid
		}
		t, ok := raw.(al.Inputs)
		if !ok || len(t) != 3 {
			return nil, invalid
		}
		dtype, dok := t["dtype"].(string)
		shape, sok := t["shape"].([]any)
		offsets, ook := t["data_offsets"].([]any)
		if !dok || !sok || !ook || len(offsets) != 2 {
			return nil, invalid
		}
		if len(shape) > 8 {
			return nil, al.Reject(al.Limit)
		}
		width := int64(0)
		switch dtype {
		case "BOOL", "U8", "I8":
			width = 1
		case "I16", "U16", "F16", "BF16":
			width = 2
		case "I32", "U32", "F32":
			width = 4
		case "I64", "U64", "F64":
			width = 8
		default:
			return nil, invalid
		}
		a, aok := offsets[0].(int64)
		z, zok := offsets[1].(int64)
		if !aok || !zok || a < 0 || z < a || z > payload {
			return nil, invalid
		}
		zero := false
		for _, x := range shape {
			v, ok := x.(int64)
			if !ok || v < 0 {
				return nil, invalid
			}
			if v == 0 {
				zero = true
			}
		}
		elements := int64(1)
		if zero {
			elements = 0
		} else {
			for _, x := range shape {
				dim := x.(int64)
				if dim > savedCodecCap/elements {
					return nil, al.Reject(al.Limit)
				}
				elements *= dim
			}
		}
		if elements*width != z-a {
			return nil, invalid
		}
		spans = append(spans, span{a, z})
		out = append(out, al.Inputs{"name": name, "dtype": dtype, "shape": shape, "offset": a, "bytes": z - a})
	}
	if len(out) > 128 {
		return nil, al.Reject(al.Limit)
	}
	sort.Slice(spans, func(i, j int) bool {
		if spans[i].a == spans[j].a {
			return spans[i].b < spans[j].b
		}
		return spans[i].a < spans[j].a
	})
	cursor := int64(0)
	for _, x := range spans {
		if x.a != cursor {
			return nil, invalid
		}
		cursor = x.b
	}
	if cursor != payload {
		return nil, invalid
	}
	sort.Slice(out, func(i, j int) bool { return out[i].(al.Inputs)["name"].(string) < out[j].(al.Inputs)["name"].(string) })
	return savedCodecOutput(ctx, al.Inputs{"header_bytes": int64(n), "payload_bytes": payload, "tensors": out})
}
func savedSTLTriangles(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedCodecData(ctx, in)
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	if len(b) < 84 {
		return nil, invalid
	}
	n := int64(binary.LittleEndian.Uint32(b[80:84]))
	if n > 512 {
		return nil, al.Reject(al.Limit)
	}
	if 84+n*50 != int64(len(b)) {
		return nil, invalid
	}
	out := make([]any, 0, int(n))
	point := func(raw []byte) ([]any, error) {
		p := make([]any, 3)
		for i := 0; i < 3; i++ {
			bits := binary.LittleEndian.Uint32(raw[i*4:])
			v := float64(math.Float32frombits(bits))
			r := new(big.Rat).SetFloat64(v)
			if r == nil {
				return nil, invalid
			}
			var wire [4]byte
			binary.BigEndian.PutUint32(wire[:], bits)
			p[i] = al.Inputs{"bits_hex": hex.EncodeToString(wire[:]), "numerator": r.Num().String(), "denominator": r.Denom().String()}
		}
		return p, nil
	}
	for i := int64(0); i < n; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := b[84+i*50 : 84+(i+1)*50]
		normal, e := point(r[:12])
		if e != nil {
			return nil, e
		}
		vertices := make([]any, 3)
		for j := 0; j < 3; j++ {
			v, e := point(r[12+12*j:])
			if e != nil {
				return nil, e
			}
			vertices[j] = v
		}
		out = append(out, al.Inputs{"ordinal": i, "normal": normal, "vertices": vertices, "attribute": int64(binary.LittleEndian.Uint16(r[48:50]))})
	}
	return savedCodecOutput(ctx, al.Inputs{"triangles": out})
}
