package webdata

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerSavedWebBindings(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"html.project_authored_datalist_bindings", al.Ports{"html": al.String}, al.Records, projectSavedDatalistBindings},
		{"html.project_fieldset_legends", al.Ports{"html": al.String}, al.Records, projectSavedFieldsetLegends},
		{"html.project_output_dependency_edges", al.Ports{"html": al.String}, al.Records, projectSavedOutputEdges},
		{"html.project_table_caption_records", al.Ports{"html": al.String}, al.Records, projectSavedTableCaptions},
		{"http.audit_saved_trailer_declarations", al.Ports{"declared": al.Array, "observed": al.Array}, al.Object, auditSavedTrailerDeclarations},
		{"openapi.project_saved_operation_tags", al.Ports{"text": al.String, "method": al.String, "path": al.String}, al.Records, projectSavedOperationTags},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}

func savedBindingWalk(ctx context.Context, n *html.Node, f func(*html.Node) (bool, error)) error {
	return htmlDocVisit(n, func(n *html.Node) (bool, error) {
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

func savedBindingID(s string) bool {
	return s != "" && len(s) <= 256 && savedBindingLabel(s) && strings.IndexFunc(s, unicode.IsSpace) < 0
}
func savedBindingLabel(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, '\uFFFD') && strings.IndexFunc(s, unicode.IsControl) < 0
}
func savedBindingTokens(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' })
}

func savedBindingDocument(ctx context.Context, in al.Inputs) (*html.Node, map[string]*html.Node, map[*html.Node]int64, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, nil, nil, e
	}
	ids := map[string]*html.Node{}
	duplicates := map[string]bool{}
	ord := map[*html.Node]int64{}
	e = savedBindingWalk(ctx, doc, func(n *html.Node) (bool, error) {
		ord[n] = int64(len(ord) + 1)
		id := htmlDocAttr(n, "id")
		if id != "" {
			if _, exists := ids[id]; exists {
				duplicates[id] = true
			}
			ids[id] = n
		}
		return true, nil
	})
	for id := range duplicates {
		ids[id] = nil
	}
	return doc, ids, ord, e
}

func projectSavedDatalistBindings(ctx context.Context, in al.Inputs) (any, error) {
	doc, ids, ord, e := savedBindingDocument(ctx, in)
	if e != nil {
		return nil, e
	}
	out := []any{}
	sizes := map[*html.Node]int64{}
	e = savedBindingWalk(ctx, doc, func(n *html.Node) (bool, error) {
		if !htmlDocIs(n, "input") {
			return true, nil
		}
		id, present := selectAttrs(n)["list"]
		if !present {
			return true, nil
		}
		if !savedBindingID(id) {
			return false, al.Reject(al.Invalid)
		}
		if len(out) == 128 {
			return false, al.Reject(al.Limit)
		}
		target, found := ids[id]
		var index any
		var count any
		state := "missing"
		if found {
			if target == nil {
				return false, al.Reject(al.Conflict)
			}
			if !htmlDocIs(target, "datalist") {
				state = "wrong_element"
			} else {
				state = "datalist"
				index = ord[target]
				total, counted := sizes[target]
				if !counted {
					e := savedBindingWalk(ctx, target, func(child *html.Node) (bool, error) {
						if htmlDocIs(child, "datalist") {
							return false, nil
						}
						if htmlDocIs(child, "option") {
							total++
						}
						if total > 512 {
							return false, al.Reject(al.Limit)
						}
						return true, nil
					})
					if e != nil {
						return false, e
					}
					sizes[target] = total
				}
				count = total
			}
		}
		out = append(out, al.Inputs{"input_ordinal": ord[n], "state": state, "datalist_ordinal": index, "option_count": count})
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}

func projectSavedOutputEdges(ctx context.Context, in al.Inputs) (any, error) {
	doc, ids, ord, e := savedBindingDocument(ctx, in)
	if e != nil {
		return nil, e
	}
	out := []any{}
	e = savedBindingWalk(ctx, doc, func(n *html.Node) (bool, error) {
		if !htmlDocIs(n, "output") {
			return true, nil
		}
		raw := htmlDocAttr(n, "for")
		if len(raw) > 8192 {
			return false, al.Reject(al.Limit)
		}
		tokens := savedBindingTokens(raw)
		if len(tokens) > 64 {
			return false, al.Reject(al.Limit)
		}
		seen := map[string]bool{}
		for i, id := range tokens {
			if !savedBindingID(id) {
				return false, al.Reject(al.Invalid)
			}
			if seen[id] {
				return false, al.Reject(al.Conflict)
			}
			seen[id] = true
			if len(out) == 512 {
				return false, al.Reject(al.Limit)
			}
			target, found := ids[id]
			var index any
			var kind any
			if found {
				if target == nil {
					return false, al.Reject(al.Conflict)
				}
				index, kind = ord[target], target.Data
			}
			out = append(out, al.Inputs{"output_ordinal": ord[n], "reference_ordinal": int64(i + 1), "target_ordinal": index, "target_tag": kind})
		}
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}

func projectSavedFieldsetLegends(ctx context.Context, in al.Inputs) (any, error) {
	return projectSavedGroups(ctx, in, true)
}
func projectSavedTableCaptions(ctx context.Context, in al.Inputs) (any, error) {
	return projectSavedGroups(ctx, in, false)
}
func projectSavedGroups(ctx context.Context, in al.Inputs, fieldset bool) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	scope, label := "table", "caption"
	if fieldset {
		scope, label = "fieldset", "legend"
	}
	out := []any{}
	totalBytes := 0
	e = savedBindingWalk(ctx, doc, func(n *html.Node) (bool, error) {
		if !htmlDocIs(n, scope) {
			return true, nil
		}
		if len(out) == 128 {
			return false, al.Reject(al.Limit)
		}
		r := al.Inputs{"ordinal": int64(len(out) + 1), label: nil}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			if ctx.Err() != nil {
				return false, al.Reject(al.Canceled)
			}
			if !htmlDocIs(child, label) {
				continue
			}
			if r[label] != nil {
				return false, al.Reject(al.Conflict)
			}
			s, e := htmlDocText(child)
			if e != nil {
				return false, e
			}
			totalBytes += len(s)
			if totalBytes > 64<<10 {
				return false, al.Reject(al.Limit)
			}
			r[label] = s
		}
		var count int64
		e := savedBindingWalk(ctx, n, func(child *html.Node) (bool, error) {
			if htmlDocIs(child, scope) {
				return false, nil
			}
			if fieldset {
				if child.Data == "input" || child.Data == "select" || child.Data == "textarea" || child.Data == "button" {
					count++
				}
			} else if htmlDocIs(child, "tr") {
				count++
			}
			return true, nil
		})
		if e != nil {
			return false, e
		}
		if fieldset {
			_, disabled := selectAttrs(n)["disabled"]
			r["disabled_authored"], r["control_count"] = disabled, count
		} else {
			r["row_count"] = count
		}
		out = append(out, r)
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}

func savedTrailerName(s string) (string, error) {
	if len(s) == 0 {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > 128 {
		return "", al.Reject(al.Limit)
	}
	for i := range len(s) {
		if !linkHeaderTchar(s[i]) {
			return "", al.Reject(al.Invalid)
		}
	}
	fold := strings.ToLower(s)
	// Narrow metadata profile, not a complete specification of permitted trailers.
	switch fold {
	case "authorization", "proxy-authorization", "proxy-authenticate", "www-authenticate", "cookie", "set-cookie", "content-length", "transfer-encoding", "host", "trailer", "connection", "upgrade", "content-type", "content-encoding", "content-range", "location":
		return "", al.Reject(al.Invalid)
	}
	return fold, nil
}
func auditSavedTrailerDeclarations(ctx context.Context, in al.Inputs) (any, error) {
	decl, obs := in["declared"].([]any), in["observed"].([]any)
	if len(decl) > 32 || len(obs) > 128 {
		return nil, al.Reject(al.Limit)
	}
	names := map[string]int64{}
	matches := []any{}
	for _, v := range decl {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s, ok := v.(string)
		if !ok || s == "" {
			return nil, al.Reject(al.Invalid)
		}
		if len(s) > 2048 {
			return nil, al.Reject(al.Limit)
		}
		for raw := range strings.SplitSeq(s, ",") {
			k, e := savedTrailerName(strings.Trim(raw, " \t"))
			if e != nil {
				return nil, e
			}
			if names[k] != 0 {
				return nil, al.Reject(al.Conflict)
			}
			if len(matches) == 128 {
				return nil, al.Reject(al.Limit)
			}
			names[k] = int64(len(matches) + 1)
			matches = append(matches, int64(0))
		}
	}
	unexpected := []any{}
	for i, v := range obs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s, ok := v.(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		k, e := savedTrailerName(s)
		if e != nil {
			return nil, e
		}
		j := names[k]
		if j == 0 {
			unexpected = append(unexpected, int64(i+1))
			continue
		}
		matches[j-1] = matches[j-1].(int64) + 1
	}
	missing := []any{}
	for i, count := range matches {
		if count.(int64) == 0 {
			missing = append(missing, int64(i+1))
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"counts_by_declaration": matches, "missing_declaration_ordinals": missing, "extra_observation_ordinals": unexpected}, nil
}

func projectSavedOperationTags(ctx context.Context, in al.Inputs) (any, error) {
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
	root := raw.(al.Inputs)
	operation := root["paths"].(al.Inputs)[in["path"].(string)].(al.Inputs)[strings.ToLower(in["method"].(string))].(al.Inputs)
	globals := map[string]int64{}
	if value, has := root["tags"]; has {
		tags, ok := value.([]any)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(tags) > 128 {
			return nil, al.Reject(al.Limit)
		}
		for i, v := range tags {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			obj, ok := v.(al.Inputs)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			name, ok := obj["name"].(string)
			if !ok || strings.TrimSpace(name) == "" || !savedBindingLabel(name) {
				return nil, al.Reject(al.Invalid)
			}
			if len(name) > 128 {
				return nil, al.Reject(al.Limit)
			}
			if globals[name] != 0 {
				return nil, al.Reject(al.Conflict)
			}
			globals[name] = int64(i + 1)
		}
	}
	out := []any{}
	if value, has := operation["tags"]; has {
		tags, ok := value.([]any)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(tags) > 64 {
			return nil, al.Reject(al.Limit)
		}
		seen := map[string]bool{}
		for i, v := range tags {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			name, ok := v.(string)
			if !ok || strings.TrimSpace(name) == "" || !savedBindingLabel(name) {
				return nil, al.Reject(al.Invalid)
			}
			if len(name) > 128 {
				return nil, al.Reject(al.Limit)
			}
			if seen[name] {
				return nil, al.Reject(al.Conflict)
			}
			seen[name] = true
			var index any
			if g := globals[name]; g != 0 {
				index = g
			}
			out = append(out, al.Inputs{"ordinal": int64(i + 1), "tag": name, "global_ordinal": index})
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}
