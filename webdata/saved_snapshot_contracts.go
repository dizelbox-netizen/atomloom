package webdata

import (
	"context"
	"slices"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerSavedSnapshotContracts(r *al.Registry) error {
	for _, s := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"html.project_heading_link_sections", al.Ports{"html": al.String}, al.Records, projectSavedHeadingLinks},
		{"xml.compare_keyed_attribute_observations", al.Ports{"before": al.String, "after": al.String, "element": al.Object, "key": al.Object, "attribute": al.Object}, al.Object, compareSavedXMLAttributes},
		{"openapi.compare_scalar_query_contracts", al.Ports{"before": al.Records, "after": al.Records}, al.Object, compareSavedQueryContracts},
		{"http.decode_saved_origin_request_line", al.Ports{"line": al.String}, al.Object, decodeSavedOriginLine},
		{"http.decode_saved_header_occurrences", al.Ports{"text": al.String}, al.Records, decodeSavedHeaderOccurrences},
		{"openapi.project_response_header_matrix", al.Ports{"text": al.String, "method": al.String, "path": al.String}, al.Records, projectSavedResponseHeaderMatrix},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: s.name, Version: "1.0.0", Inputs: s.ports, Output: s.out, Effect: al.Pure}, Apply: s.fn}); e != nil {
			return e
		}
	}
	return nil
}
func projectSavedHeadingLinks(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	out := []any{}
	var current al.Inputs
	bytes, total := 0, 0
	e = htmlDocVisit(doc, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if htmlDocSkip(n) || htmlDocIs(n, "head") {
			return false, nil
		}
		if n.Type != html.ElementNode {
			return true, nil
		}
		if len(n.Data) == 2 && n.Data[0] == 'h' && n.Data[1] >= '1' && n.Data[1] <= '6' {
			t, e := htmlDocText(n)
			if e != nil {
				return false, e
			}
			bytes += len(t)
			if bytes > 65536 || len(out) == 128 {
				return false, al.Reject(al.Limit)
			}
			current = al.Inputs{"ordinal": int64(len(out) + 1), "level": int64(n.Data[1] - '0'), "heading": t, "links": []any{}}
			out = append(out, current)
			return false, nil
		}
		if n.Data == "a" && current != nil {
			href, has := selectAttrs(n)["href"]
			if !has {
				return false, nil
			}
			if len(href) > 2048 {
				return false, al.Reject(al.Limit)
			}
			if strings.ContainsAny(href, "\x00\r\n\uFFFD") {
				return false, al.Reject(al.Invalid)
			}
			t, e := htmlDocText(n)
			if e != nil {
				return false, e
			}
			bytes += len(href) + len(t)
			total++
			if total > 512 || bytes > 65536 {
				return false, al.Reject(al.Limit)
			}
			current["links"] = append(current["links"].([]any), al.Inputs{"href": href, "label": t})
			return false, nil
		}
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
func compareSavedXMLAttributes(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	en, e := xmlQueryName(in["element"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	kn, e := xmlQueryName(in["key"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	an, e := xmlQueryName(in["attribute"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	if kn == an {
		return nil, al.Reject(al.Invalid)
	}
	index := func(src string) (map[string]any, error) {
		root, e := parseBoundedXMLProfileContext(ctx, src, true, false)
		if e != nil {
			return nil, e
		}
		out := map[string]any{}
		bytes := 0
		var walk func(*xn) error
		walk = func(n *xn) error {
			if ctx.Err() != nil {
				return al.Reject(al.Canceled)
			}
			if n.name == en {
				if len(out) == 256 {
					return al.Reject(al.Limit)
				}
				key := ""
				var val any
				for _, a := range n.a {
					if a.Name == kn {
						key = a.Value
					}
					if a.Name == an {
						val = a.Value
						bytes += len(a.Value)
					}
				}
				if key == "" || strings.ContainsRune(key, '\uFFFD') {
					return al.Reject(al.Invalid)
				}
				bytes += len(key)
				if len(key) > 512 || bytes > 65536 {
					return al.Reject(al.Limit)
				}
				if _, exists := out[key]; exists {
					return al.Reject(al.Conflict)
				}
				out[key] = val
			}
			for _, c := range n.kids {
				if e := walk(c); e != nil {
					return e
				}
			}
			return nil
		}
		if e := walk(root); e != nil {
			return nil, e
		}
		return out, nil
	}
	a, e := index(in["before"].(string))
	if e != nil {
		return nil, e
	}
	b, e := index(in["after"].(string))
	if e != nil {
		return nil, e
	}
	removed, added, same, changed, appeared, disappeared, unknown := int64(0), int64(0), int64(0), int64(0), int64(0), int64(0), int64(0)
	for k, x := range a {
		y, ok := b[k]
		switch {
		case !ok:
			removed++
		case x == nil && y == nil:
			unknown++
		case x == nil:
			appeared++
		case y == nil:
			disappeared++
		case x == y:
			same++
		default:
			changed++
		}
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			added++
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"before_only": removed, "after_only": added, "same_value": same, "changed_value": changed, "attribute_appeared": appeared, "attribute_disappeared": disappeared, "attribute_absent_both": unknown}, nil
}

func compareSavedQueryContracts(ctx context.Context, in al.Inputs) (any, error) {
	type parameter struct {
		kind     string
		required bool
	}
	parse := func(v []any) (map[string]parameter, error) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(v) > 128 {
			return nil, al.Reject(al.Limit)
		}
		m := map[string]parameter{}
		for _, raw := range v {
			r, ok := raw.(al.Inputs)
			if !ok || len(r) != 3 {
				return nil, al.Reject(al.Invalid)
			}
			k, e := savedFieldName(r["name"])
			if e != nil {
				return nil, e
			}
			t, tok := r["kind"].(string)
			req, rok := r["required"].(bool)
			if !tok || !rok || t != "int64" && t != "string" && t != "bool" {
				return nil, al.Reject(al.Invalid)
			}
			if _, has := m[k]; has {
				return nil, al.Reject(al.Conflict)
			}
			m[k] = parameter{t, req}
		}
		return m, nil
	}
	a, e := parse(in["before"].([]any))
	if e != nil {
		return nil, e
	}
	b, e := parse(in["after"].([]any))
	if e != nil {
		return nil, e
	}
	permits := func(before, after map[string]parameter) bool {
		for k, p := range before {
			q, ok := after[k]
			if !ok || p.kind != q.kind {
				return false
			}
		}
		for k, q := range after {
			if p := before[k]; q.required && !p.required {
				return false
			}
		}
		return true
	}
	x, y := permits(a, b), permits(b, a)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"before_in_after": x, "after_in_before": y}, nil
}
func decodeSavedOriginLine(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	s := in["line"].(string)
	if len(s) > 8192 {
		return nil, al.Reject(al.Limit)
	}
	p := strings.Split(s, " ")
	if len(p) != 3 {
		return nil, al.Reject(al.Invalid)
	}
	method, target, version := p[0], p[1], p[2]
	switch method {
	case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "TRACE":
	default:
		return nil, al.Reject(al.Invalid)
	}
	if version != "HTTP/1.0" && version != "HTTP/1.1" {
		return nil, al.Reject(al.Invalid)
	}
	if !strings.HasPrefix(target, "/") || strings.HasPrefix(target, "//") || strings.ContainsAny(target, "#\\") {
		return nil, al.Reject(al.Invalid)
	}
	isHex := func(c byte) bool { return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' }
	for i := 0; i < len(target); i++ {
		b := target[i]
		if b <= ' ' || b > '~' {
			return nil, al.Reject(al.Invalid)
		}
		if b == '%' {
			if i+2 >= len(target) || !isHex(target[i+1]) || !isHex(target[i+2]) {
				return nil, al.Reject(al.Invalid)
			}
			i += 2
		}
	}
	path, q, has := strings.Cut(target, "?")
	return al.Inputs{"method": method, "path": path, "query": q, "has_query": has, "version": version}, nil
}
func decodeSavedHeaderOccurrences(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	s := in["text"].(string)
	if len(s) > 16384 {
		return nil, al.Reject(al.Limit)
	}
	counts := map[string]int64{}
	order := []string{}
	rows := 0
	for {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		line, rest, found := strings.Cut(s, "\r\n")
		if !found {
			return nil, al.Reject(al.Invalid)
		}
		s = rest
		if line == "" {
			if s != "" {
				return nil, al.Reject(al.Invalid)
			}
			break
		}
		rows++
		if rows > 128 || len(line) > 2048 {
			return nil, al.Reject(al.Limit)
		}
		name, value, ok := strings.Cut(line, ":")
		if !ok || name == "" || len(name) > 128 || scanCacheToken(name, 0) != len(name) {
			return nil, al.Reject(al.Invalid)
		}
		for i := 0; i < len(value); i++ {
			c := value[i]
			if c != '\t' && (c < ' ' || c > '~') {
				return nil, al.Reject(al.Invalid)
			}
		}
		name = strings.ToLower(name)
		if counts[name] == 0 {
			order = append(order, name)
		}
		counts[name]++
	}
	out := []any{}
	for _, k := range order {
		out = append(out, al.Inputs{"name": k, "occurrences": counts[k]})
	}
	return out, nil
}
func projectSavedResponseHeaderMatrix(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if _, e := openAPIDeclaredSelect(in); e != nil {
		return nil, e
	}
	raw, e := al.Decode([]byte(in["text"].(string)))
	if e != nil {
		return nil, e
	}
	op := raw.(al.Inputs)["paths"].(al.Inputs)[in["path"].(string)].(al.Inputs)[strings.ToLower(in["method"].(string))].(al.Inputs)
	responses, ok := op["responses"].(al.Inputs)
	if !ok || len(responses) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(responses) > 64 {
		return nil, al.Reject(al.Limit)
	}
	keys := []string{}
	for k := range responses {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := []any{}
	total := 0
	for _, k := range keys {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if k != "default" && (len(k) != 3 || k[0] < '1' || k[0] > '5' || (k[1:] != "XX" && (k[1] < '0' || k[1] > '9' || k[2] < '0' || k[2] > '9'))) {
			return nil, al.Reject(al.Invalid)
		}
		response, ok := responses[k].(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if _, ref := response["$ref"]; ref {
			return nil, al.Reject(al.Invalid)
		}
		headers := []any{}
		if raw, exists := response["headers"]; exists {
			m, ok := raw.(al.Inputs)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			total += len(m)
			if total > 256 {
				return nil, al.Reject(al.Limit)
			}
			vals := map[string]bool{}
			names := []string{}
			for name, x := range m {
				if name == "" || len(name) > 128 || scanCacheToken(name, 0) != len(name) {
					return nil, al.Reject(al.Invalid)
				}
				lower := strings.ToLower(name)
				if _, seen := vals[lower]; seen {
					return nil, al.Reject(al.Conflict)
				}
				h, ok := x.(al.Inputs)
				if !ok {
					return nil, al.Reject(al.Invalid)
				}
				if _, ref := h["$ref"]; ref {
					return nil, al.Reject(al.Invalid)
				}
				req := false
				if x, exists := h["required"]; exists {
					var valid bool
					req, valid = x.(bool)
					if !valid {
						return nil, al.Reject(al.Invalid)
					}
				}
				vals[lower] = req
				names = append(names, lower)
			}
			slices.Sort(names)
			for _, n := range names {
				headers = append(headers, al.Inputs{"name": n, "required": vals[n]})
			}
		}
		out = append(out, al.Inputs{"selector": k, "headers": headers})
	}
	return out, nil
}
