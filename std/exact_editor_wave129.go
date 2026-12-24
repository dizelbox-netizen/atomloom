package std

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerEditorWave129(r *al.Registry) error {
	for _, v := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"lsp.decode_saved_content_length_frames", al.Ports{"wire": al.String}, w129FrameDecode},
		{"lsp.encode_saved_content_length_frames", al.Ports{"bodies": al.Array}, w129FrameEncode},
		{"lsp.resolve_saved_line_positions", al.Ports{"text": al.String, "encoding": al.String, "positions": al.Records}, w129Position},
		{"lsp.resolve_saved_byte_offsets", al.Ports{"text": al.String, "encoding": al.String, "offsets": al.Array}, w129Offset},
		{"lsp.replay_saved_versioned_document_changes", al.Ports{"text": al.String, "base_sha256": al.String, "encoding": al.String, "version": al.Int, "updates": al.Records}, w129Changes},
		{"lsp.apply_saved_simultaneous_text_edits", al.Ports{"text": al.String, "base_sha256": al.String, "encoding": al.String, "edits": al.Records}, w129Edits},
		{"lsp.decode_saved_semantic_token_data", al.Ports{"text": al.String, "encoding": al.String, "legend": al.Object, "data": al.Array}, w129TokenDecode},
		{"lsp.encode_saved_semantic_token_data", al.Ports{"text": al.String, "encoding": al.String, "legend": al.Object, "tokens": al.Records}, w129TokenEncode},
		{"lsp.apply_saved_semantic_token_delta", al.Ports{"text": al.String, "encoding": al.String, "legend": al.Object, "data": al.Array, "base_sha256": al.String, "edits": al.Records}, w129TokenDelta},
		{"lsp.audit_saved_document_symbol_hierarchy", al.Ports{"text": al.String, "encoding": al.String, "symbols": al.Records, "cursor": al.Object}, w129Symbols},
		{"lsp.reconcile_saved_diagnostic_ranges", al.Ports{"text": al.String, "base_sha256": al.String, "encoding": al.String, "edits": al.Records, "diagnostics": al.Records}, w129Diagnostics},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: v.name, Version: "1.0.0", Inputs: v.ports, Output: al.Object, Effect: al.Pure}, Apply: v.fn}); e != nil {
			return e
		}
	}
	return nil
}

const w129TextCap = 131072
const w129Count = 512
const w129TokenCap = 1024

