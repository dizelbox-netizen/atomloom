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

const savedWireCap = 256 << 10

func registerSavedWireWriterBatch(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"file.encode_xdr_record", al.Ports{"schema": al.Records, "values": al.Object}, al.String, savedXDREncode},
		{"file.encode_avro_primitive_record", al.Ports{"schema": al.Records, "values": al.Object}, al.String, savedAvroEncode},
		{"file.encode_resp2_value", al.Ports{"document": al.Object}, al.String, savedRESPEncode},
		{"file.encode_sqlite_record_payload", al.Ports{"fields": al.Records}, al.String, savedSQLiteEncode},
		{"file.decode_postgresql_copy_binary", al.Ports{"data": al.String, "columns": al.Int}, al.Object, savedPGCopyDecode},
		{"file.encode_postgresql_copy_binary", al.Ports{"rows": al.Array, "columns": al.Int}, al.String, savedPGCopyEncode},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedWireBytes(ctx context.Context, v any) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	s, ok := v.(string)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > base64.StdEncoding.EncodedLen(savedWireCap) {
		return nil, al.Reject(al.Limit)
	}
	b, e := base64.StdEncoding.Strict().DecodeString(s)
	if e != nil || base64.StdEncoding.EncodeToString(b) != s {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > savedWireCap {
		return nil, al.Reject(al.Limit)
	}
	return b, nil
}
func savedWireOutput(ctx context.Context, v any) (any, error) {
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
func savedWireEncoded(ctx context.Context, b []byte) (any, error) {
	if len(b) > savedWireCap {
		return nil, al.Reject(al.Limit)
	}
	return savedWireOutput(ctx, base64.StdEncoding.EncodeToString(b))
}

type savedWriterField struct {
	kind string
	v    any
}

func savedWriterFields(in al.Inputs, allowed map[string]bool) ([]savedWriterField, error) {
	rows, ok := in["schema"].([]any)
	values, vok := in["values"].(al.Inputs)
	invalid := al.Reject(al.Invalid)
	if len(in) != 2 || !ok || !vok || len(rows) != len(values) {
		return nil, invalid
	}
	if len(rows) > 128 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]savedWriterField, 0, len(rows))
	seen := map[string]bool{}
	for _, raw := range rows {
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, invalid
		}
		name, nok := r["field"].(string)
		kind, kok := r["kind"].(string)
		v, present := values[name]
		if !nok || !kok || name == "" || len(name) > 128 || strings.ContainsRune(name, '\uFFFD') || !utf8.ValidString(name) || seen[name] || !allowed[kind] || !present {
			return nil, invalid
		}
		seen[name] = true
		out = append(out, savedWriterField{kind, v})
	}
	return out, nil
}
func savedXDREncode(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, e := savedWriterFields(in, map[string]bool{"int32": true, "uint32": true, "int64": true, "uint64": true, "bool": true, "string": true, "bytes": true})
	if e != nil {
		return nil, e
	}
	out := make([]byte, 0)
	invalid := al.Reject(al.Invalid)
	be := binary.BigEndian
	for _, r := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		switch r.kind {
		case "int32", "uint32", "int64":
			n, ok := r.v.(int64)
			if !ok {
				return nil, invalid
			}
			switch r.kind {
			case "int32":
				if n < math.MinInt32 || n > math.MaxInt32 {
					return nil, invalid
				}
				out = be.AppendUint32(out, uint32(n))
			case "uint32":
				if n < 0 || n > math.MaxUint32 {
					return nil, invalid
				}
				out = be.AppendUint32(out, uint32(n))
			case "int64":
				out = be.AppendUint64(out, uint64(n))
			}
		case "uint64":
			s, ok := r.v.(string)
			if !ok {
				return nil, invalid
			}
			n, e := strconv.ParseUint(s, 10, 64)
			if e != nil || strconv.FormatUint(n, 10) != s {
				return nil, invalid
			}
			out = be.AppendUint64(out, n)
		case "bool":
			v, ok := r.v.(bool)
			if !ok {
				return nil, invalid
			}
			n := uint32(0)
			if v {
				n = 1
			}
			out = be.AppendUint32(out, n)
		case "string", "bytes":
			var b []byte
			if r.kind == "string" {
				s, ok := r.v.(string)
				if !ok || !utf8.ValidString(s) {
					return nil, invalid
				}
				if len(s) > savedWireCap {
					return nil, al.Reject(al.Limit)
				}
				b = []byte(s)
			} else {
				b, e = savedWireBytes(ctx, r.v)
				if e != nil {
					return nil, e
				}
			}
			pad := (4 - len(b)%4) % 4
			if len(b)+pad+4 > savedWireCap-len(out) {
				return nil, al.Reject(al.Limit)
			}
			out = be.AppendUint32(out, uint32(len(b)))
			out = append(out, b...)
			out = append(out, make([]byte, pad)...)
		}
		if len(out) > savedWireCap {
			return nil, al.Reject(al.Limit)
		}
	}
	return savedWireEncoded(ctx, out)
}
func savedAvroEncode(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, e := savedWriterFields(in, map[string]bool{"int": true, "long": true, "bool": true, "string": true, "bytes": true, "null": true})
	if e != nil {
		return nil, e
	}
	out := make([]byte, 0)
	invalid := al.Reject(al.Invalid)
	zig := func(n int64) { out = binary.AppendUvarint(out, uint64(n<<1)^uint64(n>>63)) }
	for _, r := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		switch r.kind {
		case "null":
			if r.v != nil {
				return nil, invalid
			}
		case "bool":
			v, ok := r.v.(bool)
			if !ok {
				return nil, invalid
			}
			n := byte(0)
			if v {
				n = 1
			}
			out = append(out, n)
		case "int", "long":
			n, ok := r.v.(int64)
			if !ok || r.kind == "int" && (n < math.MinInt32 || n > math.MaxInt32) {
				return nil, invalid
			}
			zig(n)
		case "string", "bytes":
			var raw []byte
			if r.kind == "string" {
				s, ok := r.v.(string)
				if !ok || !utf8.ValidString(s) {
					return nil, invalid
				}
				if len(s) > savedWireCap {
					return nil, al.Reject(al.Limit)
				}
				raw = []byte(s)
			} else {
				raw, e = savedWireBytes(ctx, r.v)
				if e != nil {
					return nil, e
				}
			}
			if len(raw) > savedWireCap-len(out) {
				return nil, al.Reject(al.Limit)
			}
			zig(int64(len(raw)))
			out = append(out, raw...)
		}
		if len(out) > savedWireCap {
			return nil, al.Reject(al.Limit)
		}
	}
	return savedWireEncoded(ctx, out)
}

