package webdata

import (
	"context"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerSavedStructuredNavigation(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"html.project_jsonld_breadcrumb_paths", al.Ports{"html": al.String}, al.Records, projectSavedBreadcrumbs},
		{"html.project_abbreviation_records", al.Ports{"html": al.String}, al.Records, projectSavedAbbreviations},
		{"xml.project_linked_attribute_reference_edges", al.Ports{"text": al.String, "element": al.Object, "id": al.Object, "refs": al.Object}, al.Object, projectSavedXMLReferenceEdges},
		{"openapi.compile_saved_response_header_rules", al.Ports{"text": al.String, "method": al.String, "path": al.String, "status_selector": al.String}, al.Records, compileSavedHeaderRules},
		{"http.audit_saved_response_status_sequence", al.Ports{"statuses": al.Array}, al.Object, auditSavedStatusSequence},
		{"http.project_saved_forwarded_shape", al.Ports{"values": al.Array}, al.Records, projectSavedForwardedShapes},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func projectSavedBreadcrumbs(ctx context.Context, in al.Inputs) (any, error) {
	root, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	v, e := htmlJSONLDBlocks(root, in)
	if e != nil {
		return nil, e
	}
	out := []any{}
	total, bytes := 0, 0
	for _, block := range v.([]any) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		raw, e := al.Decode([]byte(block.(al.Inputs)["json"].(string)))
		if e != nil {
			return nil, e
		}
		var nodes []any
		switch x := raw.(type) {
		case []any:
			nodes = x
		case al.Inputs:
			nodes = []any{x}
			if graph, has := x["@graph"]; has {
				g, ok := graph.([]any)
				if !ok {
					return nil, al.Reject(al.Invalid)
				}
				nodes = append(nodes, g...)
			}
		default:
			return nil, al.Reject(al.Invalid)
		}
		for _, x := range nodes {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			m, ok := x.(al.Inputs)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			if m["@type"] != "BreadcrumbList" {
				continue
			}
			if len(out) == 64 {
				return nil, al.Reject(al.Limit)
			}
			a, ok := m["itemListElement"].([]any)
			if !ok || len(a) == 0 {
				return nil, al.Reject(al.Invalid)
			}
			total += len(a)
			if len(a) > 64 || total > 256 {
				return nil, al.Reject(al.Limit)
			}
			rows := make([]any, len(a))
			for _, raw := range a {
				item, ok := raw.(al.Inputs)
				if !ok || item["@type"] != "ListItem" {
					return nil, al.Reject(al.Invalid)
				}
				pos, pok := item["position"].(int64)
				name, nok := item["name"].(string)
				if !pok || !nok || name == "" || pos < 1 || pos > int64(len(a)) || strings.ContainsAny(name, "\x00\uFFFD") {
					return nil, al.Reject(al.Invalid)
				}
				if rows[pos-1] != nil {
					return nil, al.Reject(al.Conflict)
				}
				if len(name) > 512 {
					return nil, al.Reject(al.Limit)
				}
				var href any
				if v, exists := item["item"]; exists {
					s, ok := v.(string)
					if !ok || s == "" || strings.ContainsAny(s, "\x00\uFFFD\r\n") {
						return nil, al.Reject(al.Invalid)
					}
					if len(s) > 2048 {
						return nil, al.Reject(al.Limit)
					}
					href = s
					bytes += len(s)
				}
				bytes += len(name)
				if bytes > 65536 {
					return nil, al.Reject(al.Limit)
				}
				rows[pos-1] = al.Inputs{"position": pos, "name": name, "href": href}
			}
			out = append(out, al.Inputs{"ordinal": int64(len(out) + 1), "items": rows})
		}
	}
	return out, nil
}
func projectSavedAbbreviations(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	out := []any{}
	bytes := 0
	e = htmlDocVisit(doc, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if htmlDocSkip(n) {
			return false, nil
		}
		if !htmlDocIs(n, "abbr") {
			return true, nil
		}
		if len(out) == 256 {
			return false, al.Reject(al.Limit)
		}
		t, e := htmlDocText(n)
		if e != nil {
			return false, e
		}
		var expansion any
		if s, ok := selectAttrs(n)["title"]; ok {
			if len(s) > 1024 {
				return false, al.Reject(al.Limit)
			}
			expansion = s
			bytes += len(s)
		}
		bytes += len(t)
		if bytes > 65536 {
			return false, al.Reject(al.Limit)
		}
		out = append(out, al.Inputs{"ordinal": int64(len(out) + 1), "term": t, "expansion": expansion})
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
func projectSavedXMLReferenceEdges(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	elem, e := xmlQueryName(in["element"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	id, e := xmlQueryName(in["id"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	refs, e := xmlQueryName(in["refs"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	if id == refs {
		return nil, al.Reject(al.Invalid)
	}
	root, e := parseBoundedXMLProfileContext(ctx, in["text"].(string), true, false)
	if e != nil {
		return nil, e
	}
	ids := map[string]int64{}
	pending := [][]string{}
	total := 0
	var walk func(*xn) error
	walk = func(n *xn) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if n.name == elem {
			if len(pending) == 256 {
				return al.Reject(al.Limit)
			}
			key, raw := "", ""
			for _, a := range n.a {
				switch a.Name {
				case id:
					key = a.Value
				case refs:
					raw = a.Value
				}
			}
			if key == "" || strings.ContainsAny(key, " \t\r\n\uFFFD") {
				return al.Reject(al.Invalid)
			}
			if len(key) > 256 {
				return al.Reject(al.Limit)
			}
			if ids[key] != 0 {
				return al.Reject(al.Conflict)
			}
			words := strings.FieldsFunc(raw, func(r rune) bool { return strings.ContainsRune(" \t\r\n", r) })
			total += len(words)
			if len(words) > 64 || total > 1024 {
				return al.Reject(al.Limit)
			}
			for _, s := range words {
				if len(s) > 256 {
					return al.Reject(al.Limit)
				}
				if strings.ContainsRune(s, '\uFFFD') {
					return al.Reject(al.Invalid)
				}
			}
			ids[key] = int64(len(pending) + 1)
			pending = append(pending, words)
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
	edges := []any{}
	for i, row := range pending {
		for j, word := range row {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			var target any
			if x := ids[word]; x != 0 {
				target = x
			}
			edges = append(edges, al.Inputs{"source_ordinal": int64(i + 1), "reference_ordinal": int64(j + 1), "target_ordinal": target})
		}
	}
	return al.Inputs{"nodes": int64(len(pending)), "edges": edges}, nil
}
func compileSavedHeaderRules(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	headers, e := projectSavedResponseHeaders(ctx, in)
	if e != nil {
		return nil, e
	}
	v, e := al.Decode([]byte(in["text"].(string)))
	if e != nil {
		return nil, e
	}
	item := v.(al.Inputs)["paths"].(al.Inputs)[in["path"].(string)].(al.Inputs)
	op := item[strings.ToLower(in["method"].(string))].(al.Inputs)
	response := op["responses"].(al.Inputs)[in["status_selector"].(string)].(al.Inputs)
	all, _ := response["headers"].(al.Inputs)
	kinds := map[string]string{}
	for name, x := range all {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		o := x.(al.Inputs)
		for k := range o {
			if k != "required" && k != "schema" && k != "description" {
				return nil, al.Reject(al.Invalid)
			}
		}
		s, ok := o["schema"].(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		typ, ok := s["type"].(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		switch typ {
		case "string", "boolean":
			if len(s) != 1 {
				return nil, al.Reject(al.Invalid)
			}
		case "integer":
			if len(s) != 2 || s["format"] != "int64" {
				return nil, al.Reject(al.Invalid)
			}
			typ = "int64"
		default:
			return nil, al.Reject(al.Invalid)
		}
		kinds[strings.ToLower(name)] = typ
	}
	out := []any{}
	for _, x := range headers.([]any) {
		r := x.(al.Inputs)
		out = append(out, al.Inputs{"name": r["name"], "required": r["required"], "kind": kinds[r["name"].(string)]})
	}
	return out, nil
}
func auditSavedStatusSequence(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	a := in["statuses"].([]any)
	if len(a) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > 64 {
		return nil, al.Reject(al.Limit)
	}
	count := int64(0)
	var final any
	switched := false
	for i, v := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s, ok := v.(int64)
		if !ok || s < 100 || s > 599 {
			return nil, al.Reject(al.Invalid)
		}
		if s == 101 || s >= 200 {
			if i != len(a)-1 {
				return nil, al.Reject(al.Invalid)
			}
			final = s
			switched = s == 101
		} else {
			count++
		}
	}
	return al.Inputs{"informational_count": count, "terminal_status": final, "protocol_switch": switched, "terminal_observed": final != nil}, nil
}
func projectSavedForwardedShapes(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	a := in["values"].([]any)
	if len(a) > 16 {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	total := 0
	for _, v := range a {
		s, ok := v.(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(s) > 4096-total {
			return nil, al.Reject(al.Limit)
		}
		total += len(s)
		for i := 0; i < len(s); i++ {
			if c := s[i]; c != '\t' && (c < ' ' || c > '~') {
				return nil, al.Reject(al.Invalid)
			}
		}
		p := skipCacheOWS(s, 0)
		for {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if len(out) == 64 {
				return nil, al.Reject(al.Limit)
			}
			r := al.Inputs{"for": false, "by": false, "host": false, "proto": false}
			for {
				k := scanCacheToken(s, p)
				if k <= p || k == len(s) || s[k] != '=' {
					return nil, al.Reject(al.Invalid)
				}
				name := strings.ToLower(s[p:k])
				used, known := r[name]
				if !known {
					return nil, al.Reject(al.Invalid)
				}
				if used == true {
					return nil, al.Reject(al.Conflict)
				}
				r[name] = true
				p = k + 1
				if p < len(s) && s[p] == '"' {
					x, j, ok := scanCacheQuoted(s, p)
					if !ok || x == "" {
						return nil, al.Reject(al.Invalid)
					}
					p = j
				} else {
					k = scanCacheToken(s, p)
					if k == p {
						return nil, al.Reject(al.Invalid)
					}
					p = k
				}
				p = skipCacheOWS(s, p)
				if p >= len(s) || s[p] != ';' {
					break
				}
				p = skipCacheOWS(s, p+1)
			}
			out = append(out, r)
			if p == len(s) {
				break
			}
			if s[p] != ',' {
				return nil, al.Reject(al.Invalid)
			}
			p = skipCacheOWS(s, p+1)
		}
	}
	return out, nil
}
