package std

import (
	"mime"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	mailHeaderMaxMessage   = 1 << 20
	mailHeaderMaxPrefix    = 32 << 10
	mailHeaderMaxLines     = 256
	mailHeaderMaxLineBytes = 998
	mailHeaderMaxFields    = 128
	mailHeaderMaxValue     = 4 << 10
)

func registerMailHeaders(r *al.Registry) error {
	if e := add(r, "mail.header_values", al.Ports{"message": al.String, "names": al.Array}, al.Records, mailHeaderValues); e != nil {
		return e
	}
	return add(r, "mail.declared_media_type", al.Ports{"message": al.String}, al.Object, mailDeclaredMediaType)
}

func mailHeaderAllowed(name string) bool {
	switch name {
	case "subject", "date", "message-id", "mime-version", "content-type":
		return true
	default:
		return false
	}
}

func mailHeaderName(name string) bool {
	if name == "" {
		return false
	}
	for _, b := range name {
		if !(b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '-') {
			return false
		}
	}
	return true
}

func mailHeaderRead(text string, wanted map[string]bool) (map[string][]string, error) {
	headers, _, err := mailHeaderReadBodyOffset(text, wanted)
	return headers, err
}

func mailHeaderReadBodyOffset(text string, wanted map[string]bool) (map[string][]string, int, error) {
	if len(text) > mailHeaderMaxMessage {
		return nil, 0, al.Reject(al.Limit)
	}
	out := make(map[string][]string)
	limit := min(len(text), mailHeaderMaxPrefix)
	cursor, fields, lines := 0, 0, 0
	var style string
	var current string
	var value string
	var bytes int
	var contentTypeSeen bool
	finish := func() {
		if current != "" && wanted[current] {
			out[current] = append(out[current], value)
		}
	}
	consume := func(fragment string) error {
		fragment = strings.Trim(fragment, " \t")
		if fragment == "" {
			return nil
		}
		if bytes > 0 {
			bytes++
			if wanted[current] {
				value += " "
			}
		}
		bytes += len(fragment)
		if bytes > mailHeaderMaxValue {
			return al.Reject(al.Limit)
		}
		if wanted[current] {
			value += fragment
		}
		return nil
	}
	for {
		n := strings.IndexByte(text[cursor:limit], '\n')
		if n < 0 {
			if limit < len(text) {
				return nil, 0, al.Reject(al.Limit)
			}
			return nil, 0, al.Reject(al.Invalid)
		}
		line := text[cursor : cursor+n]
		cursor += n + 1
		ending := "lf"
		if strings.HasSuffix(line, "\r") {
			line = line[:len(line)-1]
			ending = "crlf"
		}
		if style != "" && style != ending {
			return nil, 0, al.Reject(al.Invalid)
		}
		style = ending
		if line == "" {
			finish()
			// Stop at the separator: never parse the body, even if it looks
			// like another field or contains disallowed header characters.
			return out, cursor, nil
		}
		lines++
		if lines > mailHeaderMaxLines || len(line) > mailHeaderMaxLineBytes {
			return nil, 0, al.Reject(al.Limit)
		}
		if !utf8.ValidString(line) || strings.IndexFunc(line, func(ch rune) bool { return ch != '\t' && unicode.IsControl(ch) }) >= 0 {
			return nil, 0, al.Reject(al.Invalid)
		}
		if line[0] == ' ' || line[0] == '\t' {
			if current == "" {
				return nil, 0, al.Reject(al.Invalid)
			}
			if e := consume(line); e != nil {
				return nil, 0, e
			}
			continue
		}
		finish()
		name, body, colon := strings.Cut(line, ":")
		if !colon || !mailHeaderName(name) {
			return nil, 0, al.Reject(al.Invalid)
		}
		fields++
		if fields > mailHeaderMaxFields {
			return nil, 0, al.Reject(al.Limit)
		}
		current = strings.ToLower(name)
		if current == "content-type" {
			if contentTypeSeen {
				return nil, 0, al.Reject(al.Conflict)
			}
			contentTypeSeen = true
		}
		value, bytes = "", 0
		if e := consume(body); e != nil {
			return nil, 0, e
		}
	}
}

func mailHeaderValues(in al.Inputs) (any, error) {
	fields := in["names"].([]any)
	if len(fields) > 5 {
		return nil, al.Reject(al.Limit)
	}
	requested := make([]string, 0, len(fields))
	wanted := make(map[string]bool, len(fields))
	for _, raw := range fields {
		name, ok := raw.(string)
		if !ok || !mailHeaderName(name) {
			return nil, al.Reject(al.Invalid)
		}
		name = strings.ToLower(name)
		if !mailHeaderAllowed(name) || wanted[name] {
			return nil, al.Reject(al.Invalid)
		}
		wanted[name] = true
		requested = append(requested, name)
	}
	values, e := mailHeaderRead(in["message"].(string), wanted)
	if e != nil {
		return nil, e
	}
	out := make([]any, 0)
	for _, name := range requested {
		for _, v := range values[name] {
			out = append(out, al.Inputs{"name": name, "value": v})
		}
	}
	return out, nil
}

func mailDeclaredMediaType(in al.Inputs) (any, error) {
	headers, e := mailHeaderRead(in["message"].(string), map[string]bool{"content-type": true})
	if e != nil {
		return nil, e
	}
	values := headers["content-type"]
	if len(values) == 0 {
		return al.Inputs{"media_type": nil}, nil
	}
	media, _, e := mime.ParseMediaType(values[0])
	major, minor, slash := strings.Cut(media, "/")
	if e != nil || !slash || major == "" || minor == "" || strings.ContainsRune(minor, '/') {
		return nil, al.Reject(al.Invalid)
	}
	return al.Inputs{"media_type": media}, nil
}
