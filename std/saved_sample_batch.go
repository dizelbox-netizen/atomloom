package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"strconv"
	"strings"
)

const savedSampleCap = 256 << 10
const savedSampleElements = 65536

func registerSavedSampleBatch(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"file.decode_safetensors_integer_tensor", al.Ports{"data": al.String, "name": al.String}, al.Object, savedSafeTensorValues},
		{"file.decode_mat_v4_integer_matrix", al.Ports{"data": al.String}, al.Object, savedMAT4},
		{"file.encode_idx_integer_tensor", al.Ports{"kind": al.String, "shape": al.Array, "values": al.Array}, al.String, savedIDXEncode},
		{"image.encode_farbfeld_rgba16", al.Ports{"width": al.Int, "height": al.Int, "rgba16": al.Array}, al.String, savedFarbfeldEncode},
		{"image.encode_xpm2_rgba", al.Ports{"width": al.Int, "height": al.Int, "rgba_base64": al.String}, al.String, savedXPM2Encode},
		{"image.decode_netpbm_raw_samples", al.Ports{"data": al.String}, al.Object, savedNetpbmSamples},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedSampleBytes(ctx context.Context, v any) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	s, ok := v.(string)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > base64.StdEncoding.EncodedLen(savedSampleCap) {
		return nil, al.Reject(al.Limit)
	}
	b, e := base64.StdEncoding.Strict().DecodeString(s)
	if e != nil || base64.StdEncoding.EncodeToString(b) != s {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > savedSampleCap {
		return nil, al.Reject(al.Limit)
	}
	return b, nil
}
func savedSampleOutput(ctx context.Context, v any) (any, error) {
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
func savedSampleReadIntegers(ctx context.Context, b []byte, width int, signed bool, order binary.ByteOrder) ([]any, error) {
	if len(b)%width != 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(b)/width > savedSampleElements {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, len(b)/width)
	for i := 0; i < len(b); i += width {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var u uint64
		switch width {
		case 1:
			u = uint64(b[i])
		case 2:
			u = uint64(order.Uint16(b[i:]))
		case 4:
			u = uint64(order.Uint32(b[i:]))
		case 8:
			u = order.Uint64(b[i:])
		}
		var v int64
		if signed {
			switch width {
			case 1:
				v = int64(int8(u))
			case 2:
				v = int64(int16(u))
			case 4:
				v = int64(int32(u))
			case 8:
				v = int64(u)
			}
		} else {
			if u > math.MaxInt64 {
				return nil, al.Reject(al.Invalid)
			}
			v = int64(u)
		}
		out = append(out, v)
	}
	return out, nil
}
func savedSafeTensorValues(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	name, ok := in["name"].(string)
	if len(in) != 2 || !ok || name == "" || len(name) > 256 || strings.ContainsRune(name, '\uFFFD') {
		return nil, al.Reject(al.Invalid)
	}
	raw, e := savedSampleBytes(ctx, in["data"])
	if e != nil {
		return nil, e
	}
	manifest, e := savedSafeTensorManifest(ctx, al.Inputs{"data": in["data"]})
	if e != nil {
		return nil, e
	}
	m := manifest.(al.Inputs)
	for _, rawEntry := range m["tensors"].([]any) {
		t := rawEntry.(al.Inputs)
		if t["name"] != name {
			continue
		}
		dtype := t["dtype"].(string)
		width := 0
		signed := false
		switch dtype {
		case "U8":
			width = 1
		case "I8":
			width = 1
			signed = true
		case "U16":
			width = 2
		case "I16":
			width = 2
			signed = true
		case "U32":
			width = 4
		case "I32":
			width = 4
			signed = true
		case "U64":
			width = 8
		case "I64":
			width = 8
			signed = true
		default:
			return nil, al.Reject(al.Invalid)
		}
		start := 8 + m["header_bytes"].(int64) + t["offset"].(int64)
		end := start + t["bytes"].(int64)
		values, e := savedSampleReadIntegers(ctx, raw[start:end], width, signed, binary.LittleEndian)
		if e != nil {
			return nil, e
		}
		return savedSampleOutput(ctx, al.Inputs{"name": name, "dtype": dtype, "shape": t["shape"], "values": values})
	}
	return nil, al.Reject(al.Unavailable)
}
func savedMAT4(ctx context.Context, in al.Inputs) (any, error) {
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	b, e := savedSampleBytes(ctx, in["data"])
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	if len(b) < 22 {
		return nil, invalid
	}
	var order binary.ByteOrder
	var mopt uint32
	endian := ""
	valid := func(n uint32, m uint32) bool {
		return n/1000 == m && n%1000/100 == 0 && n%10 == 0 && n%100/10 >= 2 && n%100/10 <= 5
	}
	if v := binary.LittleEndian.Uint32(b[:4]); valid(v, 0) {
		order = binary.LittleEndian
		mopt = v
		endian = "little"
	} else if v := binary.BigEndian.Uint32(b[:4]); valid(v, 1) {
		order = binary.BigEndian
		mopt = v
		endian = "big"
	} else {
		return nil, invalid
	}
	rows, cols, imag, nameLen := int64(order.Uint32(b[4:8])), int64(order.Uint32(b[8:12])), order.Uint32(b[12:16]), int64(order.Uint32(b[16:20]))
	if rows < 1 || cols < 1 || imag != 0 || nameLen < 2 || nameLen > 257 || nameLen > int64(len(b)-20) {
		return nil, invalid
	}
	if rows > savedSampleElements/cols {
		return nil, al.Reject(al.Limit)
	}
	nameRaw := b[20 : 20+nameLen]
	if nameRaw[len(nameRaw)-1] != 0 {
		return nil, invalid
	}
	name := string(nameRaw[:len(nameRaw)-1])
	for i, c := range []byte(name) {
		alpha := c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z'
		if !alpha && (i == 0 || !(c >= '0' && c <= '9' || c == '_')) {
			return nil, invalid
		}
	}
	width, signed, kind := 0, false, ""
	switch mopt % 100 / 10 {
	case 2:
		width = 4
		signed = true
		kind = "int32"
	case 3:
		width = 2
		signed = true
		kind = "int16"
	case 4:
		width = 2
		kind = "uint16"
	case 5:
		width = 1
		kind = "uint8"
	}
	payload := b[20+nameLen:]
	if int64(len(payload)) != rows*cols*int64(width) {
		return nil, invalid
	}
	values, e := savedSampleReadIntegers(ctx, payload, width, signed, order)
	if e != nil {
		return nil, e
	}
	return savedSampleOutput(ctx, al.Inputs{"name": name, "kind": kind, "endian": endian, "rows": rows, "columns": cols, "values": values})
}
func savedIDXEncode(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	invalid := al.Reject(al.Invalid)
	kind, kok := in["kind"].(string)
	shape, sok := in["shape"].([]any)
	values, vok := in["values"].([]any)
	if len(in) != 3 || !kok || !sok || !vok || len(shape) < 1 || len(shape) > 4 {
		return nil, invalid
	}
	code, width, signed := byte(0), 0, false
	switch kind {
	case "uint8":
		code = 8
		width = 1
	case "int8":
		code = 9
		width = 1
		signed = true
	case "int16":
		code = 11
		width = 2
		signed = true
	case "int32":
		code = 12
		width = 4
		signed = true
	default:
		return nil, invalid
	}
	count := int64(1)
	out := []byte{0, 0, code, byte(len(shape))}
	for _, raw := range shape {
		n, ok := raw.(int64)
		if !ok || n < 1 {
			return nil, invalid
		}
		if n > savedSampleElements/count {
			return nil, al.Reject(al.Limit)
		}
		count *= n
		out = binary.BigEndian.AppendUint32(out, uint32(n))
	}
	if int64(len(values)) != count {
		return nil, invalid
	}
	if int64(len(out))+count*int64(width) > savedSampleCap {
		return nil, al.Reject(al.Limit)
	}
	for _, raw := range values {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n, ok := raw.(int64)
		if !ok {
			return nil, invalid
		}
		if signed {
			lim := int64(1) << uint(width*8-1)
			if n < -lim || n >= lim {
				return nil, invalid
			}
		} else if n < 0 || n > 255 {
			return nil, invalid
		}
		switch width {
		case 1:
			out = append(out, byte(n))
		case 2:
			out = binary.BigEndian.AppendUint16(out, uint16(n))
		case 4:
			out = binary.BigEndian.AppendUint32(out, uint32(n))
		}
	}
	return savedSampleOutput(ctx, base64.StdEncoding.EncodeToString(out))
}
func savedFarbfeldEncode(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	invalid := al.Reject(al.Invalid)
	w, wok := in["width"].(int64)
	h, hok := in["height"].(int64)
	values, vok := in["rgba16"].([]any)
	if len(in) != 3 || !wok || !hok || !vok || w < 1 || h < 1 {
		return nil, invalid
	}
	if w > 16384/h {
		return nil, al.Reject(al.Limit)
	}
	if int64(len(values)) != w*h*4 {
		return nil, invalid
	}
	out := []byte("farbfeld")
	out = binary.BigEndian.AppendUint32(out, uint32(w))
	out = binary.BigEndian.AppendUint32(out, uint32(h))
	for _, raw := range values {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v, ok := raw.(int64)
		if !ok || v < 0 || v > 65535 {
			return nil, invalid
		}
		out = binary.BigEndian.AppendUint16(out, uint16(v))
	}
	return savedSampleOutput(ctx, base64.StdEncoding.EncodeToString(out))
}
func savedXPM2Encode(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	invalid := al.Reject(al.Invalid)
	w, wok := in["width"].(int64)
	h, hok := in["height"].(int64)
	if len(in) != 3 || !wok || !hok || w < 1 || h < 1 {
		return nil, invalid
	}
	if w > 65536/h {
		return nil, al.Reject(al.Limit)
	}
	b, e := savedSampleBytes(ctx, in["rgba_base64"])
	if e != nil {
		return nil, e
	}
	if int64(len(b)) != w*h*4 {
		return nil, invalid
	}
	type pixel [4]byte
	palette := make([]pixel, 0)
	index := map[pixel]int{}
	codes := make([]int, 0, int(w*h))
	for i := 0; i < len(b); i += 4 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p := pixel{b[i], b[i+1], b[i+2], b[i+3]}
		if p[3] != 255 && (p[3] != 0 || p[0] != 0 || p[1] != 0 || p[2] != 0) {
			return nil, invalid
		}
		j, ok := index[p]
		if !ok {
			if len(palette) >= 256 {
				return nil, al.Reject(al.Limit)
			}
			j = len(palette)
			palette = append(palette, p)
			index[p] = j
		}
		codes = append(codes, j)
	}
	const chars = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	symbol := func(i int) string { return string([]byte{chars[i/len(chars)], chars[i%len(chars)]}) }
	var out strings.Builder
	out.WriteString("! XPM2\n" + strconv.FormatInt(w, 10) + " " + strconv.FormatInt(h, 10) + " " + strconv.Itoa(len(palette)) + " 2\n")
	for i, p := range palette {
		color := "None"
		if p[3] == 255 {
			color = "#" + hex.EncodeToString(p[:3])
		}
		out.WriteString(symbol(i) + " c " + color + "\n")
	}
	for i, j := range codes {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		out.WriteString(symbol(j))
		if (i+1)%int(w) == 0 {
			out.WriteByte('\n')
		}
	}
	return savedSampleOutput(ctx, out.String())
}
func savedNetpbmSamples(ctx context.Context, in al.Inputs) (any, error) {
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	b, e := savedSampleBytes(ctx, in["data"])
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	at := 0
	space := func(c byte) bool { return c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '\f' || c == '\v' }
	token := func() (string, bool) {
		for at < len(b) {
			if space(b[at]) {
				at++
				continue
			}
			if b[at] == '#' {
				for at < len(b) && b[at] != '\n' {
					at++
				}
				continue
			}
			break
		}
		start := at
		for at < len(b) && !space(b[at]) && b[at] != '#' {
			at++
		}
		return string(b[start:at]), at > start
	}
	if len(b) < 2 || b[0] != 'P' {
		return nil, invalid
	}
	magic, ok := token()
	channels := int64(0)
	if !ok {
		return nil, invalid
	}
	switch magic {
	case "P5":
		channels = 1
	case "P6":
		channels = 3
	default:
		return nil, invalid
	}
	var dims [3]int64
	for i := 0; i < 3; i++ {
		s, ok := token()
		if !ok {
			return nil, invalid
		}
		n, e := strconv.ParseInt(s, 10, 64)
		if e != nil || n < 1 || strconv.FormatInt(n, 10) != s {
			return nil, invalid
		}
		dims[i] = n
	}
	w, h, maxv := dims[0], dims[1], dims[2]
	if maxv > 65535 {
		return nil, invalid
	}
	if w > savedSampleElements/h || w*h > savedSampleElements/channels {
		return nil, al.Reject(al.Limit)
	}
	// Only one required whitespace separator after max value; raw payload
	// may itself begin with whitespace or '#', so never skip further bytes.
	if at >= len(b) || !space(b[at]) {
		return nil, invalid
	}
	if b[at] == '\r' && at+1 < len(b) && b[at+1] == '\n' {
		at += 2
	} else {
		at++
	}
	width := 1
	if maxv > 255 {
		width = 2
	}
	if w*h*channels*int64(width) != int64(len(b)-at) {
		return nil, invalid
	}
	values, e := savedSampleReadIntegers(ctx, b[at:], width, false, binary.BigEndian)
	if e != nil {
		return nil, e
	}
	for _, raw := range values {
		if raw.(int64) > maxv {
			return nil, invalid
		}
	}
	return savedSampleOutput(ctx, al.Inputs{"width": w, "height": h, "channels": channels, "max_sample": maxv, "samples": values})
}
