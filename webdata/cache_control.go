package webdata

import (
	"context"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	maxCacheControlLines = 16
	maxCacheControlBytes = 8192
	maxCacheDirectives   = 64
)

func registerCacheControl(r *al.Registry) error {
	return r.Register(al.Func{Descriptor: al.Spec{
		Name: "http.decode_cache_control", Version: "1.0.0",
		Inputs: al.Ports{"lines": al.Array}, Output: al.Records, Effect: al.Pure,
	}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
		return decodeCacheControl(ctx, in["lines"].([]any))
	}})
}

// A tchar is an ASCII HTTP token character (RFC 9110 §5.6.2).
func cacheTokenByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' ||
		strings.IndexByte("!#$%&'*+-.^_`|~", b) >= 0
}

func scanCacheToken(line string, i int) int {
	for i < len(line) && cacheTokenByte(line[i]) {
		i++
	}
	return i
}

func skipCacheOWS(line string, i int) int {
	for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	return i
}

func scanCacheQuoted(line string, i int) (string, int, bool) {
	var b strings.Builder
	for i++; i < len(line); i++ {
		c := line[i]
		if c == '"' {
			return b.String(), i + 1, true
		}
		if c == '\\' {
			i++
			if i >= len(line) {
				break
			}
			c = line[i]
		}
		// Conservative saved ASCII profile: SP/VCHAR only, including
		// after quoted-pair; no HTAB inside a quoted value.
		if c < ' ' || c > '~' {
			break
		}
		b.WriteByte(c)
	}
	return "", 0, false
}

func decodeCacheControl(ctx context.Context, lines []any) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(lines) > maxCacheControlLines {
		return nil, al.Reject(al.Limit)
	}
	total := 0
	for _, v := range lines {
		line, ok := v.(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(line) > maxCacheControlBytes-total {
			return nil, al.Reject(al.Limit)
		}
		total += len(line)
	}
	rows := make([]any, 0)
	for _, v := range lines {
		line := v.(string)
		i := skipCacheOWS(line, 0)
		for {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			start := i
			i = scanCacheToken(line, i)
			if start == i {
				return nil, al.Reject(al.Invalid)
			}
			name := strings.ToLower(line[start:i])
			kind := "bare"
			var value any
			if i < len(line) && line[i] == '=' {
				i++
				if i < len(line) && line[i] == '"' {
					text, next, ok := scanCacheQuoted(line, i)
					if !ok {
						return nil, al.Reject(al.Invalid)
					}
					value, i, kind = text, next, "quoted"
				} else {
					start = i
					i = scanCacheToken(line, i)
					if i == start {
						return nil, al.Reject(al.Invalid)
					}
					value, kind = line[start:i], "token"
				}
			}
			i = skipCacheOWS(line, i)
			if i < len(line) && line[i] != ',' {
				return nil, al.Reject(al.Invalid)
			}
			if len(rows) == maxCacheDirectives {
				return nil, al.Reject(al.Limit)
			}
			rows = append(rows, al.Inputs{"name": name, "kind": kind, "value": value})
			if i == len(line) {
				break
			}
			i = skipCacheOWS(line, i+1)
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return rows, nil
}
