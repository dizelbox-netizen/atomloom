package serviceartifact

import (
	"encoding/base64"
	al "github.com/dizelbox-netizen/atomloom"
	"strconv"
	"strings"
	"unicode/utf8"
)

// DecodeTransport accepts only canonical standard padded Base64. Keeping
// original UTF-8 bytes outside the enclosing JSON string prevents a permissive
// envelope decoder from rewriting malformed Unicode escape sequences.
func DecodeTransport(s string, limit int) (string, error) {
	if len(s) > base64.StdEncoding.EncodedLen(limit) {
		return "", al.Reject(al.Limit)
	}
	if len(s)%4 != 0 || strings.ContainsAny(s, "\r\n") {
		return "", al.Reject(al.Invalid)
	}
	padding := 0
	if strings.HasSuffix(s, "==") {
		padding = 2
	} else if strings.HasSuffix(s, "=") {
		padding = 1
	}
	if base64.StdEncoding.DecodedLen(len(s))-padding > limit {
		return "", al.Reject(al.Limit)
	}
	b, e := base64.StdEncoding.Strict().DecodeString(s)
	if e != nil || base64.StdEncoding.EncodeToString(b) != s || !utf8.Valid(b) {
		return "", al.Reject(al.Invalid)
	}
	if len(b) > limit {
		return "", al.Reject(al.Limit)
	}
	return string(b), nil
}

// scalarStrings checks actual JSON string escape boundaries before the stock
// decoder can replace lone UTF-16 surrogate escapes. In the text DSL only
// unquoted # comments are skipped, matching textdsl.parser.skip; quoted #,
// escaped backslashes, valid surrogate pairs and literal U+FFFD are preserved.
// The actual JSON/DSL parser is still responsible for all syntax and types.
func scalarStrings(s string, dsl bool) bool {
	if !utf8.ValidString(s) {
		return false
	}
	quoted := false
	hex4 := func(i int) (uint64, bool) {
		if i+4 > len(s) {
			return 0, false
		}
		for _, c := range []byte(s[i : i+4]) {
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
				return 0, false
			}
		}
		n, e := strconv.ParseUint(s[i:i+4], 16, 16)
		return n, e == nil
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !quoted {
			if dsl && c == '#' {
				for i+1 < len(s) && s[i+1] != '\n' {
					i++
				}
				continue
			}
			if c == '"' {
				quoted = true
			}
			continue
		}
		if c == '"' {
			quoted = false
			continue
		}
		if c != '\\' {
			continue
		}
		i++
		if i >= len(s) {
			return false
		}
		if s[i] != 'u' {
			continue
		}
		x, ok := hex4(i + 1)
		if !ok {
			return false
		}
		i += 4
		if x >= 0xdc00 && x <= 0xdfff {
			return false
		}
		if x >= 0xd800 && x <= 0xdbff {
			if i+6 >= len(s) || s[i+1] != '\\' || s[i+2] != 'u' {
				return false
			}
			y, ok := hex4(i + 3)
			if !ok || y < 0xdc00 || y > 0xdfff {
				return false
			}
			i += 6
		}
	}
	return !quoted
}
