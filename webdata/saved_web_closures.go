package webdata

import (
	"context"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerSavedWebClosures(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"api.audit_saved_jsonapi_relationships", al.Ports{"text": al.String}, al.Object, auditClosureJSONAPI},
		{"http.compare_saved_early_hint_preloads", al.Ports{"hints": al.Records, "final": al.Records}, al.Object, compareClosureHints},
		{"openapi.project_saved_dependent_required_edges", al.Ports{"text": al.String, "name": al.String}, al.Records, projectClosureDependencies},
		{"html.project_control_form_owners", al.Ports{"html": al.String}, al.Records, projectClosureOwners},
		{"html.project_authored_shadow_slot_inventory", al.Ports{"html": al.String, "host_id": al.String}, al.Object, projectClosureSlots},
		{"xml.audit_xsi_nil_content", al.Ports{"text": al.String}, al.Records, auditClosureXMLNil},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}

func closureLabel(s string) bool {
	return s != "" && utf8.ValidString(s) && !strings.ContainsRune(s, '\uFFFD') && strings.IndexFunc(s, unicode.IsControl) < 0
}
func closureLocalID(s string) bool {
	return closureLabel(s) && strings.IndexFunc(s, unicode.IsSpace) < 0
}

type closureResource struct{ typ, id string }

