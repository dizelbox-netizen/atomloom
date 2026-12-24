package std

import (
	"context"
	"encoding/base64"
	al "github.com/dizelbox-netizen/atomloom"
	"strings"
	"unicode/utf8"
)

func registerSavedFormatsWave46(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"file.decode_rfc7468_textual_blocks", al.Ports{"text": al.String}, al.Records, savedWave46PEMRead},
		{"file.encode_rfc7468_textual_blocks", al.Ports{"blocks": al.Records}, al.String, savedWave46PEMWrite},
		{"file.decode_rfc2397_base64_data_url", al.Ports{"text": al.String}, al.Object, savedWave46DataRead},
		{"file.encode_rfc2397_base64_data_url", al.Ports{"document": al.Object}, al.String, savedWave46DataWrite},
		{"file.decode_rfc8187_ext_value_utf8", al.Ports{"text": al.String}, al.Object, savedWave46ExtRead},
		{"file.encode_rfc8187_ext_value_utf8", al.Ports{"document": al.Object}, al.String, savedWave46ExtWrite},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: a.out, Effect: al.Pure}, Apply: a.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedWave46Text(ctx context.Context, in al.Inputs) (string, error) {
	if ctx.Err() != nil {
		return "", al.Reject(al.Canceled)
	}
	s, ok := in["text"].(string)
	if !ok || len(in) != 1 {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > savedLegacyWriterCap {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}
func savedWave46Label(s string) bool {
	if len(s) == 0 || len(s) > 64 {
		return false
	}
	prev := true
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == ' ' || c == '-' {
			if prev {
				return false
			}
			prev = true
		} else if c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			prev = false
		} else {
			return false
		}
	}
	return !prev
}
func savedWave46PEMRead(ctx context.Context, in al.Inputs) (any, error) {
	s, e := savedWave46Text(ctx, in)
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	if s == "" {
		return savedLegacyWriterOut(ctx, []any{})
	}
	if !strings.HasSuffix(s, "\n") {
		return nil, bad
	}
	lines := strings.Split(s[:len(s)-1], "\n")
	rows := []any{}
	for j := 0; j < len(lines); {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(rows) >= 4096 {
			return nil, al.Reject(al.Limit)
		}
		h := lines[j]
		if !strings.HasPrefix(h, "-----BEGIN ") || !strings.HasSuffix(h, "-----") || len(h) < 17 {
			return nil, bad
		}
		label := h[11 : len(h)-5]
		if !savedWave46Label(label) {
			return nil, bad
		}
		end := "-----END " + label + "-----"
		j++
		var data strings.Builder
		count, last := 0, 64
		for j < len(lines) && lines[j] != end {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			l := lines[j]
			if len(l) == 0 || len(l) > 64 || last != 64 {
				return nil, bad
			}
			data.WriteString(l)
			last = len(l)
			count++
			j++
		}
		if j >= len(lines) || count == 0 {
			return nil, bad
		}
		j++
		b, e := savedLegacyWriterBytes(data.String())
		if e != nil {
			return nil, e
		}
		if len(b) == 0 {
			return nil, bad
		}
		rows = append(rows, al.Inputs{"label": label, "data_base64": data.String()})
	}
	return savedLegacyWriterOut(ctx, rows)
}
func savedWave46PEMWrite(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, ok := in["blocks"].([]any)
	if !ok || len(in) != 1 {
		return nil, bad
	}
	if len(rows) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	var out strings.Builder
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		m, ok := raw.(al.Inputs)
		if !ok || len(m) != 2 {
			return nil, bad
		}
		label, ok := m["label"].(string)
		if !ok || !savedWave46Label(label) {
			return nil, bad
		}
		b, e := savedLegacyWriterBytes(m["data_base64"])
		if e != nil {
			return nil, e
		}
		if len(b) == 0 {
			return nil, bad
		}
		data := base64.StdEncoding.EncodeToString(b)
		head, foot := "-----BEGIN "+label+"-----\n", "-----END "+label+"-----\n"
		if len(head)+len(foot)+len(data)+(len(data)+63)/64 > savedLegacyWriterCap-out.Len() {
			return nil, al.Reject(al.Limit)
		}
		out.WriteString(head)
		for i := 0; i < len(data); i += 64 {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			out.WriteString(data[i:min(i+64, len(data))])
			out.WriteByte('\n')
		}
		out.WriteString(foot)
	}
	return savedLegacyWriterText(ctx, out.String())
}
func savedWave46Media(s string) bool {
	if len(s) > 127 {
		return false
	}
	a, b, ok := strings.Cut(s, "/")
	if !ok {
		return false
	}
	for _, part := range []string{a, b} {
		if part == "" {
			return false
		}
		for i := 0; i < len(part); i++ {
			c := part[i]
			if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
				continue
			}
			if i == 0 || !strings.ContainsRune(".+_-", rune(c)) {
				return false
			}
		}
	}
	return true
}
func savedWave46DataRead(ctx context.Context, in al.Inputs) (any, error) {
	s, e := savedWave46Text(ctx, in)
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	head, data, ok := strings.Cut(s, ",")
	if !ok || !strings.HasPrefix(head, "data:") || !strings.HasSuffix(head, ";base64") {
		return nil, bad
	}
	media := head[5 : len(head)-7]
	if !savedWave46Media(media) {
		return nil, bad
	}
	if _, e := savedLegacyWriterBytes(data); e != nil {
		return nil, e
	}
	return savedLegacyWriterOut(ctx, al.Inputs{"media_type": media, "data_base64": data})
}
func savedWave46DataWrite(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	m, ok := in["document"].(al.Inputs)
	if !ok || len(in) != 1 || len(m) != 2 {
		return nil, bad
	}
	media, ok := m["media_type"].(string)
	if !ok || !savedWave46Media(media) {
		return nil, bad
	}
	b, e := savedLegacyWriterBytes(m["data_base64"])
	if e != nil {
		return nil, e
	}
	return savedLegacyWriterText(ctx, "data:"+media+";base64,"+base64.StdEncoding.EncodeToString(b))
}
func savedWave46Language(s string) bool {
	if s == "" {
		return true
	}
	if len(s) > 63 {
		return false
	}
	for i, part := range strings.Split(s, "-") {
		if len(part) == 0 || len(part) > 8 || i == 0 && len(part) < 2 {
			return false
		}
		for _, c := range part {
			if !(c >= 'a' && c <= 'z' || i > 0 && c >= '0' && c <= '9') {
				return false
			}
		}
	}
	return true
}
func savedWave46Attr(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("!#$&+-.^_`|~", rune(c))
}
func savedWave46ValidUTF(s string) bool {
	if !utf8.ValidString(s) {
		return false
	}
	for _, c := range s {
		if c < 32 || c == 127 || c == utf8.RuneError {
			return false
		}
	}
	return true
}
func savedWave46Hex(c byte) int {
	if c >= '0' && c <= '9' {
		return int(c - '0')
	}
	if c >= 'A' && c <= 'F' {
		return int(c - 'A' + 10)
	}
	return -1
}
func savedWave46ExtRead(ctx context.Context, in al.Inputs) (any, error) {
	s, e := savedWave46Text(ctx, in)
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	charset, rest, ok := strings.Cut(s, "'")
	if !ok || charset != "UTF-8" {
		return nil, bad
	}
	lang, src, ok := strings.Cut(rest, "'")
	if !ok || !savedWave46Language(lang) {
		return nil, bad
	}
	var out strings.Builder
	for i := 0; i < len(src); i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		c := src[i]
		if c == '%' {
			if i+2 >= len(src) {
				return nil, bad
			}
			h, l := savedWave46Hex(src[i+1]), savedWave46Hex(src[i+2])
			if h < 0 || l < 0 {
				return nil, bad
			}
			c = byte(16*h + l)
			i += 2
			if savedWave46Attr(c) {
				return nil, bad
			}
		} else if !savedWave46Attr(c) {
			return nil, bad
		}
		out.WriteByte(c)
	}
	if !savedWave46ValidUTF(out.String()) {
		return nil, bad
	}
	return savedLegacyWriterOut(ctx, al.Inputs{"language": lang, "value": out.String()})
}
func savedWave46ExtWrite(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	m, ok := in["document"].(al.Inputs)
	if !ok || len(in) != 1 || len(m) != 2 {
		return nil, bad
	}
	lang, ok := m["language"].(string)
	if !ok || !savedWave46Language(lang) {
		return nil, bad
	}
	value, ok := m["value"].(string)
	if !ok {
		return nil, bad
	}
	if len(value) > savedLegacyWriterCap {
		return nil, al.Reject(al.Limit)
	}
	if !savedWave46ValidUTF(value) {
		return nil, bad
	}
	var out strings.Builder
	out.WriteString("UTF-8'" + lang + "'")
	const hex = "0123456789ABCDEF"
	for i := 0; i < len(value); i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		c := value[i]
		if savedWave46Attr(c) {
			out.WriteByte(c)
		} else {
			out.WriteByte('%')
			out.WriteByte(hex[c>>4])
			out.WriteByte(hex[c&15])
		}
		if out.Len() > savedLegacyWriterCap {
			return nil, al.Reject(al.Limit)
		}
	}
	return savedLegacyWriterText(ctx, out.String())
}
