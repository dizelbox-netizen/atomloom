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
	"strconv"
	"strings"
	"unicode/utf16"
)

const savedInterchangeCap = 256 << 10

func registerSavedInterchangeBatch(r *al.Registry) error {
	for _, x := range []struct {
		name, port string
		out        al.Kind
		fn         func(context.Context, al.Inputs) (any, error)
	}{
		{"file.decode_protobuf_wire", "data", al.Records, savedProtoWire},
		{"file.decode_wkb_geometry", "data", al.Object, savedWKBGeometry},
		{"file.decode_rtf_plain", "text", al.String, savedRTFPlain},
		{"file.decode_nrrd_integer_tensor", "data", al.Object, savedNRRDTensor},
		{"encoding.quoted_printable_encode_bytes", "data", al.String, savedQPEncode},
		{"encoding.uu_encode_bytes", "data", al.String, savedUUEncode},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: al.Ports{x.port: al.String}, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedInterchangeData(ctx context.Context, in al.Inputs) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	s, ok := in["data"].(string)
	if len(in) != 1 || !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > base64.StdEncoding.EncodedLen(savedInterchangeCap) {
		return nil, al.Reject(al.Limit)
	}
	b, e := base64.StdEncoding.Strict().DecodeString(s)
	if e != nil || base64.StdEncoding.EncodeToString(b) != s {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > savedInterchangeCap {
		return nil, al.Reject(al.Limit)
	}
	return b, nil
}
func savedInterchangeOutput(ctx context.Context, v any) (any, error) {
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
func savedProtoWire(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedInterchangeData(ctx, in)
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	at := 0
	varint := func() (uint64, bool) {
		var n uint64
		for i := 0; i < 10; i++ {
			if at >= len(b) {
				return 0, false
			}
			x := b[at]
			at++
			if i == 9 && x > 1 {
				return 0, false
			}
			n |= uint64(x&127) << uint(7*i)
			if x&128 == 0 {
				return n, i == 0 || x != 0
			}
		}
		return 0, false
	}
	out := make([]any, 0)
	for at < len(b) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(out) >= 4096 {
			return nil, al.Reject(al.Limit)
		}
		start := at
		tag, ok := varint()
		if !ok || tag>>3 == 0 || tag>>3 > 536870911 {
			return nil, invalid
		}
		wire := tag & 7
		kind := ""
		var value string
		switch wire {
		case 0:
			n, ok := varint()
			if !ok {
				return nil, invalid
			}
			kind = "varint"
			value = strconv.FormatUint(n, 10)
		case 1:
			if len(b)-at < 8 {
				return nil, invalid
			}
			kind = "fixed64"
			value = strconv.FormatUint(binary.LittleEndian.Uint64(b[at:at+8]), 10)
			at += 8
		case 2:
			n, ok := varint()
			if !ok || n > uint64(len(b)-at) {
				return nil, invalid
			}
			kind = "bytes"
			value = base64.StdEncoding.EncodeToString(b[at : at+int(n)])
			at += int(n)
		case 5:
			if len(b)-at < 4 {
				return nil, invalid
			}
			kind = "fixed32"
			value = strconv.FormatUint(uint64(binary.LittleEndian.Uint32(b[at:at+4])), 10)
			at += 4
		default:
			return nil, invalid
		}
		out = append(out, al.Inputs{"ordinal": int64(len(out)), "offset": int64(start), "field": int64(tag >> 3), "kind": kind, "value": value})
	}
	return savedInterchangeOutput(ctx, out)
}
func savedWKBGeometry(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedInterchangeData(ctx, in)
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	if len(b) < 5 {
		return nil, invalid
	}
	var order binary.ByteOrder
	switch b[0] {
	case 0:
		order = binary.BigEndian
	case 1:
		order = binary.LittleEndian
	default:
		return nil, invalid
	}
	kind := order.Uint32(b[1:5])
	at := 5
	points := 0
	type xy struct{ x, y uint64 }
	point := func() (any, xy, error) {
		var raw xy
		if ctx.Err() != nil {
			return nil, raw, al.Reject(al.Canceled)
		}
		if points >= 4096 {
			return nil, raw, al.Reject(al.Limit)
		}
		if len(b)-at < 16 {
			return nil, raw, invalid
		}
		raw = xy{order.Uint64(b[at:]), order.Uint64(b[at+8:])}
		at += 16
		points++
		out := make([]any, 2)
		for i, u := range []uint64{raw.x, raw.y} {
			v := math.Float64frombits(u)
			r := new(big.Rat).SetFloat64(v)
			if r == nil {
				return nil, raw, invalid
			}
			var bits [8]byte
			binary.BigEndian.PutUint64(bits[:], u)
			out[i] = al.Inputs{"bits_hex": hex.EncodeToString(bits[:]), "numerator": r.Num().String(), "denominator": r.Denom().String()}
		}
		return out, raw, nil
	}
	count := func() (int, error) {
		if len(b)-at < 4 {
			return 0, invalid
		}
		n := order.Uint32(b[at:])
		at += 4
		if n > 4096 {
			return 0, al.Reject(al.Limit)
		}
		return int(n), nil
	}
	name := ""
	var coordinates any
	switch kind {
	case 1:
		name = "Point"
		v, _, e := point()
		if e != nil {
			return nil, e
		}
		coordinates = v
	case 2:
		name = "LineString"
		n, e := count()
		if e != nil {
			return nil, e
		}
		if n < 2 {
			return nil, invalid
		}
		line := make([]any, 0, n)
		for i := 0; i < n; i++ {
			v, _, e := point()
			if e != nil {
				return nil, e
			}
			line = append(line, v)
		}
		coordinates = line
	case 3:
		name = "Polygon"
		n, e := count()
		if e != nil {
			return nil, e
		}
		if n < 1 || n > 256 {
			return nil, invalid
		}
		rings := make([]any, 0, n)
		for i := 0; i < n; i++ {
			nr, e := count()
			if e != nil {
				return nil, e
			}
			if nr < 4 {
				return nil, invalid
			}
			r := make([]any, 0, nr)
			var first, last xy
			for j := 0; j < nr; j++ {
				v, raw, e := point()
				if e != nil {
					return nil, e
				}
				if j == 0 {
					first = raw
				}
				last = raw
				r = append(r, v)
			}
			if math.Float64frombits(first.x) != math.Float64frombits(last.x) || math.Float64frombits(first.y) != math.Float64frombits(last.y) {
				return nil, invalid
			}
			rings = append(rings, r)
		}
		coordinates = rings
	default:
		return nil, invalid
	}
	if at != len(b) {
		return nil, invalid
	}
	return savedInterchangeOutput(ctx, al.Inputs{"type": name, "coordinates": coordinates})
}
func savedRTFPlain(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	s, ok := in["text"].(string)
	if len(in) != 1 || !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > savedInterchangeCap {
		return nil, al.Reject(al.Limit)
	}
	invalid := al.Reject(al.Invalid)
	prefix := "{\\rtf1\\ansi "
	if !strings.HasPrefix(s, prefix) {
		return nil, invalid
	}
	at := len(prefix)
	depth := 1
	var out strings.Builder
	letter := func(c byte) bool { return c >= 'a' && c <= 'z' }
	control := func() (string, string, error) {
		start := at
		for at < len(s) && letter(s[at]) {
			at++
		}
		if start == at {
			return "", "", invalid
		}
		word := s[start:at]
		start = at
		if at < len(s) && s[at] == '-' {
			at++
		}
		for at < len(s) && s[at] >= '0' && s[at] <= '9' {
			at++
		}
		param := s[start:at]
		if param == "-" {
			return "", "", invalid
		}
		if at < len(s) && s[at] == ' ' {
			at++
		}
		return word, param, nil
	}
	unit := func(param string) (rune, error) {
		n, e := strconv.ParseInt(param, 10, 16)
		if e != nil || strconv.FormatInt(n, 10) != param || at >= len(s) || s[at] != '?' {
			return 0, invalid
		}
		at++
		return rune(uint16(int16(n))), nil
	}
	for at < len(s) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		c := s[at]
		at++
		switch c {
		case '{':
			depth++
			if depth > 32 {
				return nil, al.Reject(al.Limit)
			}
		case '}':
			depth--
			if depth == 0 {
				if at != len(s) {
					return nil, invalid
				}
				return savedInterchangeOutput(ctx, out.String())
			}
		case '\\':
			if at >= len(s) {
				return nil, invalid
			}
			switch s[at] {
			case '\\', '{', '}':
				out.WriteByte(s[at])
				at++
			case '\'':
				if len(s)-at < 3 {
					return nil, invalid
				}
				v, e := strconv.ParseUint(s[at+1:at+3], 16, 8)
				if e != nil || v < 32 || v > 126 {
					return nil, invalid
				}
				out.WriteByte(byte(v))
				at += 3
			default:
				word, param, e := control()
				if e != nil {
					return nil, e
				}
				switch word {
				case "par", "line", "tab", "plain", "ulnone":
					if param != "" {
						return nil, invalid
					}
					if word == "tab" {
						out.WriteByte('\t')
					} else if word == "par" || word == "line" {
						out.WriteByte('\n')
					}
				case "b", "i", "ul", "strike":
					if param != "" && param != "0" && param != "1" {
						return nil, invalid
					}
				case "uc":
					if param != "1" {
						return nil, invalid
					}
				case "u":
					v, e := unit(param)
					if e != nil {
						return nil, e
					}
					if v >= 0xd800 && v <= 0xdbff {
						if !strings.HasPrefix(s[at:], "\\u") {
							return nil, invalid
						}
						at++
						w, p, e := control()
						if e != nil || w != "u" {
							return nil, invalid
						}
						low, e := unit(p)
						if e != nil || low < 0xdc00 || low > 0xdfff {
							return nil, invalid
						}
						v = utf16.DecodeRune(v, low)
					} else if v >= 0xdc00 && v <= 0xdfff {
						return nil, invalid
					}
					out.WriteRune(v)
				default:
					return nil, invalid
				}
			}
		case '\r', '\n': // raw source formatting, not displayed
		default:
			if c < 32 || c > 126 {
				return nil, invalid
			}
			out.WriteByte(c)
		}
		if out.Len() > savedInterchangeCap {
			return nil, al.Reject(al.Limit)
		}
	}
	return nil, invalid
}
func savedNRRDTensor(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedInterchangeData(ctx, in)
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	sep := bytes.Index(b, []byte("\n\n"))
	sepLen := 2
	crlf := bytes.Index(b, []byte("\r\n\r\n"))
	if crlf >= 0 && (sep < 0 || crlf < sep) {
		sep = crlf
		sepLen = 4
	}
	if sep < 0 || sep > 4096 {
		return nil, invalid
	}
	h := string(b[:sep])
	if sepLen == 4 {
		h = strings.ReplaceAll(h, "\r\n", "\n")
	}
	if strings.ContainsRune(h, '\r') {
		return nil, invalid
	}
	for _, c := range []byte(h) {
		if c != '\n' && c != '\t' && (c < 32 || c > 126) {
			return nil, invalid
		}
	}
	lines := strings.Split(h, "\n")
	if len(lines) < 2 || lines[0] != "NRRD0005" {
		return nil, invalid
	}
	fields := map[string]string{}
	for _, line := range lines[1:] {
		if strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		v = strings.TrimSpace(v)
		if !ok || v == "" || fields[k] != "" {
			return nil, invalid
		}
		switch k {
		case "type", "dimension", "sizes", "encoding", "endian":
		default:
			return nil, invalid
		}
		fields[k] = v
	}
	if fields["encoding"] != "raw" {
		return nil, invalid
	}
	rank, e := strconv.Atoi(fields["dimension"])
	if e != nil || rank < 1 || rank > 4 || strconv.Itoa(rank) != fields["dimension"] {
		return nil, invalid
	}
	dims := strings.Fields(fields["sizes"])
	if len(dims) != rank {
		return nil, invalid
	}
	width := 0
	signed := false
	k := fields["type"]
	switch k {
	case "uint8":
		width = 1
	case "int8":
		width = 1
		signed = true
	case "uint16":
		width = 2
	case "int16":
		width = 2
		signed = true
	case "uint32":
		width = 4
	case "int32":
		width = 4
		signed = true
	case "int64":
		width = 8
		signed = true
	default:
		return nil, invalid
	}
	var order binary.ByteOrder = binary.LittleEndian
	if width > 1 {
		if fields["endian"] == "big" {
			order = binary.BigEndian
		} else if fields["endian"] != "little" {
			return nil, invalid
		}
	} else if fields["endian"] != "" {
		return nil, invalid
	}
	shape := make([]any, 0, rank)
	count := int64(1)
	for _, s := range dims {
		n, e := strconv.ParseInt(s, 10, 64)
		if e != nil || n < 1 || strconv.FormatInt(n, 10) != s {
			return nil, invalid
		}
		if n > 65536/count {
			return nil, al.Reject(al.Limit)
		}
		count *= n
		shape = append(shape, n)
	}
	at := sep + sepLen
	if count*int64(width) != int64(len(b)-at) {
		return nil, invalid
	}
	values := make([]any, 0, int(count))
	for i := int64(0); i < count; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var u uint64
		switch width {
		case 1:
			u = uint64(b[at])
		case 2:
			u = uint64(order.Uint16(b[at:]))
		case 4:
			u = uint64(order.Uint32(b[at:]))
		case 8:
			u = order.Uint64(b[at:])
		}
		v := int64(u)
		if signed {
			switch width {
			case 1:
				v = int64(int8(u))
			case 2:
				v = int64(int16(u))
			case 4:
				v = int64(int32(u))
			}
		}
		values = append(values, v)
		at += width
	}
	return savedInterchangeOutput(ctx, al.Inputs{"kind": k, "shape": shape, "values": values})
}
func savedQPEncode(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedInterchangeData(ctx, in)
	if e != nil {
		return nil, e
	}
	var out strings.Builder
	line := 0
	const hexDigits = "0123456789ABCDEF"
	for _, c := range b {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		token := []byte{c}
		if c < 33 || c > 126 || c == '=' {
			token = []byte{'=', hexDigits[c>>4], hexDigits[c&15]}
		}
		if line+len(token) > 75 {
			out.WriteString("=\r\n")
			line = 0
		}
		out.Write(token)
		line += len(token)
	}
	return savedInterchangeOutput(ctx, out.String())
}
func savedUUEncode(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedInterchangeData(ctx, in)
	if e != nil {
		return nil, e
	}
	var out strings.Builder
	out.WriteString("begin 600 data\n")
	enc := func(n byte) byte {
		n &= 63
		if n == 0 {
			return 96
		}
		return n + 32
	}
	for at := 0; at < len(b); {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n := min(45, len(b)-at)
		out.WriteByte(enc(byte(n)))
		line := b[at : at+n]
		for i := 0; i < n; i += 3 {
			a := line[i]
			var v, c byte
			if i+1 < n {
				v = line[i+1]
			}
			if i+2 < n {
				c = line[i+2]
			}
			out.WriteByte(enc(a >> 2))
			out.WriteByte(enc(a<<4 | v>>4))
			out.WriteByte(enc(v<<2 | c>>6))
			out.WriteByte(enc(c))
		}
		out.WriteByte('\n')
		at += n
	}
	out.WriteString("`\nend\n")
	return savedInterchangeOutput(ctx, out.String())
}