type savedRESPWriter struct {
	ctx   context.Context
	out   []byte
	nodes int
}

func (w *savedRESPWriter) add(b []byte) error {
	if len(b) > savedWireCap-len(w.out) {
		return al.Reject(al.Limit)
	}
	w.out = append(w.out, b...)
	return nil
}
func (w *savedRESPWriter) encode(v any, d int) error {
	if w.ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	w.nodes++
	if d > 32 || w.nodes > 4096 {
		return al.Reject(al.Limit)
	}
	invalid := al.Reject(al.Invalid)
	if n, ok := v.(int64); ok {
		return w.add([]byte(":" + strconv.FormatInt(n, 10) + "\r\n"))
	}
	m, ok := v.(al.Inputs)
	if !ok || len(m) != 1 {
		return invalid
	}
	if raw, ok := m["bulk"]; ok {
		if raw == nil {
			return w.add([]byte("$-1\r\n"))
		}
		b, e := savedWireBytes(w.ctx, raw)
		if e != nil {
			return e
		}
		if e := w.add([]byte("$" + strconv.Itoa(len(b)) + "\r\n")); e != nil {
			return e
		}
		if e := w.add(b); e != nil {
			return e
		}
		return w.add([]byte("\r\n"))
	}
	if raw, ok := m["array"]; ok {
		if raw == nil {
			return w.add([]byte("*-1\r\n"))
		}
		rows, ok := raw.([]any)
		if !ok {
			return invalid
		}
		if len(rows) > 4096 {
			return al.Reject(al.Limit)
		}
		if e := w.add([]byte("*" + strconv.Itoa(len(rows)) + "\r\n")); e != nil {
			return e
		}
		for _, v := range rows {
			if e := w.encode(v, d+1); e != nil {
				return e
			}
		}
		return nil
	}
	raw, ok := m["simple_base64"]
	prefix := "+"
	if !ok {
		raw, ok = m["error_base64"]
		prefix = "-"
	}
	if !ok {
		return invalid
	}
	b, e := savedWireBytes(w.ctx, raw)
	if e != nil {
		return e
	}
	if bytes.IndexAny(b, "\r\n") >= 0 {
		return invalid
	}
	if e := w.add([]byte(prefix)); e != nil {
		return e
	}
	if e := w.add(b); e != nil {
		return e
	}
	return w.add([]byte("\r\n"))
}
func savedRESPEncode(ctx context.Context, in al.Inputs) (any, error) {
	doc, ok := in["document"].(al.Inputs)
	if len(in) != 1 || !ok || len(doc) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	v, ok := doc["value"]
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	w := savedRESPWriter{ctx: ctx}
	if e := w.encode(v, 0); e != nil {
		return nil, e
	}
	return savedWireEncoded(ctx, w.out)
}

