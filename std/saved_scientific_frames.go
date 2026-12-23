package std

import (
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

const savedScientificFrameCap = 256 << 10

func registerSavedScientificFrames(r *al.Registry) error {
	for _, x := range []struct {
		name, port string
		kind, out  al.Kind
		fn         func(context.Context, al.Inputs) (any, error)
	}{
		{"file.decode_fits_integer_image", "bytes_base64", al.String, al.Object, savedFITSRead},
		{"file.encode_fits_integer_image", "image", al.Object, al.String, savedFITSWrite},
		{"file.decode_netcdf_classic_integer_variable", "bytes_base64", al.String, al.Object, savedNCRead},
		{"file.encode_netcdf_classic_integer_variable", "variable", al.Object, al.String, savedNCWrite},
		{"image.decode_sun_raster_rgb24", "bytes_base64", al.String, al.Object, savedSunRasterRead},
		{"image.encode_sun_raster_rgb24", "image", al.Object, al.String, savedSunRasterWrite},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: al.Ports{x.port: x.kind}, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedScientificFrameBytes(v any) ([]byte, error) {
	s, ok := v.(string)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > base64.StdEncoding.EncodedLen(savedScientificFrameCap) {
		return nil, al.Reject(al.Limit)
	}
	b, e := base64.StdEncoding.Strict().DecodeString(s)
	if e != nil || base64.StdEncoding.EncodeToString(b) != s {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > savedScientificFrameCap {
		return nil, al.Reject(al.Limit)
	}
	return b, nil
}
func savedScientificFrameOut(ctx context.Context, v any) (any, error) {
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
func savedScientificFrameEncoded(ctx context.Context, b []byte) (any, error) {
	if len(b) > savedScientificFrameCap {
		return nil, al.Reject(al.Limit)
	}
	return savedScientificFrameOut(ctx, base64.StdEncoding.EncodeToString(b))
}
func savedScientificFrameInts(ctx context.Context, values []any, width int, signed bool) ([]byte, error) {
	if len(values) > 65536 || len(values)*width > savedScientificFrameCap {
		return nil, al.Reject(al.Limit)
	}
	out := []byte{}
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
			m := int64(1) << uint(8*width-1)
			if v < -m || v >= m {
				return nil, bad
			}
		}
		if !signed && (v < 0 || v > 255) {
			return nil, bad
		}
		switch width {
		case 1:
			out = append(out, byte(v))
		case 2:
			out = binary.BigEndian.AppendUint16(out, uint16(v))
		case 4:
			out = binary.BigEndian.AppendUint32(out, uint32(v))
		case 8:
			out = binary.BigEndian.AppendUint64(out, uint64(v))
		default:
			return nil, bad
		}
	}
	return out, nil
}
func savedScientificFrameProduct(shape []any, allowScalar bool) (int64, error) {
	if len(shape) > 8 {
		return 0, al.Reject(al.Limit)
	}
	if !allowScalar && len(shape) == 0 {
		return 0, al.Reject(al.Invalid)
	}
	n := int64(1)
	for _, raw := range shape {
		v, ok := raw.(int64)
		if !ok || v <= 0 {
			return 0, al.Reject(al.Invalid)
		}
		if v > 65536/n {
			return 0, al.Reject(al.Limit)
		}
		n *= v
	}
	return n, nil
}
func savedFITSRead(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	if len(in) != 1 {
		return nil, bad
	}
	b, e := savedScientificFrameBytes(in["bytes_base64"])
	if e != nil {
		return nil, e
	}
	if len(b) < 2880 || len(b)%2880 != 0 {
		return nil, bad
	}
	at := 0
	card := func() (string, string, bool) {
		if at+80 > len(b) {
			return "", "", false
		}
		s := string(b[at : at+80])
		at += 80
		for _, c := range []byte(s) {
			if c < 32 || c > 126 {
				return "", "", false
			}
		}
		key := strings.TrimRight(s[:8], " ")
		if s[8:10] != "= " {
			return key, s[8:], true
		}
		v, _, _ := strings.Cut(s[10:], "/")
		return key, strings.TrimSpace(v), true
	}
	readval := func(key string) (string, bool) {
		k, v, ok := card()
		if !ok || k != key || string(b[at-72:at-70]) != "= " {
			return "", false
		}
		return v, true
	}
	num := func(key string) (int64, bool) {
		s, ok := readval(key)
		if !ok {
			return 0, false
		}
		n, e := strconv.ParseInt(s, 10, 64)
		return n, e == nil && strconv.FormatInt(n, 10) == s
	}
	simple, ok := readval("SIMPLE")
	if !ok || simple != "T" {
		return nil, bad
	}
	bit, ok := num("BITPIX")
	if !ok || (bit != 8 && bit != 16 && bit != 32 && bit != 64) {
		return nil, bad
	}
	rank, ok := num("NAXIS")
	if !ok || rank < 1 || rank > 8 {
		return nil, bad
	}
	shape := []any{}
	for i := int64(1); i <= rank; i++ {
		n, ok := num("NAXIS" + strconv.FormatInt(i, 10))
		if !ok || n < 1 {
			return nil, bad
		}
		shape = append(shape, n)
	}
	count, e := savedScientificFrameProduct(shape, false)
	if e != nil {
		return nil, e
	}
	for {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		key, v, ok := card()
		if !ok {
			return nil, bad
		}
		if key == "END" {
			if strings.TrimSpace(string(b[at-72:at])) != "" {
				return nil, bad
			}
			break
		}
		if key != "" && key != "COMMENT" && key != "HISTORY" {
			return nil, bad
		}
		if key == "" && strings.TrimSpace(v) != "" {
			return nil, bad
		}
	}
	start := (at + 2879) / 2880 * 2880
	if start > len(b) {
		return nil, bad
	}
	for _, v := range b[at:start] {
		if v != ' ' {
			return nil, bad
		}
	}
	end := start + int(count*bit/8)
	padded := (end + 2879) / 2880 * 2880
	if end > len(b) || padded != len(b) {
		return nil, bad
	}
	for _, v := range b[end:] {
		if v != 0 {
			return nil, bad
		}
	}
	values, e := savedSampleReadIntegers(ctx, b[start:end], int(bit/8), bit != 8, binary.BigEndian)
	if e != nil {
		return nil, e
	}
	return savedScientificFrameOut(ctx, al.Inputs{"bitpix": bit, "shape": shape, "values": values})
}
func savedFITSWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	im, ok := in["image"].(al.Inputs)
	if len(in) != 1 || !ok || len(im) != 3 {
		return nil, bad
	}
	bit, bok := im["bitpix"].(int64)
	shape, sok := im["shape"].([]any)
	values, vok := im["values"].([]any)
	if !bok || !sok || !vok || (bit != 8 && bit != 16 && bit != 32 && bit != 64) {
		return nil, bad
	}
	n, e := savedScientificFrameProduct(shape, false)
	if e != nil {
		return nil, e
	}
	if int64(len(values)) != n {
		return nil, bad
	}
	payload, e := savedScientificFrameInts(ctx, values, int(bit/8), bit != 8)
	if e != nil {
		return nil, e
	}
	out := []byte{}
	card := func(k, v string) {
		s := fmt.Sprintf("%-8s= %20s", k, v)
		out = append(out, s...)
		out = append(out, strings.Repeat(" ", 80-len(s))...)
	}
	card("SIMPLE", "T")
	card("BITPIX", strconv.FormatInt(bit, 10))
	card("NAXIS", strconv.Itoa(len(shape)))
	for i, n := range shape {
		card("NAXIS"+strconv.Itoa(i+1), strconv.FormatInt(n.(int64), 10))
	}
	out = append(out, "END"...)
	out = append(out, strings.Repeat(" ", 77)...)
	for len(out)%2880 != 0 {
		out = append(out, ' ')
	}
	out = append(out, payload...)
	for len(out)%2880 != 0 {
		out = append(out, 0)
	}
	return savedScientificFrameEncoded(ctx, out)
}

var savedNCName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]{0,127}$`)

func savedNCRead(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	if len(in) != 1 {
		return nil, bad
	}
	b, e := savedScientificFrameBytes(in["bytes_base64"])
	if e != nil {
		return nil, e
	}
	if len(b) < 8 || string(b[:4]) != "CDF\x01" || binary.BigEndian.Uint32(b[4:8]) != 0 {
		return nil, bad
	}
	at := 8
	u := func() (uint32, bool) {
		if at+4 > len(b) {
			return 0, false
		}
		v := binary.BigEndian.Uint32(b[at : at+4])
		at += 4
		return v, true
	}
	name := func() (string, bool) {
		n, ok := u()
		if !ok || n < 1 || n > 128 {
			return "", false
		}
		pad := (int(n) + 3) &^ 3
		if at+pad > len(b) {
			return "", false
		}
		s := string(b[at : at+int(n)])
		for _, c := range b[at+int(n) : at+pad] {
			if c != 0 {
				return "", false
			}
		}
		at += pad
		return s, savedNCName.MatchString(s)
	}
	absent := func() bool { t, tok := u(); n, nok := u(); return tok && nok && t == 0 && n == 0 }
	tag, tok := u()
	nd, nok := u()
	if !tok || !nok || nd > 8 || nd == 0 && tag != 0 || nd > 0 && tag != 10 {
		return nil, bad
	}
	dims := []any{}
	shape := []any{}
	seen := map[string]bool{}
	for i := uint32(0); i < nd; i++ {
		s, ok := name()
		v, vok := u()
		if !ok || !vok || v == 0 || seen[s] {
			return nil, bad
		}
		seen[s] = true
		dims = append(dims, al.Inputs{"name": s, "length": int64(v)})
		shape = append(shape, int64(v))
	}
	if !absent() {
		return nil, bad
	}
	tag, tok = u()
	nv, nok := u()
	if !tok || !nok || tag != 11 || nv != 1 {
		return nil, bad
	}
	variable, ok := name()
	rank, rok := u()
	if !ok || !rok || rank != nd {
		return nil, bad
	}
	for i := uint32(0); i < rank; i++ {
		id, ok := u()
		if !ok || id != i {
			return nil, bad
		}
	}
	if !absent() {
		return nil, bad
	}
	typ, tok := u()
	vsize, vok := u()
	begin, bok := u()
	if !tok || !vok || !bok || uint64(begin) != uint64(at) {
		return nil, bad
	}
	kind := ""
	width := 0
	switch typ {
	case 1:
		kind = "int8"
		width = 1
	case 3:
		kind = "int16"
		width = 2
	case 4:
		kind = "int32"
		width = 4
	default:
		return nil, bad
	}
	n, e := savedScientificFrameProduct(shape, true)
	if e != nil {
		return nil, e
	}
	size := int(n) * width
	pad := (size + 3) &^ 3
	if uint32(pad) != vsize || len(b)-at != pad {
		return nil, bad
	}
	for _, c := range b[at+size:] {
		if c != 0 {
			return nil, bad
		}
	}
	values, e := savedSampleReadIntegers(ctx, b[at:at+size], width, true, binary.BigEndian)
	if e != nil {
		return nil, e
	}
	return savedScientificFrameOut(ctx, al.Inputs{"name": variable, "dimensions": dims, "kind": kind, "values": values})
}
func savedNCWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	v, ok := in["variable"].(al.Inputs)
	if !ok || len(in) != 1 || len(v) != 4 {
		return nil, bad
	}
	name, nok := v["name"].(string)
	dims, dok := v["dimensions"].([]any)
	kind, kok := v["kind"].(string)
	values, vok := v["values"].([]any)
	if !nok || !dok || !kok || !vok || !savedNCName.MatchString(name) {
		return nil, bad
	}
	if len(dims) > 8 {
		return nil, al.Reject(al.Limit)
	}
	out := []byte("CDF\x01")
	put := func(v uint32) { out = binary.BigEndian.AppendUint32(out, v) }
	putName := func(s string) {
		put(uint32(len(s)))
		out = append(out, s...)
		for len(out)%4 != 0 {
			out = append(out, 0)
		}
	}
	put(0)
	if len(dims) == 0 {
		put(0)
	} else {
		put(10)
	}
	put(uint32(len(dims)))
	shape := []any{}
	seen := map[string]bool{}
	for _, raw := range dims {
		d, ok := raw.(al.Inputs)
		if !ok || len(d) != 2 {
			return nil, bad
		}
		s, sok := d["name"].(string)
		n, nok := d["length"].(int64)
		if !sok || !nok || !savedNCName.MatchString(s) || seen[s] || n < 1 || n > 65536 {
			return nil, bad
		}
		seen[s] = true
		shape = append(shape, n)
		putName(s)
		put(uint32(n))
	}
	n, e := savedScientificFrameProduct(shape, true)
	if e != nil {
		return nil, e
	}
	if int64(len(values)) != n {
		return nil, bad
	}
	var typ uint32
	width := 0
	switch kind {
	case "int8":
		typ, width = 1, 1
	case "int16":
		typ, width = 3, 2
	case "int32":
		typ, width = 4, 4
	default:
		return nil, bad
	}
	payload, e := savedScientificFrameInts(ctx, values, width, true)
	if e != nil {
		return nil, e
	}
	for len(payload)%4 != 0 {
		payload = append(payload, 0)
	}
	put(0)
	put(0)
	put(11)
	put(1)
	putName(name)
	put(uint32(len(dims)))
	for i := range dims {
		put(uint32(i))
	}
	put(0)
	put(0)
	put(typ)
	put(uint32(len(payload)))
	put(uint32(len(out) + 4))
	out = append(out, payload...)
	return savedScientificFrameEncoded(ctx, out)
}
func savedSunRasterRead(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	if len(in) != 1 {
		return nil, bad
	}
	b, e := savedScientificFrameBytes(in["bytes_base64"])
	if e != nil {
		return nil, e
	}
	if len(b) < 32 {
		return nil, bad
	}
	u := binary.BigEndian.Uint32
	if u(b[:4]) != 0x59a66a95 || u(b[12:16]) != 24 || u(b[24:28]) != 0 || u(b[28:32]) != 0 {
		return nil, bad
	}
	w, h := uint64(u(b[4:8])), uint64(u(b[8:12]))
	kind := u(b[20:24])
	order := "bgr"
	if kind == 3 {
		order = "rgb"
	} else if kind != 1 {
		return nil, bad
	}
	if w == 0 || h == 0 {
		return nil, bad
	}
	if w > 65536/h || w*h > 65536/3 {
		return nil, al.Reject(al.Limit)
	}
	stride := (w*3 + 1) &^ uint64(1)
	length := stride * h
	if uint64(u(b[16:20])) != length || uint64(len(b)-32) != length {
		return nil, bad
	}
	rgb := []byte{}
	for y := uint64(0); y < h; y++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := b[32+y*stride : 32+(y+1)*stride]
		for x := uint64(0); x < w*3; x += 3 {
			if order == "rgb" {
				rgb = append(rgb, row[x:x+3]...)
			} else {
				rgb = append(rgb, row[x+2], row[x+1], row[x])
			}
		}
		if stride > w*3 && row[stride-1] != 0 {
			return nil, bad
		}
	}
	return savedScientificFrameOut(ctx, al.Inputs{"width": int64(w), "height": int64(h), "order": order, "rgb_base64": base64.StdEncoding.EncodeToString(rgb)})
}
func savedSunRasterWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	im, ok := in["image"].(al.Inputs)
	if !ok || len(in) != 1 || len(im) != 4 {
		return nil, bad
	}
	w, wok := im["width"].(int64)
	h, hok := im["height"].(int64)
	order, ook := im["order"].(string)
	if !wok || !hok || !ook || w < 1 || h < 1 || (order != "rgb" && order != "bgr") {
		return nil, bad
	}
	if w > 65536/h || w*h > 65536/3 {
		return nil, al.Reject(al.Limit)
	}
	rgb, e := savedScientificFrameBytes(im["rgb_base64"])
	if e != nil {
		return nil, e
	}
	if int64(len(rgb)) != w*h*3 {
		return nil, bad
	}
	stride := (w*3 + 1) &^ int64(1)
	kind := uint32(1)
	if order == "rgb" {
		kind = 3
	}
	out := []byte{}
	for _, v := range []uint32{0x59a66a95, uint32(w), uint32(h), 24, uint32(stride * h), kind, 0, 0} {
		out = binary.BigEndian.AppendUint32(out, v)
	}
	for y := int64(0); y < h; y++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := rgb[y*w*3 : (y+1)*w*3]
		for x := int64(0); x < w*3; x += 3 {
			if order == "rgb" {
				out = append(out, row[x:x+3]...)
			} else {
				out = append(out, row[x+2], row[x+1], row[x])
			}
		}
		if stride > w*3 {
			out = append(out, 0)
		}
	}
	return savedScientificFrameEncoded(ctx, out)
}
