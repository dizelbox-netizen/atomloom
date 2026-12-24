package webdata

import (
	"context"
	"encoding/xml"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerSavedWebOrder(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"api.audit_saved_graphql_connection_edges", al.Ports{"text": al.String}, al.Object, auditOrderConnection},
		{"api.project_saved_graphql_type_wrappers", al.Ports{"text": al.String}, al.Object, projectOrderWrappers},
		{"http.audit_saved_strong_etag_lengths", al.Ports{"observations": al.Records}, al.Records, auditOrderTagLengths},
		{"openapi.project_named_array_constraints", al.Ports{"text": al.String, "name": al.String}, al.Object, projectOrderArraySchema},
		{"html.project_authored_tabindex_bands", al.Ports{"html": al.String}, al.Records, projectOrderTabIndex},
		{"xml.audit_selected_child_order", al.Ports{"text": al.String, "parent": al.Object, "expected": al.Records}, al.Records, auditOrderXMLChildren},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func orderWebClean(s string) bool {
	return s != "" && utf8.ValidString(s) && !strings.ContainsRune(s, '\uFFFD') && strings.IndexFunc(s, unicode.IsControl) < 0
}
func orderWebJSON(ctx context.Context, in al.Inputs) (al.Inputs, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	t := in["text"].(string)
	if len(t) > 256<<10 {
		return nil, al.Reject(al.Limit)
	}
	v, e := al.Decode([]byte(t))
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	m, ok := v.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	return m, nil
}
func auditOrderConnection(ctx context.Context, in al.Inputs) (any, error) {
	m, e := orderWebJSON(ctx, in)
	if e != nil {
		return nil, e
	}
	edges, ok := m["edges"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(edges) > 256 {
		return nil, al.Reject(al.Limit)
	}
	p, ok := m["pageInfo"].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	next, a := p["hasNextPage"].(bool)
	prev, b := p["hasPreviousPage"].(bool)
	if !a || !b {
		return nil, al.Reject(al.Invalid)
	}
	readCursor := func(v any) (string, error) {
		s, ok := v.(string)
		if !ok || !orderWebClean(s) {
			return "", al.Reject(al.Invalid)
		}
		if len(s) > 512 {
			return "", al.Reject(al.Limit)
		}
		return s, nil
	}
	seen := map[string]bool{}
	var first, last any
	for _, v := range edges {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := v.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		s, e := readCursor(r["cursor"])
		if e != nil {
			return nil, e
		}
		if seen[s] {
			return nil, al.Reject(al.Conflict)
		}
		if len(seen) == 0 {
			first = s
		}
		last = s
		seen[s] = true
	}
	matches := func(k string, expected any) (bool, error) {
		v, has := p[k]
		if !has {
			return false, al.Reject(al.Invalid)
		}
		if v == nil {
			return expected == nil, nil
		}
		s, e := readCursor(v)
		if e != nil {
			return false, e
		}
		return s == expected, nil
	}
	left, e := matches("startCursor", first)
	if e != nil {
		return nil, e
	}
	right, e := matches("endCursor", last)
	if e != nil {
		return nil, e
	}
	return al.Inputs{"edge_count": int64(len(edges)), "start_matches": left, "end_matches": right, "has_next": next, "has_previous": prev}, nil
}
func projectOrderWrappers(ctx context.Context, in al.Inputs) (any, error) {
	o, e := orderWebJSON(ctx, in)
	if e != nil {
		return nil, e
	}
	wrappers := []any{}
	for i := 0; i <= 16; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		k, ok := o["kind"].(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(o) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		name, hasName := o["name"]
		next, hasNext := o["ofType"]
		if !hasName || !hasNext {
			return nil, al.Reject(al.Invalid)
		}
		switch k {
		case "LIST", "NON_NULL":
			if i == 16 {
				return nil, al.Reject(al.Limit)
			}
			if name != nil {
				return nil, al.Reject(al.Invalid)
			}
			if k == "NON_NULL" && len(wrappers) > 0 && wrappers[len(wrappers)-1] == "NON_NULL" {
				return nil, al.Reject(al.Invalid)
			}
			wrappers = append(wrappers, k)
			child, ok := next.(al.Inputs)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			o = child
		case "SCALAR", "OBJECT", "INTERFACE", "UNION", "ENUM", "INPUT_OBJECT":
			s, ok := name.(string)
			if !ok || !orderWebClean(s) || len(s) > 128 || next != nil {
				return nil, al.Reject(al.Invalid)
			}
			return al.Inputs{"wrappers": wrappers, "terminal_kind": k, "terminal_name": s}, nil
		default:
			return nil, al.Reject(al.Invalid)
		}
	}
	return nil, al.Reject(al.Limit)
}
func auditOrderTagLengths(ctx context.Context, in al.Inputs) (any, error) {
	a := in["observations"].([]any)
	if len(a) > 256 {
		return nil, al.Reject(al.Limit)
	}
	type key struct{ variant, opaque string }
	type obs struct{ ordinal, bytes int64 }
	seen := map[key]obs{}
	out := []any{}
	for i, v := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		variant, x := r["variant"].(string)
		tag, y := r["etag"].(string)
		count, z := r["body_bytes"].(int64)
		if !x || !y || !z || count < 0 || !orderWebClean(variant) || len(variant) > 256 {
			return nil, al.Reject(al.Invalid)
		}
		t, e := oneSavedEntityTag([]any{tag})
		if e != nil {
			return nil, e
		}
		var first, match any
		if !t.weak {
			k := key{variant, t.opaque}
			p, ok := seen[k]
			if !ok {
				p = obs{int64(i + 1), count}
				seen[k] = p
			}
			first, match = p.ordinal, p.bytes == count
		}
		out = append(out, al.Inputs{"ordinal": int64(i + 1), "weak": t.weak, "first_strong_ordinal": first, "length_matches_first": match})
	}
	return out, nil
}
func projectOrderArraySchema(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := orderWebJSON(ctx, in)
	if e != nil {
		return nil, e
	}
	v, ok := doc["openapi"].(string)
	if !ok || !strings.HasPrefix(v, "3.1.") || !openAPIDeclaredVersion(v) {
		return nil, al.Reject(al.Version)
	}
	c, ok := doc["components"].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	schemas, ok := c["schemas"].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	name := in["name"].(string)
	if !orderWebClean(name) || len(name) > 128 {
		return nil, al.Reject(al.Invalid)
	}
	raw, has := schemas[name]
	if !has {
		return nil, al.Reject(al.Unavailable)
	}
	s, ok := raw.(al.Inputs)
	if !ok || s["type"] != "array" {
		return nil, al.Reject(al.Invalid)
	}
	out := al.Inputs{"min_items": int64(0), "max_items": nil, "unique_items": false}
	for k, v := range s {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		switch k {
		case "type":
		case "minItems", "maxItems":
			n, ok := v.(int64)
			if !ok || n < 0 {
				return nil, al.Reject(al.Invalid)
			}
			if k == "minItems" {
				out["min_items"] = n
			} else {
				out["max_items"] = n
			}
		case "uniqueItems":
			b, ok := v.(bool)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			out["unique_items"] = b
		case "items":
			ob, ok := v.(al.Inputs)
			if !ok || len(ob) != 1 {
				return nil, al.Reject(al.Invalid)
			}
			t, ok := ob["type"].(string)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			switch t {
			case "integer", "string", "boolean", "number", "null", "array", "object":
			default:
				return nil, al.Reject(al.Invalid)
			}
			out["item_type"] = t
		default:
			return nil, al.Reject(al.Invalid)
		}
	}
	if _, has := out["item_type"]; !has {
		return nil, al.Reject(al.Invalid)
	}
	max, has := out["max_items"].(int64)
	if has && max < out["min_items"].(int64) {
		return nil, al.Reject(al.Invalid)
	}
	return out, nil
}
func projectOrderTabIndex(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	out := []any{}
	var ordinal int64
	e = htmlDocVisit(doc, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if htmlDocSkip(n) {
			return false, nil
		}
		if n.Type != html.ElementNode {
			return true, nil
		}
		ordinal++
		raw, has := selectAttrs(n)["tabindex"]
		if !has {
			return true, nil
		}
		if len(out) == 256 {
			return false, al.Reject(al.Limit)
		}
		if len(raw) > 6 {
			return false, al.Reject(al.Invalid)
		}
		index, e := strconv.ParseInt(raw, 10, 16)
		if e != nil || strconv.FormatInt(index, 10) != raw {
			return false, al.Reject(al.Invalid)
		}
		band := "zero"
		if index > 0 {
			band = "positive"
		} else if index < 0 {
			band = "negative"
		}
		out = append(out, al.Inputs{"element_ordinal": ordinal, "tag": n.Data, "tabindex": index, "band": band})
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
func auditOrderXMLChildren(ctx context.Context, in al.Inputs) (any, error) {
	root, e := parseBoundedXMLProfileContext(ctx, in["text"].(string), true, false)
	if e != nil {
		return nil, e
	}
	parent, e := xmlQueryName(in["parent"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	raw := in["expected"].([]any)
	if len(raw) > 128 {
		return nil, al.Reject(al.Limit)
	}
	expected := make([]xml.Name, len(raw))
	for i, v := range raw {
		n, e := xmlQueryName(v.(al.Inputs))
		if e != nil {
			return nil, e
		}
		expected[i] = n
	}
	nodes := []*xn{root}
	var ordinal int64
	out := []any{}
	for len(nodes) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n := nodes[len(nodes)-1]
		nodes = nodes[:len(nodes)-1]
		ordinal++
		if n.name == parent {
			if len(out) == 128 || len(n.kids) > 128 {
				return nil, al.Reject(al.Limit)
			}
			mismatches := []any{}
			for i := 0; i < max(len(n.kids), len(expected)); i++ {
				if i >= len(n.kids) || i >= len(expected) || n.kids[i].name != expected[i] {
					mismatches = append(mismatches, int64(i+1))
				}
			}
			out = append(out, al.Inputs{"element_ordinal": ordinal, "child_count": int64(len(n.kids)), "mismatch_ordinals": mismatches})
		}
		for i := len(n.kids) - 1; i >= 0; i-- {
			nodes = append(nodes, n.kids[i])
		}
	}
	return out, nil
}
