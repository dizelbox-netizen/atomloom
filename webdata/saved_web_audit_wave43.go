package webdata

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerWebAuditWave43(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"http.audit_saved_har_timing_total", al.Ports{"text": al.String}, al.Records, auditHARTotalWave43},
		{"api.project_saved_graphql_argument_deprecations", al.Ports{"text": al.String}, al.Records, projectArgumentDeprecatedWave43},
		{"openapi.project_saved_operation_callback_shapes", al.Ports{"text": al.String, "method": al.String, "path": al.String}, al.Records, projectCallbacksWave43},
		{"html.project_authored_aria_expanded_bindings", al.Ports{"html": al.String}, al.Records, projectExpandedWave43},
		{"html.project_authored_form_method_profiles", al.Ports{"html": al.String}, al.Records, projectFormMethodWave43},
		{"xml.project_selected_leaf_civil_dates", al.Ports{"text": al.String, "name": al.Object}, al.Records, projectCivilDatesWave43},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func cleanTextWave43(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, '\uFFFD') && strings.IndexFunc(s, unicode.IsControl) < 0
}
func gqlNameWave43(s string) bool {
	if s == "" || len(s) > 128 {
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
func jsonObjectWave43(ctx context.Context, in al.Inputs) (al.Inputs, error) {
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
func auditHARTotalWave43(ctx context.Context, in al.Inputs) (any, error) {
	v, e := projectSavedHARTimings(ctx, in)
	if e != nil {
		return nil, e
	}
	out := []any{}
	for _, raw := range v.([]any) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		p := r["phases_ms"].(al.Inputs)
		sum, omitted := int64(0), int64(0)
		for _, k := range []string{"blocked", "dns", "connect", "send", "wait", "receive"} {
			if p[k] == nil {
				omitted++
				continue
			}
			n := p[k].(int64)
			if n > int64(^uint64(0)>>1)-sum {
				return nil, al.Reject(al.Limit)
			}
			sum += n
		}
		var sslWithin any
		if p["ssl"] != nil && p["connect"] != nil {
			sslWithin = p["ssl"].(int64) <= p["connect"].(int64)
		}
		out = append(out, al.Inputs{"ordinal": r["ordinal"], "sum_without_ssl": sum, "total_matches": sum == r["total_ms"], "omitted_phase_count": omitted, "ssl_within_connect": sslWithin})
	}
	return out, nil
}
func projectArgumentDeprecatedWave43(ctx context.Context, in al.Inputs) (any, error) {
	m, e := jsonObjectWave43(ctx, in)
	if e != nil {
		return nil, e
	}
	if m["kind"] != "OBJECT" && m["kind"] != "INTERFACE" {
		return nil, al.Reject(al.Invalid)
	}
	fields, ok := m["fields"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(fields) > 128 {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	seenFields := map[string]bool{}
	for i, v := range fields {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		f, ok := v.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		name, ok := f["name"].(string)
		if !ok || !gqlNameWave43(name) {
			return nil, al.Reject(al.Invalid)
		}
		if seenFields[name] {
			return nil, al.Reject(al.Conflict)
		}
		seenFields[name] = true
		args, ok := f["args"].([]any)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(args) > 128 {
			return nil, al.Reject(al.Limit)
		}
		seen := map[string]bool{}
		for j, v := range args {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			a, ok := v.(al.Inputs)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			n, ok := a["name"].(string)
			if !ok || !gqlNameWave43(n) {
				return nil, al.Reject(al.Invalid)
			}
			if seen[n] {
				return nil, al.Reject(al.Conflict)
			}
			seen[n] = true
			var deprecated any
			if raw, has := a["isDeprecated"]; has {
				b, ok := raw.(bool)
				if !ok {
					return nil, al.Reject(al.Invalid)
				}
				deprecated = b
			}
			var reason any
			if raw, has := a["deprecationReason"]; has {
				if raw != nil {
					s, ok := raw.(string)
					if !ok || len(s) > 2048 {
						return nil, al.Reject(al.Invalid)
					}
				}
				reason = raw != nil
			}
			if len(out) == 512 {
				return nil, al.Reject(al.Limit)
			}
			out = append(out, al.Inputs{"field_ordinal": int64(i + 1), "argument_ordinal": int64(j + 1), "field": name, "argument": n, "deprecated": deprecated, "reason_present": reason})
		}
	}
	return out, nil
}
func projectCallbacksWave43(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if _, e := openAPIDeclaredSelect(in); e != nil {
		return nil, e
	}
	v, e := al.Decode([]byte(in["text"].(string)))
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	op := v.(al.Inputs)["paths"].(al.Inputs)[in["path"].(string)].(al.Inputs)[strings.ToLower(in["method"].(string))].(al.Inputs)
	out := []any{}
	raw, has := op["callbacks"]
	if !has {
		return out, nil
	}
	callbacks, ok := raw.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(callbacks) > 64 {
		return nil, al.Reject(al.Limit)
	}
	for i, k := range slices.Sorted(maps.Keys(callbacks)) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if k == "" || len(k) > 128 || !cleanTextWave43(k) {
			return nil, al.Reject(al.Invalid)
		}
		c, ok := callbacks[k].(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if _, ref := c["$ref"]; ref {
			return nil, al.Reject(al.Invalid)
		}
		if len(c) > 32 {
			return nil, al.Reject(al.Limit)
		}
		for j, key := range slices.Sorted(maps.Keys(c)) {
			if key == "" || len(key) > 512 || !cleanTextWave43(key) {
				return nil, al.Reject(al.Invalid)
			}
			item, ok := c[key].(al.Inputs)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			methods := []any{}
			for _, m := range []string{"delete", "get", "head", "options", "patch", "post", "put", "trace"} {
				if raw, has := item[m]; has {
					if _, ok := raw.(al.Inputs); !ok {
						return nil, al.Reject(al.Invalid)
					}
					methods = append(methods, strings.ToUpper(m))
				}
			}
			if _, ref := item["$ref"]; ref {
				return nil, al.Reject(al.Invalid)
			}
			if len(out) == 128 {
				return nil, al.Reject(al.Limit)
			}
			out = append(out, al.Inputs{"callback_ordinal": int64(i + 1), "expression_ordinal": int64(j + 1), "declared_methods": methods})
		}
	}
	return out, nil
}
func walkHTMLWave43(ctx context.Context, root *html.Node, f func(*html.Node) (bool, error)) error {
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
func projectExpandedWave43(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	ids := map[string]int64{}
	nodes := []*html.Node{}
	e = walkHTMLWave43(ctx, doc, func(n *html.Node) (bool, error) {
		nodes = append(nodes, n)
		if id := htmlDocAttr(n, "id"); id != "" {
			if _, has := ids[id]; has {
				ids[id] = -1
			} else {
				ids[id] = int64(len(nodes))
			}
		}
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	out := []any{}
	for i, n := range nodes {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		a := selectAttrs(n)
		raw, has := a["aria-expanded"]
		if !has {
			continue
		}
		if len(out) == 128 {
			return nil, al.Reject(al.Limit)
		}
		if raw != "true" && raw != "false" {
			return nil, al.Reject(al.Invalid)
		}
		control := a["aria-controls"]
		if len(control) > 4096 {
			return nil, al.Reject(al.Limit)
		}
		tokens := strings.FieldsFunc(control, func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' })
		if len(tokens) > 32 {
			return nil, al.Reject(al.Limit)
		}
		targets := []any{}
		seen := map[string]bool{}
		for _, id := range tokens {
			if len(id) > 256 || !cleanTextWave43(id) || strings.IndexFunc(id, unicode.IsSpace) >= 0 {
				return nil, al.Reject(al.Invalid)
			}
			if seen[id] || ids[id] < 0 {
				return nil, al.Reject(al.Conflict)
			}
			seen[id] = true
			var j any
			if v := ids[id]; v > 0 {
				j = v
			}
			targets = append(targets, j)
		}
		out = append(out, al.Inputs{"element_ordinal": int64(i + 1), "expanded": raw == "true", "control_target_ordinals": targets})
	}
	return out, nil
}
func projectFormMethodWave43(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	out := []any{}
	e = walkHTMLWave43(ctx, doc, func(n *html.Node) (bool, error) {
		if !htmlDocIs(n, "form") {
			return true, nil
		}
		if len(out) == 128 {
			return false, al.Reject(al.Limit)
		}
		a := selectAttrs(n)
		m, methodPresent := a["method"]
		t, enctypePresent := a["enctype"]
		for _, s := range []string{m, t} {
			for i := range len(s) {
				if s[i] >= 128 {
					return false, al.Reject(al.Invalid)
				}
			}
		}
		m = strings.ToLower(m)
		t = strings.ToLower(t)
		if !methodPresent {
			m = "get"
		}
		if !enctypePresent {
			t = "application/x-www-form-urlencoded"
		}
		if m != "get" && m != "post" && m != "dialog" {
			return false, al.Reject(al.Invalid)
		}
		if t != "application/x-www-form-urlencoded" && t != "multipart/form-data" && t != "text/plain" {
			return false, al.Reject(al.Invalid)
		}
		_, action := a["action"]
		out = append(out, al.Inputs{"ordinal": int64(len(out) + 1), "method": m, "enctype": t, "method_authored": methodPresent, "enctype_authored": enctypePresent, "action_present": action, "nondefault_enctype_without_post": m != "post" && t != "application/x-www-form-urlencoded"})
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
func projectCivilDatesWave43(ctx context.Context, in al.Inputs) (any, error) {
	root, e := parseBoundedXMLProfileContext(ctx, in["text"].(string), true, false)
	if e != nil {
		return nil, e
	}
	name, e := xmlQueryName(in["name"].(al.Inputs))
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
		if n.name == name {
			if len(out) == 256 {
				return nil, al.Reject(al.Limit)
			}
			s := strings.Trim(n.text.String(), " \t\r\n")
			if len(n.kids) != 0 || len(s) != 10 {
				return nil, al.Reject(al.Invalid)
			}
			date, e := time.Parse("2006-01-02", s)
			if e != nil || date.Year() < 1 || date.Format("2006-01-02") != s {
				return nil, al.Reject(al.Invalid)
			}
			out = append(out, al.Inputs{"element_ordinal": ordinal, "year": int64(date.Year()), "month": int64(date.Month()), "day": int64(date.Day())})
		}
		for i := len(n.kids) - 1; i >= 0; i-- {
			nodes = append(nodes, n.kids[i])
		}
	}
	return out, nil
}
