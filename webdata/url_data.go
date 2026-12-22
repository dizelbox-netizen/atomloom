package webdata

import (
	"context"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const urlDataMaxURL = 8 << 10
const urlDataMaxQuery = 64 << 10
const urlDataMaxField = 4 << 10
const urlDataMaxPairs = 1024

func registerURLData(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		in    al.Ports
		out   al.Kind
		apply func(al.Inputs) (any, error)
	}{
		{"url.encode_path_segment", al.Ports{"segment": al.String}, al.String, urlEncodePathSegment},
		{"url.parse_http", al.Ports{"url": al.String}, al.Object, urlDataParseHTTP},
		{"url.resolve_http", al.Ports{"base": al.String, "reference": al.String}, al.String, urlDataResolveHTTP},
		{"url.query_pairs", al.Ports{"query": al.String}, al.Records, urlDataQueryPairs},
		{"url.encode_query_pairs", al.Ports{"pairs": al.Records}, al.String, urlDataEncodePairs},
	} {
		e := r.Register(al.Func{Descriptor: al.Spec{Name: op.name, Version: "1.0.0", Inputs: op.in, Output: op.out, Effect: al.Pure}, Apply: func(_ context.Context, i al.Inputs) (any, error) { return op.apply(i) }})
		if e != nil {
			return e
		}
	}
	return nil
}

func urlDataURL(raw string) (*url.URL, error) {
	if len(raw) > urlDataMaxURL {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(raw) || strings.ContainsRune(raw, '\\') || strings.IndexFunc(raw, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) >= 0 {
		return nil, al.Reject(al.Invalid)
	}
	u, e := url.Parse(raw)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	query, e := url.QueryUnescape(u.RawQuery)
	if e != nil || !utf8.ValidString(query) || !utf8.ValidString(u.Path) || !utf8.ValidString(u.Fragment) {
		return nil, al.Reject(al.Invalid)
	}
	return u, nil
}

func urlDataHTTP(u *url.URL) error {
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.Opaque != "" || strings.HasSuffix(u.Host, ":") {
		return al.Reject(al.Invalid)
	}
	h := u.Hostname()
	if strings.HasPrefix(u.Host, "[") {
		addr, e := netip.ParseAddr(h)
		if e != nil || !addr.Is6() || addr.Zone() != "" {
			return al.Reject(al.Invalid)
		}
	} else {
		host := strings.TrimSuffix(h, ".")
		if len(host) == 0 || len(host) > 253 {
			return al.Reject(al.Invalid)
		}
		for label := range strings.SplitSeq(host, ".") {
			if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
				return al.Reject(al.Invalid)
			}
			for _, c := range label {
				if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '-' {
					return al.Reject(al.Invalid)
				}
			}
		}
	}
	if port := u.Port(); port != "" {
		n, e := strconv.ParseUint(port, 10, 16)
		if e != nil || n == 0 {
			return al.Reject(al.Invalid)
		}
	}
	return nil
}

func urlDataParseHTTP(in al.Inputs) (any, error) {
	u, e := urlDataURL(in["url"].(string))
	if e != nil {
		return nil, e
	}
	if e = urlDataHTTP(u); e != nil {
		return nil, e
	}
	return al.Inputs{"scheme": u.Scheme, "host": u.Hostname(), "port": u.Port(), "path": u.EscapedPath(), "query": u.RawQuery, "fragment": u.EscapedFragment()}, nil
}

func urlDataResolveHTTP(in al.Inputs) (any, error) {
	b, e := urlDataURL(in["base"].(string))
	if e != nil {
		return nil, e
	}
	if e = urlDataHTTP(b); e != nil {
		return nil, e
	}
	ref, e := urlDataURL(in["reference"].(string))
	if e != nil {
		return nil, e
	}
	u := b.ResolveReference(ref)
	if e = urlDataHTTP(u); e != nil {
		return nil, e
	}
	out := u.String()
	if len(out) > urlDataMaxURL {
		return nil, al.Reject(al.Limit)
	}
	return out, nil
}

func urlDataQueryPairs(in al.Inputs) (any, error) {
	raw := in["query"].(string)
	if len(raw) > urlDataMaxQuery {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	if raw == "" {
		return out, nil
	}
	for item := range strings.SplitSeq(raw, "&") {
		if len(out) >= urlDataMaxPairs {
			return nil, al.Reject(al.Limit)
		}
		if item == "" || strings.ContainsRune(item, ';') {
			return nil, al.Reject(al.Invalid)
		}
		rawKey, rawValue, _ := strings.Cut(item, "=")
		k, e := url.QueryUnescape(rawKey)
		if e != nil || !utf8.ValidString(k) {
			return nil, al.Reject(al.Invalid)
		}
		v, e := url.QueryUnescape(rawValue)
		if e != nil || !utf8.ValidString(v) {
			return nil, al.Reject(al.Invalid)
		}
		if len(k) > urlDataMaxField || len(v) > urlDataMaxField {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, al.Inputs{"key": k, "value": v})
	}
	return out, nil
}

func urlDataEncodePairs(in al.Inputs) (any, error) {
	rows := in["pairs"].([]any)
	if len(rows) > urlDataMaxPairs {
		return nil, al.Reject(al.Limit)
	}
	var b strings.Builder
	for i, row := range rows {
		pair := row.(al.Inputs)
		k, kOK := pair["key"].(string)
		v, vOK := pair["value"].(string)
		if len(pair) != 2 || !kOK || !vOK || !utf8.ValidString(k) || !utf8.ValidString(v) {
			return nil, al.Reject(al.Invalid)
		}
		if len(k) > urlDataMaxField || len(v) > urlDataMaxField {
			return nil, al.Reject(al.Limit)
		}
		key, value := url.QueryEscape(k), url.QueryEscape(v)
		n := b.Len() + len(key) + len(value) + 1
		if i != 0 {
			n++
		}
		if n > urlDataMaxQuery {
			return nil, al.Reject(al.Limit)
		}
		if i != 0 {
			b.WriteByte('&')
		}
		b.WriteString(key)
		b.WriteByte('=')
		b.WriteString(value)
	}
	return b.String(), nil
}

// Encode exactly one opaque path component. Callers choose the origin and
// routing separately. Never interpret a previously escaped value as a path.
func urlEncodePathSegment(in al.Inputs) (any, error) {
	s := in["segment"].(string)
	if len(s) > urlDataMaxField {
		return nil, al.Reject(al.Limit)
	}
	if s == "" || s == "." || s == ".." || !utf8.ValidString(s) || strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return nil, al.Reject(al.Invalid)
	}
	return url.PathEscape(s), nil
}
