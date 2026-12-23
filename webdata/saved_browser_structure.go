package webdata

import (
	"context"
	"encoding/json"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerSavedBrowserStructure(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"html.project_select_option_labels", al.Ports{"html": al.String, "id": al.String}, al.Records, projectSavedOptions},
		{"html.project_details_disclosures", al.Ports{"html": al.String}, al.Records, projectSavedDisclosures},
		{"html.project_landmark_paths", al.Ports{"html": al.String}, al.Records, projectSavedLandmarks},
		{"html.audit_local_fragment_targets", al.Ports{"html": al.String}, al.Object, auditSavedLocalFragments},
		{"html.compare_form_control_shapes", al.Ports{"before": al.String, "after": al.String, "form_id": al.String}, al.Object, compareSavedForms},
		{"html.project_navigation_link_groups", al.Ports{"html": al.String}, al.Records, projectSavedNavigation},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}

// Shared bounded saved DOM traversal. The inherited parser also bounds tokens,
// input and attributes. No computed state or browser/session APIs are used.
func walkSavedBrowserHTML(ctx context.Context, root *html.Node, fn func(*html.Node) (bool, error)) error {
	count := 0
	var visit func(*html.Node, int) error
	visit = func(n *html.Node, depth int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		count++
		if count > 8192 || depth > htmlSelectMaxDepth {
			return al.Reject(al.Limit)
		}
		if htmlDocSkip(n) {
			return nil
		}
		descend, e := fn(n)
		if e != nil {
			return e
		}
		if !descend {
			return nil
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if e := visit(c, depth+1); e != nil {
				return e
			}
		}
		return nil
	}
	return visit(root, 0)
}
func savedAuthoredLabel(a map[string]string, k string) (any, error) {
	s, ok := a[k]
	if !ok {
		return nil, nil
	}
	if len(s) > 1024 {
		return nil, al.Reject(al.Limit)
	}
	if strings.ContainsAny(s, "\x00\uFFFD") {
		return nil, al.Reject(al.Invalid)
	}
	return s, nil
}

