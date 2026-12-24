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

func registerSavedWebDeclarations(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"html.project_select_optgroup_ranges", al.Ports{"html": al.String, "select_id": al.String}, al.Records, projectDeclarationOptions},
		{"html.project_authored_image_dimensions", al.Ports{"html": al.String}, al.Records, projectDeclarationImages},
		{"openapi.project_saved_parameter_serialization", al.Ports{"text": al.String, "method": al.String, "path": al.String}, al.Records, projectDeclarationSerialization},
		{"openapi.project_named_scalar_enum", al.Ports{"text": al.String, "name": al.String}, al.Object, projectDeclarationEnum},
		{"http.project_saved_csp_directive_shape", al.Ports{"values": al.Array}, al.Records, projectDeclarationCSP},
		{"http.audit_saved_age_progression", al.Ports{"observations": al.Records}, al.Records, auditDeclarationAge},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func declarationHTMLWalk(ctx context.Context, node *html.Node, f func(*html.Node) (bool, error)) error {
	return htmlDocVisit(node, func(n *html.Node) (bool, error) {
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
func declarationClean(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, '\uFFFD') && strings.IndexFunc(s, unicode.IsControl) < 0
}
func projectDeclarationOptions(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	selected, e := savedUniqueBrowserElement(ctx, doc, in["select_id"].(string))
	if e != nil {
		return nil, e
	}
	if !htmlDocIs(selected, "select") {
		return nil, al.Reject(al.Invalid)
	}
	out := []any{}
	var count int64
	e = declarationHTMLWalk(ctx, selected, func(n *html.Node) (bool, error) {
		if htmlDocIs(n, "select") {
			return false, nil
		}
		if htmlDocIs(n, "option") {
			count++
			if count > 512 {
				return false, al.Reject(al.Limit)
			}
			return false, nil
		}
		if !htmlDocIs(n, "optgroup") {
			return true, nil
		}
		if len(out) == 128 {
			return false, al.Reject(al.Limit)
		}
		start := count
		e := declarationHTMLWalk(ctx, n, func(c *html.Node) (bool, error) {
			if htmlDocIs(c, "optgroup") || htmlDocIs(c, "select") {
				return false, al.Reject(al.Invalid)
			}
			if htmlDocIs(c, "option") {
				count++
				if count > 512 {
					return false, al.Reject(al.Limit)
				}
				return false, nil
			}
			return true, nil
		})
		if e != nil {
			return false, e
		}
		a := selectAttrs(n)
		_, disabled := a["disabled"]
		label := a["label"]
		if len(label) > 1024 || !declarationClean(label) {
			return false, al.Reject(al.Invalid)
		}
		out = append(out, al.Inputs{"ordinal": int64(len(out) + 1), "label": label, "disabled_authored": disabled, "start": start, "end_exclusive": count})
		return false, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
func projectDeclarationImages(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	out := []any{}
	e = declarationHTMLWalk(ctx, doc, func(n *html.Node) (bool, error) {
		if !htmlDocIs(n, "img") {
			return true, nil
		}
		if len(out) == 256 {
			return false, al.Reject(al.Limit)
		}
		a := selectAttrs(n)
		r := al.Inputs{"ordinal": int64(len(out) + 1), "width": nil, "height": nil}
		for _, k := range []string{"width", "height"} {
			if s, has := a[k]; has {
				if len(s) > 5 {
					return false, al.Reject(al.Invalid)
				}
				x, e := strconv.ParseInt(s, 10, 64)
				if e != nil || x < 0 || x > 32767 || strconv.FormatInt(x, 10) != s {
					return false, al.Reject(al.Invalid)
				}
				r[k] = x
			}
		}
		out = append(out, r)
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
func projectDeclarationSerialization(ctx context.Context, in al.Inputs) (any, error) {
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
	type key struct{ name, location string }
	indexes := map[key]int{}
	out := []any{}
	for level, owner := range []al.Inputs{item, op} {
		v, ok := owner["parameters"]
		if !ok {
			continue
		}
		a, ok := v.([]any)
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
			if _, ref := r["$ref"]; ref {
				return nil, al.Reject(al.Invalid)
			}
			if _, content := r["content"]; content {
				return nil, al.Reject(al.Invalid)
			}
			name, x := r["name"].(string)
			loc, y := r["in"].(string)
			if !x || !y || name == "" || len(name) > 128 || !declarationClean(name) {
				return nil, al.Reject(al.Invalid)
			}
			k := key{name, loc}
			if loc == "header" {
				k.name = strings.ToLower(name)
			}
			if seen[k] {
				return nil, al.Reject(al.Conflict)
			}
			seen[k] = true
			style := ""
			switch loc {
			case "query", "cookie":
				style = "form"
			case "path", "header":
				style = "simple"
			default:
				return nil, al.Reject(al.Invalid)
			}
			if v, has := r["style"]; has {
				var ok bool
				style, ok = v.(string)
				if !ok {
					return nil, al.Reject(al.Invalid)
				}
			}
			valid := false
			switch loc {
			case "query":
				valid = style == "form" || style == "spaceDelimited" || style == "pipeDelimited" || style == "deepObject"
			case "cookie":
				valid = style == "form"
			case "path":
				valid = style == "simple" || style == "label" || style == "matrix"
			case "header":
				valid = style == "simple"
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
			row := al.Inputs{"name": name, "in": loc, "style": style, "explode": explode, "source": map[bool]string{true: "operation", false: "path_item"}[level == 1]}
			if index, exists := indexes[k]; exists {
				out[index] = row
			} else {
				if len(out) == 128 {
					return nil, al.Reject(al.Limit)
				}
				indexes[k] = len(out)
				out = append(out, row)
			}
		}
	}
	return out, nil
}
func projectDeclarationEnum(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	text, name := in["text"].(string), in["name"].(string)
	if len(text) > 256<<10 || len(name) > 128 {
		return nil, al.Reject(al.Limit)
	}
	if name == "" || !declarationClean(name) {
		return nil, al.Reject(al.Invalid)
	}
	v, e := al.Decode([]byte(text))
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	root, ok := v.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	version, ok := root["openapi"].(string)
	if !ok || !openAPIDeclaredVersion(version) {
		return nil, al.Reject(al.Version)
	}
	c, ok := root["components"].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	schemas, ok := c["schemas"].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	r, ok := schemas[name].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Unavailable)
	}
	if len(r) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	kind, ok := r["type"].(string)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	switch kind {
	case "string", "integer", "boolean":
	default:
		return nil, al.Reject(al.Invalid)
	}
	a, ok := r["enum"].([]any)
	if !ok || len(a) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > 128 {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	seen := map[any]bool{}
	for _, v := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		switch x := v.(type) {
		case string:
			if kind != "string" || len(x) > 1024 || !declarationClean(x) {
				return nil, al.Reject(al.Invalid)
			}
		case int64:
			if kind != "integer" {
				return nil, al.Reject(al.Invalid)
			}
		case bool:
			if kind != "boolean" {
				return nil, al.Reject(al.Invalid)
			}
		default:
			return nil, al.Reject(al.Invalid)
		}
		if seen[v] {
			return nil, al.Reject(al.Conflict)
		}
		seen[v] = true
		out = append(out, v)
	}
	return al.Inputs{"type": kind, "values": out}, nil
}
func projectDeclarationCSP(ctx context.Context, in al.Inputs) (any, error) {
	a := in["values"].([]any)
	if len(a) > 16 {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	for i, v := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s, ok := v.(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(s) > 8192 {
			return nil, al.Reject(al.Limit)
		}
		for j := range len(s) {
			if s[j] != '\t' && (s[j] < ' ' || s[j] > '~') || s[j] == ',' {
				return nil, al.Reject(al.Invalid)
			}
		}
		seen := map[string]bool{}
		for part := range strings.SplitSeq(s, ";") {
			tokens := strings.Fields(part)
			if len(tokens) == 0 {
				continue
			}
			name := strings.ToLower(tokens[0])
			if len(name) > 64 || len(tokens) > 129 {
				return nil, al.Reject(al.Limit)
			}
			for j := range len(name) {
				b := name[j]
				if !(b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '-') {
					return nil, al.Reject(al.Invalid)
				}
			}
			switch name {
			case "default-src", "script-src", "style-src", "img-src", "font-src", "connect-src", "media-src", "object-src", "child-src", "frame-src", "worker-src", "manifest-src", "base-uri", "form-action", "frame-ancestors", "sandbox", "report-uri", "report-to", "upgrade-insecure-requests", "block-all-mixed-content":
			default:
				return nil, al.Reject(al.Invalid)
			}
			if len(out) == 256 {
				return nil, al.Reject(al.Limit)
			}
			out = append(out, al.Inputs{"field_ordinal": int64(i + 1), "directive": name, "value_token_count": int64(len(tokens) - 1), "repeated": seen[name]})
			seen[name] = true
		}
	}
	return out, nil
}
func auditDeclarationAge(ctx context.Context, in al.Inputs) (any, error) {
	a := in["observations"].([]any)
	if len(a) > 256 {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	var lastTick, lastAge int64
	for i, v := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		tick, x := r["tick"].(int64)
		age, y := r["age"].(int64)
		if !x || !y || tick < 0 || age < 0 || i > 0 && tick <= lastTick {
			return nil, al.Reject(al.Invalid)
		}
		relation := "initial"
		if i > 0 {
			elapsed := tick - lastTick
			switch {
			case age < lastAge:
				relation = "decrease"
			case age-lastAge < elapsed:
				relation = "slower"
			case age-lastAge == elapsed:
				relation = "equal_elapsed"
			default:
				relation = "faster"
			}
		}
		out = append(out, al.Inputs{"ordinal": int64(i + 1), "relation": relation})
		lastTick, lastAge = tick, age
	}
	return out, nil
}
