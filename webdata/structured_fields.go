package webdata

import (
	"context"
	"encoding/json"
	"io"
	"net/url"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerStructuredFields(r *al.Registry) error {
	for _, s := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(al.Inputs) (any, error)
	}{
		{"records.where_json_string_equals", al.Ports{"rows": al.Records, "raw_field": al.String, "pointer": al.String, "equals": al.String}, al.Records, whereJSONStringEquals},
		{"json.read_scalar_text", al.Ports{"text": al.String, "pointer": al.String, "kind": al.String, "fallback": al.String}, al.String, jsonReadScalarText},
		{"json.read_string_array", al.Ports{"text": al.String, "pointer": al.String}, al.Array, jsonReadStringArray},
		{"url.filter_https_paths", al.Ports{"items": al.Array, "host": al.String, "path_prefix": al.String, "max_bytes": al.Int}, al.Array, filterHTTPSPaths},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: s.name, Version: "1.0.0", Inputs: s.ports, Output: s.out, Effect: al.Pure}, Apply: func(_ context.Context, in al.Inputs) (any, error) { return s.fn(in) }}); e != nil {
			return e
		}
	}
	return nil
}

func htmlInlineScriptText(root *html.Node, in al.Inputs) (any, error) {
	want := in["type"].(string)
	if want == "" || len(want) > 128 {
		return nil, al.Reject(al.Invalid)
	}
	rows := []any{}
	total := 0
	e := htmlDocVisit(root, func(n *html.Node) (bool, error) {
		if !htmlDocIs(n, "script") {
			return !htmlDocSkip(n), nil
		}
		if htmlDocAttr(n, "type") != want || htmlDocAttr(n, "src") != "" {
			return false, nil
		}
		var b strings.Builder
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.TextNode {
				return false, al.Reject(al.Invalid)
			}
			if b.Len()+len(c.Data) > 64<<10 {
				return false, al.Reject(al.Limit)
			}
			b.WriteString(c.Data)
		}
		total += b.Len()
		if len(rows) >= 24 || total > 256<<10 {
			return false, al.Reject(al.Limit)
		}
		rows = append(rows, al.Inputs{"index": int64(len(rows)), "text": b.String()})
		return false, nil
	})
	if e != nil {
		return nil, e
	}
	return rows, nil
}

func structuredPointer(p string) ([]string, error) {
	if p == "" {
		return nil, nil
	}
	if len(p) > 1024 || p[0] != '/' {
		return nil, al.Reject(al.Invalid)
	}
	parts := strings.Split(p[1:], "/")
	if len(parts) > 32 {
		return nil, al.Reject(al.Limit)
	}
	for i, part := range parts {
		var b strings.Builder
		for j := 0; j < len(part); j++ {
			if part[j] != '~' {
				b.WriteByte(part[j])
				continue
			}
			j++
			if j >= len(part) {
				return nil, al.Reject(al.Invalid)
			}
			switch part[j] {
			case '0':
				b.WriteByte('~')
			case '1':
				b.WriteByte('/')
			default:
				return nil, al.Reject(al.Invalid)
			}
		}
		parts[i] = b.String()
	}
	return parts, nil
}

func structuredLookup(source string, parts []string) (any, error) {
	if len(source) > 64<<10 {
		return nil, al.Reject(al.Limit)
	}
	d := json.NewDecoder(strings.NewReader(source))
	d.UseNumber()
	var root map[string]any
	if d.Decode(&root) != nil || root == nil {
		return nil, al.Reject(al.Invalid)
	}
	if _, e := d.Token(); e != io.EOF {
		return nil, al.Reject(al.Invalid)
	}
	var value any = root
	for _, key := range parts {
		node, ok := value.(map[string]any)
		if !ok {
			return nil, nil
		}
		value = node[key]
	}
	return value, nil
}

func whereJSONStringEquals(in al.Inputs) (any, error) {
	path, e := structuredPointer(in["pointer"].(string))
	if e != nil {
		return nil, e
	}
	rows := in["rows"].([]any)
	if len(rows) > 256 {
		return nil, al.Reject(al.Limit)
	}
	field, want := in["raw_field"].(string), in["equals"].(string)
	out := []any{}
	total := 0
	for _, v := range rows {
		raw, ok := v.(al.Inputs)[field].(string)
		if !ok {
			continue
		}
		total += len(raw)
		if total > 1<<20 {
			return nil, al.Reject(al.Limit)
		}
		value, e := structuredLookup(raw, path)
		if al.Is(e, al.Limit) {
			return nil, e
		}
		if e != nil {
			continue
		} // Unparseable inline block is not a matching object.
		if s, ok := value.(string); ok && s == want {
			out = append(out, v)
		}
	}
	return out, nil
}

func jsonReadScalarText(in al.Inputs) (any, error) {
	path, e := structuredPointer(in["pointer"].(string))
	if e != nil {
		return nil, e
	}
	kind := in["kind"].(string)
	if kind != "string" && kind != "number_or_string" {
		return nil, al.Reject(al.Invalid)
	}
	value, e := structuredLookup(in["text"].(string), path)
	if e != nil {
		return nil, e
	}
	if value == nil {
		return in["fallback"], nil
	}
	switch v := value.(type) {
	case string:
		return v, nil
	case json.Number:
		if kind == "number_or_string" {
			return v.String(), nil
		}
	}
	return nil, al.Reject(al.Invalid)
}

func jsonReadStringArray(in al.Inputs) (any, error) {
	path, e := structuredPointer(in["pointer"].(string))
	if e != nil {
		return nil, e
	}
	value, e := structuredLookup(in["text"].(string), path)
	if e != nil {
		return nil, e
	}
	out := []any{}
	if value == nil {
		return out, nil
	}
	values, ok := value.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(values) > 2048 {
		return nil, al.Reject(al.Limit)
	}
	for _, v := range values {
		if v == nil {
			continue
		}
		if s, ok := v.(string); ok {
			out = append(out, s)
		} else {
			return nil, al.Reject(al.Invalid)
		}
	}
	return out, nil
}

func filterHTTPSPaths(in al.Inputs) (any, error) {
	items, host, prefix, max := in["items"].([]any), in["host"].(string), in["path_prefix"].(string), in["max_bytes"].(int64)
	if len(items) > 2048 || max > 8192 {
		return nil, al.Reject(al.Limit)
	}
	if host == "" || !strings.HasPrefix(prefix, "/") || max < 1 {
		return nil, al.Reject(al.Invalid)
	}
	out := []any{}
	for _, v := range items {
		raw, ok := v.(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if int64(len(raw)) > max {
			continue
		}
		u, e := url.Parse(raw)
		if e == nil && u.Scheme == "https" && u.Host == host && u.User == nil && u.RawQuery == "" && u.Fragment == "" && strings.HasPrefix(u.Path, prefix) {
			out = append(out, raw)
		}
	}
	return out, nil
}
