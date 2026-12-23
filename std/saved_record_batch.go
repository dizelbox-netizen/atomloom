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
	"unicode/utf8"
)

const savedRecordCap = 256 << 10
const savedRecordNodes = 4096

func registerSavedRecordBatch(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"file.decode_bson_document", al.Ports{"data": al.String}, al.Object, savedBSONDecode},
		{"file.encode_bson_document", al.Ports{"document": al.Object}, al.String, savedBSONEncode},
		{"file.decode_xdr_record", al.Ports{"data": al.String, "schema": al.Records}, al.Object, savedXDRRecord},
		{"file.decode_avro_primitive_record", al.Ports{"data": al.String, "schema": al.Records}, al.Object, savedAvroRecord},
		{"file.decode_sqlite_record_payload", al.Ports{"data": al.String}, al.Object, savedSQLiteRecord},
		{"file.decode_resp2_value", al.Ports{"data": al.String}, al.Object, savedRESP2},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedRecordBytes(ctx context.Context, v any) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	s, ok := v.(string)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > base64.StdEncoding.EncodedLen(savedRecordCap) {
		return nil, al.Reject(al.Limit)
	}
	b, e := base64.StdEncoding.Strict().DecodeString(s)
	if e != nil || base64.StdEncoding.EncodeToString(b) != s {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > savedRecordCap {
		return nil, al.Reject(al.Limit)
	}
	return b, nil
}
func savedRecordOutput(ctx context.Context, v any) (any, error) {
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

type savedRecordReader struct {
	ctx       context.Context
	b         []byte
	at, nodes int
}

func (p *savedRecordReader) node(d int) error {
	if p.ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	p.nodes++
	if d > 32 || p.nodes > savedRecordNodes {
		return al.Reject(al.Limit)
	}
	return nil
}
func (p *savedRecordReader) take(n int) ([]byte, error) {
	if n < 0 || n > len(p.b)-p.at {
		return nil, al.Reject(al.Invalid)
	}
	v := p.b[p.at : p.at+n]
	p.at += n
	return v, nil
}
func (p *savedRecordReader) varint() (uint64, error) {
	var n uint64
	for i := 0; i < 10; i++ {
		v, e := p.take(1)
		if e != nil {
			return 0, e
		}
		x := v[0]
		if i == 9 && x > 1 {
			return 0, al.Reject(al.Invalid)
		}
		n |= uint64(x&127) << uint(7*i)
		if x&128 == 0 {
			if i > 0 && x == 0 {
				return 0, al.Reject(al.Invalid)
			}
			return n, nil
		}
	}
	return 0, al.Reject(al.Invalid)
}
func savedBSONDecode(ctx context.Context, in al.Inputs) (any, error) {
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	b, e := savedRecordBytes(ctx, in["data"])
	if e != nil {
		return nil, e
	}
	p := savedRecordReader{ctx: ctx, b: b}
	v, e := p.bson(0, false)
	if e != nil {
		return nil, e
	}
	if p.at != len(b) {
		return nil, al.Reject(al.Invalid)
	}
	return savedRecordOutput(ctx, v)
}
func (p *savedRecordReader) bson(d int, array bool) (any, error) {
	if e := p.node(d); e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	start := p.at
	head, e := p.take(4)
	if e != nil {
		return nil, e
	}
	n := int64(int32(binary.LittleEndian.Uint32(head)))
	if n < 5 || n > int64(len(p.b)-start) {
		return nil, invalid
	}
	end := start + int(n)
	out := make([]any, 0)
	seen := map[string]bool{}
	for p.at < end-1 {
		if e := p.node(d + 1); e != nil {
			return nil, e
		}
		kind := p.b[p.at]
		p.at++
		if kind == 0 {
			return nil, invalid
		}
		z := bytes.IndexByte(p.b[p.at:end-1], 0)
		if z < 0 {
			return nil, invalid
		}
		keyBytes := p.b[p.at : p.at+z]
		p.at += z + 1
		if !utf8.Valid(keyBytes) {
			return nil, invalid
		}
		key := string(keyBytes)
		if seen[key] || array && key != strconv.Itoa(len(out)) {
			return nil, invalid
		}
		seen[key] = true
		var v any
		switch kind {
		case 2:
			h, e := p.take(4)
			if e != nil {
				return nil, e
			}
			size := int64(int32(binary.LittleEndian.Uint32(h)))
			if size < 1 || size > int64(end-p.at) {
				return nil, invalid
			}
			b, e := p.take(int(size))
			if e != nil || b[len(b)-1] != 0 || !utf8.Valid(b[:len(b)-1]) {
				return nil, invalid
			}
			v = string(b[:len(b)-1])
		case 3, 4:
			v, e = p.bson(d+1, kind == 4)
			if e != nil {
				return nil, e
			}
		case 5:
			h, e := p.take(5)
			if e != nil {
				return nil, e
			}
			size := int64(int32(binary.LittleEndian.Uint32(h)))
			if size < 0 || size > int64(end-p.at) || h[4] != 0 {
				return nil, invalid
			}
			b, e := p.take(int(size))
			if e != nil {
				return nil, e
			}
			v = al.Inputs{"bytes_base64": base64.StdEncoding.EncodeToString(b)}
		case 8:
			b, e := p.take(1)
			if e != nil || b[0] > 1 {
				return nil, invalid
			}
			v = b[0] == 1
		case 10:
			v = nil
		case 16:
			b, e := p.take(4)
			if e != nil {
				return nil, e
			}
			v = al.Inputs{"int32": int64(int32(binary.LittleEndian.Uint32(b)))}
		case 18:
			b, e := p.take(8)
			if e != nil {
				return nil, e
			}
			v = al.Inputs{"int64": int64(binary.LittleEndian.Uint64(b))}
		default:
			return nil, invalid
		}
		if p.at > end-1 {
			return nil, invalid
		}
		if array {
			out = append(out, v)
		} else {
			out = append(out, al.Inputs{"key": key, "value": v})
		}
	}
	if p.at != end-1 || p.b[p.at] != 0 {
		return nil, invalid
	}
	p.at++
	if array {
		return out, nil
	}
	return al.Inputs{"document": out}, nil
}

type savedBSONWriter struct {
	ctx   context.Context
	out   []byte
	nodes int
}

func (w *savedBSONWriter) node(d int) error {
	if w.ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	w.nodes++
	if d > 32 || w.nodes > savedRecordNodes {
		return al.Reject(al.Limit)
	}
	return nil
}
func (w *savedBSONWriter) add(b []byte) error {
	if len(b) > savedRecordCap-len(w.out) {
		return al.Reject(al.Limit)
	}
	w.out = append(w.out, b...)
	return nil
}
func (w *savedBSONWriter) document(rows []any, d int, array bool) error {
	if e := w.node(d); e != nil {
		return e
	}
	if len(rows) > savedRecordNodes {
		return al.Reject(al.Limit)
	}
	invalid := al.Reject(al.Invalid)
	start := len(w.out)
	if e := w.add(make([]byte, 4)); e != nil {
		return e
	}
	seen := map[string]bool{}
	for i, raw := range rows {
		if e := w.node(d + 1); e != nil {
			return e
		}
		key := strconv.Itoa(i)
		v := raw
		if !array {
			r, ok := raw.(al.Inputs)
			if !ok || len(r) != 2 {
				return invalid
			}
			var kok, vok bool
			key, kok = r["key"].(string)
			v, vok = r["value"]
			if !kok || !vok {
				return invalid
			}
		}
		if strings.IndexByte(key, 0) >= 0 || !utf8.ValidString(key) || seen[key] {
			return invalid
		}
		seen[key] = true
		code := byte(0)
		switch x := v.(type) {
		case nil:
			code = 10
		case bool:
			code = 8
		case string:
			code = 2
		case []any:
			code = 4
		case al.Inputs:
			if len(x) != 1 {
				return invalid
			}
			if _, ok := x["document"]; ok {
				code = 3
			} else if _, ok := x["bytes_base64"]; ok {
				code = 5
			} else if _, ok := x["int32"]; ok {
				code = 16
			} else if _, ok := x["int64"]; ok {
				code = 18
			} else {
				return invalid
			}
		default:
			return invalid
		}
		if e := w.add([]byte{code}); e != nil {
			return e
		}
		if e := w.add([]byte(key)); e != nil {
			return e
		}
		if e := w.add([]byte{0}); e != nil {
			return e
		}
		var b [8]byte
		switch code {
		case 10:
		case 8:
			x := byte(0)
			if v.(bool) {
				x = 1
			}
			if e := w.add([]byte{x}); e != nil {
				return e
			}
		case 2:
			s := v.(string)
			if !utf8.ValidString(s) || len(s) > savedRecordCap {
				return invalid
			}
			binary.LittleEndian.PutUint32(b[:], uint32(len(s)+1))
			if e := w.add(b[:4]); e != nil {
				return e
			}
			if e := w.add([]byte(s)); e != nil {
				return e
			}
			if e := w.add([]byte{0}); e != nil {
				return e
			}
		case 3:
			n, ok := v.(al.Inputs)["document"].([]any)
			if !ok {
				return invalid
			}
			if e := w.document(n, d+1, false); e != nil {
				return e
			}
		case 4:
			if e := w.document(v.([]any), d+1, true); e != nil {
				return e
			}
		case 5:
			raw, e := savedRecordBytes(w.ctx, v.(al.Inputs)["bytes_base64"])
			if e != nil {
				return e
			}
			binary.LittleEndian.PutUint32(b[:], uint32(len(raw)))
			if e := w.add(b[:4]); e != nil {
				return e
			}
			if e := w.add([]byte{0}); e != nil {
				return e
			}
			if e := w.add(raw); e != nil {
				return e
			}
		case 16:
			n, ok := v.(al.Inputs)["int32"].(int64)
			if !ok || n < math.MinInt32 || n > math.MaxInt32 {
				return invalid
			}
			binary.LittleEndian.PutUint32(b[:], uint32(n))
			if e := w.add(b[:4]); e != nil {
				return e
			}
		case 18:
			n, ok := v.(al.Inputs)["int64"].(int64)
			if !ok {
				return invalid
			}
			binary.LittleEndian.PutUint64(b[:], uint64(n))
			if e := w.add(b[:]); e != nil {
				return e
			}
		}
	}
	if e := w.add([]byte{0}); e != nil {
		return e
	}
	binary.LittleEndian.PutUint32(w.out[start:start+4], uint32(len(w.out)-start))
	return nil
}
func savedBSONEncode(ctx context.Context, in al.Inputs) (any, error) {
	doc, ok := in["document"].(al.Inputs)
	if len(in) != 1 || !ok || len(doc) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	rows, ok := doc["document"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	w := savedBSONWriter{ctx: ctx}
	if e := w.document(rows, 0, false); e != nil {
		return nil, e
	}
	return savedRecordOutput(ctx, base64.StdEncoding.EncodeToString(w.out))
}

type savedRecordField struct{ name, kind string }

func savedRecordSchema(in al.Inputs, allowed map[string]bool) ([]savedRecordField, error) {
	rows, ok := in["schema"].([]any)
	if len(in) != 2 || !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > 128 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]savedRecordField, 0, len(rows))
	seen := map[string]bool{}
	for _, raw := range rows {
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		name, nok := r["field"].(string)
		kind, kok := r["kind"].(string)
		if !nok || !kok || name == "" || len(name) > 128 || strings.ContainsRune(name, '\uFFFD') || !utf8.ValidString(name) || seen[name] || !allowed[kind] {
			return nil, al.Reject(al.Invalid)
		}
		seen[name] = true
		out = append(out, savedRecordField{name, kind})
	}
	return out, nil
}
func savedXDRRecord(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedRecordBytes(ctx, in["data"])
	if e != nil {
		return nil, e
	}
	fields, e := savedRecordSchema(in, map[string]bool{"int32": true, "uint32": true, "int64": true, "uint64": true, "bool": true, "string": true, "bytes": true})
	if e != nil {
		return nil, e
	}
	p := savedRecordReader{ctx: ctx, b: b}
	out := al.Inputs{}
	invalid := al.Reject(al.Invalid)
	for _, f := range fields {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n, e := p.take(4)
		if e != nil {
			return nil, e
		}
		u := binary.BigEndian.Uint32(n)
		var v any
		switch f.kind {
		case "int32":
			v = int64(int32(u))
		case "uint32":
			v = int64(u)
		case "bool":
			if u > 1 {
				return nil, invalid
			}
			v = u == 1
		case "int64", "uint64":
			tail, e := p.take(4)
			if e != nil {
				return nil, e
			}
			val := uint64(u)<<32 | uint64(binary.BigEndian.Uint32(tail))
			if f.kind == "int64" {
				v = int64(val)
			} else {
				v = strconv.FormatUint(val, 10)
			}
		case "string", "bytes":
			if uint64(u) > uint64(len(b)-p.at) {
				return nil, invalid
			}
			raw, e := p.take(int(u))
			if e != nil {
				return nil, e
			}
			pad, e := p.take((4 - int(u)%4) % 4)
			if e != nil {
				return nil, e
			}
			for _, c := range pad {
				if c != 0 {
					return nil, invalid
				}
			}
			if f.kind == "string" {
				if !utf8.Valid(raw) {
					return nil, invalid
				}
				v = string(raw)
			} else {
				v = base64.StdEncoding.EncodeToString(raw)
			}
		}
		out[f.name] = v
	}
	if p.at != len(b) {
		return nil, invalid
	}
	return savedRecordOutput(ctx, out)
}
func savedAvroRecord(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedRecordBytes(ctx, in["data"])
	if e != nil {
		return nil, e
	}
	fields, e := savedRecordSchema(in, map[string]bool{"int": true, "long": true, "bool": true, "string": true, "bytes": true, "null": true})
	if e != nil {
		return nil, e
	}
	p := savedRecordReader{ctx: ctx, b: b}
	out := al.Inputs{}
	invalid := al.Reject(al.Invalid)
	zigzag := func() (int64, error) {
		u, e := p.varint()
		if e != nil {
			return 0, e
		}
		return int64(u>>1) ^ -int64(u&1), nil
	}
	for _, f := range fields {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var v any
		switch f.kind {
		case "null":
			v = nil
		case "bool":
			raw, e := p.take(1)
			if e != nil || raw[0] > 1 {
				return nil, invalid
			}
			v = raw[0] == 1
		case "long", "int":
			n, e := zigzag()
			if e != nil {
				return nil, e
			}
			if f.kind == "int" && (n < math.MinInt32 || n > math.MaxInt32) {
				return nil, invalid
			}
			v = n
		case "bytes", "string":
			n, e := zigzag()
			if e != nil || n < 0 || n > int64(len(b)-p.at) {
				return nil, invalid
			}
			raw, e := p.take(int(n))
			if e != nil {
				return nil, e
			}
			if f.kind == "string" {
				if !utf8.Valid(raw) {
					return nil, invalid
				}
				v = string(raw)
			} else {
				v = base64.StdEncoding.EncodeToString(raw)
			}
		}
		out[f.name] = v
	}
	if p.at != len(b) {
		return nil, invalid
	}
	return savedRecordOutput(ctx, out)
}
func (p *savedRecordReader) sqliteVar() (uint64, error) {
	var n uint64
	for i := 0; i < 9; i++ {
		b, e := p.take(1)
		if e != nil {
			return 0, e
		}
		c := b[0]
		if i == 8 {
			n = n<<8 | uint64(c)
			if n < 1<<56 {
				return 0, al.Reject(al.Invalid)
			}
			return n, nil
		}
		n = n<<7 | uint64(c&127)
		if c&128 == 0 {
			if i > 0 && n < (uint64(1)<<uint(7*i)) {
				return 0, al.Reject(al.Invalid)
			}
			return n, nil
		}
	}
	return 0, al.Reject(al.Invalid)
}
func savedSQLiteRecord(ctx context.Context, in al.Inputs) (any, error) {
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	b, e := savedRecordBytes(ctx, in["data"])
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	p := savedRecordReader{ctx: ctx, b: b}
	h, e := p.sqliteVar()
	if e != nil || h < uint64(p.at) || h > uint64(len(b)) {
		return nil, invalid
	}
	header := savedRecordReader{ctx: ctx, b: b[:h], at: p.at}
	p.at = int(h)
	out := make([]any, 0)
	for header.at < len(header.b) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(out) >= savedRecordNodes {
			return nil, al.Reject(al.Limit)
		}
		t, e := header.sqliteVar()
		if e != nil || t > math.MaxInt64 {
			return nil, invalid
		}
		var v any
		kind := ""
		switch t {
		case 0:
			kind = "null"
		case 1, 2, 3, 4, 5, 6:
			widths := []int{0, 1, 2, 3, 4, 6, 8}
			n := widths[t]
			raw, e := p.take(n)
			if e != nil {
				return nil, e
			}
			var u uint64
			for _, c := range raw {
				u = u<<8 | uint64(c)
			}
			if n < 8 && raw[0]&128 != 0 {
				u |= ^uint64(0) << uint(n*8)
			}
			v = int64(u)
			kind = "integer"
		case 7:
			raw, e := p.take(8)
			if e != nil {
				return nil, e
			}
			bits := binary.BigEndian.Uint64(raw)
			r := new(big.Rat).SetFloat64(math.Float64frombits(bits))
			if r == nil {
				return nil, invalid
			}
			kind = "real"
			v = al.Inputs{"bits_hex": hex.EncodeToString(raw), "numerator": r.Num().String(), "denominator": r.Denom().String()}
		case 8, 9:
			kind = "integer"
			v = int64(t - 8)
		case 10, 11:
			return nil, invalid
		default:
			size := (t - 12) / 2
			if size > uint64(len(b)-p.at) {
				return nil, invalid
			}
			raw, e := p.take(int(size))
			if e != nil {
				return nil, e
			}
			if t%2 == 0 {
				kind = "blob"
				v = base64.StdEncoding.EncodeToString(raw)
			} else {
				kind = "text"
				if !utf8.Valid(raw) {
					return nil, invalid
				}
				v = string(raw)
			}
		}
		out = append(out, al.Inputs{"serial": int64(t), "kind": kind, "value": v})
	}
	if p.at != len(b) {
		return nil, invalid
	}
	return savedRecordOutput(ctx, al.Inputs{"fields": out})
}
func (p *savedRecordReader) respLine() ([]byte, error) {
	z := bytes.Index(p.b[p.at:], []byte("\r\n"))
	if z < 0 {
		return nil, al.Reject(al.Invalid)
	}
	b, e := p.take(z + 2)
	if e != nil {
		return nil, e
	}
	v := b[:z]
	if bytes.IndexByte(v, '\r') >= 0 || bytes.IndexByte(v, '\n') >= 0 {
		return nil, al.Reject(al.Invalid)
	}
	return v, nil
}
func (p *savedRecordReader) resp(d int) (any, error) {
	if e := p.node(d); e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	code, e := p.take(1)
	if e != nil {
		return nil, e
	}
	line, e := p.respLine()
	if e != nil {
		return nil, e
	}
	if code[0] == '+' || code[0] == '-' {
		kind := "simple_base64"
		if code[0] == '-' {
			kind = "error_base64"
		}
		return al.Inputs{kind: base64.StdEncoding.EncodeToString(line)}, nil
	}
	n, e := strconv.ParseInt(string(line), 10, 64)
	if e != nil || strconv.FormatInt(n, 10) != string(line) {
		return nil, invalid
	}
	switch code[0] {
	case ':':
		return n, nil
	case '$':
		if n == -1 {
			return al.Inputs{"bulk": nil}, nil
		}
		if n < 0 || n > int64(len(p.b)-p.at)-2 {
			return nil, invalid
		}
		raw, e := p.take(int(n))
		if e != nil {
			return nil, e
		}
		tail, e := p.take(2)
		if e != nil || string(tail) != "\r\n" {
			return nil, invalid
		}
		return al.Inputs{"bulk": base64.StdEncoding.EncodeToString(raw)}, nil
	case '*':
		if n == -1 {
			return al.Inputs{"array": nil}, nil
		}
		if n < 0 {
			return nil, invalid
		}
		if n > savedRecordNodes {
			return nil, al.Reject(al.Limit)
		}
		out := make([]any, 0, int(n))
		for i := int64(0); i < n; i++ {
			v, e := p.resp(d + 1)
			if e != nil {
				return nil, e
			}
			out = append(out, v)
		}
		return al.Inputs{"array": out}, nil
	default:
		return nil, invalid
	}
}
func savedRESP2(ctx context.Context, in al.Inputs) (any, error) {
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	b, e := savedRecordBytes(ctx, in["data"])
	if e != nil {
		return nil, e
	}
	p := savedRecordReader{ctx: ctx, b: b}
	v, e := p.resp(0)
	if e != nil {
		return nil, e
	}
	if p.at != len(b) {
		return nil, al.Reject(al.Invalid)
	}
	return savedRecordOutput(ctx, al.Inputs{"value": v})
}