// Serial type and header lengths are bounded by the payload profile,
// hence canonical 1–8 byte SQLite varints suffice for every emitted value.
func savedSQLiteVar(n uint64) []byte {
	var b [9]byte
	i := len(b) - 1
	b[i] = byte(n & 127)
	for n >>= 7; n > 0; n >>= 7 {
		i--
		b[i] = byte(n&127) | 128
	}
	return append([]byte(nil), b[i:]...)
}
func savedSQLiteEncode(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, ok := in["fields"].([]any)
	if len(in) != 1 || !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	invalid := al.Reject(al.Invalid)
	serials := make([]byte, 0)
	payload := make([]byte, 0)
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, invalid
		}
		t, tok := r["serial"].(int64)
		kind, kok := r["kind"].(string)
		v, vok := r["value"]
		if !tok || !kok || !vok || t < 0 || t > 2*savedWireCap+13 {
			return nil, invalid
		}
		var b []byte
		switch t {
		case 0:
			if kind != "null" || v != nil {
				return nil, invalid
			}
		case 1, 2, 3, 4, 5, 6:
			widths := []int{0, 1, 2, 3, 4, 6, 8}
			width := widths[t]
			n, ok := v.(int64)
			if kind != "integer" || !ok {
				return nil, invalid
			}
			if width < 8 {
				lim := int64(1) << uint(width*8-1)
				if n < -lim || n >= lim {
					return nil, invalid
				}
			}
			var word [8]byte
			binary.BigEndian.PutUint64(word[:], uint64(n))
			b = word[8-width:]
		case 7:
			val, ok := v.(al.Inputs)
			if kind != "real" || !ok || len(val) != 3 {
				return nil, invalid
			}
			h, hok := val["bits_hex"].(string)
			n, nok := val["numerator"].(string)
			d, dok := val["denominator"].(string)
			if !hok || !nok || !dok || len(h) != 16 || strings.ToLower(h) != h {
				return nil, invalid
			}
			raw, e := hex.DecodeString(h)
			if e != nil {
				return nil, invalid
			}
			ratio := new(big.Rat).SetFloat64(math.Float64frombits(binary.BigEndian.Uint64(raw)))
			if ratio == nil || ratio.Num().String() != n || ratio.Denom().String() != d {
				return nil, invalid
			}
			b = raw
		case 8, 9:
			n, ok := v.(int64)
			if kind != "integer" || !ok || n != t-8 {
				return nil, invalid
			}
		case 10, 11:
			return nil, invalid
		default:
			if t%2 == 0 {
				if kind != "blob" {
					return nil, invalid
				}
				var e error
				b, e = savedWireBytes(ctx, v)
				if e != nil {
					return nil, e
				}
			} else {
				s, ok := v.(string)
				if kind != "text" || !ok || !utf8.ValidString(s) {
					return nil, invalid
				}
				if len(s) > savedWireCap {
					return nil, al.Reject(al.Limit)
				}
				b = []byte(s)
			}
			if int64(len(b)) != (t-12)/2 {
				return nil, invalid
			}
		}
		h := savedSQLiteVar(uint64(t))
		if len(h)+len(b) > savedWireCap-len(payload)-len(serials) {
			return nil, al.Reject(al.Limit)
		}
		serials = append(serials, h...)
		payload = append(payload, b...)
	}
	// Header size includes its own varint, so find its fixed point.
	size := len(serials) + 1
	for {
		v := savedSQLiteVar(uint64(size))
		n := len(serials) + len(v)
		if n == size {
			out := append(v, serials...)
			out = append(out, payload...)
			return savedWireEncoded(ctx, out)
		}
		size = n
	}
}

