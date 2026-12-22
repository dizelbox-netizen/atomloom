package std

import (
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	vcardMaxInput  = 256 << 10
	vcardMaxLine   = 8 << 10
	vcardMaxCards  = 512
	vcardMaxDetail = 32
	vcardMaxOutput = 1 << 20
)

func registerVCard(r *al.Registry) error {
	if e := add(r, "contact.decode_vcard", al.Ports{"text": al.String}, al.Records, decodeVCard); e != nil {
		return e
	}
	return add(r, "contact.encode_vcard", al.Ports{"contacts": al.Records}, al.String, encodeVCard)
}

type localVCard struct {
	uid, fn          string
	version, hasName bool
	name             any
	emails, phones   []any
}

type vcardDecoder struct {
	card  *localVCard
	seen  map[string]bool
	out   []any
	bytes int
}

func decodeVCard(in al.Inputs) (any, error) {
	source := in["text"].(string)
	if len(source) > vcardMaxInput {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(source) || strings.HasSuffix(source, "\r") {
		return bad()
	}
	if source == "" {
		return []any{}, nil
	}
	source = strings.TrimSuffix(source, "\n")
	d := vcardDecoder{seen: map[string]bool{}, out: []any{}, bytes: 2}
	var logical strings.Builder
	for physical := range strings.SplitSeq(source, "\n") {
		physical = strings.TrimSuffix(physical, "\r")
		if physical == "" || strings.ContainsRune(physical, '\r') {
			return bad()
		}
		if physical[0] == ' ' || physical[0] == '\t' {
			if logical.Len() == 0 || len(physical) == 1 {
				return bad()
			}
			physical = physical[1:]
		} else if logical.Len() != 0 {
			if e := d.consume(logical.String()); e != nil {
				return nil, e
			}
			logical.Reset()
		}
		if len(physical) > vcardMaxLine-logical.Len() {
			return nil, al.Reject(al.Limit)
		}
		logical.WriteString(physical)
	}
	if e := d.consume(logical.String()); e != nil {
		return nil, e
	}
	if d.card != nil {
		return bad()
	}
	return d.out, nil
}

func (d *vcardDecoder) consume(line string) error {
	if d.card == nil {
		if line != "BEGIN:VCARD" {
			return al.Reject(al.Invalid)
		}
		if len(d.out) >= vcardMaxCards {
			return al.Reject(al.Limit)
		}
		d.card = &localVCard{emails: []any{}, phones: []any{}}
		return nil
	}
	c := d.card
	if !c.version {
		if line != "VERSION:4.0" {
			return al.Reject(al.Invalid)
		}
		c.version = true
		return nil
	}
	if line == "END:VCARD" {
		if c.uid == "" || c.fn == "" {
			return al.Reject(al.Invalid)
		}
		if d.seen[c.uid] {
			return al.Reject(al.Conflict)
		}
		row := al.Inputs{"uid": c.uid, "formatted_name": c.fn, "name": c.name, "emails": c.emails, "phones": c.phones}
		wire, e := json.Marshal(row)
		if e != nil {
			return al.Reject(al.Invalid)
		}
		d.bytes += len(wire)
		if len(d.out) > 0 {
			d.bytes++
		}
		if d.bytes > vcardMaxOutput {
			return al.Reject(al.Limit)
		}
		d.out = append(d.out, row)
		d.seen[c.uid] = true
		d.card = nil
		return nil
	}
	name, value, ok := strings.Cut(line, ":")
	if !ok {
		return al.Reject(al.Invalid)
	}
	switch name {
	case "FN":
		if c.fn != "" {
			return al.Reject(al.Invalid)
		}
		s, e := icsLiteral(value)
		if e != nil || strings.TrimSpace(s) == "" {
			return al.Reject(al.Invalid)
		}
		c.fn = s
	case "UID", "UID;VALUE=text":
		if c.uid != "" {
			return al.Reject(al.Invalid)
		}
		if name == "UID" {
			if !vcardUUID(value) {
				return al.Reject(al.Invalid)
			}
		} else {
			var e error
			value, e = icsLiteral(value)
			if e != nil {
				return e
			}
			if strings.TrimSpace(value) == "" || strings.IndexFunc(value, unicode.IsControl) >= 0 {
				return al.Reject(al.Invalid)
			}
		}
		if len(value) > 256 {
			return al.Reject(al.Limit)
		}
		c.uid = value
	case "N":
		if c.hasName {
			return al.Reject(al.Invalid)
		}
		parts, e := vcardName(value)
		if e != nil {
			return e
		}
		c.name = parts
		c.hasName = true
	default:
		property, _, _ := strings.Cut(name, ";")
		if property != "EMAIL" && property != "TEL" {
			return al.Reject(al.Invalid)
		}
		if property == "EMAIL" {
			if len(c.emails) >= vcardMaxDetail {
				return al.Reject(al.Limit)
			}
		} else if len(c.phones) >= vcardMaxDetail {
			return al.Reject(al.Limit)
		}
		detail, e := vcardDetail(property, name, value)
		if e != nil {
			return e
		}
		if property == "EMAIL" {
			c.emails = append(c.emails, detail)
		} else {
			c.phones = append(c.phones, detail)
		}
	}
	return nil
}

func vcardUUID(value string) bool {
	s, ok := strings.CutPrefix(value, "urn:uuid:")
	if !ok || len(s) != 36 {
		return false
	}
	for j := 0; j < len(s); j++ {
		ch := s[j]
		if j == 8 || j == 13 || j == 18 || j == 23 {
			if ch != '-' {
				return false
			}
			continue
		}
		if !(ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'f') {
			return false
		}
	}
	return true
}

func vcardName(value string) (al.Inputs, error) {
	keys := [5]string{"family", "given", "additional", "prefix", "suffix"}
	out := make(al.Inputs, len(keys))
	offset, component := 0, 0
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '\\':
			i++
		case ';':
			if component == 4 {
				return nil, al.Reject(al.Invalid)
			}
			text, e := icsLiteral(value[offset:i])
			if e != nil {
				return nil, e
			}
			out[keys[component]] = text
			offset, component = i+1, component+1
		}
	}
	if component != 4 {
		return nil, al.Reject(al.Invalid)
	}
	text, e := icsLiteral(value[offset:])
	if e != nil {
		return nil, e
	}
	out[keys[component]] = text
	return out, nil
}

