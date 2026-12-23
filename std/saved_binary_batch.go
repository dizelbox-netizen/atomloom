package std

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

const savedBinaryBytes = 256 << 10
const savedBinaryPixels = 65536
const savedBinaryNodes = 4096

func registerSavedBinaryBatch(r *al.Registry) error {
	for _, x := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
	}{
		{"file.decode_npy_integer_tensor", savedNPYTensor},
		{"image.decode_qoi_rgba", savedQOI},
		{"image.decode_bmp_rgb24", savedBMP},
		{"file.decode_bencode_value", savedBencode},
		{"file.decode_messagepack_value", savedMessagePack},
		{"file.decode_cbor_value", savedCBOR},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: al.Ports{"data": al.String}, Output: al.Object, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedBinaryData(ctx context.Context, in al.Inputs) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	s, ok := in["data"].(string)
	if !ok || len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > base64.StdEncoding.EncodedLen(savedBinaryBytes) {
		return nil, al.Reject(al.Limit)
	}
	b, e := base64.StdEncoding.Strict().DecodeString(s)
	if e != nil || base64.StdEncoding.EncodeToString(b) != s {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > savedBinaryBytes {
		return nil, al.Reject(al.Limit)
	}
	return b, nil
}
func savedBinaryOutput(ctx context.Context, v any) (any, error) {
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

var savedNPYHeader = regexp.MustCompile("^\\{'descr': *'([<>|][iu][1248])', *'fortran_order': *False, *'shape': *\\(([0-9, ]+)\\), *\\} *\\n$")

func savedNPYTensor(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedBinaryData(ctx, in)
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	if len(b) < 10 || string(b[:8]) != "\x93NUMPY\x01\x00" {
		return nil, invalid
	}
	n := int(binary.LittleEndian.Uint16(b[8:10]))
	if n < 1 || n > 4096 || n > len(b)-10 || (10+n)%16 != 0 {
		return nil, invalid
	}
	m := savedNPYHeader.FindSubmatch(b[10 : 10+n])
	if len(m) != 3 {
		return nil, invalid
	}
	desc := string(m[1])
	sz := int(desc[2] - '0')
	if sz == 1 && desc[0] != '|' || sz > 1 && desc[0] == '|' {
		return nil, invalid
	}
	shapeText := strings.TrimSpace(string(m[2]))
	parts := strings.Split(shapeText, ",")
	trailing := len(parts) > 1 && strings.TrimSpace(parts[len(parts)-1]) == ""
	if trailing {
		parts = parts[:len(parts)-1]
	}
	if len(parts) < 1 || len(parts) > 4 || len(parts) == 1 && !trailing {
		return nil, invalid
	}
	shape := make([]any, 0, len(parts))
	count := int64(1)
	for _, p := range parts {
		s := strings.TrimSpace(p)
		v, e := strconv.ParseInt(s, 10, 64)
		if e != nil || v < 1 || strconv.FormatInt(v, 10) != s {
			return nil, invalid
		}
		if v > 65536/count {
			return nil, al.Reject(al.Limit)
		}
		count *= v
		shape = append(shape, v)
	}
	at := 10 + n
	if count*int64(sz) != int64(len(b)-at) {
		return nil, invalid
	}
	var order binary.ByteOrder = binary.LittleEndian
	if desc[0] == '>' {
		order = binary.BigEndian
	}
	values := make([]any, 0, int(count))
	for i := int64(0); i < count; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var u uint64
		switch sz {
		case 1:
			u = uint64(b[at])
		case 2:
			u = uint64(order.Uint16(b[at:]))
		case 4:
			u = uint64(order.Uint32(b[at:]))
		case 8:
			u = order.Uint64(b[at:])
		}
		var value int64
		if desc[1] == 'i' {
			switch sz {
			case 1:
				value = int64(int8(u))
			case 2:
				value = int64(int16(u))
			case 4:
				value = int64(int32(u))
			case 8:
				value = int64(u)
			}
		} else {
			if u > math.MaxInt64 {
				return nil, invalid
			}
			value = int64(u)
		}
		values = append(values, value)
		at += sz
	}
	return savedBinaryOutput(ctx, al.Inputs{"descr": desc, "shape": shape, "values": values})
}
func savedQOI(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedBinaryData(ctx, in)
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	if len(b) < 22 || string(b[:4]) != "qoif" || b[12] != 3 && b[12] != 4 || b[13] > 1 {
		return nil, invalid
	}
	w, h := int64(binary.BigEndian.Uint32(b[4:8])), int64(binary.BigEndian.Uint32(b[8:12]))
	if w < 1 || h < 1 {
		return nil, invalid
	}
	if w > savedBinaryPixels/h {
		return nil, al.Reject(al.Limit)
	}
	count := int(w * h)
	end := len(b) - 8
	if !bytes.Equal(b[end:], []byte{0, 0, 0, 0, 0, 0, 0, 1}) {
		return nil, invalid
	}
	var index [64][4]byte
	px := [4]byte{0, 0, 0, 255}
	out := make([]byte, 0, count*4)
	at := 14
	run := 0
	for i := 0; i < count; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if run > 0 {
			run--
		} else {
			if at >= end {
				return nil, invalid
			}
			op := b[at]
			at++
			switch op {
			case 0xfe:
				if end-at < 3 {
					return nil, invalid
				}
				copy(px[:3], b[at:at+3])
				at += 3
			case 0xff:
				if end-at < 4 {
					return nil, invalid
				}
				copy(px[:], b[at:at+4])
				at += 4
			default:
				switch op & 0xc0 {
				case 0:
					px = index[op&63]
				case 0x40:
					px[0] += ((op >> 4) & 3) - 2
					px[1] += ((op >> 2) & 3) - 2
					px[2] += (op & 3) - 2
				case 0x80:
					if at >= end {
						return nil, invalid
					}
					g := (op & 63) - 32
					extra := b[at]
					at++
					px[0] += g + (extra >> 4) - 8
					px[1] += g
					px[2] += g + (extra & 15) - 8
				case 0xc0:
					run = int(op & 63)
					if run > count-i-1 {
						return nil, invalid
					}
				}
			}
		}
		hash := (int(px[0])*3 + int(px[1])*5 + int(px[2])*7 + int(px[3])*11) % 64
		index[hash] = px
		out = append(out, px[:]...)
	}
	if at != end || run != 0 {
		return nil, invalid
	}
	return savedBinaryOutput(ctx, al.Inputs{"width": w, "height": h, "channels": int64(b[12]), "colorspace": int64(b[13]), "rgba_base64": base64.StdEncoding.EncodeToString(out)})
}
func savedBMP(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedBinaryData(ctx, in)
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	le := binary.LittleEndian
	if len(b) < 54 || string(b[:2]) != "BM" || int64(le.Uint32(b[2:6])) != int64(len(b)) || le.Uint32(b[6:10]) != 0 || le.Uint32(b[10:14]) != 54 || le.Uint32(b[14:18]) != 40 || le.Uint16(b[26:28]) != 1 || le.Uint16(b[28:30]) != 24 || le.Uint32(b[30:34]) != 0 || le.Uint32(b[46:50]) != 0 {
		return nil, invalid
	}
	w := int64(int32(le.Uint32(b[18:22])))
	h := int64(int32(le.Uint32(b[22:26])))
	top := h < 0
	if top {
		h = -h
	}
	if w < 1 || h < 1 {
		return nil, invalid
	}
	if w > savedBinaryPixels/h {
		return nil, al.Reject(al.Limit)
	}
	stride := (w*3 + 3) &^ 3
	size := stride * h
	declared := int64(le.Uint32(b[34:38]))
	if size != int64(len(b)-54) || declared != 0 && declared != size {
		return nil, invalid
	}
	out := make([]byte, 0, int(w*h*3))
	for y := int64(0); y < h; y++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		source := y
		if !top {
			source = h - 1 - y
		}
		at := 54 + source*stride
		for x := int64(0); x < w; x++ {
			p := at + x*3
			out = append(out, b[p+2], b[p+1], b[p])
		}
	}
	return savedBinaryOutput(ctx, al.Inputs{"width": w, "height": h, "rgb_base64": base64.StdEncoding.EncodeToString(out)})
}

