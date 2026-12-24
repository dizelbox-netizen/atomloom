package webdata

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerSavedWebContext(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"http.project_saved_sse_id_trail", al.Ports{"initial": al.String, "updates": al.Records}, al.Records, projectContextSSE},
		{"api.project_saved_graphql_enum_inventory", al.Ports{"text": al.String}, al.Records, projectContextEnum},
		{"api.audit_saved_graphql_argument_requirements", al.Ports{"definitions": al.Records, "supplied": al.Array}, al.Object, auditContextArguments},
		{"html.project_authored_language_scopes", al.Ports{"html": al.String}, al.Records, projectContextLang},
		{"html.project_authored_dialog_commands", al.Ports{"html": al.String}, al.Records, projectContextDialog},
		{"xml.project_leaf_whitespace_profiles", al.Ports{"text": al.String}, al.Records, projectContextXMLLeaves},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func contextWebClean(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, '\uFFFD') && strings.IndexFunc(s, unicode.IsControl) < 0
}
func contextGraphQLName(s string) bool {
	if len(s) == 0 || len(s) > 128 {
		return false
	}
	for i := range len(s) {
		b := s[i]
		if !(b == '_' || b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z' || i > 0 && b >= '0' && b <= '9') {
			return false
		}
	}
	return true
}
func projectContextSSE(ctx context.Context, in al.Inputs) (any, error) {
	state := in["initial"].(string)
	if len(state) > 512 {
		return nil, al.Reject(al.Limit)
	}
	if !contextWebClean(state) {
		return nil, al.Reject(al.Invalid)
	}
	rows := in["updates"].([]any)
	if len(rows) > 256 {
		return nil, al.Reject(al.Limit)
	}
	var origin int64
	out := []any{}
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 1 {
			return nil, al.Reject(al.Invalid)
		}
		raw, has := r["id"]
		if !has {
			return nil, al.Reject(al.Invalid)
		}
		kind := "carry"
		if raw != nil {
			s, ok := raw.(string)
			if !ok || !contextWebClean(s) {
				return nil, al.Reject(al.Invalid)
			}
			if len(s) > 512 {
				return nil, al.Reject(al.Limit)
			}
			origin = int64(i + 1)
			if s == "" {
				kind = "reset"
			} else if s == state {
				kind = "repeat"
			} else {
				kind = "replace"
			}
			state = s
		}
		out = append(out, al.Inputs{"ordinal": int64(i + 1), "transition": kind, "effective_id_present": state != "", "last_update_ordinal": origin})
	}
	return out, nil
}
func projectContextEnum(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	text := in["text"].(string)
	if len(text) > 256<<10 {
		return nil, al.Reject(al.Limit)
	}
	raw, e := al.Decode([]byte(text))
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	m, ok := raw.(al.Inputs)
	if !ok || m["kind"] != "ENUM" {
		return nil, al.Reject(al.Invalid)
	}
	a, ok := m["enumValues"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > 128 {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	seen := map[string]bool{}
	for i, v := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := v.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		name, x := row["name"].(string)
		deprecated, y := row["isDeprecated"].(bool)
		if !x || !y || !contextGraphQLName(name) {
			return nil, al.Reject(al.Invalid)
		}
		if seen[name] {
			return nil, al.Reject(al.Conflict)
		}
		seen[name] = true
		reason, has := row["deprecationReason"]
		reasonPresent := has && reason != nil
		if reasonPresent {
			s, ok := reason.(string)
			if !ok || len(s) > 2048 {
				return nil, al.Reject(al.Invalid)
			}
		}
		out = append(out, al.Inputs{"ordinal": int64(i + 1), "name": name, "deprecated": deprecated, "reason_present": reasonPresent})
	}
	return out, nil
}
func auditContextArguments(ctx context.Context, in al.Inputs) (any, error) {
	definitions, supplied := in["definitions"].([]any), in["supplied"].([]any)
	if len(definitions) > 128 || len(supplied) > 128 {
		return nil, al.Reject(al.Limit)
	}
	ord := map[string]int64{}
	required := []bool{}
	for _, v := range definitions {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		name, a := r["name"].(string)
		nonNull, b := r["non_null"].(bool)
		hasDefault, c := r["has_default"].(bool)
		if !a || !b || !c || !contextGraphQLName(name) {
			return nil, al.Reject(al.Invalid)
		}
		if ord[name] != 0 {
			return nil, al.Reject(al.Conflict)
		}
		required = append(required, nonNull && !hasDefault)
		ord[name] = int64(len(required))
	}
	unknown := []any{}
	seen := map[string]bool{}
	present := map[int64]bool{}
	for i, v := range supplied {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		name, ok := v.(string)
		if !ok || !contextGraphQLName(name) {
			return nil, al.Reject(al.Invalid)
		}
		if seen[name] {
			return nil, al.Reject(al.Conflict)
		}
		seen[name] = true
		j := ord[name]
		if j == 0 {
			unknown = append(unknown, int64(i+1))
		} else {
			present[j] = true
		}
	}
	missing := []any{}
	for i, b := range required {
		if b && !present[int64(i+1)] {
			missing = append(missing, int64(i+1))
		}
	}
	return al.Inputs{"missing_required_ordinals": missing, "unknown_supplied_ordinals": unknown, "known_supplied": int64(len(present))}, nil
}
func contextHTMLWalk(ctx context.Context, node *html.Node, f func(*html.Node) (bool, error)) error {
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
func projectContextLang(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	type inherited struct {
		ordinal int64
		lang    any
		scope   any
	}
	by := map[*html.Node]inherited{}
	out := []any{}
	e = contextHTMLWalk(ctx, doc, func(n *html.Node) (bool, error) {
		if len(out) == 512 {
			return false, al.Reject(al.Limit)
		}
		p := by[n.Parent]
		current := inherited{int64(len(out) + 1), p.lang, p.scope}
		var authored any
		if raw, present := selectAttrs(n)["lang"]; present {
			if len(raw) > 128 {
				return false, al.Reject(al.Limit)
			}
			if raw != "" {
				for _, token := range strings.Split(raw, "-") {
					if len(token) == 0 || len(token) > 8 {
						return false, al.Reject(al.Invalid)
					}
					for i := range len(token) {
						b := token[i]
						if !(b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9') {
							return false, al.Reject(al.Invalid)
						}
					}
				}
			}
			authored = raw
			current.lang, current.scope = raw, current.ordinal
		}
		var parent any
		if p.ordinal != 0 {
			parent = p.ordinal
		}
		out = append(out, al.Inputs{"ordinal": current.ordinal, "parent_ordinal": parent, "authored": authored, "language": current.lang, "scope_ordinal": current.scope})
		by[n] = current
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
func projectContextDialog(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	ids := map[string]int{}
	nodes := []*html.Node{}
	e = contextHTMLWalk(ctx, doc, func(n *html.Node) (bool, error) {
		nodes = append(nodes, n)
		if id := htmlDocAttr(n, "id"); id != "" {
			if _, exists := ids[id]; exists {
				ids[id] = -1
			} else {
				ids[id] = len(nodes)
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
		if !htmlDocIs(n, "button") {
			continue
		}
		a := selectAttrs(n)
		cmd := a["command"]
		switch cmd {
		case "show-modal", "close", "request-close":
		default:
			continue
		}
		if len(out) == 128 {
			return nil, al.Reject(al.Limit)
		}
		target := a["commandfor"]
		if target == "" || len(target) > 256 || !contextWebClean(target) || strings.IndexFunc(target, unicode.IsSpace) >= 0 {
			return nil, al.Reject(al.Invalid)
		}
		j := ids[target]
		if j < 0 {
			return nil, al.Reject(al.Conflict)
		}
		state := "missing"
		var ordinal any
		var open any
		if j > 0 {
			ordinal = int64(j)
			state = "non_dialog"
			if htmlDocIs(nodes[j-1], "dialog") {
				state = "dialog"
				_, present := selectAttrs(nodes[j-1])["open"]
				open = present
			}
		}
		out = append(out, al.Inputs{"invoker_ordinal": int64(i + 1), "target_ordinal": ordinal, "command": cmd, "target_state": state, "authored_open": open})
	}
	return out, nil
}
func projectContextXMLLeaves(ctx context.Context, in al.Inputs) (any, error) {
	root, e := parseBoundedXMLProfileContext(ctx, in["text"].(string), true, false)
	if e != nil {
		return nil, e
	}
	nodes := []*xn{root}
	out := []any{}
	var ordinal int64
	for len(nodes) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n := nodes[len(nodes)-1]
		nodes = nodes[:len(nodes)-1]
		ordinal++
		if len(n.kids) == 0 {
			if len(out) == 256 {
				return nil, al.Reject(al.Limit)
			}
			s := n.text.String()
			var spaces, other int64
			for _, r := range s {
				if ctx.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				if r == ' ' || r == '\n' || r == '\r' || r == '\t' {
					spaces++
				} else {
					other++
				}
			}
			out = append(out, al.Inputs{"element_ordinal": ordinal, "utf8_bytes": int64(len(s)), "xml_space_runes": spaces, "other_runes": other})
		}
		for i := len(n.kids) - 1; i >= 0; i-- {
			nodes = append(nodes, n.kids[i])
		}
	}
	return out, nil
}
