package std

import (
	"regexp"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

const maxNormalizeText = 256 << 10
const maxNormalizePositions = 4096

func registerTextNormalize(r *al.Registry) error {
	if e := add(r, "text.lower", al.Ports{"text": al.String}, al.String, normalizeLower); e != nil {
		return e
	}
	if e := add(r, "text.split_exact", al.Ports{"text": al.String, "separator": al.String}, al.Array, normalizeSplit); e != nil {
		return e
	}
	return add(r, "text.regex_replace_literal", al.Ports{"text": al.String, "pattern": al.String, "replacement": al.String}, al.String, normalizeRegexLiteral)
}

func normalizeLower(in al.Inputs) (any, error) {
	s := in["text"].(string)
	if len(s) > maxNormalizeText {
		return nil, al.Reject(al.Limit)
	}
	out := strings.ToLower(s)
	if len(out) > maxNormalizeText {
		return nil, al.Reject(al.Limit)
	}
	return out, nil
}

func normalizeSplit(in al.Inputs) (any, error) {
	s, sep := in["text"].(string), in["separator"].(string)
	if len(s) > maxNormalizeText || len(sep) > 1024 {
		return nil, al.Reject(al.Limit)
	}
	if sep == "" {
		return nil, al.Reject(al.Invalid)
	}
	if strings.Count(s, sep) >= maxNormalizePositions {
		return nil, al.Reject(al.Limit)
	}
	parts := strings.Split(s, sep)
	out := make([]any, len(parts))
	for i, p := range parts {
		out[i] = p
	}
	return out, nil
}

func normalizeRegexLiteral(in al.Inputs) (any, error) {
	s, pattern, to := in["text"].(string), in["pattern"].(string), in["replacement"].(string)
	if len(s) > maxNormalizeText || len(to) > maxNormalizeText || len(pattern) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	if pattern == "" {
		return nil, al.Reject(al.Invalid)
	}
	re, e := regexp.Compile(pattern)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	matches := re.FindAllStringIndex(s, maxNormalizePositions+1)
	if len(matches) > maxNormalizePositions {
		return nil, al.Reject(al.Limit)
	}
	size := len(s)
	for _, match := range matches {
		size += len(to) - (match[1] - match[0])
	}
	if size > maxNormalizeText {
		return nil, al.Reject(al.Limit)
	}
	var out strings.Builder
	out.Grow(size)
	prev := 0
	for _, m := range matches {
		out.WriteString(s[prev:m[0]])
		out.WriteString(to)
		prev = m[1]
	}
	out.WriteString(s[prev:])
	return out.String(), nil
}