func projectSavedOptions(ctx context.Context, in al.Inputs) (any, error) {
	root, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	id := in["id"].(string)
	if id == "" || len(id) > 256 || !utf8.ValidString(id) || strings.ContainsAny(id, " \t\r\n\f\x00\uFFFD") {
		return nil, al.Reject(al.Invalid)
	}
	var target *html.Node
	e = walkSavedBrowserHTML(ctx, root, func(n *html.Node) (bool, error) {
		if n.Type == html.ElementNode && htmlDocAttr(n, "id") == id {
			if target != nil {
				return false, al.Reject(al.Conflict)
			}
			target = n
		}
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	if target == nil {
		return nil, al.Reject(al.Unavailable)
	}
	if !htmlDocIs(target, "select") {
		return nil, al.Reject(al.Invalid)
	}
	out := []any{}
	bytes := 0
	appendOption := func(n *html.Node, label any, groupDisabled bool) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if len(out) == 256 {
			return al.Reject(al.Limit)
		}
		a := selectAttrs(n)
		l, e := savedAuthoredLabel(a, "label")
		if e != nil {
			return e
		}
		if l == nil {
			t, e := htmlDocText(n)
			if e != nil {
				return e
			}
			l = t
		}
		bytes += len(l.(string))
		if label != nil {
			bytes += len(label.(string))
		}
		if bytes > 65536 {
			return al.Reject(al.Limit)
		}
		_, selected := a["selected"]
		_, disabled := a["disabled"]
		out = append(out, al.Inputs{"ordinal": int64(len(out) + 1), "label": l, "group_label": label, "selected_attribute": selected, "disabled_attribute": disabled, "group_disabled_attribute": groupDisabled})
		return nil
	}
	for c := target.FirstChild; c != nil; c = c.NextSibling {
		if htmlDocIs(c, "option") {
			if e := appendOption(c, nil, false); e != nil {
				return nil, e
			}
		}
		if htmlDocIs(c, "optgroup") {
			a := selectAttrs(c)
			g, e := savedAuthoredLabel(a, "label")
			if e != nil {
				return nil, e
			}
			_, gd := a["disabled"]
			for o := c.FirstChild; o != nil; o = o.NextSibling {
				if htmlDocIs(o, "option") {
					if e := appendOption(o, g, gd); e != nil {
						return nil, e
					}
				}
			}
		}
	}
	return out, nil
}
func projectSavedDisclosures(ctx context.Context, in al.Inputs) (any, error) {
	root, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	out := []any{}
	ids := map[*html.Node]int64{}
	bytes := 0
	e = walkSavedBrowserHTML(ctx, root, func(n *html.Node) (bool, error) {
		if !htmlDocIs(n, "details") {
			return true, nil
		}
		if len(out) == 128 {
			return false, al.Reject(al.Limit)
		}
		var summary, parent any
		for a := n.Parent; a != nil; a = a.Parent {
			if i, ok := ids[a]; ok {
				parent = i
				break
			}
		}
		for x := n.FirstChild; x != nil; x = x.NextSibling {
			if !htmlDocIs(x, "summary") {
				continue
			}
			if summary != nil {
				return false, al.Reject(al.Conflict)
			}
			s, e := htmlDocText(x)
			if e != nil {
				return false, e
			}
			bytes += len(s)
			if bytes > 65536 {
				return false, al.Reject(al.Limit)
			}
			summary = s
		}
		_, open := selectAttrs(n)["open"]
		id := int64(len(out) + 1)
		ids[n] = id
		out = append(out, al.Inputs{"ordinal": id, "parent_ordinal": parent, "summary": summary, "open_attribute": open})
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
func projectSavedLandmarks(ctx context.Context, in al.Inputs) (any, error) {
	root, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	allowed := map[string]bool{"banner": true, "complementary": true, "contentinfo": true, "form": true, "main": true, "navigation": true, "region": true, "search": true}
	byTag := map[string]string{"main": "main", "nav": "navigation", "aside": "complementary", "search": "search"}
	out := []any{}
	ids := map[*html.Node]int64{}
	bytes := 0
	e = walkSavedBrowserHTML(ctx, root, func(n *html.Node) (bool, error) {
		if n.Type != html.ElementNode {
			return true, nil
		}
		a := selectAttrs(n)
		role, explicit := a["role"]
		if explicit {
			if !allowed[role] {
				return true, nil
			}
		} else {
			role = byTag[n.Data]
			if role == "" {
				return true, nil
			}
		}
		if len(out) == 256 {
			return false, al.Reject(al.Limit)
		}
		label, e := savedAuthoredLabel(a, "aria-label")
		if e != nil {
			return false, e
		}
		if label != nil {
			bytes += len(label.(string))
			if bytes > 65536 {
				return false, al.Reject(al.Limit)
			}
		}
		var parent any
		for k := n.Parent; k != nil; k = k.Parent {
			if p, ok := ids[k]; ok {
				parent = p
				break
			}
		}
		ord := int64(len(out) + 1)
		ids[n] = ord
		out = append(out, al.Inputs{"ordinal": ord, "parent_ordinal": parent, "tag": n.Data, "role": role, "explicit_role": explicit, "authored_label": label})
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
func auditSavedLocalFragments(ctx context.Context, in al.Inputs) (any, error) {
	root, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	ids := map[string]int{}
	fragments := []string{}
	e = walkSavedBrowserHTML(ctx, root, func(n *html.Node) (bool, error) {
		if n.Type != html.ElementNode {
			return true, nil
		}
		a := selectAttrs(n)
		if id := a["id"]; id != "" {
			if len(id) > 512 {
				return false, al.Reject(al.Limit)
			}
			ids[id]++
		}
		if n.Data == "a" {
			if t, ok := strings.CutPrefix(a["href"], "#"); ok {
				if len(t) > 512 || len(fragments) == 1024 {
					return false, al.Reject(al.Limit)
				}
				fragments = append(fragments, t)
			}
		}
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	unique, missing, ambiguous, empty := int64(0), int64(0), int64(0), int64(0)
	for _, f := range fragments {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if f == "" {
			empty++
			continue
		}
		switch ids[f] {
		case 0:
			missing++
		case 1:
			unique++
		default:
			ambiguous++
		}
	}
	return al.Inputs{"fragment_links": int64(len(fragments)), "unique_target": unique, "missing_target": missing, "ambiguous_target": ambiguous, "empty_fragment": empty}, nil
}
func compareSavedForms(ctx context.Context, in al.Inputs) (any, error) {
	a, e := inspectHTMLFormControls(ctx, al.Inputs{"html": in["before"], "form_id": in["form_id"]})
	if e != nil {
		return nil, e
	}
	b, e := inspectHTMLFormControls(ctx, al.Inputs{"html": in["after"], "form_id": in["form_id"]})
	if e != nil {
		return nil, e
	}
	counters := func(v any) (map[string]int64, error) {
		counts := map[string]int64{}
		for _, x := range v.([]any) {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			r := x.(al.Inputs)
			// Closed typed tuple: preserve distinctions between absent, empty and false.
			k, e := json.Marshal([]any{r["tag"], r["name"], r["declared_type"], r["required_attribute"], r["disabled_attribute"], r["multiple_attribute"]})
			if e != nil {
				return nil, al.Reject(al.Invalid)
			}
			counts[string(k)]++
		}
		return counts, nil
	}
	left, e := counters(a)
	if e != nil {
		return nil, e
	}
	right, e := counters(b)
	if e != nil {
		return nil, e
	}
	common, removed, added := int64(0), int64(0), int64(0)
	for k, n := range left {
		shared := min(n, right[k])
		common += shared
		removed += n - shared
	}
	for k, n := range right {
		added += n - min(n, left[k])
	}
	return al.Inputs{"shared": common, "before_only": removed, "after_only": added, "same_shape_multiset": removed == 0 && added == 0}, nil
}
func projectSavedNavigation(ctx context.Context, in al.Inputs) (any, error) {
	root, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	groups := []any{}
	positions := map[*html.Node]int{}
	bytes, links := 0, 0
	e = walkSavedBrowserHTML(ctx, root, func(n *html.Node) (bool, error) {
		if n.Type != html.ElementNode {
			return true, nil
		}
		if n.Data == "nav" {
			if len(groups) == 128 {
				return false, al.Reject(al.Limit)
			}
			l, e := savedAuthoredLabel(selectAttrs(n), "aria-label")
			if e != nil {
				return false, e
			}
			if l != nil {
				bytes += len(l.(string))
				if bytes > 65536 {
					return false, al.Reject(al.Limit)
				}
			}
			var parent any
			for k := n.Parent; k != nil; k = k.Parent {
				if i, ok := positions[k]; ok {
					parent = int64(i + 1)
					break
				}
			}
			i := len(groups)
			positions[n] = i
			groups = append(groups, al.Inputs{"ordinal": int64(i + 1), "parent_ordinal": parent, "authored_label": l, "links": []any{}})
		} else if n.Data == "a" {
			state := -1
			for k := n.Parent; k != nil; k = k.Parent {
				if i, ok := positions[k]; ok {
					state = i
					break
				}
			}
			if state < 0 {
				return true, nil
			}
			href, ok := selectAttrs(n)["href"]
			if !ok {
				return false, nil
			}
			if len(href) > 2048 {
				return false, al.Reject(al.Limit)
			}
			if strings.ContainsAny(href, "\x00\uFFFD\r\n") {
				return false, al.Reject(al.Invalid)
			}
			t, e := htmlDocText(n)
			if e != nil {
				return false, e
			}
			bytes += len(t) + len(href)
			links++
			if bytes > 65536 || links > 512 {
				return false, al.Reject(al.Limit)
			}
			group := groups[state].(al.Inputs)
			group["links"] = append(group["links"].([]any), al.Inputs{"label": t, "href": href})
			return false, nil
		}
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	return groups, nil
}
