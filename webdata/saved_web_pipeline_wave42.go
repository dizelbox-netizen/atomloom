package webdata

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerWebPipelineWave42(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"api.compare_saved_jsonapi_resource_identities", al.Ports{"before": al.String, "after": al.String}, al.Object, compareResourceIDsWave42},
		{"api.audit_saved_graphql_fragment_type_coverage", al.Ports{"possible": al.Array, "covered": al.Array}, al.Object, auditFragmentCoverageWave42},
		{"html.project_authored_media_source_profiles", al.Ports{"html": al.String}, al.Records, projectMediaSourcesWave42},
		{"html.project_authored_role_token_inventory", al.Ports{"html": al.String}, al.Records, projectRoleTokensWave42},
		{"openapi.project_saved_array_parameter_profiles", al.Ports{"text": al.String, "method": al.String, "path": al.String}, al.Records, projectArrayParametersWave42},
		{"xml.audit_selected_child_attribute_uniqueness", al.Ports{"text": al.String, "parent": al.Object, "child": al.Object, "attribute": al.Object}, al.Records, auditChildKeyWave42},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func cleanTextWave42(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, '\uFFFD') && strings.IndexFunc(s, unicode.IsControl) < 0
}
func graphqlNameWave42(s string) bool {
	if s == "" || len(s) > 128 {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if !(c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || i > 0 && c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}
func compareResourceIDsWave42(ctx context.Context, in al.Inputs) (any, error) {
	type key struct{ typ, id string }
	parse := func(s string) ([]key, map[key]int64, error) {
		if ctx.Err() != nil {
			return nil, nil, al.Reject(al.Canceled)
		}
		if len(s) > 256<<10 {
			return nil, nil, al.Reject(al.Limit)
		}
		v, e := al.Decode([]byte(s))
		if e != nil {
			return nil, nil, al.Reject(al.CodeOf(e))
		}
		m, ok := v.(al.Inputs)
		if !ok {
			return nil, nil, al.Reject(al.Invalid)
		}
		if _, has := m["errors"]; has {
			return nil, nil, al.Reject(al.Invalid)
		}
		raw, has := m["data"]
		if !has {
			return nil, nil, al.Reject(al.Invalid)
		}
		rows, ok := raw.([]any)
		if !ok {
			return nil, nil, al.Reject(al.Invalid)
		}
		if len(rows) > 256 {
			return nil, nil, al.Reject(al.Limit)
		}
		ordered := []key{}
		index := map[key]int64{}
		for i, v := range rows {
			if ctx.Err() != nil {
				return nil, nil, al.Reject(al.Canceled)
			}
			r, ok := v.(al.Inputs)
			if !ok {
				return nil, nil, al.Reject(al.Invalid)
			}
			if _, has := r["lid"]; has {
				return nil, nil, al.Reject(al.Invalid)
			}
			t, x := r["type"].(string)
			id, y := r["id"].(string)
			if !x || !y || t == "" || id == "" || len(t) > 128 || len(id) > 256 || !cleanTextWave42(t) || !cleanTextWave42(id) {
				return nil, nil, al.Reject(al.Invalid)
			}
			k := key{t, id}
			if index[k] != 0 {
				return nil, nil, al.Reject(al.Conflict)
			}
			ordered = append(ordered, k)
			index[k] = int64(i + 1)
		}
		return ordered, index, nil
	}
	a, ai, e := parse(in["before"].(string))
	if e != nil {
		return nil, e
	}
	b, bi, e := parse(in["after"].(string))
	if e != nil {
		return nil, e
	}
	pairs, oldOnly, newOnly := []any{}, []any{}, []any{}
	for i, k := range a {
		if j := bi[k]; j > 0 {
			pairs = append(pairs, al.Inputs{"before_ordinal": int64(i + 1), "after_ordinal": j})
		} else {
			oldOnly = append(oldOnly, int64(i+1))
		}
	}
	for i, k := range b {
		if ai[k] == 0 {
			newOnly = append(newOnly, int64(i+1))
		}
	}
	return al.Inputs{"shared": pairs, "before_only": oldOnly, "after_only": newOnly}, nil
}
func auditFragmentCoverageWave42(ctx context.Context, in al.Inputs) (any, error) {
	parse := func(a []any) (map[string]int64, error) {
		if len(a) > 128 {
			return nil, al.Reject(al.Limit)
		}
		m := map[string]int64{}
		for i, v := range a {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			s, ok := v.(string)
			if !ok || !graphqlNameWave42(s) {
				return nil, al.Reject(al.Invalid)
			}
			if m[s] != 0 {
				return nil, al.Reject(al.Conflict)
			}
			m[s] = int64(i + 1)
		}
		return m, nil
	}
	possible, covered := in["possible"].([]any), in["covered"].([]any)
	p, e := parse(possible)
	if e != nil {
		return nil, e
	}
	c, e := parse(covered)
	if e != nil {
		return nil, e
	}
	missing, unknown := []any{}, []any{}
	var count int64
	for i, v := range possible {
		if c[v.(string)] == 0 {
			missing = append(missing, int64(i+1))
		} else {
			count++
		}
	}
	for i, v := range covered {
		if p[v.(string)] == 0 {
			unknown = append(unknown, int64(i+1))
		}
	}
	return al.Inputs{"covered_count": count, "missing_possible_ordinals": missing, "unlisted_covered_ordinals": unknown}, nil
}
func walkHTMLWave42(ctx context.Context, root *html.Node, f func(*html.Node) (bool, error)) error {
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
func projectMediaSourcesWave42(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	out := []any{}
	e = walkHTMLWave42(ctx, doc, func(n *html.Node) (bool, error) {
		if !htmlDocIs(n, "audio") && !htmlDocIs(n, "video") {
			return true, nil
		}
		if len(out) == 128 {
			return false, al.Reject(al.Limit)
		}
		_, src := selectAttrs(n)["src"]
		sources := []any{}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if ctx.Err() != nil {
				return false, al.Reject(al.Canceled)
			}
			if !htmlDocIs(c, "source") {
				continue
			}
			if len(sources) == 64 {
				return false, al.Reject(al.Limit)
			}
			a := selectAttrs(c)
			_, url := a["src"]
			_, media := a["media"]
			_, typ := a["type"]
			sources = append(sources, al.Inputs{"ordinal": int64(len(sources) + 1), "src_present": url, "media_present": media, "type_present": typ})
		}
		out = append(out, al.Inputs{"ordinal": int64(len(out) + 1), "tag": n.Data, "direct_src_present": src, "sources": sources})
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
func projectRoleTokensWave42(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	out := []any{}
	var ordinal int64
	e = walkHTMLWave42(ctx, doc, func(n *html.Node) (bool, error) {
		ordinal++
		raw, has := selectAttrs(n)["role"]
		if !has {
			return true, nil
		}
		if len(raw) > 512 || len(out) == 128 {
			return false, al.Reject(al.Limit)
		}
		parts := strings.FieldsFunc(raw, func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' })
		if len(parts) == 0 || len(parts) > 16 {
			return false, al.Reject(al.Invalid)
		}
		tokens := []any{}
		seen := map[string]bool{}
		for _, part := range parts {
			if len(part) > 64 {
				return false, al.Reject(al.Limit)
			}
			for i := range len(part) {
				b := part[i]
				if !(b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '-') {
					return false, al.Reject(al.Invalid)
				}
			}
			part = strings.ToLower(part)
			if seen[part] {
				return false, al.Reject(al.Conflict)
			}
			seen[part] = true
			tokens = append(tokens, part)
		}
		out = append(out, al.Inputs{"element_ordinal": ordinal, "tag": n.Data, "roles": tokens})
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
func projectArrayParametersWave42(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if _, e := openAPIDeclaredSelect(in); e != nil {
		return nil, e
	}
	raw, e := al.Decode([]byte(in["text"].(string)))
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	item := raw.(al.Inputs)["paths"].(al.Inputs)[in["path"].(string)].(al.Inputs)
	op := item[strings.ToLower(in["method"].(string))].(al.Inputs)
	type key struct{ name, loc string }
	ordered := []key{}
	resolved := map[key]al.Inputs{}
	for _, owner := range []al.Inputs{item, op} {
		raw, has := owner["parameters"]
		if !has {
			continue
		}
		a, ok := raw.([]any)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(a) > 128 {
			return nil, al.Reject(al.Limit)
		}
		seen := map[key]bool{}
		for _, v := range a {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			r, ok := v.(al.Inputs)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			if _, has := r["$ref"]; has {
				return nil, al.Reject(al.Invalid)
			}
			n, x := r["name"].(string)
			loc, y := r["in"].(string)
			if !x || !y || n == "" || len(n) > 128 || !cleanTextWave42(n) {
				return nil, al.Reject(al.Invalid)
			}
			switch loc {
			case "query", "path", "header", "cookie":
			default:
				return nil, al.Reject(al.Invalid)
			}
			k := key{n, loc}
			if loc == "header" {
				k.name = strings.ToLower(n)
			}
			if seen[k] {
				return nil, al.Reject(al.Conflict)
			}
			seen[k] = true
			if _, has := resolved[k]; !has {
				ordered = append(ordered, k)
			}
			resolved[k] = r
		}
	}
	if len(ordered) > 128 {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	for _, k := range ordered {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := resolved[k]
		schema, ok := r["schema"].(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if _, has := schema["$ref"]; has {
			return nil, al.Reject(al.Invalid)
		}
		if schema["type"] != "array" {
			continue
		}
		items, ok := schema["items"].(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		typ, ok := items["type"].(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		switch typ {
		case "string", "integer", "number", "boolean":
		default:
			return nil, al.Reject(al.Invalid)
		}
		if _, has := items["$ref"]; has {
			return nil, al.Reject(al.Invalid)
		}
		style := "simple"
		if k.loc == "query" || k.loc == "cookie" {
			style = "form"
		}
		if v, has := r["style"]; has {
			var ok bool
			style, ok = v.(string)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
		}
		valid := false
		switch k.loc {
		case "query":
			valid = style == "form" || style == "spaceDelimited" || style == "pipeDelimited"
		case "cookie":
			valid = style == "form"
		case "header":
			valid = style == "simple"
		case "path":
			valid = style == "simple" || style == "label" || style == "matrix"
		}
		if !valid {
			return nil, al.Reject(al.Invalid)
		}
		explode := style == "form"
		if v, has := r["explode"]; has {
			var ok bool
			explode, ok = v.(bool)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
		}
		out = append(out, al.Inputs{"name": r["name"], "in": k.loc, "item_type": typ, "style": style, "explode": explode})
	}
	return out, nil
}
func auditChildKeyWave42(ctx context.Context, in al.Inputs) (any, error) {
	root, e := parseBoundedXMLProfileContext(ctx, in["text"].(string), true, false)
	if e != nil {
		return nil, e
	}
	parent, e := xmlQueryName(in["parent"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	child, e := xmlQueryName(in["child"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	attr, e := xmlQueryName(in["attribute"].(al.Inputs))
	if e != nil {
		return nil, e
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
			if len(out) == 128 {
				return nil, al.Reject(al.Limit)
			}
			seen := map[string]int64{}
			duplicates, missing := []any{}, []any{}
			var count int64
			for _, c := range n.kids {
				if ctx.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				if c.name != child {
					continue
				}
				count++
				if count > 256 {
					return nil, al.Reject(al.Limit)
				}
				var value string
				var found bool
				for _, a := range c.a {
					if a.Name == attr {
						value = a.Value
						found = true
						break
					}
				}
				if !found {
					missing = append(missing, count)
					continue
				}
				if len(value) > 512 || !cleanTextWave42(value) {
					return nil, al.Reject(al.Invalid)
				}
				if j := seen[value]; j > 0 {
					duplicates = append(duplicates, al.Inputs{"first_child_ordinal": j, "duplicate_child_ordinal": count})
				} else {
					seen[value] = count
				}
			}
			out = append(out, al.Inputs{"element_ordinal": ordinal, "selected_children": count, "missing_ordinals": missing, "duplicates": duplicates})
		}
		for i := len(n.kids) - 1; i >= 0; i-- {
			nodes = append(nodes, n.kids[i])
		}
	}
	return out, nil
}
