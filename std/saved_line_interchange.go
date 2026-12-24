package std

import (
	"context"
	"encoding/json"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const savedLineInterchangeCap = 256 << 10

func registerSavedLineInterchange(r *al.Registry) error {
	for _, p := range []struct {
		name    string
		parse   bool
		profile int
	}{
		{"file.decode_rfc7464_json_sequence", true, 0}, {"file.encode_rfc7464_json_sequence", false, 0},
		{"file.decode_sha256sum_manifest", true, 1}, {"file.encode_sha256sum_manifest", false, 1},
		{"file.decode_java_properties_literal", true, 2}, {"file.encode_java_properties_literal", false, 2},
	} {
		ports, out := al.Ports{"records": al.Records}, al.String
		if p.parse {
			ports, out = al.Ports{"text": al.String}, al.Records
		}
		profile, parse := p.profile, p.parse
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: p.name, Version: "1.0.0", Inputs: ports, Output: out, Effect: al.Pure}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			return savedLineInterchange(ctx, in, profile, parse)
		}}); e != nil {
			return e
		}
	}
	return nil
}
func savedLineInterchangeClean(s string) bool {
	if !utf8.ValidString(s) || strings.ContainsRune(s, '\uFFFD') {
		return false
	}
	for _, r := range s {
		if r < 32 || r == 127 {
			return false
		}
	}
	return true
}

// RFC7464 accepts raw JSON text; no object decoding, numeric coercion or duplicate collapse.
func savedLineJSON(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, '\uFFFD') && !strings.ContainsRune(s, 30) && json.Valid([]byte(s))
}
func savedLineDigest(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range []byte(s) {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
func savedLinePropertyKey(s string) bool {
	if s == "" || len(s) > 1024 {
		return false
	}
	for _, c := range []byte(s) {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '.' || c == '-') {
			return false
		}
	}
	return true
}
func savedLinePropertyValue(s string) bool {
	return savedLineInterchangeClean(s) && !strings.HasPrefix(s, " ") && !strings.ContainsRune(s, '\\')
}
func savedLineFilename(s string) bool {
	return s != "" && len(s) <= 4096 && savedLineInterchangeClean(s) && !strings.ContainsRune(s, '\\')
}
func savedLineInterchange(ctx context.Context, in al.Inputs, profile int, parse bool) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, bad
	}
	seen := map[string]bool{}
	var result any
	if parse {
		s, ok := in["text"].(string)
		if !ok || !utf8.ValidString(s) {
			return nil, bad
		}
		if len(s) > savedLineInterchangeCap {
			return nil, al.Reject(al.Limit)
		}
		rows := []any{}
		for s != "" {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if len(rows) >= 4096 {
				return nil, al.Reject(al.Limit)
			}
			var line string
			if profile == 0 {
				if s[0] != 30 {
					return nil, bad
				}
				s = s[1:]
				i := strings.IndexByte(s, 30)
				if i < 0 {
					i = len(s)
				}
				line, s = s[:i], s[i:]
				if !strings.HasSuffix(line, "\n") {
					return nil, bad
				}
				line = line[:len(line)-1]
				if !savedLineJSON(line) {
					return nil, bad
				}
				rows = append(rows, al.Inputs{"json": line})
				continue
			}
			i := strings.IndexByte(s, '\n')
			if i < 0 {
				return nil, bad
			}
			line, s = s[:i], s[i+1:]
			if profile == 1 {
				if len(line) < 67 || line[64] != ' ' || line[65] != ' ' && line[65] != '*' || !savedLineDigest(line[:64]) || !savedLineFilename(line[66:]) {
					return nil, bad
				}
				rows = append(rows, al.Inputs{"sha256": line[:64], "binary": line[65] == '*', "filename": line[66:]})
			} else {
				k, v, ok := strings.Cut(line, "=")
				if !ok || !savedLinePropertyKey(k) || !savedLinePropertyValue(v) || seen[k] {
					return nil, bad
				}
				seen[k] = true
				rows = append(rows, al.Inputs{"key": k, "value": v})
			}
		}
		result = rows
	} else {
		rows, ok := in["records"].([]any)
		if !ok {
			return nil, bad
		}
		if len(rows) > 4096 {
			return nil, al.Reject(al.Limit)
		}
		var b strings.Builder
		for _, raw := range rows {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			row, ok := raw.(al.Inputs)
			if !ok {
				return nil, bad
			}
			switch profile {
			case 0:
				v, ok := row["json"].(string)
				if !ok || len(row) != 1 {
					return nil, bad
				}
				if len(v) > savedLineInterchangeCap {
					return nil, al.Reject(al.Limit)
				}
				if !savedLineJSON(v) {
					return nil, bad
				}
				if b.Len()+len(v)+2 > savedLineInterchangeCap {
					return nil, al.Reject(al.Limit)
				}
				b.WriteByte(30)
				b.WriteString(v)
				b.WriteByte('\n')
			case 1:
				d, dok := row["sha256"].(string)
				f, fok := row["filename"].(string)
				binary, bok := row["binary"].(bool)
				if len(row) != 3 || !dok || !fok || !bok || !savedLineDigest(d) || !savedLineFilename(f) {
					return nil, bad
				}
				if b.Len()+67+len(f) > savedLineInterchangeCap {
					return nil, al.Reject(al.Limit)
				}
				b.WriteString(d)
				b.WriteByte(' ')
				if binary {
					b.WriteByte('*')
				} else {
					b.WriteByte(' ')
				}
				b.WriteString(f)
				b.WriteByte('\n')
			default:
				k, kok := row["key"].(string)
				v, vok := row["value"].(string)
				if len(row) != 2 || !kok || !vok || !savedLinePropertyKey(k) || seen[k] {
					return nil, bad
				}
				if len(v) > savedLineInterchangeCap || b.Len()+len(k)+len(v)+2 > savedLineInterchangeCap {
					return nil, al.Reject(al.Limit)
				}
				if !savedLinePropertyValue(v) {
					return nil, bad
				}
				seen[k] = true
				b.WriteString(k)
				b.WriteByte('=')
				b.WriteString(v)
				b.WriteByte('\n')
			}
		}
		result = b.String()
	}
	encoded, e := json.Marshal(result)
	if e != nil {
		return nil, bad
	}
	if len(encoded) > 1<<20 {
		return nil, al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return result, nil
}
