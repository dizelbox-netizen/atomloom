package std

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	al "github.com/dizelbox-netizen/atomloom"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

const savedInteropCap = 256 << 10

func registerSavedInteropBatch(r *al.Registry) error {
	for _, x := range []struct {
		name, port string
		kind, out  al.Kind
		fn         func(context.Context, al.Inputs) (any, error)
	}{
		{"file.decode_matrix_market_integer_coordinates", "text", al.String, al.Object, savedMMDecode},
		{"file.encode_matrix_market_integer_coordinates", "matrix", al.Object, al.String, savedMMEncode},
		{"file.decode_gnu_mo_catalog", "bytes_base64", al.String, al.Object, savedMODecode},
		{"file.encode_gnu_mo_catalog", "catalog", al.Object, al.String, savedMOEncode},
		{"file.decode_warc_records", "bytes_base64", al.String, al.Records, savedWARCDecode},
		{"file.encode_warc_records", "records", al.Records, al.String, savedWARCEncode},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: al.Ports{x.port: x.kind}, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedInteropBytes(v any) ([]byte, error) {
	s, ok := v.(string)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > base64.StdEncoding.EncodedLen(savedInteropCap) {
		return nil, al.Reject(al.Limit)
	}
	b, e := base64.StdEncoding.Strict().DecodeString(s)
	if e != nil || base64.StdEncoding.EncodeToString(b) != s {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > savedInteropCap {
		return nil, al.Reject(al.Limit)
	}
	return b, nil
}
func savedInteropOutput(ctx context.Context, v any) (any, error) {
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

var savedInterInt = regexp.MustCompile(`^(0|-?[1-9][0-9]*)$`)

func savedInteropInt(s string) (int64, bool) {
	if !savedInterInt.MatchString(s) {
		return 0, false
	}
	n, e := strconv.ParseInt(s, 10, 64)
	return n, e == nil
}
func savedMMDecode(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	s, ok := in["text"].(string)
	if !ok || len(in) != 1 {
		return nil, bad
	}
	if len(s) > savedInteropCap {
		return nil, al.Reject(al.Limit)
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	for _, c := range s {
		if c != '\t' && c != '\n' && (c < 32 || c > 126) {
			return nil, bad
		}
	}
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	if len(lines) > 32768 {
		return nil, al.Reject(al.Limit)
	}
	if len(lines) == 0 || strings.ToLower(lines[0]) != "%%matrixmarket matrix coordinate integer general" {
		return nil, bad
	}
	var r, c, count int64
	have := false
	entries := []any{}
	for _, l := range lines[1:] {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "%") {
			continue
		}
		f := strings.Fields(l)
		if len(f) != 3 {
			return nil, bad
		}
		a, ao := savedInteropInt(f[0])
		b, bo := savedInteropInt(f[1])
		v, vo := savedInteropInt(f[2])
		if !ao || !bo || !vo {
			return nil, bad
		}
		if !have {
			if a <= 0 || b <= 0 || v < 0 {
				return nil, bad
			}
			if v > 16384 {
				return nil, al.Reject(al.Limit)
			}
			r, c, count = a, b, v
			have = true
			continue
		}
		if int64(len(entries)) >= count || a < 1 || b < 1 || a > r || b > c {
			return nil, bad
		}
		entries = append(entries, al.Inputs{"row": a, "column": b, "value": v})
	}
	if !have || int64(len(entries)) != count {
		return nil, bad
	}
	return savedInteropOutput(ctx, al.Inputs{"rows": r, "columns": c, "entries": entries})
}
func savedMMEncode(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	m, ok := in["matrix"].(al.Inputs)
	if !ok || len(in) != 1 || len(m) != 3 {
		return nil, bad
	}
	r, rok := m["rows"].(int64)
	c, cok := m["columns"].(int64)
	entries, eok := m["entries"].([]any)
	if !rok || !cok || !eok || r < 1 || c < 1 {
		return nil, bad
	}
	if len(entries) > 16384 {
		return nil, al.Reject(al.Limit)
	}
	var out strings.Builder
	fmt.Fprintf(&out, "%%%%MatrixMarket matrix coordinate integer general\n%d %d %d\n", r, c, len(entries))
	for _, raw := range entries {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		e, ok := raw.(al.Inputs)
		if !ok || len(e) != 3 {
			return nil, bad
		}
		a, ao := e["row"].(int64)
		b, bo := e["column"].(int64)
		v, vo := e["value"].(int64)
		if !ao || !bo || !vo || a < 1 || a > r || b < 1 || b > c {
			return nil, bad
		}
		fmt.Fprintf(&out, "%d %d %d\n", a, b, v)
		if out.Len() > savedInteropCap {
			return nil, al.Reject(al.Limit)
		}
	}
	return savedInteropOutput(ctx, out.String())
}
func savedMOString(s string) bool {
	return len(s) <= savedInteropCap && utf8.ValidString(s) && !strings.ContainsRune(s, utf8.RuneError) && !strings.ContainsRune(s, 0)
}
func savedMODecode(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	if len(in) != 1 {
		return nil, bad
	}
	b, e := savedInteropBytes(in["bytes_base64"])
	if e != nil {
		return nil, e
	}
	if len(b) < 28 {
		return nil, bad
	}
	var order binary.ByteOrder
	endian := "little"
	if binary.LittleEndian.Uint32(b[:4]) == 0x950412de {
		order = binary.LittleEndian
	} else if binary.BigEndian.Uint32(b[:4]) == 0x950412de {
		order = binary.BigEndian
		endian = "big"
	} else {
		return nil, bad
	}
	get := func(i int) uint32 { return order.Uint32(b[i : i+4]) }
	if get(4) != 0 || get(20) != 0 || get(24) != 0 {
		return nil, bad
	}
	n := uint64(get(8))
	if n > 4096 {
		return nil, al.Reject(al.Limit)
	}
	orig, trans := uint64(get(12)), uint64(get(16))
	if orig != 28 || trans != 28+8*n || trans+8*n > uint64(len(b)) {
		return nil, bad
	}
	start := trans + 8*n
	type span struct{ a, b uint64 }
	spans := []span{}
	entries := []any{}
	prev := ""
	read := func(table, i uint64) (string, bool) {
		pos := table + i*8
		l, o := uint64(get(int(pos))), uint64(get(int(pos+4)))
		if o < start || o+l >= uint64(len(b)) || b[o+l] != 0 {
			return "", false
		}
		s := string(b[o : o+l])
		if !savedMOString(s) {
			return "", false
		}
		spans = append(spans, span{o, o + l + 1})
		return s, true
	}
	for i := uint64(0); i < n; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		id, ok := read(orig, i)
		v, vok := read(trans, i)
		if !ok || !vok || i > 0 && id <= prev {
			return nil, bad
		}
		prev = id
		entries = append(entries, al.Inputs{"id": id, "translation": v})
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].a < spans[j].a })
	at := start
	for _, s := range spans {
		if s.a != at {
			return nil, bad
		}
		at = s.b
	}
	if at != uint64(len(b)) {
		return nil, bad
	}
	return savedInteropOutput(ctx, al.Inputs{"endian": endian, "entries": entries})
}
func savedMOEncode(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	cat, ok := in["catalog"].(al.Inputs)
	if !ok || len(in) != 1 || len(cat) != 2 {
		return nil, bad
	}
	endian, eok := cat["endian"].(string)
	entries, nok := cat["entries"].([]any)
	if !eok || !nok {
		return nil, bad
	}
	var order binary.ByteOrder
	switch endian {
	case "little":
		order = binary.LittleEndian
	case "big":
		order = binary.BigEndian
	default:
		return nil, bad
	}
	if len(entries) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	type pair struct{ id, v string }
	pairs := []pair{}
	seen := map[string]bool{}
	size := 28 + 16*len(entries)
	for _, raw := range entries {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, bad
		}
		id, iok := r["id"].(string)
		v, vok := r["translation"].(string)
		if !iok || !vok || !savedMOString(id) || !savedMOString(v) || seen[id] {
			return nil, bad
		}
		seen[id] = true
		size += len(id) + len(v) + 2
		if size > savedInteropCap {
			return nil, al.Reject(al.Limit)
		}
		pairs = append(pairs, pair{id, v})
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].id < pairs[j].id })
	n := len(pairs)
	out := make([]byte, 28+16*n, size)
	put := func(i int, v uint32) { order.PutUint32(out[i:i+4], v) }
	put(0, 0x950412de)
	put(8, uint32(n))
	put(12, 28)
	put(16, uint32(28+8*n))
	for i, p := range pairs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		put(28+i*8, uint32(len(p.id)))
		put(32+i*8, uint32(len(out)))
		out = append(out, p.id...)
		out = append(out, 0)
	}
	for i, p := range pairs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		put(28+8*n+i*8, uint32(len(p.v)))
		put(32+8*n+i*8, uint32(len(out)))
		out = append(out, p.v...)
		out = append(out, 0)
	}
	return savedInteropOutput(ctx, base64.StdEncoding.EncodeToString(out))
}