type savedValueParser struct {
	ctx       context.Context
	b         []byte
	at, nodes int
}

func (p *savedValueParser) node(depth int) error {
	if p.ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	p.nodes++
	if depth > 32 || p.nodes > savedBinaryNodes {
		return al.Reject(al.Limit)
	}
	return nil
}
func (p *savedValueParser) take(n uint64) ([]byte, error) {
	if n > uint64(len(p.b)-p.at) {
		return nil, al.Reject(al.Invalid)
	}
	v := p.b[p.at : p.at+int(n)]
	p.at += int(n)
	return v, nil
}
func (p *savedValueParser) num(n uint64) (uint64, error) {
	b, e := p.take(n)
	if e != nil {
		return 0, e
	}
	var u uint64
	for _, x := range b {
		u = u<<8 | uint64(x)
	}
	return u, nil
}
func (p *savedValueParser) text(n uint64) (any, error) {
	b, e := p.take(n)
	if e != nil {
		return nil, e
	}
	if !utf8.Valid(b) {
		return nil, al.Reject(al.Invalid)
	}
	return string(b), nil
}
func (p *savedValueParser) blob(n uint64) (any, error) {
	b, e := p.take(n)
	if e != nil {
		return nil, e
	}
	return al.Inputs{"bytes_base64": base64.StdEncoding.EncodeToString(b)}, nil
}

