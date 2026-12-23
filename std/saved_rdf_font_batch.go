package std

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

const savedRFcap = 256 << 10

func registerSavedRDFFontBatch(r *al.Registry) error {
	for _, x := range []struct {
		name, port string
		kind, out  al.Kind
		fn         func(context.Context, al.Inputs) (any, error)
	}{
		{"file.decode_ntriples_records", "text", al.String, al.Records, savedNTRead},
		{"file.encode_ntriples_records", "records", al.Records, al.String, savedNTWrite},
		{"file.decode_extended_m3u_playlist", "text", al.String, al.Records, savedM3URead},
		{"file.encode_extended_m3u_playlist", "records", al.Records, al.String, savedM3UWrite},
		{"file.decode_woff1_tables", "bytes_base64", al.String, al.Object, savedWOFFRead},
		{"file.encode_woff1_tables", "font", al.Object, al.String, savedWOFFWrite},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: al.Ports{x.port: x.kind}, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedRFText(v any, line bool) (string, bool) {
	s, ok := v.(string)
	if !ok || len(s) > savedRFcap || !utf8.ValidString(s) || strings.ContainsRune(s, utf8.RuneError) {
		return "", false
	}
	for _, c := range s {
		if c == 0 || line && (c < 32 && c != '\t' || c == 127) {
			return "", false
		}
	}
	return s, true
}
func savedRFLines(ctx context.Context, in al.Inputs) ([]string, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	s, ok := savedRFText(in["text"], false)
	if !ok || len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	for _, c := range s {
		if c < 32 && c != '\t' && c != '\n' || c == 127 {
			return nil, al.Reject(al.Invalid)
		}
	}
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	if len(lines) > 32768 {
		return nil, al.Reject(al.Limit)
	}
	return lines, nil
}
func savedRFBytes(v any) ([]byte, error) {
	s, ok := v.(string)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > base64.StdEncoding.EncodedLen(savedRFcap) {
		return nil, al.Reject(al.Limit)
	}
	b, e := base64.StdEncoding.Strict().DecodeString(s)
	if e != nil || base64.StdEncoding.EncodeToString(b) != s {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > savedRFcap {
		return nil, al.Reject(al.Limit)
	}
	return b, nil
}
func savedRFOut(ctx context.Context, v any) (any, error) {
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

var savedNTIRI = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)
var savedNTBlank = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,127}$`)
var savedNTLang = regexp.MustCompile(`^[A-Za-z]+(?:-[A-Za-z0-9]+)*$`)

func savedNTIRIOK(s string) bool {
	if !savedNTIRI.MatchString(s) || len(s) > 8192 {
		return false
	}
	for _, c := range s {
		if c <= 32 || c == 127 || strings.ContainsRune("<>\"{}|^\\`", c) {
			return false
		}
	}
	return true
}
func savedNTTerm(s string, at *int, allowLiteral bool) (al.Inputs, bool) {
	i := *at
	if i >= len(s) {
		return nil, false
	}
	if s[i] == '<' {
		end := strings.IndexByte(s[i+1:], '>')
		if end < 0 {
			return nil, false
		}
		end += i + 1
		v := s[i+1 : end]
		if !savedNTIRIOK(v) {
			return nil, false
		}
		*at = end + 1
		return al.Inputs{"kind": "iri", "value": v}, true
	}
	if strings.HasPrefix(s[i:], "_:") {
		start := i + 2
		i = start
		for i < len(s) && s[i] != ' ' && s[i] != '\t' {
			i++
		}
		v := s[start:i]
		if !savedNTBlank.MatchString(v) {
			return nil, false
		}
		*at = i
		return al.Inputs{"kind": "blank", "value": v}, true
	}
	if s[i] != '"' || !allowLiteral {
		return nil, false
	}
	start := i
	i++
	for i < len(s) && s[i] != '"' {
		if s[i] == '\\' {
			i++
			if i >= len(s) {
				return nil, false
			}
			if s[i] == 'u' {
				if i+4 >= len(s) {
					return nil, false
				}
				n, e := strconv.ParseUint(s[i+1:i+5], 16, 16)
				if e != nil || n >= 0xd800 && n <= 0xdfff {
					return nil, false
				}
				i += 4
			} else if !strings.ContainsRune(`tbnrf"\`, rune(s[i])) {
				return nil, false
			}
		}
		i++
	}
	if i >= len(s) {
		return nil, false
	}
	i++
	var v string
	if json.Unmarshal([]byte(s[start:i]), &v) != nil {
		return nil, false
	}
	if _, ok := savedRFText(v, false); !ok {
		return nil, false
	}
	out := al.Inputs{"kind": "literal", "value": v}
	if i < len(s) && s[i] == '@' {
		i++
		st := i
		for i < len(s) && s[i] != ' ' && s[i] != '\t' && s[i] != '.' {
			i++
		}
		lang := s[st:i]
		if len(lang) > 128 || !savedNTLang.MatchString(lang) {
			return nil, false
		}
		out["language"] = lang
	} else if strings.HasPrefix(s[i:], "^^") {
		i += 2
		t, ok := savedNTTerm(s, &i, false)
		if !ok || t["kind"] != "iri" {
			return nil, false
		}
		out["datatype"] = t["value"]
	}
	*at = i
	return out, true
}
func savedNTSpace(s string, i *int) bool {
	start := *i
	for *i < len(s) && (s[*i] == ' ' || s[*i] == '\t') {
		(*i)++
	}
	return *i > start
}
func savedNTRead(ctx context.Context, in al.Inputs) (any, error) {
	lines, e := savedRFLines(ctx, in)
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	out := []any{}
	for _, s := range lines {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s = strings.TrimSpace(s)
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		i := 0
		sub, ok := savedNTTerm(s, &i, false)
		if !ok || !savedNTSpace(s, &i) {
			return nil, bad
		}
		pred, ok := savedNTTerm(s, &i, false)
		if !ok || pred["kind"] != "iri" || !savedNTSpace(s, &i) {
			return nil, bad
		}
		obj, ok := savedNTTerm(s, &i, true)
		if !ok || !savedNTSpace(s, &i) || i >= len(s) || s[i] != '.' {
			return nil, bad
		}
		i++
		savedNTSpace(s, &i)
		if i < len(s) && s[i] != '#' {
			return nil, bad
		}
		out = append(out, al.Inputs{"subject": sub, "predicate": pred, "object": obj})
		if len(out) > 8192 {
			return nil, al.Reject(al.Limit)
		}
	}
	return savedRFOut(ctx, out)
}
func savedNTFormat(raw any, position int) (string, bool) {
	term, ok := raw.(al.Inputs)
	if !ok {
		return "", false
	}
	kind, kok := term["kind"].(string)
	v, vok := savedRFText(term["value"], false)
	if !kok || !vok {
		return "", false
	}
	switch kind {
	case "iri":
		if len(term) != 2 || !savedNTIRIOK(v) {
			return "", false
		}
		return "<" + v + ">", true
	case "blank":
		if position == 1 || len(term) != 2 || !savedNTBlank.MatchString(v) {
			return "", false
		}
		return "_:" + v, true
	case "literal":
		if position != 2 || len(term) < 2 || len(term) > 3 {
			return "", false
		}
		b, e := json.Marshal(v)
		if e != nil {
			return "", false
		}
		s := string(b)
		lang, lp := term["language"]
		dt, dp := term["datatype"]
		if lp && dp {
			return "", false
		}
		if len(term) == 3 && !lp && !dp {
			return "", false
		}
		if lp {
			v, ok := lang.(string)
			if !ok || len(v) > 128 || !savedNTLang.MatchString(v) {
				return "", false
			}
			s += "@" + v
		}
		if dp {
			v, ok := savedRFText(dt, false)
			if !ok || !savedNTIRIOK(v) {
				return "", false
			}
			s += "^^<" + v + ">"
		}
		return s, true
	}
	return "", false
}
func savedNTWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	rows, ok := in["records"].([]any)
	if len(in) != 1 || !ok {
		return nil, bad
	}
	if len(rows) > 8192 {
		return nil, al.Reject(al.Limit)
	}
	var out strings.Builder
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, bad
		}
		a, ao := savedNTFormat(r["subject"], 0)
		b, bo := savedNTFormat(r["predicate"], 1)
		c, co := savedNTFormat(r["object"], 2)
		if !ao || !bo || !co {
			return nil, bad
		}
		out.WriteString(a + " " + b + " " + c + " .\n")
		if out.Len() > savedRFcap {
			return nil, al.Reject(al.Limit)
		}
	}
	return savedRFOut(ctx, out.String())
}
func savedM3URead(ctx context.Context, in al.Inputs) (any, error) {
	lines, e := savedRFLines(ctx, in)
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	if len(lines) == 0 || lines[0] != "#EXTM3U" {
		return nil, bad
	}
	out := []any{}
	var pending al.Inputs
	for _, l := range lines[1:] {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if l == "" {
			if pending != nil {
				return nil, bad
			}
			continue
		}
		if strings.HasPrefix(l, "#EXTINF:") {
			if pending != nil {
				return nil, bad
			}
			d, title, ok := strings.Cut(l[len("#EXTINF:"):], ",")
			if !ok {
				return nil, bad
			}
			n, e := strconv.ParseInt(d, 10, 64)
			if e != nil || n < -1 || strconv.FormatInt(n, 10) != d {
				return nil, bad
			}
			pending = al.Inputs{"duration_seconds": n, "title": title}
			continue
		}
		if strings.HasPrefix(l, "#") || pending == nil || strings.TrimSpace(l) != l {
			return nil, bad
		}
		pending["location"] = l
		out = append(out, pending)
		pending = nil
		if len(out) > 4096 {
			return nil, al.Reject(al.Limit)
		}
	}
	if pending != nil {
		return nil, bad
	}
	return savedRFOut(ctx, out)
}
func savedM3UWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	rows, ok := in["records"].([]any)
	if len(in) != 1 || !ok {
		return nil, bad
	}
	if len(rows) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	var out strings.Builder
	out.WriteString("#EXTM3U\n")
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, bad
		}
		n, nok := r["duration_seconds"].(int64)
		title, tok := savedRFText(r["title"], true)
		loc, lok := savedRFText(r["location"], true)
		if !nok || !tok || !lok || n < -1 || loc == "" || strings.HasPrefix(loc, "#") || strings.TrimSpace(loc) != loc {
			return nil, bad
		}
		out.WriteString("#EXTINF:" + strconv.FormatInt(n, 10) + "," + title + "\n" + loc + "\n")
		if out.Len() > savedRFcap {
			return nil, al.Reject(al.Limit)
		}
	}
	return savedRFOut(ctx, out.String())
}
func savedWOFFTag(s string) bool {
	if len(s) != 4 {
		return false
	}
	for _, c := range []byte(s) {
		if c < 32 || c > 126 {
			return false
		}
	}
	return true
}
func savedWOFFFlavor(n uint32) bool { return n == 0x00010000 || n == 0x4f54544f || n == 0x74727565 }
func savedWOFFChecksum(tag string, b []byte) (uint32, bool) {
	if tag == "head" && len(b) < 12 {
		return 0, false
	}
	var sum uint32
	for i := 0; i < len(b); i += 4 {
		var word [4]byte
		copy(word[:], b[i:])
		if tag == "head" && i == 8 {
			continue
		}
		sum += binary.BigEndian.Uint32(word[:])
	}
	return sum, true
}
func savedWOFFPad(n int) int { return (n + 3) &^ 3 }
func savedWOFFRead(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	if len(in) != 1 {
		return nil, bad
	}
	b, e := savedRFBytes(in["bytes_base64"])
	if e != nil {
		return nil, e
	}
	if len(b) < 44 || string(b[:4]) != "wOFF" {
		return nil, bad
	}
	u := binary.BigEndian.Uint32
	h := binary.BigEndian.Uint16
	flavor := u(b[4:8])
	if !savedWOFFFlavor(flavor) || uint64(u(b[8:12])) != uint64(len(b)) || h(b[14:16]) != 0 {
		return nil, bad
	}
	for i := 24; i < 44; i++ {
		if b[i] != 0 {
			return nil, bad
		}
	}
	n := int(h(b[12:14]))
	if n == 0 {
		return nil, bad
	}
	if n > 256 {
		return nil, al.Reject(al.Limit)
	}
	first := 44 + 20*n
	if first > len(b) {
		return nil, bad
	}
	type span struct{ a, b int }
	spans := []span{}
	tables := []any{}
	sfnt := 12 + 16*n
	prev := ""
	for i := 0; i < n; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		d := b[44+i*20 : 64+i*20]
		tag := string(d[:4])
		if !savedWOFFTag(tag) || i > 0 && tag <= prev {
			return nil, bad
		}
		prev = tag
		off, cl, ol := uint64(u(d[4:8])), uint64(u(d[8:12])), uint64(u(d[12:16]))
		if off%4 != 0 || off < uint64(first) || cl == 0 || ol == 0 || cl > ol || off+cl > uint64(len(b)) {
			return nil, bad
		}
		if ol > savedRFcap {
			return nil, al.Reject(al.Limit)
		}
		padded := savedWOFFPad(int(off + cl))
		if padded > len(b) {
			return nil, bad
		}
		for _, c := range b[off+cl : uint64(padded)] {
			if c != 0 {
				return nil, bad
			}
		}
		spans = append(spans, span{int(off), padded})
		sfnt += savedWOFFPad(int(ol))
		if sfnt > savedRFcap {
			return nil, al.Reject(al.Limit)
		}
		data := b[off : off+cl]
		if cl < ol {
			reader := bytes.NewReader(data)
			zr, e := zlib.NewReader(reader)
			if e != nil {
				return nil, bad
			}
			raw, e := io.ReadAll(io.LimitReader(zr, int64(ol)+1))
			ce := zr.Close()
			if e != nil || ce != nil || uint64(len(raw)) != ol || reader.Len() != 0 {
				return nil, bad
			}
			data = raw
		}
		sum, ok := savedWOFFChecksum(tag, data)
		if !ok || sum != u(d[16:20]) {
			return nil, bad
		}
		tables = append(tables, al.Inputs{"tag": tag, "data_base64": base64.StdEncoding.EncodeToString(data)})
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].a < spans[j].a })
	last := first
	for _, s := range spans {
		if s.a != last {
			return nil, bad
		}
		last = s.b
	}
	if last != len(b) || uint32(sfnt) != u(b[16:20]) {
		return nil, bad
	}
	return savedRFOut(ctx, al.Inputs{"flavor": int64(flavor), "major": int64(h(b[20:22])), "minor": int64(h(b[22:24])), "tables": tables})
}
func savedWOFFWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	font, ok := in["font"].(al.Inputs)
	if !ok || len(in) != 1 || len(font) != 4 {
		return nil, bad
	}
	flavor, fok := font["flavor"].(int64)
	major, mok := font["major"].(int64)
	minor, nok := font["minor"].(int64)
	rows, rok := font["tables"].([]any)
	if !fok || !mok || !nok || !rok || flavor < 0 || flavor > 0xffffffff || !savedWOFFFlavor(uint32(flavor)) || major < 0 || major > 65535 || minor < 0 || minor > 65535 || len(rows) == 0 {
		return nil, bad
	}
	if len(rows) > 256 {
		return nil, al.Reject(al.Limit)
	}
	type table struct {
		tag  string
		data []byte
		sum  uint32
	}
	tables := []table{}
	seen := map[string]bool{}
	sfnt := 12 + 16*len(rows)
	length := 44 + 20*len(rows)
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, bad
		}
		tag, tok := r["tag"].(string)
		if !tok || !savedWOFFTag(tag) || seen[tag] {
			return nil, bad
		}
		seen[tag] = true
		data, e := savedRFBytes(r["data_base64"])
		if e != nil {
			return nil, e
		}
		if len(data) == 0 {
			return nil, bad
		}
		sum, ok := savedWOFFChecksum(tag, data)
		if !ok {
			return nil, bad
		}
		sfnt += savedWOFFPad(len(data))
		length += savedWOFFPad(len(data))
		if sfnt > savedRFcap || length > savedRFcap {
			return nil, al.Reject(al.Limit)
		}
		tables = append(tables, table{tag, data, sum})
	}
	sort.Slice(tables, func(i, j int) bool { return tables[i].tag < tables[j].tag })
	out := make([]byte, 44+20*len(rows), length)
	copy(out, "wOFF")
	u := binary.BigEndian.PutUint32
	h := binary.BigEndian.PutUint16
	u(out[4:8], uint32(flavor))
	u(out[8:12], uint32(length))
	h(out[12:14], uint16(len(rows)))
	u(out[16:20], uint32(sfnt))
	h(out[20:22], uint16(major))
	h(out[22:24], uint16(minor))
	for i, t := range tables {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		d := out[44+20*i : 64+20*i]
		copy(d, t.tag)
		u(d[4:8], uint32(len(out)))
		u(d[8:12], uint32(len(t.data)))
		u(d[12:16], uint32(len(t.data)))
		u(d[16:20], t.sum)
		out = append(out, t.data...)
		for len(out)%4 != 0 {
			out = append(out, 0)
		}
	}
	return savedRFOut(ctx, base64.StdEncoding.EncodeToString(out))
}