func w129fail(c al.Code) (any, error) { return nil, al.Reject(c) }
func w129start(c context.Context, i al.Inputs, n int) error {
	if c.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(i) != n {
		return al.Reject(al.Invalid)
	}
	return wave12Cap(i)
}
func w129obj(v any) (al.Inputs, error) {
	m, ok := v.(al.Inputs)
	if !ok || m == nil {
		return nil, al.Reject(al.Invalid)
	}
	return m, nil
}
func w129arr(v any, n int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || a == nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > n {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func w129str(v any, n int) (string, error) {
	s, ok := v.(string)
	if !ok || !utf8.ValidString(s) || strings.ContainsRune(s, '\uFFFD') {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > n {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}
func w129int(v any) (int, error) {
	n, ok := v.(int64)
	if !ok || n < 0 || n > 2147483647 {
		return 0, al.Reject(al.Invalid)
	}
	return int(n), nil
}
func w129keys(m al.Inputs, keys ...string) bool {
	if len(m) != len(keys) {
		return false
	}
	for _, k := range keys {
		if _, ok := m[k]; !ok {
			return false
		}
	}
	return true
}
func w129sha(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
func w129pin(v any, s string) error {
	p, e := w129str(v, 64)
	if e != nil {
		return e
	}
	if p != w129sha(s) {
		return al.Reject(al.Conflict)
	}
	return nil
}
func w129enc(v any) (int, error) {
	switch v {
	case "utf8":
		return 0, nil
	case "utf16":
		return 1, nil
	case "utf32":
		return 2, nil
	}
	return 0, al.Reject(al.Invalid)
}

// Body retains exact original source. Strict signed-int64 JSON tree with
// duplicate keys refused by al.Decode, and no replacement rune anywhere.
// A genuine U+FFFD (literal or escaped) is deliberately excluded.
func w129body(c context.Context, s string) error {
	if len(s) == 0 || len(s) > 65536 {
		return al.Reject(al.Limit)
	}
	v, e := al.Decode([]byte(s))
	if e != nil {
		return e
	}
	switch v.(type) {
	case al.Inputs:
	case []any:
	default:
		return al.Reject(al.Invalid)
	}
	n := 0
	var scan func(any, int) error
	scan = func(v any, d int) error {
		if c.Err() != nil {
			return al.Reject(al.Canceled)
		}
		n++
		if n > 4096 || d > 24 {
			return al.Reject(al.Limit)
		}
		switch x := v.(type) {
		case string:
			if strings.ContainsRune(x, '\uFFFD') {
				return al.Reject(al.Invalid)
			}
		case al.Inputs:
			keys := make([]string, 0, len(x))
			for k := range x {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				if strings.ContainsRune(k, '\uFFFD') {
					return al.Reject(al.Invalid)
				}
				if e := scan(x[k], d+1); e != nil {
					return e
				}
			}
		case []any:
			for _, q := range x {
				if e := scan(q, d+1); e != nil {
					return e
				}
			}
		}
		return nil
	}
	return scan(v, 0)
}
func w129FrameDecode(c context.Context, i al.Inputs) (any, error) {
	if e := w129start(c, i, 1); e != nil {
		return nil, e
	}
	s, e := w129str(i["wire"], 262144)
	if e != nil {
		return nil, e
	}
	out := []any{}
	pos := 0
	for pos < len(s) {
		if c.Err() != nil {
			return w129fail(al.Canceled)
		}
		if len(out) >= 64 {
			return w129fail(al.Limit)
		}
		if !strings.HasPrefix(s[pos:], "Content-Length: ") {
			return w129fail(al.Invalid)
		}
		head := pos + 16
		limit := head + 8
		if limit > len(s) {
			limit = len(s)
		}
		idx := strings.Index(s[head:limit], "\r\n")
		if idx < 0 {
			return w129fail(al.Invalid)
		}
		num := s[head : head+idx]
		n64, err := strconv.ParseInt(num, 10, 32)
		if err != nil || n64 <= 0 || strconv.FormatInt(n64, 10) != num {
			return w129fail(al.Invalid)
		}
		if n64 > 65536 {
			return w129fail(al.Limit)
		}
		start := head + idx
		if !strings.HasPrefix(s[start:], "\r\n\r\n") {
			return w129fail(al.Invalid)
		}
		start += 4
		end := start + int(n64)
		if end > len(s) {
			return w129fail(al.Invalid)
		}
		body := s[start:end]
		if e := w129body(c, body); e != nil {
			return nil, e
		}
		out = append(out, al.Inputs{"body": body, "body_offset": int64(start), "length": n64, "sha256": w129sha(body)})
		pos = end
	}
	return wave12Finish(c, al.Inputs{"frames": out})
}
func w129FrameEncode(c context.Context, i al.Inputs) (any, error) {
	if e := w129start(c, i, 1); e != nil {
		return nil, e
	}
	a, e := w129arr(i["bodies"], 64)
	if e != nil {
		return nil, e
	}
	var b strings.Builder
	for _, v := range a {
		if c.Err() != nil {
			return w129fail(al.Canceled)
		}
		s, e := w129str(v, 65536)
		if e != nil {
			return nil, e
		}
		if e = w129body(c, s); e != nil {
			return nil, e
		}
		h := "Content-Length: " + strconv.Itoa(len(s)) + "\r\n\r\n"
		if b.Len()+len(h)+len(s) > 262144 {
			return w129fail(al.Limit)
		}
		b.WriteString(h)
		b.WriteString(s)
	}
	return wave12Finish(c, al.Inputs{"wire": b.String()})
}

// Explicit document coordinate index: each line stores all Unicode scalar
// boundaries and cumulative UTF8/16/32 units. CRLF interior is not a position.
type w129point struct{ b, u16, u32 int }
type w129line struct {
	start, end int
	points     []w129point
}
type w129doc struct {
	s     string
	enc   int
	lines []w129line
}

func w129docRead(c context.Context, t, enc any) (*w129doc, error) {
	s, e := w129str(t, w129TextCap)
	if e != nil {
		return nil, e
	}
	k, e := w129enc(enc)
	if e != nil {
		return nil, e
	}
	d := &w129doc{s: s, enc: k}
	start := 0
	u16, u32 := 0, 0
	ps := []w129point{{}}
	for j := 0; j < len(s); {
		if j%1024 < 4 && c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if s[j] == '\n' || s[j] == '\r' {
			if len(d.lines) >= 8191 {
				return nil, al.Reject(al.Limit)
			}
			d.lines = append(d.lines, w129line{start, j, ps})
			if s[j] == '\r' {
				if j+1 >= len(s) || s[j+1] != '\n' {
					return nil, al.Reject(al.Invalid)
				}
				j += 2
			} else {
				j++
			}
			start = j
			u16, u32 = 0, 0
			ps = []w129point{{}}
			continue
		}
		r, n := utf8.DecodeRuneInString(s[j:])
		j += n
		u16++
		if r > 0xffff {
			u16++
		}
		u32++
		ps = append(ps, w129point{j - start, u16, u32})
	}
	d.lines = append(d.lines, w129line{start, len(s), ps})
	if c.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return d, nil
}
func (d *w129doc) units(p w129point) int {
	switch d.enc {
	case 1:
		return p.u16
	case 2:
		return p.u32
	}
	return p.b
}
func (d *w129doc) at(l, u int) (int, error) {
	if l < 0 || l >= len(d.lines) || u < 0 {
		return 0, al.Reject(al.Invalid)
	}
	line := d.lines[l]
	j := sort.Search(len(line.points), func(j int) bool { return d.units(line.points[j]) >= u })
	if j == len(line.points) || d.units(line.points[j]) != u {
		return 0, al.Reject(al.Invalid)
	}
	return line.start + line.points[j].b, nil
}
func (d *w129doc) readPos(v any) (int, error) {
	m, e := w129obj(v)
	if e != nil {
		return 0, e
	}
	if !w129keys(m, "line", "character") {
		return 0, al.Reject(al.Invalid)
	}
	l, e := w129int(m["line"])
	if e != nil {
		return 0, e
	}
	u, e := w129int(m["character"])
	if e != nil {
		return 0, e
	}
	return d.at(l, u)
}
func (d *w129doc) position(b int) (al.Inputs, error) {
	if b < 0 || b > len(d.s) {
		return nil, al.Reject(al.Invalid)
	}
	l := sort.Search(len(d.lines), func(j int) bool { return d.lines[j].start > b }) - 1
	if l < 0 {
		return nil, al.Reject(al.Invalid)
	}
	line := d.lines[l]
	if b > line.end {
		return nil, al.Reject(al.Invalid)
	}
	j := sort.Search(len(line.points), func(j int) bool { return line.points[j].b >= b-line.start })
	if j == len(line.points) || line.points[j].b != b-line.start {
		return nil, al.Reject(al.Invalid)
	}
	return al.Inputs{"line": int64(l), "character": int64(d.units(line.points[j]))}, nil
}
func w129Position(c context.Context, i al.Inputs) (any, error) {
	if e := w129start(c, i, 3); e != nil {
		return nil, e
	}
	d, e := w129docRead(c, i["text"], i["encoding"])
	if e != nil {
		return nil, e
	}
	a, e := w129arr(i["positions"], w129Count)
	if e != nil {
		return nil, e
	}
	out := []any{}
	for _, v := range a {
		if c.Err() != nil {
			return w129fail(al.Canceled)
		}
		b, e := d.readPos(v)
		if e != nil {
			return nil, e
		}
		out = append(out, int64(b))
	}
	return wave12Finish(c, al.Inputs{"offsets": out, "text_sha256": w129sha(d.s)})
}
func w129Offset(c context.Context, i al.Inputs) (any, error) {
	if e := w129start(c, i, 3); e != nil {
		return nil, e
	}
	d, e := w129docRead(c, i["text"], i["encoding"])
	if e != nil {
		return nil, e
	}
	a, e := w129arr(i["offsets"], w129Count)
	if e != nil {
		return nil, e
	}
	out := []any{}
	for _, v := range a {
		if c.Err() != nil {
			return w129fail(al.Canceled)
		}
		b, e := w129int(v)
		if e != nil {
			return nil, e
		}
		p, e := d.position(b)
		if e != nil {
			return nil, e
		}
		out = append(out, p)
	}
	return wave12Finish(c, al.Inputs{"positions": out, "text_sha256": w129sha(d.s)})
}

type w129edit struct {
	a, b    int
	text    string
	ordinal int
}

func (d *w129doc) readRange(v any) (int, int, error) {
	m, e := w129obj(v)
	if e != nil {
		return 0, 0, e
	}
	if !w129keys(m, "start", "end") {
		return 0, 0, al.Reject(al.Invalid)
	}
	a, e := d.readPos(m["start"])
	if e != nil {
		return 0, 0, e
	}
	b, e := d.readPos(m["end"])
	if e != nil {
		return 0, 0, e
	}
	if b < a {
		return 0, 0, al.Reject(al.Invalid)
	}
	return a, b, nil
}
func (d *w129doc) rangeAt(a, b int) (al.Inputs, error) {
	x, e := d.position(a)
	if e != nil {
		return nil, e
	}
	y, e := d.position(b)
	if e != nil {
		return nil, e
	}
	return al.Inputs{"start": x, "end": y}, nil
}
func (d *w129doc) edit(v any, ord int, seq bool) (w129edit, error) {
	var q w129edit
	m, e := w129obj(v)
	if e != nil {
		return q, e
	}
	q.ordinal = ord
	if seq && w129keys(m, "text") {
		q.b = len(d.s)
	} else {
		if !w129keys(m, "range", "text") && !(seq && w129keys(m, "range", "text", "range_length")) {
			return q, al.Reject(al.Invalid)
		}
		q.a, q.b, e = d.readRange(m["range"])
		if e != nil {
			return q, e
		}
		if v, ok := m["range_length"]; ok {
			n, e := w129int(v)
			if e != nil {
				return q, e
			}
			actual := 0
			if d.enc == 0 {
				actual = q.b - q.a
			} else {
				for _, r := range d.s[q.a:q.b] {
					actual++
					if d.enc == 1 && r > 0xffff {
						actual++
					}
				}
			}
			if n != actual {
				return q, al.Reject(al.Conflict)
			}
		}
	}
	q.text, e = w129str(m["text"], w129TextCap)
	return q, e
}
func (d *w129doc) edits(c context.Context, v any) ([]w129edit, error) {
	a, e := w129arr(v, 128)
	if e != nil {
		return nil, e
	}
	out := make([]w129edit, 0, len(a))
	for j, v := range a {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		q, e := d.edit(v, j, false)
		if e != nil {
			return nil, e
		}
		out = append(out, q)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].a < out[j].a })
	for j := 1; j < len(out); j++ {
		if out[j].a == out[j-1].a || out[j].a < out[j-1].b {
			return nil, al.Reject(al.Conflict)
		}
	}
	return out, nil
}
func w129apply(c context.Context, d *w129doc, es []w129edit, enc any) (*w129doc, error) {
	size := len(d.s)
	for _, q := range es {
		size += len(q.text) - (q.b - q.a)
	}
	if size > w129TextCap {
		return nil, al.Reject(al.Limit)
	}
	var b strings.Builder
	b.Grow(size)
	p := 0
	for _, q := range es {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		b.WriteString(d.s[p:q.a])
		b.WriteString(q.text)
		p = q.b
	}
	b.WriteString(d.s[p:])
	return w129docRead(c, b.String(), enc)
}
func w129editsResult(c context.Context, i al.Inputs) (*w129doc, *w129doc, []w129edit, error) {
	d, e := w129docRead(c, i["text"], i["encoding"])
	if e != nil {
		return nil, nil, nil, e
	}
	if e = w129pin(i["base_sha256"], d.s); e != nil {
		return nil, nil, nil, e
	}
	es, e := d.edits(c, i["edits"])
	if e != nil {
		return nil, nil, nil, e
	}
	after, e := w129apply(c, d, es, i["encoding"])
	return d, after, es, e
}
func w129Edits(c context.Context, i al.Inputs) (any, error) {
	if e := w129start(c, i, 4); e != nil {
		return nil, e
	}
	_, after, es, e := w129editsResult(c, i)
	if e != nil {
		return nil, e
	}
	ord := []any{}
	for _, q := range es {
		ord = append(ord, int64(q.ordinal))
	}
	return wave12Finish(c, al.Inputs{"text": after.s, "sha256": w129sha(after.s), "base_order": ord})
}
func w129Changes(c context.Context, i al.Inputs) (any, error) {
	if e := w129start(c, i, 5); e != nil {
		return nil, e
	}
	d, e := w129docRead(c, i["text"], i["encoding"])
	if e != nil {
		return nil, e
	}
	if e = w129pin(i["base_sha256"], d.s); e != nil {
		return nil, e
	}
	ver, e := w129int(i["version"])
	if e != nil {
		return nil, e
	}
	a, e := w129arr(i["updates"], 32)
	if e != nil {
		return nil, e
	}
	trace := []any{}
	count := 0
	for _, v := range a {
		if c.Err() != nil {
			return w129fail(al.Canceled)
		}
		m, e := w129obj(v)
		if e != nil {
			return nil, e
		}
		if !w129keys(m, "version", "changes") {
			return w129fail(al.Invalid)
		}
		nv, e := w129int(m["version"])
		if e != nil {
			return nil, e
		}
		if nv <= ver {
			return w129fail(al.Conflict)
		}
		ch, e := w129arr(m["changes"], 32)
		if e != nil {
			return nil, e
		}
		if len(ch) == 0 {
			return w129fail(al.Invalid)
		}
		count += len(ch)
		if count > 64 {
			return w129fail(al.Limit)
		}
		for j, v := range ch {
			q, e := d.edit(v, j, true)
			if e != nil {
				return nil, e
			}
			d, e = w129apply(c, d, []w129edit{q}, i["encoding"])
			if e != nil {
				return nil, e
			}
		}
		ver = nv
		trace = append(trace, al.Inputs{"version": int64(ver), "sha256": w129sha(d.s)})
	}
	return wave12Finish(c, al.Inputs{"text": d.s, "sha256": w129sha(d.s), "version": int64(ver), "updates": trace})
}

type w129legend struct {
	types, mods []string
	bitmask     int64
}

func w129legendRead(v any) (w129legend, error) {
	var l w129legend
	m, e := w129obj(v)
	if e != nil {
		return l, e
	}
	if !w129keys(m, "types", "modifiers") {
		return l, al.Reject(al.Invalid)
	}
	for j, q := range []struct {
		k   string
		cap int
		dst *[]string
	}{{"types", 64, &l.types}, {"modifiers", 31, &l.mods}} {
		a, e := w129arr(m[q.k], q.cap)
		if e != nil {
			return l, e
		}
		if j == 0 && len(a) == 0 {
			return l, al.Reject(al.Invalid)
		}
		seen := map[string]bool{}
		for _, v := range a {
			s, e := w129str(v, 64)
			if e != nil {
				return l, e
			}
			if s == "" || seen[s] {
				return l, al.Reject(al.Invalid)
			}
			seen[s] = true
			*q.dst = append(*q.dst, s)
		}
	}
	l.bitmask = (int64(1) << len(l.mods)) - 1
	return l, nil
}
func w129vector(v any, cap int) ([]int, error) {
	a, e := w129arr(v, cap)
	if e != nil {
		return nil, e
	}
	out := make([]int, len(a))
	for j, v := range a {
		x, e := w129int(v)
		if e != nil {
			return nil, e
		}
		out[j] = x
	}
	return out, nil
}
func w129words(a []int) []any {
	out := make([]any, len(a))
	for i, v := range a {
		out[i] = int64(v)
	}
	return out
}
func w129vectorSHA(a []int) string           { b, _ := json.Marshal(a); return w129sha(string(b)) }
func w129tokenMask(l w129legend, v int) bool { return int64(v) & ^l.bitmask == 0 }
func w129tokenRead(c context.Context, d *w129doc, l w129legend, data []int) ([]any, error) {
	if len(data)%5 != 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(data)/5 > w129TokenCap {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	line, col, prevEnd := 0, 0, -1
	for j := 0; j < len(data); j += 5 {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		dl, dc, n, kind, mask := data[j], data[j+1], data[j+2], data[j+3], data[j+4]
		// Bound before addition; line and column are bounded by the actual text.
		if dl >= len(d.lines) || line > len(d.lines)-1-dl || dc > w129TextCap || n <= 0 || n > w129TextCap || kind >= len(l.types) || !w129tokenMask(l, mask) {
			return nil, al.Reject(al.Invalid)
		}
		line += dl
		if dl > 0 {
			col = dc
		} else {
			col += dc
		}
		if col > w129TextCap || n > w129TextCap-col {
			return nil, al.Reject(al.Invalid)
		}
		a, e := d.at(line, col)
		if e != nil {
			return nil, e
		}
		b, e := d.at(line, col+n)
		if e != nil {
			return nil, e
		}
		if a < prevEnd {
			return nil, al.Reject(al.Conflict)
		}
		prevEnd = b
		out = append(out, al.Inputs{"line": int64(line), "character": int64(col), "length": int64(n), "type": int64(kind), "modifiers": int64(mask)})
	}
	return out, nil
}
func w129tokenContext(c context.Context, i al.Inputs) (*w129doc, w129legend, error) {
	d, e := w129docRead(c, i["text"], i["encoding"])
	if e != nil {
		return nil, w129legend{}, e
	}
	l, e := w129legendRead(i["legend"])
	return d, l, e
}
func w129TokenDecode(c context.Context, i al.Inputs) (any, error) {
	if e := w129start(c, i, 4); e != nil {
		return nil, e
	}
	d, l, e := w129tokenContext(c, i)
	if e != nil {
		return nil, e
	}
	v, e := w129vector(i["data"], 5*w129TokenCap)
	if e != nil {
		return nil, e
	}
	tokens, e := w129tokenRead(c, d, l, v)
	if e != nil {
		return nil, e
	}
	return wave12Finish(c, al.Inputs{"tokens": tokens, "data_sha256": w129vectorSHA(v)})
}
func w129TokenEncode(c context.Context, i al.Inputs) (any, error) {
	if e := w129start(c, i, 4); e != nil {
		return nil, e
	}
	d, l, e := w129tokenContext(c, i)
	if e != nil {
		return nil, e
	}
	a, e := w129arr(i["tokens"], w129TokenCap)
	if e != nil {
		return nil, e
	}
	data := make([]int, 0, 5*len(a))
	pl, pc := 0, 0
	for _, v := range a {
		if c.Err() != nil {
			return w129fail(al.Canceled)
		}
		m, e := w129obj(v)
		if e != nil {
			return nil, e
		}
		if !w129keys(m, "line", "character", "length", "type", "modifiers") {
			return w129fail(al.Invalid)
		}
		row := make([]int, 5)
		for j, k := range []string{"line", "character", "length", "type", "modifiers"} {
			row[j], e = w129int(m[k])
			if e != nil {
				return nil, e
			}
		}
		dl := row[0] - pl
		dc := row[1]
		if dl == 0 {
			dc -= pc
		}
		if dl < 0 || dc < 0 {
			return w129fail(al.Conflict)
		}
		data = append(data, dl, dc, row[2], row[3], row[4])
		pl, pc = row[0], row[1]
	}
	if _, e = w129tokenRead(c, d, l, data); e != nil {
		return nil, e
	}
	return wave12Finish(c, al.Inputs{"data": w129words(data), "data_sha256": w129vectorSHA(data)})
}
func w129TokenDelta(c context.Context, i al.Inputs) (any, error) {
	if e := w129start(c, i, 6); e != nil {
		return nil, e
	}
	d, l, e := w129tokenContext(c, i)
	if e != nil {
		return nil, e
	}
	v, e := w129vector(i["data"], 5*w129TokenCap)
	if e != nil {
		return nil, e
	}
	pin, e := w129str(i["base_sha256"], 64)
	if e != nil {
		return nil, e
	}
	if pin != w129vectorSHA(v) {
		return w129fail(al.Conflict)
	}
	if _, e = w129tokenRead(c, d, l, v); e != nil {
		return nil, e
	}
	a, e := w129arr(i["edits"], 128)
	if e != nil {
		return nil, e
	}
	type edit struct {
		a, b int
		data []int
	}
	es := make([]edit, 0, len(a))
	size := len(v)
	for _, x := range a {
		if c.Err() != nil {
			return w129fail(al.Canceled)
		}
		m, e := w129obj(x)
		if e != nil {
			return nil, e
		}
		if !w129keys(m, "start", "delete_count", "data") {
			return w129fail(al.Invalid)
		}
		start, e := w129int(m["start"])
		if e != nil {
			return nil, e
		}
		n, e := w129int(m["delete_count"])
		if e != nil {
			return nil, e
		}
		if start > len(v) || n > len(v)-start {
			return w129fail(al.Invalid)
		}
		add, e := w129vector(m["data"], 5*w129TokenCap)
		if e != nil {
			return nil, e
		}
		size += len(add) - n
		es = append(es, edit{start, start + n, add})
	}
	if size > 5*w129TokenCap {
		return w129fail(al.Limit)
	}
	sort.Slice(es, func(i, j int) bool { return es[i].a < es[j].a })
	for j := 1; j < len(es); j++ {
		if es[j].a == es[j-1].a || es[j].a < es[j-1].b {
			return w129fail(al.Conflict)
		}
	}
	out := make([]int, 0, size)
	p := 0
	for _, q := range es {
		out = append(out, v[p:q.a]...)
		out = append(out, q.data...)
		p = q.b
	}
	out = append(out, v[p:]...)
	tokens, e := w129tokenRead(c, d, l, out)
	if e != nil {
		return nil, e
	}
	return wave12Finish(c, al.Inputs{"data": w129words(out), "data_sha256": w129vectorSHA(out), "tokens": tokens})
}
func w129Symbols(c context.Context, i al.Inputs) (any, error) {
	if e := w129start(c, i, 4); e != nil {
		return nil, e
	}
	d, e := w129docRead(c, i["text"], i["encoding"])
	if e != nil {
		return nil, e
	}
	cursor, e := d.readPos(i["cursor"])
	if e != nil {
		return nil, e
	}
	a, e := w129arr(i["symbols"], 256)
	if e != nil {
		return nil, e
	}
	type sym struct {
		parent, start, end, sa, sb int
		name                       string
	}
	ss := make([]sym, 0, len(a))
	issues := []any{}
	issue := func(k string, j, h int) {
		issues = append(issues, al.Inputs{"kind": k, "ordinal": int64(j), "other": int64(h)})
	}
	for j, v := range a {
		if c.Err() != nil {
			return w129fail(al.Canceled)
		}
		m, e := w129obj(v)
		if e != nil {
			return nil, e
		}
		if !w129keys(m, "name", "parent", "range", "selection_range") {
			return w129fail(al.Invalid)
		}
		p, ok := m["parent"].(int64)
		if !ok || p < -1 || p >= int64(j) {
			return w129fail(al.Invalid)
		}
		name, e := w129str(m["name"], 256)
		if e != nil {
			return nil, e
		}
		if name == "" {
			return w129fail(al.Invalid)
		}
		s, b, e := d.readRange(m["range"])
		if e != nil {
			return nil, e
		}
		sa, sb, e := d.readRange(m["selection_range"])
		if e != nil {
			return nil, e
		}
		if s == b || sa == sb {
			return w129fail(al.Invalid)
		}
		q := sym{int(p), s, b, sa, sb, name}
		ss = append(ss, q)
		if sa < s || sb > b {
			issue("selection_outside_symbol", j, -1)
		}
		if p >= 0 && (s < ss[p].start || b > ss[p].end) {
			issue("child_outside_parent", j, int(p))
		}
		for h := 0; h < j; h++ {
			if ss[h].parent == q.parent && s < ss[h].end && ss[h].start < b {
				issue("sibling_overlap", j, h)
			}
		}
		if len(issues) > 4096 {
			return w129fail(al.Limit)
		}
	}
	path := []any{}
	if len(issues) == 0 {
		parent := -1
		for {
			next := -1
			for j, q := range ss {
				if q.parent == parent && q.start <= cursor && cursor < q.end {
					next = j
					break
				}
			}
			if next < 0 {
				break
			}
			path = append(path, int64(next))
			parent = next
		}
	}
	return wave12Finish(c, al.Inputs{"consistent": len(issues) == 0, "issues": issues, "cursor_path": path})
}
func w129Diagnostics(c context.Context, i al.Inputs) (any, error) {
	if e := w129start(c, i, 5); e != nil {
		return nil, e
	}
	d, after, es, e := w129editsResult(c, i)
	if e != nil {
		return nil, e
	}
	a, e := w129arr(i["diagnostics"], w129Count)
	if e != nil {
		return nil, e
	}
	out := []any{}
	for j, v := range a {
		if c.Err() != nil {
			return w129fail(al.Canceled)
		}
		m, e := w129obj(v)
		if e != nil {
			return nil, e
		}
		if !w129keys(m, "range") {
			return w129fail(al.Invalid)
		}
		start, end, e := d.readRange(m["range"])
		if e != nil {
			return nil, e
		}
		if start == end {
			return w129fail(al.Invalid)
		}
		stale := false
		shift := 0
		for _, q := range es {
			if q.a == q.b {
				if start < q.a && q.a < end {
					stale = true
				}
			} else if q.a < end && start < q.b {
				stale = true
			}
			if q.b <= start {
				shift += len(q.text) - (q.b - q.a)
			}
		}
		status := "unchanged_range_translated"
		var translated any
		if stale {
			status = "intersecting_edit"
		} else {
			r, e := after.rangeAt(start+shift, end+shift)
			if e != nil {
				status = "boundary_changed"
			} else if after.s[start+shift:end+shift] != d.s[start:end] {
				return w129fail(al.Invalid)
			} else {
				translated = r
			}
		}
		out = append(out, al.Inputs{"ordinal": int64(j), "status": status, "range": translated})
	}
	return wave12Finish(c, al.Inputs{"text_sha256": w129sha(after.s), "diagnostics": out})
}