type savedDecode func(int) (any, error)

func (p *savedValueParser) array(n uint64, depth int, decode savedDecode) (any, error) {
	if n > savedBinaryNodes {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, int(n))
	for i := uint64(0); i < n; i++ {
		v, e := decode(depth + 1)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, nil
}
func (p *savedValueParser) mapping(n uint64, depth int, decode savedDecode) (any, error) {
	if n > savedBinaryNodes {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, int(n))
	seen := map[string]bool{}
	for i := uint64(0); i < n; i++ {
		k, e := decode(depth + 1)
		if e != nil {
			return nil, e
		}
		s, ok := k.(string)
		if !ok || seen[s] {
			return nil, al.Reject(al.Invalid)
		}
		seen[s] = true
		v, e := decode(depth + 1)
		if e != nil {
			return nil, e
		}
		out = append(out, al.Inputs{"key": s, "value": v})
	}
	return al.Inputs{"map": out}, nil
}
func (p *savedValueParser) bstr() ([]byte, error) {
	start := p.at
	for p.at < len(p.b) && p.b[p.at] >= '0' && p.b[p.at] <= '9' {
		p.at++
	}
	if start == p.at || p.at >= len(p.b) || p.b[p.at] != ':' || p.at-start > 1 && p.b[start] == '0' {
		return nil, al.Reject(al.Invalid)
	}
	n, e := strconv.ParseUint(string(p.b[start:p.at]), 10, 64)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	p.at++
	return p.take(n)
}
func (p *savedValueParser) bencode(depth int) (any, error) {
	if e := p.node(depth); e != nil {
		return nil, e
	}
	if p.at >= len(p.b) {
		return nil, al.Reject(al.Invalid)
	}
	c := p.b[p.at]
	switch c {
	case 'i':
		p.at++
		start := p.at
		for p.at < len(p.b) && p.b[p.at] != 'e' {
			p.at++
		}
		if p.at >= len(p.b) {
			return nil, al.Reject(al.Invalid)
		}
		s := string(p.b[start:p.at])
		p.at++
		n, e := strconv.ParseInt(s, 10, 64)
		if e != nil || strconv.FormatInt(n, 10) != s {
			return nil, al.Reject(al.Invalid)
		}
		return n, nil
	case 'l', 'd':
		p.at++
		out := make([]any, 0)
		var prev []byte
		for {
			if p.at >= len(p.b) {
				return nil, al.Reject(al.Invalid)
			}
			if p.b[p.at] == 'e' {
				p.at++
				break
			}
			if c == 'l' {
				v, e := p.bencode(depth + 1)
				if e != nil {
					return nil, e
				}
				out = append(out, v)
			} else {
				if e := p.node(depth + 1); e != nil {
					return nil, e
				}
				k, e := p.bstr()
				if e != nil {
					return nil, e
				}
				if len(out) > 0 && bytes.Compare(prev, k) >= 0 {
					return nil, al.Reject(al.Invalid)
				}
				prev = k
				v, e := p.bencode(depth + 1)
				if e != nil {
					return nil, e
				}
				out = append(out, al.Inputs{"key_base64": base64.StdEncoding.EncodeToString(k), "value": v})
			}
		}
		if c == 'd' {
			return al.Inputs{"dictionary": out}, nil
		}
		return out, nil
	default:
		v, e := p.bstr()
		if e != nil {
			return nil, e
		}
		return al.Inputs{"bytes_base64": base64.StdEncoding.EncodeToString(v)}, nil
	}
}
func (p *savedValueParser) msgpack(depth int) (any, error) {
	if e := p.node(depth); e != nil {
		return nil, e
	}
	b, e := p.take(1)
	if e != nil {
		return nil, e
	}
	c := b[0]
	invalid := al.Reject(al.Invalid)
	switch {
	case c <= 0x7f:
		return int64(c), nil
	case c >= 0xe0:
		return int64(int8(c)), nil
	case c >= 0xa0 && c <= 0xbf:
		return p.text(uint64(c & 31))
	case c >= 0x90 && c <= 0x9f:
		return p.array(uint64(c&15), depth, p.msgpack)
	case c >= 0x80 && c <= 0x8f:
		return p.mapping(uint64(c&15), depth, p.msgpack)
	}
	if c == 0xc0 {
		return nil, nil
	}
	if c == 0xc2 || c == 0xc3 {
		return c == 0xc3, nil
	}
	if c >= 0xcc && c <= 0xd3 {
		n, e := p.num(uint64(1 << (c & 3)))
		if e != nil {
			return nil, e
		}
		if c <= 0xcf {
			if n > math.MaxInt64 {
				return nil, invalid
			}
			return int64(n), nil
		}
		switch c {
		case 0xd0:
			return int64(int8(n)), nil
		case 0xd1:
			return int64(int16(n)), nil
		case 0xd2:
			return int64(int32(n)), nil
		case 0xd3:
			return int64(n), nil
		}
	}
	var width uint64
	var kind byte
	switch c {
	case 0xc4, 0xc5, 0xc6:
		width = 1 << uint(c-0xc4)
		kind = 'b'
	case 0xd9, 0xda, 0xdb:
		width = 1 << uint(c-0xd9)
		kind = 's'
	case 0xdc, 0xdd:
		width = 2 << uint(c-0xdc)
		kind = 'a'
	case 0xde, 0xdf:
		width = 2 << uint(c-0xde)
		kind = 'm'
	default:
		return nil, invalid
	}
	n, e := p.num(width)
	if e != nil {
		return nil, e
	}
	switch kind {
	case 'b':
		return p.blob(n)
	case 's':
		return p.text(n)
	case 'a':
		return p.array(n, depth, p.msgpack)
	default:
		return p.mapping(n, depth, p.msgpack)
	}
}
func (p *savedValueParser) cbor(depth int) (any, error) {
	if e := p.node(depth); e != nil {
		return nil, e
	}
	b, e := p.take(1)
	if e != nil {
		return nil, e
	}
	major, extra := b[0]>>5, b[0]&31
	invalid := al.Reject(al.Invalid)
	if major == 7 {
		switch extra {
		case 20:
			return false, nil
		case 21:
			return true, nil
		case 22:
			return nil, nil
		default:
			return nil, invalid
		}
	}
	if major == 6 {
		return nil, invalid
	}
	var n uint64
	if extra < 24 {
		n = uint64(extra)
	} else if extra <= 27 {
		n, e = p.num(1 << uint(extra-24))
		if e != nil {
			return nil, e
		}
		min := []uint64{24, 256, 65536, 4294967296}[extra-24]
		if n < min {
			return nil, invalid
		}
	} else {
		return nil, invalid
	}
	switch major {
	case 0:
		if n > math.MaxInt64 {
			return nil, invalid
		}
		return int64(n), nil
	case 1:
		if n > math.MaxInt64 {
			return nil, invalid
		}
		return -1 - int64(n), nil
	case 2:
		return p.blob(n)
	case 3:
		return p.text(n)
	case 4:
		return p.array(n, depth, p.cbor)
	case 5:
		return p.mapping(n, depth, p.cbor)
	default:
		return nil, invalid
	}
}
func savedStructured(ctx context.Context, in al.Inputs, kind string) (any, error) {
	b, e := savedBinaryData(ctx, in)
	if e != nil {
		return nil, e
	}
	p := savedValueParser{ctx: ctx, b: b}
	var v any
	switch kind {
	case "bencode":
		v, e = p.bencode(0)
	case "msgpack":
		v, e = p.msgpack(0)
	case "cbor":
		v, e = p.cbor(0)
	}
	if e != nil {
		return nil, e
	}
	if p.at != len(b) {
		return nil, al.Reject(al.Invalid)
	}
	return savedBinaryOutput(ctx, al.Inputs{"value": v})
}
func savedBencode(ctx context.Context, in al.Inputs) (any, error) {
	return savedStructured(ctx, in, "bencode")
}
func savedMessagePack(ctx context.Context, in al.Inputs) (any, error) {
	return savedStructured(ctx, in, "msgpack")
}
func savedCBOR(ctx context.Context, in al.Inputs) (any, error) {
	return savedStructured(ctx, in, "cbor")
}
