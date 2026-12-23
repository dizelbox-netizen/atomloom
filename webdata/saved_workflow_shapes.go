package webdata

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerSavedWorkflowShapes(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"html.project_authored_autocomplete_sections", al.Ports{"html": al.String}, al.Records, projectWorkflowAutocomplete},
		{"html.audit_authored_aria_ownership", al.Ports{"html": al.String}, al.Object, auditWorkflowOwnership},
		{"http.audit_saved_preflight_methods_headers", al.Ports{"method": al.String, "requested_headers": al.Array, "allowed_methods": al.Array, "allowed_headers": al.Array}, al.Object, auditWorkflowPreflight},
		{"api.project_saved_json_patch_footprint", al.Ports{"text": al.String}, al.Records, projectWorkflowPatch},
		{"openapi.project_saved_schema_composition", al.Ports{"text": al.String, "name": al.String}, al.Records, projectWorkflowSchema},
		{"xml.project_effective_space_policy", al.Ports{"text": al.String}, al.Records, projectWorkflowXMLSpace},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}

func workflowDOMWalk(ctx context.Context, root *html.Node, f func(*html.Node) (bool, error)) error {
	return htmlDocVisit(root, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if htmlDocSkip(n) {
			return false, nil
		}
		if n.Type != html.ElementNode {
			return true, nil
		}
		return f(n)
	})
}
func workflowHTMLTokens(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' })
}
func workflowClean(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, '\uFFFD') && strings.IndexFunc(s, unicode.IsControl) < 0
}

