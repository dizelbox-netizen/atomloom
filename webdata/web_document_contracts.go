package webdata

import (
	"context"
	"encoding/xml"
	"slices"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerWebDocumentContracts(r *al.Registry) error {
	for _, s := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		apply func(context.Context, al.Inputs) (any, error)
	}{
		{"openapi.project_declared_request_media", al.Ports{"text": al.String, "method": al.String, "path": al.String}, al.Object, projectDeclaredRequestMedia},
		{"openapi.project_declared_response_media", al.Ports{"text": al.String, "method": al.String, "path": al.String, "status_selector": al.String}, al.Object, projectDeclaredResponseMedia},
		{"xml.project_direct_child_attributes", al.Ports{"text": al.String, "parent": al.Object, "child": al.Object, "columns": al.Records}, al.Records, projectDirectChildAttrs},
		{"html.project_table_header_keys", al.Ports{"html": al.String, "index": al.Int, "header_rows": al.Int}, al.Records, projectTableHeaderKeys},
		{"http.decode_cross_origin_isolation_metadata", al.Ports{"coop": al.Array, "coep": al.Array}, al.Object, decodeIsolationDeclarations},
		{"http.decode_referrer_policy_tokens", al.Ports{"values": al.Array}, al.Object, decodeReferrerPolicies},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: s.name, Version: "1.0.0", Inputs: s.ports, Output: s.out, Effect: al.Pure}, Apply: s.apply}); e != nil {
			return e
		}
	}
	return nil
}
func webContractOperation(ctx context.Context, in al.Inputs) (al.Inputs, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if _, e := openAPIDeclaredSelect(in); e != nil {
		return nil, e
	}
	doc, e := al.Decode([]byte(in["text"].(string)))
	if e != nil {
		return nil, e
	}
	path := doc.(al.Inputs)["paths"].(al.Inputs)[in["path"].(string)].(al.Inputs)
	return path[strings.ToLower(in["method"].(string))].(al.Inputs), nil
}
func webDeclaredConcreteMedia(ctx context.Context, node al.Inputs) ([]any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if _, ref := node["$ref"]; ref {
		return nil, al.Reject(al.Invalid)
	}
	raw, exists := node["content"]
	if !exists {
		return []any{}, nil
	}
	m, ok := raw.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(m) > 64 {
		return nil, al.Reject(al.Limit)
	}
	keys := []string{}
	seen := map[string]bool{}
	for k, v := range m {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if _, ok := v.(al.Inputs); !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(k) > 255 {
			return nil, al.Reject(al.Limit)
		}
		a, b, ok := strings.Cut(k, "/")
		if !ok || a == "" || b == "" || scanCacheToken(a, 0) != len(a) || scanCacheToken(b, 0) != len(b) || strings.ContainsRune(k, '*') {
			return nil, al.Reject(al.Invalid)
		}
		normalized := strings.ToLower(k)
		if seen[normalized] {
			return nil, al.Reject(al.Conflict)
		}
		seen[normalized] = true
		keys = append(keys, normalized)
	}
	slices.Sort(keys)
	out := []any{}
	for _, k := range keys {
		out = append(out, k)
	}
	return out, nil
}
func projectDeclaredRequestMedia(ctx context.Context, in al.Inputs) (any, error) {
	op, e := webContractOperation(ctx, in)
	if e != nil {
		return nil, e
	}
	v, exists := op["requestBody"]
	if !exists {
		return al.Inputs{"declared": false, "required": false, "media_types": []any{}}, nil
	}
	body, ok := v.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	required := false
	if req, exists := body["required"]; exists {
		var valid bool
		required, valid = req.(bool)
		if !valid {
			return nil, al.Reject(al.Invalid)
		}
	}
	found, e := webDeclaredConcreteMedia(ctx, body)
	if e != nil {
		return nil, e
	}
	if len(found) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	return al.Inputs{"declared": true, "required": required, "media_types": found}, nil
}
func projectDeclaredResponseMedia(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	k := in["status_selector"].(string)
	if k != "default" && (len(k) != 3 || k[0] < '1' || k[0] > '5' || (k[1:] != "XX" && (k[1] < '0' || k[1] > '9' || k[2] < '0' || k[2] > '9'))) {
		return nil, al.Reject(al.Invalid)
	}
	op, e := webContractOperation(ctx, in)
	if e != nil {
		return nil, e
	}
	responses, ok := op["responses"].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(responses) > 128 {
		return nil, al.Reject(al.Limit)
	}
	v, exists := responses[k]
	if !exists {
		return nil, al.Reject(al.Unavailable)
	}
	response, ok := v.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	found, e := webDeclaredConcreteMedia(ctx, response)
	if e != nil {
		return nil, e
	}
	return al.Inputs{"media_types": found, "has_content": len(found) > 0}, nil
}
func projectDirectChildAttrs(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	p, e := xmlQueryName(in["parent"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	c, e := xmlQueryName(in["child"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	rules := in["columns"].([]any)
	if len(rules) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rules) > 32 {
		return nil, al.Reject(al.Limit)
	}
	keys := map[xml.Name]string{}
	names := map[string]bool{}
	for _, x := range rules {
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		dst, ok := m["output"].(string)
		if !ok || dst == "" || len(dst) > 64 || !utf8.ValidString(dst) || strings.ContainsAny(dst, "\x00\r\n\uFFFD") {
			return nil, al.Reject(al.Invalid)
		}
		raw, ok := m["name"].(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		k, e := xmlQueryName(raw)
		if e != nil {
			return nil, e
		}
		if _, has := keys[k]; has || names[dst] {
			return nil, al.Reject(al.Conflict)
		}
		keys[k] = dst
		names[dst] = true
	}
	root, e := parseBoundedXMLProfileContext(ctx, in["text"].(string), true, false)
	if e != nil {
		return nil, e
	}
	out := []any{}
	bytes := 0
	var walk func(*xn, bool) error
	walk = func(n *xn, parent bool) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if parent && n.name == c {
			if len(out) == 256 {
				return al.Reject(al.Limit)
			}
			row := al.Inputs{}
			for k := range names {
				row[k] = nil
			}
			for _, a := range n.a {
				if key, ok := keys[a.Name]; ok {
					if len(a.Value) > 131072-bytes {
						return al.Reject(al.Limit)
					}
					bytes += len(a.Value)
					row[key] = a.Value
				}
			}
			out = append(out, row)
		}
		for _, child := range n.kids {
			if e := walk(child, n.name == p); e != nil {
				return e
			}
		}
		return nil
	}
	if e := walk(root, false); e != nil {
		return nil, e
	}
	return out, nil
}
func projectTableHeaderKeys(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	n := in["header_rows"].(int64)
	if n < 1 || n > 16 {
		return nil, al.Reject(al.Invalid)
	}
	source := in["html"].(string)
	if len(source) > 256<<10 {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(source) {
		return nil, al.Reject(al.Invalid)
	}
	root, e := boundedHTMLSelectDOM(ctx, source)
	if e != nil {
		return nil, e
	}
	v, e := htmlSpanTable(root, in)
	if e != nil {
		return nil, e
	}
	grid, cells := v.(al.Inputs)["owners"].([]any), v.(al.Inputs)["cells"].([]any)
	if n > int64(len(grid)) {
		return nil, al.Reject(al.Invalid)
	}
	out := []any{}
	seen := map[string]bool{}
	bytes := 0
	for col := range grid[0].([]any) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		parts := []string{}
		prev := int64(-1)
		for row := int64(0); row < n; row++ {
			idx := grid[row].([]any)[col].(int64)
			if idx == prev {
				continue
			}
			prev = idx
			cell := cells[idx].(al.Inputs)
			if cell["kind"] != "th" || cell["row"].(int64)+cell["rowspan"].(int64) > n {
				return nil, al.Reject(al.Invalid)
			}
			part := cell["text"].(string)
			if part == "" || strings.ContainsAny(part, "\x00\uFFFD") || strings.Contains(part, " / ") {
				return nil, al.Reject(al.Invalid)
			}
			if len(part) > 512 {
				return nil, al.Reject(al.Limit)
			}
			parts = append(parts, part)
		}
		key := strings.Join(parts, " / ")
		if seen[key] {
			return nil, al.Reject(al.Conflict)
		}
		seen[key] = true
		if len(key) > 16384-bytes {
			return nil, al.Reject(al.Limit)
		}
		bytes += len(key)
		out = append(out, al.Inputs{"column": int64(col), "key": key})
	}
	return out, nil
}
func decodeIsolationDeclarations(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	parse := func(v []any, allowed []string) (any, error) {
		if len(v) == 0 {
			return nil, nil
		}
		if len(v) != 1 {
			return nil, al.Reject(al.Invalid)
		}
		x, ok := v[0].(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(x) > 128 {
			return nil, al.Reject(al.Limit)
		}
		s := strings.Trim(x, " \t")
		if !slices.Contains(allowed, s) {
			return nil, al.Reject(al.Invalid)
		}
		return s, nil
	}
	coop, e := parse(in["coop"].([]any), []string{"unsafe-none", "same-origin", "same-origin-allow-popups", "noopener-allow-popups"})
	if e != nil {
		return nil, e
	}
	coep, e := parse(in["coep"].([]any), []string{"unsafe-none", "require-corp", "credentialless"})
	if e != nil {
		return nil, e
	}
	return al.Inputs{"coop": coop, "coep": coep, "declares_isolating_pair": coop == "same-origin" && (coep == "require-corp" || coep == "credentialless")}, nil
}
func decodeReferrerPolicies(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	values := in["values"].([]any)
	if len(values) > 16 {
		return nil, al.Reject(al.Limit)
	}
	allowed := []string{"no-referrer", "no-referrer-when-downgrade", "origin", "origin-when-cross-origin", "same-origin", "strict-origin", "strict-origin-when-cross-origin", "unsafe-url"}
	encountered := []any{}
	var chosen any
	bytes := 0
	ignored, total := int64(0), int64(0)
	for _, v := range values {
		raw, ok := v.(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(raw) > 4096-bytes {
			return nil, al.Reject(al.Limit)
		}
		bytes += len(raw)
		for p := range strings.SplitSeq(raw, ",") {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			total++
			if total > 64 {
				return nil, al.Reject(al.Limit)
			}
			s := strings.Trim(p, " \t")
			if s == "" || scanCacheToken(s, 0) != len(s) {
				return nil, al.Reject(al.Invalid)
			}
			if !slices.Contains(allowed, s) {
				ignored++
				continue
			}
			chosen = s
			encountered = append(encountered, s)
		}
	}
	return al.Inputs{"recognized": encountered, "ignored_count": ignored, "last_recognized": chosen}, nil
}
