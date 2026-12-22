package std

import (
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	iniBytes           = 128 << 10
	iniSections        = 64
	iniEntries         = 1024
	iniIdentifierBytes = 64
	iniValueBytes      = 4096
	iniLineBytes       = iniValueBytes + 256
)

func registerINI(r *al.Registry) error {
	if err := add(r, "ini.decode_literal", al.Ports{"text": al.String}, al.Records, decodeLiteralINI); err != nil {
		return err
	}
	return add(r, "ini.encode_literal", al.Ports{"entries": al.Records}, al.String, encodeLiteralINI)
}

func iniIdentifier(s string) bool {
	if len(s) == 0 || len(s) > iniIdentifierBytes {
		return false
	}
	for i, c := range []byte(s) {
		letter := c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c == '_'
		if !letter && !(i > 0 && (c >= '0' && c <= '9' || c == '-' || c == '.')) {
			return false
		}
	}
	return true
}

func iniText(s string, tabs bool) bool {
	if !utf8.ValidString(s) {
		return false
	}
	for _, c := range s {
		if (unicode.IsControl(c) && !(tabs && c == '\t')) || c == 0x2028 || c == 0x2029 || c == 0xfeff {
			return false
		}
	}
	return true
}

func iniValue(s string) bool {
	// Do not reinterpret logical text as INI interpolation/quoting.
	return s == strings.TrimSpace(s) && iniText(s, true)
}

type iniRoster struct {
	section  string
	sections map[string]bool
	keys     map[string]bool
}

func (r *iniRoster) open(section string) error {
	if !iniIdentifier(section) || strings.EqualFold(section, "DEFAULT") ||
		r.section != "" && len(r.keys) == 0 {
		return al.Reject(al.Invalid)
	}
	if r.sections[section] {
		return al.Reject(al.Conflict)
	}
	if len(r.sections) >= iniSections {
		return al.Reject(al.Limit)
	}
	r.sections[section] = true
	r.section = section
	r.keys = make(map[string]bool)
	return nil
}
func (r *iniRoster) key(k string) error {
	if r.section == "" || !iniIdentifier(k) {
		return al.Reject(al.Invalid)
	}
	if r.keys[k] {
		return al.Reject(al.Conflict)
	}
	r.keys[k] = true
	return nil
}

func decodeLiteralINI(in al.Inputs) (any, error) {
	raw := in["text"].(string)
	if len(raw) > iniBytes {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(raw) {
		return nil, al.Reject(al.Invalid)
	}
	rows := []any{}
	r := iniRoster{sections: make(map[string]bool)}
	for len(raw) > 0 {
		line, rest, lf := strings.Cut(raw, "\n")
		raw = rest
		if lf {
			line = strings.TrimSuffix(line, "\r")
		}
		if len(line) > iniLineBytes {
			return nil, al.Reject(al.Limit)
		}
		if !iniText(line, true) {
			return nil, al.Reject(al.Invalid)
		}
		trim := strings.Trim(line, " \t")
		if trim == "" || strings.HasPrefix(trim, "#") || strings.HasPrefix(trim, ";") {
			continue
		}
		if line[0] == ' ' || line[0] == '\t' {
			return nil, al.Reject(al.Invalid)
		}
		if trim[0] == '[' {
			if len(trim) < 3 || trim[len(trim)-1] != ']' {
				return nil, al.Reject(al.Invalid)
			}
			if err := r.open(trim[1 : len(trim)-1]); err != nil {
				return nil, err
			}
			continue
		}
		key, value, found := strings.Cut(trim, "=")
		if !found {
			return nil, al.Reject(al.Invalid)
		}
		key = strings.TrimRight(key, " \t")
		value = strings.Trim(value, " \t")
		if len(value) > iniValueBytes || len(rows) >= iniEntries {
			return nil, al.Reject(al.Limit)
		}
		if !iniValue(value) {
			return nil, al.Reject(al.Invalid)
		}
		if err := r.key(key); err != nil {
			return nil, err
		}
		rows = append(rows, al.Inputs{"section": r.section, "key": key, "value": value})
	}
	if r.section != "" && len(r.keys) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	return rows, nil
}

func encodeLiteralINI(in al.Inputs) (any, error) {
	rows := in["entries"].([]any)
	if len(rows) > iniEntries {
		return nil, al.Reject(al.Limit)
	}
	r := iniRoster{sections: make(map[string]bool)}
	var out strings.Builder
	for _, item := range rows {
		row, ok := item.(al.Inputs)
		if !ok || len(row) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		section, s := row["section"].(string)
		key, k := row["key"].(string)
		value, v := row["value"].(string)
		if !s || !k || !v {
			return nil, al.Reject(al.Invalid)
		}
		if len(value) > iniValueBytes {
			return nil, al.Reject(al.Limit)
		}
		if !iniValue(value) {
			return nil, al.Reject(al.Invalid)
		}
		extra := 0
		if section != r.section {
			if err := r.open(section); err != nil {
				return nil, err
			}
			extra = len(section) + 3
		}
		if err := r.key(key); err != nil {
			return nil, err
		}
		if out.Len()+extra+len(key)+1+len(value)+1 > iniBytes {
			return nil, al.Reject(al.Limit)
		}
		if extra != 0 {
			out.WriteByte('[')
			out.WriteString(section)
			out.WriteString("]\n")
		}
		out.WriteString(key)
		out.WriteByte('=')
		out.WriteString(value)
		out.WriteByte('\n')
	}
	return out.String(), nil
}