func closureResourceID(r al.Inputs) (closureResource, error) {
	t, a := r["type"].(string)
	id, b := r["id"].(string)
	if !a || !b || !closureLabel(t) || !closureLabel(id) {
		return closureResource{}, al.Reject(al.Invalid)
	}
	if len(t) > 128 || len(id) > 256 {
		return closureResource{}, al.Reject(al.Limit)
	}
	if _, has := r["lid"]; has {
		return closureResource{}, al.Reject(al.Invalid)
	}
	return closureResource{t, id}, nil
}
func auditClosureJSONAPI(ctx context.Context, in al.Inputs) (any, error) {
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
	root, ok := v.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if _, has := root["errors"]; has {
		return nil, al.Reject(al.Invalid)
	}
	data, has := root["data"]
	if !has {
		return nil, al.Reject(al.Invalid)
	}
	var primary []any
	switch x := data.(type) {
	case nil:
	case []any:
		primary = x
	case al.Inputs:
		primary = []any{x}
	default:
		return nil, al.Reject(al.Invalid)
	}
	var included []any
	if raw, has := root["included"]; has {
		included, ok = raw.([]any)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	if len(primary) > 128 || len(included) > 128 {
		return nil, al.Reject(al.Limit)
	}
	resources := make([]al.Inputs, 0, len(primary)+len(included))
	ids := map[closureResource]int64{}
	for _, set := range [][]any{primary, included} {
		for _, v := range set {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			r, ok := v.(al.Inputs)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			id, e := closureResourceID(r)
			if e != nil {
				return nil, e
			}
			if ids[id] != 0 {
				return nil, al.Reject(al.Conflict)
			}
			resources = append(resources, r)
			ids[id] = int64(len(resources))
		}
	}
	edges := []any{}
	var unresolved, unmaterialized int64
	for i, r := range resources {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		raw, present := r["relationships"]
		if !present {
			continue
		}
		rels, ok := raw.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(rels) > 32 {
			return nil, al.Reject(al.Limit)
		}
		for j, name := range slices.Sorted(maps.Keys(rels)) {
			if !closureLabel(name) {
				return nil, al.Reject(al.Invalid)
			}
			if len(name) > 128 {
				return nil, al.Reject(al.Limit)
			}
			rel, ok := rels[name].(al.Inputs)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			raw, has := rel["data"]
			if !has {
				unmaterialized++
				continue
			}
			var links []any
			switch x := raw.(type) {
			case nil:
			case []any:
				links = x
			case al.Inputs:
				links = []any{x}
			default:
				return nil, al.Reject(al.Invalid)
			}
			if len(links) > 128 {
				return nil, al.Reject(al.Limit)
			}
			seen := map[closureResource]bool{}
			for k, x := range links {
				if ctx.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				link, ok := x.(al.Inputs)
				if !ok {
					return nil, al.Reject(al.Invalid)
				}
				id, e := closureResourceID(link)
				if e != nil {
					return nil, e
				}
				if seen[id] {
					return nil, al.Reject(al.Conflict)
				}
				seen[id] = true
				if len(edges) == 512 {
					return nil, al.Reject(al.Limit)
				}
				var target any
				if dst := ids[id]; dst > 0 {
					target = dst
				} else {
					unresolved++
				}
				edges = append(edges, al.Inputs{"source_ordinal": int64(i + 1), "relationship_ordinal": int64(j + 1), "link_ordinal": int64(k + 1), "target_ordinal": target})
			}
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"primary_count": int64(len(primary)), "included_count": int64(len(included)), "edges": edges, "unresolved_links": unresolved, "relationships_without_data": unmaterialized}, nil
}

type closureHint struct{ target, relation, as string }

func compareClosureHints(ctx context.Context, in al.Inputs) (any, error) {
	parse := func(a []any) ([]closureHint, map[closureHint]int64, error) {
		if len(a) > 128 {
			return nil, nil, al.Reject(al.Limit)
		}
		out := []closureHint{}
		pos := map[closureHint]int64{}
		for _, v := range a {
			if ctx.Err() != nil {
				return nil, nil, al.Reject(al.Canceled)
			}
			r, ok := v.(al.Inputs)
			if !ok || len(r) != 3 {
				return nil, nil, al.Reject(al.Invalid)
			}
			t, x := r["target"].(string)
			rel, y := r["relation"].(string)
			as, z := r["as"].(string)
			if !x || !y || !z || !closureLocalID(t) {
				return nil, nil, al.Reject(al.Invalid)
			}
			if len(t) > 2048 {
				return nil, nil, al.Reject(al.Limit)
			}
			if rel != "preload" && rel != "modulepreload" {
				return nil, nil, al.Reject(al.Invalid)
			}
			switch as {
			case "", "audio", "document", "fetch", "font", "image", "script", "style", "track", "video", "worker":
			default:
				return nil, nil, al.Reject(al.Invalid)
			}
			k := closureHint{t, rel, as}
			if pos[k] != 0 {
				return nil, nil, al.Reject(al.Conflict)
			}
			out = append(out, k)
			pos[k] = int64(len(out))
		}
		return out, pos, nil
	}
	hint, hp, e := parse(in["hints"].([]any))
	if e != nil {
		return nil, e
	}
	final, fp, e := parse(in["final"].([]any))
	if e != nil {
		return nil, e
	}
	matched, earlyOnly, finalOnly := []any{}, []any{}, []any{}
	for i, k := range hint {
		if p := fp[k]; p > 0 {
			matched = append(matched, al.Inputs{"hint_ordinal": int64(i + 1), "final_ordinal": p})
		} else {
			earlyOnly = append(earlyOnly, int64(i+1))
		}
	}
	for i, k := range final {
		if hp[k] == 0 {
			finalOnly = append(finalOnly, int64(i+1))
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"matched": matched, "hint_only_ordinals": earlyOnly, "final_only_ordinals": finalOnly}, nil
}

func projectClosureDependencies(ctx context.Context, in al.Inputs) (any, error) {
	s, name := in["text"].(string), in["name"].(string)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(s) > 256<<10 || len(name) > 128 {
		return nil, al.Reject(al.Limit)
	}
	if !closureLocalID(name) {
		return nil, al.Reject(al.Invalid)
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
	if !ok || !strings.HasPrefix(version, "3.1.") || !openAPIDeclaredVersion(version) {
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
	raw, has := schemas[name]
	if !has {
		return nil, al.Reject(al.Unavailable)
	}
	schema, ok := raw.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if _, has := schema["$ref"]; has {
		return nil, al.Reject(al.Invalid)
	}
	out := []any{}
	v, has = schema["dependentRequired"]
	if !has {
		return out, nil
	}
	deps, ok := v.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(deps) > 64 {
		return nil, al.Reject(al.Limit)
	}
	for _, prop := range slices.Sorted(maps.Keys(deps)) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		required, ok := deps[prop].([]any)
		if !ok || !closureLabel(prop) {
			return nil, al.Reject(al.Invalid)
		}
		if len(prop) > 128 || len(required) > 64 {
			return nil, al.Reject(al.Limit)
		}
		seen := map[string]bool{}
		for _, v := range required {
			s, ok := v.(string)
			if !ok || !closureLabel(s) {
				return nil, al.Reject(al.Invalid)
			}
			if len(s) > 128 || len(out) == 256 {
				return nil, al.Reject(al.Limit)
			}
			if seen[s] {
				return nil, al.Reject(al.Conflict)
			}
			seen[s] = true
			out = append(out, al.Inputs{"property": prop, "requires": s})
		}
	}
	return out, nil
}

func closureHTMLWalk(ctx context.Context, n *html.Node, f func(*html.Node) (bool, error)) error {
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
func projectClosureOwners(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	nodes := []*html.Node{}
	ids := map[string]int{}
	forms := map[*html.Node]int64{}
	nearest := map[*html.Node]int64{}
	e = closureHTMLWalk(ctx, doc, func(n *html.Node) (bool, error) {
		nodes = append(nodes, n)
		if id := htmlDocAttr(n, "id"); id != "" {
			if _, seen := ids[id]; seen {
				ids[id] = -1
			} else {
				ids[id] = len(nodes)
			}
		}
		owner := nearest[n.Parent]
		if htmlDocIs(n, "form") {
			owner = int64(len(nodes))
			forms[n] = owner
		}
		nearest[n] = owner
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
		switch n.Data {
		case "input", "button", "textarea", "select", "fieldset", "output":
		default:
			continue
		}
		if len(out) == 256 {
			return nil, al.Reject(al.Limit)
		}
		var position any
		basis := "none"
		if id, explicit := selectAttrs(n)["form"]; explicit {
			if len(id) > 256 {
				return nil, al.Reject(al.Limit)
			}
			if !closureLocalID(id) {
				return nil, al.Reject(al.Invalid)
			}
			j := ids[id]
			switch {
			case j < 0:
				return nil, al.Reject(al.Conflict)
			case j == 0:
				basis = "explicit_missing"
			default:
				if f := forms[nodes[j-1]]; f == 0 {
					basis = "explicit_nonform"
				} else {
					position = f
					basis = "explicit"
				}
			}
		} else if owner := nearest[n]; owner > 0 {
			position = owner
			basis = "ancestor"
		}
		out = append(out, al.Inputs{"control_ordinal": int64(i + 1), "tag": n.Data, "basis": basis, "form_ordinal": position})
	}
	return out, nil
}

func projectClosureSlots(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	id := in["host_id"].(string)
	if len(id) > 256 {
		return nil, al.Reject(al.Limit)
	}
	if !closureLocalID(id) {
		return nil, al.Reject(al.Invalid)
	}
	host, e := savedUniqueBrowserElement(ctx, doc, id)
	if e != nil {
		return nil, e
	}
	var tpl *html.Node
	var mode string
	for c := host.FirstChild; c != nil; c = c.NextSibling {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if !htmlDocIs(c, "template") {
			continue
		}
		m, has := selectAttrs(c)["shadowrootmode"]
		if !has {
			continue
		}
		if tpl != nil {
			return nil, al.Reject(al.Conflict)
		}
		if m != "open" && m != "closed" {
			return nil, al.Reject(al.Invalid)
		}
		tpl, mode = c, m
	}
	if tpl == nil {
		return nil, al.Reject(al.Unavailable)
	}
	out := []any{}
	slots := map[string]int{}
	e = closureHTMLWalk(ctx, tpl, func(n *html.Node) (bool, error) {
		if !htmlDocIs(n, "slot") {
			return true, nil
		}
		if len(out) == 64 {
			return false, al.Reject(al.Limit)
		}
		key := htmlDocAttr(n, "name")
		if len(key) > 128 {
			return false, al.Reject(al.Limit)
		}
		if key != "" && !closureLocalID(key) {
			return false, al.Reject(al.Invalid)
		}
		if slots[key] != 0 {
			return false, al.Reject(al.Conflict)
		}
		fallback := false
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			if child.Type == html.ElementNode || (child.Type == html.TextNode && strings.TrimSpace(child.Data) != "") {
				fallback = true
				break
			}
		}
		slots[key] = len(out) + 1
		out = append(out, al.Inputs{"ordinal": int64(len(out) + 1), "default": key == "", "has_authored_fallback": fallback, "matched_child_ordinals": []any{}})
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	unmatched := []any{}
	var pos int64
	for c := host.FirstChild; c != nil; c = c.NextSibling {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if c.Type != html.ElementNode || htmlDocIs(c, "template") {
			continue
		}
		pos++
		if pos > 256 {
			return nil, al.Reject(al.Limit)
		}
		key := htmlDocAttr(c, "slot")
		if len(key) > 128 {
			return nil, al.Reject(al.Limit)
		}
		if key != "" && !closureLocalID(key) {
			return nil, al.Reject(al.Invalid)
		}
		if j := slots[key]; j > 0 {
			slot := out[j-1].(al.Inputs)
			slot["matched_child_ordinals"] = append(slot["matched_child_ordinals"].([]any), pos)
		} else {
			unmatched = append(unmatched, pos)
		}
	}
	return al.Inputs{"authored_mode": mode, "slots": out, "unmatched_child_ordinals": unmatched}, nil
}

func auditClosureXMLNil(ctx context.Context, in al.Inputs) (any, error) {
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
		for _, a := range n.a {
			if a.Name.Space != "http://www.w3.org/2001/XMLSchema-instance" || a.Name.Local != "nil" {
				continue
			}
			var nilValue bool
			switch strings.Trim(a.Value, " \t\r\n") {
			case "true", "1":
				nilValue = true
			case "false", "0":
			default:
				return nil, al.Reject(al.Invalid)
			}
			if len(out) == 256 {
				return nil, al.Reject(al.Limit)
			}
			textPresent := n.text.Len() != 0
			out = append(out, al.Inputs{"ordinal": ordinal, "nil": nilValue, "direct_characters": textPresent, "element_children": int64(len(n.kids)), "nil_conflict": nilValue && (textPresent || len(n.kids) > 0)})
		}
		for i := len(n.kids) - 1; i >= 0; i-- {
			nodes = append(nodes, n.kids[i])
		}
	}
	return out, nil
}
