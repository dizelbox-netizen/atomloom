package webdata

import (
	"context"
	"encoding/xml"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerSavedWebReconciliation(r *al.Registry) error {
	for _, s := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"openapi.compare_declared_operations", al.Ports{"before": al.String, "after": al.String}, compareDeclaredOperations},
		{"html.audit_canonical_targets", al.Ports{"html": al.String, "expected": al.String}, auditCanonicalTargets},
		{"html.audit_label_bindings", al.Ports{"html": al.String}, auditLabelBindings},
		{"html.audit_image_alt_coverage", al.Ports{"html": al.String}, auditImageAlt},
		{"xml.audit_direct_child_cardinality", al.Ports{"text": al.String, "parent": al.Object, "child": al.Object, "min": al.Int, "max": al.Int}, auditXMLCardinality},
		{"url.compare_query_multisets", al.Ports{"before": al.String, "after": al.String}, compareSavedQueryMultisets},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: s.name, Version: "1.0.0", Inputs: s.ports, Output: al.Object, Effect: al.Pure}, Apply: s.fn}); e != nil {
			return e
		}
	}
	return nil
}

func compareDeclaredOperations(ctx context.Context, in al.Inputs) (any, error) {
	type route struct{ method, path string }
	index := func(text string) (map[route]any, map[string]route, error) {
		if ctx.Err() != nil {
			return nil, nil, al.Reject(al.Canceled)
		}
		rows, e := openAPIDeclaredScan(text)
		if e != nil {
			return nil, nil, e
		}
		routes := map[route]any{}
		ids := map[string]route{}
		for _, x := range rows {
			if ctx.Err() != nil {
				return nil, nil, al.Reject(al.Canceled)
			}
			row := x.(al.Inputs)
			k := route{row["method"].(string), row["path"].(string)}
			id := row["operation_id"]
			routes[k] = id
			if id != nil {
				ids[id.(string)] = k
			}
		}
		return routes, ids, nil
	}
	before, bi, e := index(in["before"].(string))
	if e != nil {
		return nil, e
	}
	after, ai, e := index(in["after"].(string))
	if e != nil {
		return nil, e
	}
	removed, added, unchanged, changed, moved := int64(0), int64(0), int64(0), int64(0), int64(0)
	for k, v := range before {
		a, ok := after[k]
		switch {
		case !ok:
			removed++
		case a == v:
			unchanged++
		default:
			changed++
		}
	}
	for k := range after {
		if _, ok := before[k]; !ok {
			added++
		}
	}
	for id, k := range bi {
		if j, ok := ai[id]; ok && j != k {
			moved++
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"removed": removed, "added": added, "same_route_same_id": unchanged, "same_route_changed_id": changed, "shared_ids_moved": moved}, nil
}

func savedReconcileDOM(ctx context.Context, src string, fn func(*html.Node, map[string]string) error) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(src) > 256<<10 {
		return al.Reject(al.Limit)
	}
	if !utf8.ValidString(src) || strings.ContainsAny(src, "\x00\uFFFD") {
		return al.Reject(al.Invalid)
	}
	root, e := boundedHTMLSelectDOM(ctx, src)
	if e != nil {
		return e
	}
	var walker func(*html.Node, int) error
	nodes := 0
	walker = func(n *html.Node, depth int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		nodes++
		if nodes > 8192 || depth > htmlSelectMaxDepth {
			return al.Reject(al.Limit)
		}
		if htmlSelectPruned(n) {
			return nil
		}
		if n.Type == html.ElementNode {
			if e := fn(n, selectAttrs(n)); e != nil {
				return e
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if e := walker(c, depth+1); e != nil {
				return e
			}
		}
		return nil
	}
	return walker(root, 0)
}
func trimSavedHTMLSpace(s string) string { return strings.Trim(s, " \t\n\r\f") }

func auditCanonicalTargets(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	want := in["expected"].(string)
	if len(want) > 2048 {
		return nil, al.Reject(al.Limit)
	}
	if want == "" || trimSavedHTMLSpace(want) != want || !utf8.ValidString(want) || strings.ContainsAny(want, "\x00\uFFFD") {
		return nil, al.Reject(al.Invalid)
	}
	declarations, missing, match, other := int64(0), int64(0), int64(0), int64(0)
	e := savedReconcileDOM(ctx, in["html"].(string), func(n *html.Node, a map[string]string) error {
		if n.Data != "link" || n.Parent == nil || n.Parent.Data != "head" {
			return nil
		}
		found := false
		for _, t := range strings.FieldsFunc(a["rel"], func(r rune) bool { return strings.ContainsRune(" \t\n\r\f", r) }) {
			if len(t) == 9 && utf8.RuneCountInString(t) == 9 && strings.EqualFold(t, "canonical") {
				found = true
				break
			}
		}
		if !found {
			return nil
		}
		declarations++
		h := trimSavedHTMLSpace(a["href"])
		if len(h) > 2048 {
			return al.Reject(al.Limit)
		}
		switch h {
		case "":
			missing++
		case want:
			match++
		default:
			other++
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	return al.Inputs{"declarations": declarations, "missing_target": missing, "matching_target": match, "other_target": other, "single_matching_target": declarations == 1 && match == 1}, nil
}

func auditLabelBindings(ctx context.Context, in al.Inputs) (any, error) {
	type targets struct{ all, labelable int64 }
	ids := map[string]targets{}
	tos := []string{}
	implicit, empty := int64(0), int64(0)
	e := savedReconcileDOM(ctx, in["html"].(string), func(n *html.Node, a map[string]string) error {
		if id := a["id"]; id != "" {
			if len(id) > 512 {
				return al.Reject(al.Limit)
			}
			t := ids[id]
			t.all++
			switch n.Data {
			case "button", "meter", "output", "progress", "select", "textarea":
				t.labelable++
			case "input":
				if !strings.EqualFold(a["type"], "hidden") {
					t.labelable++
				}
			}
			ids[id] = t
		}
		if n.Data == "label" {
			s, exists := a["for"]
			switch {
			case !exists:
				implicit++
			case s == "":
				empty++
			default:
				if len(s) > 512 {
					return al.Reject(al.Limit)
				}
				tos = append(tos, s)
			}
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	out := al.Inputs{"without_for": implicit, "empty_for": empty, "bound": int64(0), "missing": int64(0), "ambiguous": int64(0), "non_labelable": int64(0)}
	for _, s := range tos {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		t := ids[s]
		k := "bound"
		switch {
		case t.all == 0:
			k = "missing"
		case t.all > 1:
			k = "ambiguous"
		case t.labelable == 0:
			k = "non_labelable"
		}
		out[k] = out[k].(int64) + 1
	}
	return out, nil
}

func auditImageAlt(ctx context.Context, in al.Inputs) (any, error) {
	missing, blank, nonblank := int64(0), int64(0), int64(0)
	e := savedReconcileDOM(ctx, in["html"].(string), func(n *html.Node, a map[string]string) error {
		if n.Data != "img" {
			return nil
		}
		s, exists := a["alt"]
		switch {
		case !exists:
			missing++
		case trimSavedHTMLSpace(s) == "":
			blank++
		default:
			nonblank++
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	return al.Inputs{"images": missing + blank + nonblank, "missing_alt": missing, "blank_alt": blank, "nonblank_alt": nonblank}, nil
}

func auditXMLCardinality(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	name := func(v any) (xml.Name, error) {
		n, ok := v.(al.Inputs)
		if !ok || len(n) != 2 {
			return xml.Name{}, al.Reject(al.Invalid)
		}
		local, lok := n["local"].(string)
		ns, nok := n["namespace"].(string)
		if !lok || !nok || local == "" || strings.ContainsAny(local, " :\t\r\n/[]*@\x00\uFFFD") || strings.ContainsAny(ns, "\x00\uFFFD") || !utf8.ValidString(local) || !utf8.ValidString(ns) {
			return xml.Name{}, al.Reject(al.Invalid)
		}
		if len(local) > 256 || len(ns) > 1024 {
			return xml.Name{}, al.Reject(al.Limit)
		}
		return xml.Name{Local: local, Space: ns}, nil
	}
	p, e := name(in["parent"])
	if e != nil {
		return nil, e
	}
	ch, e := name(in["child"])
	if e != nil {
		return nil, e
	}
	lo, hi := in["min"].(int64), in["max"].(int64)
	if lo < 0 || hi < lo || hi > 16000 {
		return nil, al.Reject(al.Invalid)
	}
	root, e := parseBoundedXMLProfileContext(ctx, in["text"].(string), true, false)
	if e != nil {
		return nil, e
	}
	below, within, above, children := int64(0), int64(0), int64(0), int64(0)
	stack := []*xn{root}
	for len(stack) != 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if n.name == p {
			count := int64(0)
			for _, k := range n.kids {
				if k.name == ch {
					count++
				}
			}
			children += count
			switch {
			case count < lo:
				below++
			case count > hi:
				above++
			default:
				within++
			}
		}
		stack = append(stack, n.kids...)
	}
	return al.Inputs{"parents": below + within + above, "matching_direct_children": children, "below": below, "within": within, "above": above}, nil
}

func compareSavedQueryMultisets(ctx context.Context, in al.Inputs) (any, error) {
	type pair struct{ k, v string }
	parse := func(s string) (map[pair]int64, error) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, e := urlDataQueryPairs(al.Inputs{"query": s})
		if e != nil {
			return nil, e
		}
		m := map[pair]int64{}
		for _, x := range r.([]any) {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			row := x.(al.Inputs)
			m[pair{row["key"].(string), row["value"].(string)}]++
		}
		return m, nil
	}
	a, e := parse(in["before"].(string))
	if e != nil {
		return nil, e
	}
	b, e := parse(in["after"].(string))
	if e != nil {
		return nil, e
	}
	shared, left, right := int64(0), int64(0), int64(0)
	for k, n := range a {
		common := min(n, b[k])
		shared += common
		left += n - common
	}
	for k, n := range b {
		right += n - min(n, a[k])
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"shared_occurrences": shared, "before_only_occurrences": left, "after_only_occurrences": right, "equal_multisets": left == 0 && right == 0}, nil
}