func vcardDetail(prop, header, value string) (al.Inputs, error) {
	types := make([]any, 0)
	seenParams := map[string]bool{}
	kind := "text"
	_, rest, _ := strings.Cut(header, ";")
	if strings.Contains(header, ";") && rest == "" {
		return nil, al.Reject(al.Invalid)
	}
	if rest != "" {
		for raw := range strings.SplitSeq(rest, ";") {
			name, param, ok := strings.Cut(raw, "=")
			if !ok || param == "" || seenParams[name] {
				return nil, al.Reject(al.Invalid)
			}
			seenParams[name] = true
			switch name {
			case "TYPE":
				selected := map[string]bool{}
				for label := range strings.SplitSeq(param, ",") {
					ok := label == "home" || label == "work" || prop == "TEL" && (label == "cell" || label == "voice" || label == "fax")
					if !ok || selected[label] {
						return nil, al.Reject(al.Invalid)
					}
					selected[label] = true
					types = append(types, label)
				}
			case "VALUE":
				if prop != "TEL" || param != "text" && param != "uri" {
					return nil, al.Reject(al.Invalid)
				}
				if param == "uri" {
					kind = "tel_uri"
				}
			default:
				return nil, al.Reject(al.Invalid)
			}
		}
	}
	if kind == "tel_uri" {
		if !vcardTelURI(value) {
			return nil, al.Reject(al.Invalid)
		}
	} else {
		var e error
		value, e = icsLiteral(value)
		if e != nil {
			return nil, e
		}
		if strings.TrimSpace(value) == "" || strings.IndexFunc(value, unicode.IsControl) >= 0 {
			return nil, al.Reject(al.Invalid)
		}
		if prop == "EMAIL" {
			a, b, ok := strings.Cut(value, "@")
			if !ok || a == "" || b == "" || strings.Contains(b, "@") || strings.IndexFunc(value, unicode.IsSpace) >= 0 {
				return nil, al.Reject(al.Invalid)
			}
		}
	}
	out := al.Inputs{"value": value, "types": types}
	if prop == "TEL" {
		out["kind"] = kind
	}
	return out, nil
}

func vcardTelURI(value string) bool {
	s, ok := strings.CutPrefix(value, "tel:")
	if !ok || len(s) == 0 {
		return false
	}
	digit := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= '0' && c <= '9' {
			digit = true
			continue
		}
		if c == '-' || c == '.' || c == '(' || c == ')' || i == 0 && c == '+' {
			continue
		}
		return false
	}
	return digit
}