var savedWARCName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,127}$`)

func savedWARCValue(s string) bool {
	if s == "" || len(s) > 8192 || s[0] == ' ' || s[len(s)-1] == ' ' || !utf8.ValidString(s) || strings.ContainsRune(s, utf8.RuneError) {
		return false
	}
	for _, c := range s {
		if c < 32 || c == 127 {
			return false
		}
	}
	return true
}
func savedWARCRequired(seen map[string]bool) bool {
	return seen["warc-type"] && seen["warc-record-id"] && seen["warc-date"] && seen["content-length"]
}
func savedWARCDecode(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	if len(in) != 1 {
		return nil, bad
	}
	b, e := savedInteropBytes(in["bytes_base64"])
	if e != nil {
		return nil, e
	}
	out := []any{}
	total := 0
	for len(b) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		i := bytes.Index(b, []byte("\r\n\r\n"))
		if i < 0 {
			return nil, bad
		}
		if i > 65536 {
			return nil, al.Reject(al.Limit)
		}
		lines := strings.Split(string(b[:i]), "\r\n")
		if len(lines) < 2 || (lines[0] != "WARC/1.0" && lines[0] != "WARC/1.1") {
			return nil, bad
		}
		if len(lines) > 129 {
			return nil, al.Reject(al.Limit)
		}
		headers := []any{}
		seen := map[string]bool{}
		length := int64(-1)
		for _, l := range lines[1:] {
			name, v, ok := strings.Cut(l, ": ")
			if !ok || !savedWARCName.MatchString(name) || !savedWARCValue(v) {
				return nil, bad
			}
			key := strings.ToLower(name)
			if seen[key] {
				return nil, bad
			}
			seen[key] = true
			if key == "content-length" {
				n, ok := savedInteropInt(v)
				if !ok || n < 0 {
					return nil, bad
				}
				length = n
			}
			headers = append(headers, al.Inputs{"name": name, "value": v})
			total++
			if total > 16384 {
				return nil, al.Reject(al.Limit)
			}
		}
		if !savedWARCRequired(seen) || length > int64(len(b)-i-4) {
			return nil, bad
		}
		start := i + 4
		end := start + int(length)
		if len(b)-end < 4 || string(b[end:end+4]) != "\r\n\r\n" {
			return nil, bad
		}
		out = append(out, al.Inputs{"version": lines[0], "headers": headers, "body_base64": base64.StdEncoding.EncodeToString(b[start:end])})
		if len(out) > 4096 {
			return nil, al.Reject(al.Limit)
		}
		b = b[end+4:]
	}
	if len(out) == 0 {
		return nil, bad
	}
	return savedInteropOutput(ctx, out)
}
func savedWARCEncode(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	rows, ok := in["records"].([]any)
	if len(in) != 1 || !ok || len(rows) == 0 {
		return nil, bad
	}
	if len(rows) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	var out bytes.Buffer
	total := 0
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, bad
		}
		version, vok := r["version"].(string)
		headers, hok := r["headers"].([]any)
		if !vok || !hok || (version != "WARC/1.0" && version != "WARC/1.1") {
			return nil, bad
		}
		if len(headers) > 128 {
			return nil, al.Reject(al.Limit)
		}
		body, e := savedInteropBytes(r["body_base64"])
		if e != nil {
			return nil, e
		}
		seen := map[string]bool{}
		start := out.Len()
		out.WriteString(version + "\r\n")
		for _, h := range headers {
			header, ok := h.(al.Inputs)
			if !ok || len(header) != 2 {
				return nil, bad
			}
			name, nok := header["name"].(string)
			v, vok := header["value"].(string)
			if !nok || !vok || !savedWARCName.MatchString(name) || !savedWARCValue(v) {
				return nil, bad
			}
			key := strings.ToLower(name)
			if seen[key] {
				return nil, bad
			}
			seen[key] = true
			if key == "content-length" {
				n, ok := savedInteropInt(v)
				if !ok || n != int64(len(body)) {
					return nil, bad
				}
			}
			out.WriteString(name + ": " + v + "\r\n")
			total++
			if total > 16384 || out.Len()-start > 65538 || out.Len() > savedInteropCap {
				return nil, al.Reject(al.Limit)
			}
		}
		if !savedWARCRequired(seen) {
			return nil, bad
		}
		out.WriteString("\r\n")
		if out.Len()+len(body)+4 > savedInteropCap {
			return nil, al.Reject(al.Limit)
		}
		out.Write(body)
		out.WriteString("\r\n\r\n")
	}
	return savedInteropOutput(ctx, base64.StdEncoding.EncodeToString(out.Bytes()))
}
