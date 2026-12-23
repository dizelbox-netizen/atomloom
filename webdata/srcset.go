package webdata

import (
	"context"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	srcsetBytes      = 16 << 10
	srcsetURLBytes   = 2048
	srcsetCandidates = 64
)

func registerSrcset(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "html.parse_srcset", Version: "1.0.0",
			Inputs: al.Ports{"srcset": al.String}, Output: al.Records, Effect: al.Pure},
		Apply: parseSrcset,
	})
}

func srcsetSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n' || b == '\f'
}

func srcsetTrim(s string) string {
	return strings.Trim(s, " \t\r\n\f")
}

func srcsetDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// srcsetDensityKey compares decimal values exactly without floating point.
func srcsetDensityKey(raw string) (string, bool) {
	head, tail, hasDot := strings.Cut(raw, ".")
	if !srcsetDigits(head) || len(head) > 6 || (hasDot && (!srcsetDigits(tail) || len(tail) > 6)) {
		return "", false
	}
	head = strings.TrimLeft(head, "0")
	if head == "" {
		head = "0"
	}
	tail = strings.TrimRight(tail, "0")
	if tail == "" {
		return head, head != "0"
	}
	return head + "." + tail, true
}

func parseSrcset(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	s, ok := in["srcset"].(string)
	if !ok || len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > srcsetBytes {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(s) {
		return nil, al.Reject(al.Invalid)
	}
	s = srcsetTrim(s)
	rows := make([]any, 0)
	seen := make(map[string]bool)
	var mode byte
	for len(s) != 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(rows) == srcsetCandidates {
			return nil, al.Reject(al.Limit)
		}
		i := 0
		for i < len(s) && !srcsetSpace(s[i]) {
			i++
		}
		token, rest := s[:i], s[i:]
		var descriptor string
		var separated bool
		if strings.HasSuffix(token, ",") {
			// A bare URL separator must be followed by HTML whitespace.
			if rest == "" {
				return nil, al.Reject(al.Invalid)
			}
			token = token[:len(token)-1]
			separated = true
		} else {
			descriptor, separated, rest = cutSrcsetDescriptor(rest)
		}
		if len(token) > srcsetURLBytes {
			return nil, al.Reject(al.Limit)
		}
		if token == "" || strings.ContainsAny(token, ",<>\"'") ||
			(len(token) >= 5 && strings.EqualFold(token[:5], "data:")) ||
			strings.IndexFunc(token, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
			return nil, al.Reject(al.Invalid)
		}
		row := al.Inputs{"url": token, "width": nil, "density": nil}
		kind, key := byte('x'), "1"
		if descriptor == "" {
			row["density"] = key
		} else {
			kind = descriptor[len(descriptor)-1]
			raw := descriptor[:len(descriptor)-1]
			switch kind {
			case 'w':
				if len(raw) > 19 || !srcsetDigits(raw) {
					return nil, al.Reject(al.Invalid)
				}
				width, err := strconv.ParseInt(raw, 10, 64)
				if err != nil || width <= 0 {
					return nil, al.Reject(al.Invalid)
				}
				key = strconv.FormatInt(width, 10)
				row["width"] = width
			case 'x':
				key, ok = srcsetDensityKey(raw)
				if !ok {
					return nil, al.Reject(al.Invalid)
				}
				row["density"] = raw
			default:
				return nil, al.Reject(al.Invalid)
			}
		}
		if (mode != 0 && mode != kind) || seen[key] {
			return nil, al.Reject(al.Invalid)
		}
		mode, seen[key] = kind, true
		rows = append(rows, row)
		s = srcsetTrim(rest)
		if separated && s == "" {
			return nil, al.Reject(al.Invalid)
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return rows, nil
}

func cutSrcsetDescriptor(s string) (descriptor string, separated bool, rest string) {
	head, rest, separated := strings.Cut(s, ",")
	return srcsetTrim(head), separated, rest
}