var savedPGSig = []byte("PGCOPY\n\xff\r\n\x00")

func savedPGColumns(in al.Inputs) (int, error) {
	n, ok := in["columns"].(int64)
	if !ok || n < 1 {
		return 0, al.Reject(al.Invalid)
	}
	if n > 128 {
		return 0, al.Reject(al.Limit)
	}
	return int(n), nil
}
func savedPGCopyDecode(ctx context.Context, in al.Inputs) (any, error) {
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	cols, e := savedPGColumns(in)
	if e != nil {
		return nil, e
	}
	b, e := savedWireBytes(ctx, in["data"])
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	if len(b) < 21 || !bytes.Equal(b[:11], savedPGSig) || binary.BigEndian.Uint32(b[11:15]) != 0 || binary.BigEndian.Uint32(b[15:19]) != 0 {
		return nil, invalid
	}
	at := 19
	out := make([]any, 0)
	for {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(b)-at < 2 {
			return nil, invalid
		}
		n := int16(binary.BigEndian.Uint16(b[at:]))
		at += 2
		if n == -1 {
			if at != len(b) {
				return nil, invalid
			}
			break
		}
		if int(n) != cols {
			return nil, invalid
		}
		if len(out) >= 4096 || (len(out)+1)*cols > 65536 {
			return nil, al.Reject(al.Limit)
		}
		row := make([]any, cols)
		for i := 0; i < cols; i++ {
			if len(b)-at < 4 {
				return nil, invalid
			}
			size := int32(binary.BigEndian.Uint32(b[at:]))
			at += 4
			if size == -1 {
				continue
			}
			if size < 0 || int64(size) > int64(len(b)-at) {
				return nil, invalid
			}
			row[i] = base64.StdEncoding.EncodeToString(b[at : at+int(size)])
			at += int(size)
		}
		out = append(out, row)
	}
	return savedWireOutput(ctx, al.Inputs{"columns": int64(cols), "rows": out})
}
func savedPGCopyEncode(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	cols, e := savedPGColumns(in)
	if e != nil {
		return nil, e
	}
	rows, ok := in["rows"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > 4096 || len(rows)*cols > 65536 {
		return nil, al.Reject(al.Limit)
	}
	out := append(append([]byte(nil), savedPGSig...), make([]byte, 8)...)
	be := binary.BigEndian
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.([]any)
		if !ok || len(row) != cols {
			return nil, al.Reject(al.Invalid)
		}
		out = be.AppendUint16(out, uint16(cols))
		for _, v := range row {
			if v == nil {
				out = be.AppendUint32(out, math.MaxUint32)
			} else {
				b, e := savedWireBytes(ctx, v)
				if e != nil {
					return nil, e
				}
				if len(b) > savedWireCap-len(out)-4 {
					return nil, al.Reject(al.Limit)
				}
				out = be.AppendUint32(out, uint32(len(b)))
				out = append(out, b...)
			}
			if len(out) > savedWireCap {
				return nil, al.Reject(al.Limit)
			}
		}
	}
	out = be.AppendUint16(out, math.MaxUint16)
	return savedWireEncoded(ctx, out)
}