func projectWorkflowAutocomplete(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	groups := map[string]int64{}
	out := []any{}
	e = workflowDOMWalk(ctx, doc, func(n *html.Node) (bool, error) {
		if n.Data != "input" && n.Data != "select" && n.Data != "textarea" {
			return true, nil
		}
		raw, found := selectAttrs(n)["autocomplete"]
		if !found {
			return true, nil
		}
		if len(raw) > 256 || len(out) == 128 {
			return false, al.Reject(al.Limit)
		}
		for i := range len(raw) {
			if raw[i] >= 128 {
				return false, al.Reject(al.Invalid)
			}
		}
		a := workflowHTMLTokens(strings.ToLower(raw))
		if len(a) == 0 {
			return false, al.Reject(al.Invalid)
		}
		field, mode, contact := "", "", ""
		var group any
		if len(a) == 1 && (a[0] == "on" || a[0] == "off") {
			field = a[0]
		} else {
			if strings.HasPrefix(a[0], "section-") {
				k := a[0][8:]
				if len(k) == 0 || len(k) > 32 {
					return false, al.Reject(al.Invalid)
				}
				for i := range len(k) {
					if (k[i] < 'a' || k[i] > 'z') && (k[i] < '0' || k[i] > '9') {
						return false, al.Reject(al.Invalid)
					}
				}
				if groups[k] == 0 {
					groups[k] = int64(len(groups) + 1)
				}
				group = groups[k]
				a = a[1:]
			}
			if len(a) > 0 && (a[0] == "shipping" || a[0] == "billing") {
				mode = a[0]
				a = a[1:]
			}
			if len(a) > 0 && (a[0] == "home" || a[0] == "work" || a[0] == "mobile" || a[0] == "fax" || a[0] == "pager") {
				contact = a[0]
				a = a[1:]
			}
			if len(a) != 1 {
				return false, al.Reject(al.Invalid)
			}
			field = a[0]
			switch field {
			case "email", "tel", "tel-national", "tel-country-code", "impp":
			case "name", "given-name", "family-name", "organization", "street-address", "address-line1", "address-line2", "address-level1", "address-level2", "country", "country-name", "postal-code":
				if contact != "" {
					return false, al.Reject(al.Invalid)
				}
			default:
				return false, al.Reject(al.Invalid)
			}
		}
		out = append(out, al.Inputs{"ordinal": int64(len(out) + 1), "tag": n.Data, "section_ordinal": group, "address_mode": mode, "contact_mode": contact, "field": field})
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}

func auditWorkflowOwnership(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	ids := map[string]int64{}
	elements := []*html.Node{}
	e = workflowDOMWalk(ctx, doc, func(n *html.Node) (bool, error) {
		elements = append(elements, n)
		if id := htmlDocAttr(n, "id"); id != "" {
			if _, exists := ids[id]; exists {
				ids[id] = -1
			} else {
				ids[id] = int64(len(elements))
			}
		}
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	edges := []any{}
	parents := map[int64]int64{}
	for i, n := range elements {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		raw := htmlDocAttr(n, "aria-owns")
		if len(raw) > 4096 {
			return nil, al.Reject(al.Limit)
		}
		tokens := workflowHTMLTokens(raw)
		if len(tokens) > 64 {
			return nil, al.Reject(al.Limit)
		}
		src := int64(i + 1)
		seen := map[string]bool{}
		for _, id := range tokens {
			if len(id) > 256 {
				return nil, al.Reject(al.Limit)
			}
			if !workflowClean(id) || strings.IndexFunc(id, unicode.IsSpace) >= 0 {
				return nil, al.Reject(al.Invalid)
			}
			dst := ids[id]
			if seen[id] || dst < 0 || (dst != 0 && parents[dst] != 0) {
				return nil, al.Reject(al.Conflict)
			}
			seen[id] = true
			if len(edges) == 256 {
				return nil, al.Reject(al.Limit)
			}
			var target any
			if dst != 0 {
				target = dst
				parents[dst] = src
			}
			edges = append(edges, al.Inputs{"owner_ordinal": src, "target_ordinal": target})
		}
	}
	var cycle bool
	done := map[int64]bool{}
	for start := range parents {
		chain := []int64{}
		visiting := map[int64]bool{}
		for node := start; node != 0 && !done[node]; node = parents[node] {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if visiting[node] {
				cycle = true
				break
			}
			visiting[node] = true
			chain = append(chain, node)
		}
		for _, node := range chain {
			done[node] = true
		}
	}
	return al.Inputs{"edges": edges, "has_explicit_cycle": cycle}, nil
}

func workflowHeaderName(s string) bool {
	if s == "" || len(s) > 128 {
		return false
	}
	for i := range len(s) {
		if !linkHeaderTchar(s[i]) {
			return false
		}
	}
	return true
}
func auditWorkflowPreflight(ctx context.Context, in al.Inputs) (any, error) {
	requested, methods, headers := in["requested_headers"].([]any), in["allowed_methods"].([]any), in["allowed_headers"].([]any)
	if len(requested) > 128 || len(methods) > 32 || len(headers) > 128 {
		return nil, al.Reject(al.Limit)
	}
	method := in["method"].(string)
	if !workflowHeaderName(method) || method == "*" {
		return nil, al.Reject(al.Invalid)
	}
	collect := func(a []any, fold bool) (map[string]bool, error) {
		out := map[string]bool{}
		for _, v := range a {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			s, ok := v.(string)
			if !ok || !workflowHeaderName(s) || s == "*" {
				return nil, al.Reject(al.Invalid)
			}
			if fold {
				s = strings.ToLower(s)
			}
			if out[s] {
				return nil, al.Reject(al.Conflict)
			}
			out[s] = true
		}
		return out, nil
	}
	allow, e := collect(methods, false)
	if e != nil {
		return nil, e
	}
	names, e := collect(headers, true)
	if e != nil {
		return nil, e
	}
	if _, e = collect(requested, true); e != nil {
		return nil, e
	}
	missing := []any{}
	for i, v := range requested {
		if !names[strings.ToLower(v.(string))] {
			missing = append(missing, int64(i+1))
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"method_listed": allow[method], "missing_requested_header_ordinals": missing}, nil
}

func workflowPointer(v any) ([]string, error) {
	p, ok := v.(string)
	if !ok || !workflowClean(p) {
		return nil, al.Reject(al.Invalid)
	}
	if len(p) > 2048 {
		return nil, al.Reject(al.Limit)
	}
	if p == "" {
		return []string{}, nil
	}
	if p[0] != '/' {
		return nil, al.Reject(al.Invalid)
	}
	a := strings.Split(p[1:], "/")
	if len(a) > 64 {
		return nil, al.Reject(al.Limit)
	}
	for _, token := range a {
		for i := 0; i < len(token); i++ {
			if token[i] == '~' {
				i++
				if i == len(token) || (token[i] != '0' && token[i] != '1') {
					return nil, al.Reject(al.Invalid)
				}
			}
		}
	}
	// Canonical RFC 6901 escaping is injective; equality of encoded tokens
	// is equality of decoded tokens. Do not print the tokens.
	return a, nil
}

func projectWorkflowPatch(ctx context.Context, in al.Inputs) (any, error) {
	s := in["text"].(string)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(s) > 256<<10 {
		return nil, al.Reject(al.Limit)
	}
	v, e := al.Decode([]byte(s))
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	rows, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > 128 {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		op, ok := r["op"].(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		dst, e := workflowPointer(r["path"])
		if e != nil {
			return nil, e
		}
		var source, common any
		switch op {
		case "add", "replace", "test":
			if _, ok := r["value"]; !ok || len(r) != 3 {
				return nil, al.Reject(al.Invalid)
			}
		case "remove":
			if len(r) != 2 {
				return nil, al.Reject(al.Invalid)
			}
		case "move", "copy":
			if len(r) != 3 {
				return nil, al.Reject(al.Invalid)
			}
			src, e := workflowPointer(r["from"])
			if e != nil {
				return nil, e
			}
			n := 0
			for n < len(src) && n < len(dst) && src[n] == dst[n] {
				n++
			}
			if op == "move" && n == len(src) && len(src) < len(dst) {
				return nil, al.Reject(al.Invalid)
			}
			source, common = int64(len(src)), int64(n)
		default:
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, al.Inputs{"ordinal": int64(i + 1), "op": op, "target_depth": int64(len(dst)), "source_depth": source, "common_depth": common})
	}
	return out, nil
}

func projectWorkflowSchema(ctx context.Context, in al.Inputs) (any, error) {
	s, name := in["text"].(string), in["name"].(string)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(s) > 256<<10 || len(name) > 128 {
		return nil, al.Reject(al.Limit)
	}
	if name == "" {
		return nil, al.Reject(al.Invalid)
	}
	for _, c := range name {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '-' || c == '_') {
			return nil, al.Reject(al.Invalid)
		}
	}
	v, e := al.Decode([]byte(s))
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	doc, ok := v.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	version, ok := doc["openapi"].(string)
	if !ok || !openAPIDeclaredVersion(version) {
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
	root, found := schemas[name]
	if !found {
		return nil, al.Reject(al.Unavailable)
	}
	out := []any{}
	var visit func(any, int64, string, int64, int) error
	visit = func(value any, parent int64, relation string, branch int64, depth int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if depth > 16 || len(out) == 256 {
			return al.Reject(al.Limit)
		}
		var ref bool
		shape := "object"
		obj, isObj := value.(al.Inputs)
		if !isObj {
			b, ok := value.(bool)
			if !ok || !strings.HasPrefix(version, "3.1.") {
				return al.Reject(al.Invalid)
			}
			shape = "false"
			if b {
				shape = "true"
			}
		} else if v, present := obj["$ref"]; present {
			s, ok := v.(string)
			if !ok || s == "" || !workflowClean(s) {
				return al.Reject(al.Invalid)
			}
			if len(s) > 2048 {
				return al.Reject(al.Limit)
			}
			ref = true
		}
		position := int64(len(out) + 1)
		out = append(out, al.Inputs{"ordinal": position, "parent_ordinal": parent, "relation": relation, "branch_ordinal": branch, "shape": shape, "ref_present": ref})
		for _, rel := range []string{"allOf", "anyOf", "oneOf", "not"} {
			x, ok := obj[rel]
			if !ok {
				continue
			}
			if rel == "not" {
				if e := visit(x, position, rel, 1, depth+1); e != nil {
					return e
				}
				continue
			}
			a, ok := x.([]any)
			if !ok || len(a) == 0 {
				return al.Reject(al.Invalid)
			}
			if len(a) > 64 {
				return al.Reject(al.Limit)
			}
			for i, x := range a {
				if e := visit(x, position, rel, int64(i+1), depth+1); e != nil {
					return e
				}
			}
		}
		return nil
	}
	if e := visit(root, 0, "root", 0, 0); e != nil {
		return nil, e
	}
	return out, nil
}

func projectWorkflowXMLSpace(ctx context.Context, in al.Inputs) (any, error) {
	n, e := parseBoundedXMLProfileContext(ctx, in["text"].(string), true, false)
	if e != nil {
		return nil, e
	}
	type frame struct {
		node      *xn
		inherited string
		parent    int64
	}
	pending := []frame{{n, "default", 0}}
	out := []any{}
	for len(pending) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(out) == 512 {
			return nil, al.Reject(al.Limit)
		}
		f := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		mode := f.inherited
		var authored any
		for _, a := range f.node.a {
			if a.Name.Space == "http://www.w3.org/XML/1998/namespace" && a.Name.Local == "space" {
				if authored != nil {
					return nil, al.Reject(al.Conflict)
				}
				if a.Value != "default" && a.Value != "preserve" {
					return nil, al.Reject(al.Invalid)
				}
				mode, authored = a.Value, a.Value
			}
		}
		position := int64(len(out) + 1)
		out = append(out, al.Inputs{"ordinal": position, "parent_ordinal": f.parent, "mode": mode, "authored": authored})
		for i := len(f.node.kids) - 1; i >= 0; i-- {
			pending = append(pending, frame{f.node.kids[i], mode, position})
		}
	}
	return out, nil
}
