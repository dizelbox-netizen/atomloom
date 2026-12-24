package webdata

import (
	"context"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerSavedWebStructures(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"http.project_saved_har_size_accounting", al.Ports{"text": al.String}, al.Object, projectStructureHAR},
		{"api.project_saved_graphql_field_deprecations", al.Ports{"text": al.String}, al.Records, projectStructureDeprecated},
		{"api.audit_saved_graphql_page_overlap", al.Ports{"before": al.Array, "after": al.Array}, al.Object, auditStructurePageOverlap},
		{"html.project_authored_radio_groups", al.Ports{"html": al.String, "form_id": al.String}, al.Records, projectStructureRadio},
		{"xml.project_selected_leaf_int64", al.Ports{"text": al.String, "name": al.Object}, al.Records, projectStructureXMLInt},
		{"openapi.project_named_additional_properties_profile", al.Ports{"text": al.String, "name": al.String}, al.Object, projectStructureAdditional},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func structureWebClean(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, '\uFFFD') && strings.IndexFunc(s, unicode.IsControl) < 0
}
func structureGraphQLName(s string) bool {
	if len(s) == 0 || len(s) > 128 {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || i > 0 && c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}
func structureJSON(ctx context.Context, in al.Inputs) (al.Inputs, error) {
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
func projectStructureHAR(ctx context.Context, in al.Inputs) (any, error) {
	m, e := structureJSON(ctx, in)
	if e != nil {
		return nil, e
	}
	totals := al.Inputs{}
	for _, side := range []string{"request", "response"} {
		r, ok := m[side].(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		h, a := r["headersSize"].(int64)
		b, z := r["bodySize"].(int64)
		if !a || !z || h < -1 || b < -1 {
			return nil, al.Reject(al.Invalid)
		}
		var total any
		if h >= 0 && b >= 0 {
			if h > int64(^uint64(0)>>1)-b {
				return nil, al.Reject(al.Limit)
			}
			total = h + b
		}
		totals[side+"_total"] = total
		if side == "response" {
			content, ok := r["content"].(al.Inputs)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			size, ok := content["size"].(int64)
			if !ok || size < 0 {
				return nil, al.Reject(al.Invalid)
			}
			var decodedDelta any
			if b >= 0 {
				decodedDelta = size - b
			}
			totals["response_content_minus_body"] = decodedDelta
			var matches any
			if raw, has := content["compression"]; has {
				n, ok := raw.(int64)
				if !ok {
					return nil, al.Reject(al.Invalid)
				}
				if b >= 0 {
					matches = size-b == n
				}
			}
			totals["compression_matches"] = matches
		}
	}
	return totals, nil
}
func projectStructureDeprecated(ctx context.Context, in al.Inputs) (any, error) {
	m, e := structureJSON(ctx, in)
	if e != nil {
		return nil, e
	}
	if m["kind"] != "OBJECT" && m["kind"] != "INTERFACE" {
		return nil, al.Reject(al.Invalid)
	}
	rows, ok := m["fields"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > 256 {
		return nil, al.Reject(al.Limit)
	}
	seen := map[string]bool{}
	out := []any{}
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := v.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		name, x := r["name"].(string)
		deprecated, y := r["isDeprecated"].(bool)
		if !x || !y || !structureGraphQLName(name) {
			return nil, al.Reject(al.Invalid)
		}
		if seen[name] {
			return nil, al.Reject(al.Conflict)
		}
		seen[name] = true
		reason, has := r["deprecationReason"]
		has = has && reason != nil
		if has {
			s, ok := reason.(string)
			if !ok || len(s) > 2048 {
				return nil, al.Reject(al.Invalid)
			}
		}
		nargs, hasArgs := r["args"]
		var count any
		if hasArgs {
			a, ok := nargs.([]any)
			if !ok || len(a) > 128 {
				return nil, al.Reject(al.Invalid)
			}
			count = int64(len(a))
		}
		out = append(out, al.Inputs{"ordinal": int64(i + 1), "field": name, "deprecated": deprecated, "reason_present": has, "argument_count": count})
	}
	return out, nil
}
func auditStructurePageOverlap(ctx context.Context, in al.Inputs) (any, error) {
	parse := func(a []any) (map[string]int64, error) {
		if len(a) > 256 {
			return nil, al.Reject(al.Limit)
		}
		out := map[string]int64{}
		for i, v := range a {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			s, ok := v.(string)
			if !ok || s == "" || !structureWebClean(s) || len(s) > 512 {
				return nil, al.Reject(al.Invalid)
			}
			if out[s] != 0 {
				return nil, al.Reject(al.Conflict)
			}
			out[s] = int64(i + 1)
		}
		return out, nil
	}
	before, after := in["before"].([]any), in["after"].([]any)
	a, e := parse(before)
	if e != nil {
		return nil, e
	}
	b, e := parse(after)
	if e != nil {
		return nil, e
	}
	pairs, oldOnly, newOnly := []any{}, []any{}, []any{}
	for i, v := range before {
		j := b[v.(string)]
		if j == 0 {
			oldOnly = append(oldOnly, int64(i+1))
		} else {
			pairs = append(pairs, al.Inputs{"before_ordinal": int64(i + 1), "after_ordinal": j})
		}
	}
	for i, v := range after {
		if a[v.(string)] == 0 {
			newOnly = append(newOnly, int64(i+1))
		}
	}
	return al.Inputs{"shared": pairs, "before_only": oldOnly, "after_only": newOnly}, nil
}
func projectStructureRadio(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	id := in["form_id"].(string)
	selected, e := savedUniqueBrowserElement(ctx, doc, id)
	if e != nil {
		return nil, e
	}
	if !htmlDocIs(selected, "form") {
		return nil, al.Reject(al.Invalid)
	}
	groups := map[string]int{}
	out := []any{}
	var count int64
	e = htmlDocVisit(doc, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if htmlDocSkip(n) {
			return false, nil
		}
		if !htmlDocIs(n, "input") {
			return true, nil
		}
		a := selectAttrs(n)
		if strings.ToLower(a["type"]) != "radio" {
			return true, nil
		}
		owner := false
		if explicit, has := a["form"]; has {
			owner = explicit == id
		} else {
			for p := n.Parent; p != nil; p = p.Parent {
				if htmlDocIs(p, "form") {
					owner = p == selected
					break
				}
			}
		}
		if !owner {
			return true, nil
		}
		name := a["name"]
		if name == "" {
			return true, nil
		}
		if len(name) > 256 || !structureWebClean(name) {
			return false, al.Reject(al.Invalid)
		}
		count++
		if count > 512 {
			return false, al.Reject(al.Limit)
		}
		j := groups[name]
		if j == 0 {
			if len(out) == 128 {
				return false, al.Reject(al.Limit)
			}
			j = len(out) + 1
			groups[name] = j
			out = append(out, al.Inputs{"group_ordinal": int64(j), "members": int64(0), "checked_authored": int64(0), "required_authored": int64(0)})
		}
		r := out[j-1].(al.Inputs)
		r["members"] = r["members"].(int64) + 1
		if _, has := a["checked"]; has {
			r["checked_authored"] = r["checked_authored"].(int64) + 1
		}
		if _, has := a["required"]; has {
			r["required_authored"] = r["required_authored"].(int64) + 1
		}
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
func projectStructureXMLInt(ctx context.Context, in al.Inputs) (any, error) {
	root, e := parseBoundedXMLProfileContext(ctx, in["text"].(string), true, false)
	if e != nil {
		return nil, e
	}
	name, e := xmlQueryName(in["name"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	pending := []*xn{root}
	var ordinal int64
	out := []any{}
	for len(pending) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		ordinal++
		if n.name == name {
			if len(out) == 256 {
				return nil, al.Reject(al.Limit)
			}
			s := strings.Trim(n.text.String(), " \r\n\t")
			if len(n.kids) != 0 || len(s) > 20 {
				return nil, al.Reject(al.Invalid)
			}
			value, e := strconv.ParseInt(s, 10, 64)
			if e != nil || strconv.FormatInt(value, 10) != s {
				return nil, al.Reject(al.Invalid)
			}
			out = append(out, al.Inputs{"element_ordinal": ordinal, "value": value})
		}
		for i := len(n.kids) - 1; i >= 0; i-- {
			pending = append(pending, n.kids[i])
		}
	}
	return out, nil
}
func projectStructureAdditional(ctx context.Context, in al.Inputs) (any, error) {
	m, e := structureJSON(ctx, in)
	if e != nil {
		return nil, e
	}
	version, ok := m["openapi"].(string)
	if !ok || !openAPIDeclaredVersion(version) {
		return nil, al.Reject(al.Version)
	}
	comps, ok := m["components"].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	schemas, ok := comps["schemas"].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	name := in["name"].(string)
	if name == "" || len(name) > 128 || !structureWebClean(name) {
		return nil, al.Reject(al.Invalid)
	}
	r, ok := schemas[name].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Unavailable)
	}
	if r["type"] != "object" {
		return nil, al.Reject(al.Invalid)
	}
	if _, ref := r["$ref"]; ref {
		return nil, al.Reject(al.Invalid)
	}
	raw, has := r["additionalProperties"]
	if !has {
		return al.Inputs{"declared": false, "mode": "allow", "value_type": nil}, nil
	}
	var mode string
	var kind any
	switch x := raw.(type) {
	case bool:
		mode = "forbid"
		if x {
			mode = "allow"
		}
	case al.Inputs:
		if len(x) != 1 {
			return nil, al.Reject(al.Invalid)
		}
		t, ok := x["type"].(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		switch t {
		case "string", "boolean", "integer", "number", "object", "array":
		default:
			return nil, al.Reject(al.Invalid)
		}
		mode = "typed"
		kind = t
	default:
		return nil, al.Reject(al.Invalid)
	}
	return al.Inputs{"declared": true, "mode": mode, "value_type": kind}, nil
}
