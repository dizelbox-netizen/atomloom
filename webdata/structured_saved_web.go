package webdata

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerStructuredSavedWeb(r *al.Registry) error {
	for _, s := range []struct {
		name   string
		ports  al.Ports
		output al.Kind
		apply  func(context.Context, al.Inputs) (any, error)
	}{
		{"html.extract_heading_sections", al.Ports{"html": al.String}, al.Records, extractSavedHeadingSections},
		{"html.evaluate_selector_contract", al.Ports{"html": al.String, "rules": al.Records}, al.Records, evaluateSavedSelectors},
		{"xml.project_expanded_ancestor_paths", al.Ports{"text": al.String, "target": al.Object}, al.Records, projectSavedAncestorPaths},
		{"openapi.project_response_status_intervals", al.Ports{"text": al.String, "method": al.String, "path": al.String}, al.Records, projectSavedStatusIntervals},
		{"http.project_cache_control_budget", al.Ports{"values": al.Array, "scope": al.String}, al.Object, projectSavedCacheBudget},
		{"http.project_link_relation_targets", al.Ports{"value": al.String, "relation": al.String}, al.Records, projectSavedRelations},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: s.name, Version: "1.0.0", Inputs: s.ports, Output: s.output, Effect: al.Pure}, Apply: s.apply}); e != nil {
			return e
		}
	}
	return nil
}

func extractSavedHeadingSections(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	out := []any{}
	var body strings.Builder
	var level int64
	heading := ""
	wire := 2
	flush := func() error {
		if level == 0 {
			return nil
		}
		r := al.Inputs{"ordinal": int64(len(out) + 1), "level": level, "heading": heading, "body": strings.TrimSpace(body.String())}
		b, e := json.Marshal(r)
		if e != nil {
			return al.Reject(al.Invalid)
		}
		wire += len(b) + 1
		if wire > 128<<10 || len(out) == 128 {
			return al.Reject(al.Limit)
		}
		out = append(out, r)
		body.Reset()
		return nil
	}
	e = htmlDocVisit(doc, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if htmlDocSkip(n) || htmlDocIs(n, "head") {
			return false, nil
		}
		if n.Type == html.ElementNode && len(n.Data) == 2 && n.Data[0] == 'h' && n.Data[1] >= '1' && n.Data[1] <= '6' {
			if e := flush(); e != nil {
				return false, e
			}
			text, e := htmlDocText(n)
			if e != nil {
				return false, e
			}
			level, heading = int64(n.Data[1]-'0'), text
			return false, nil
		}
		if level != 0 && n.Type == html.TextNode {
			s := strings.Join(strings.Fields(n.Data), " ")
			if s != "" {
				if len(s)+1 > 16384-body.Len() {
					return false, al.Reject(al.Limit)
				}
				body.WriteString(s)
				body.WriteByte(' ')
			}
		}
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	if e = flush(); e != nil {
		return nil, e
	}
	return out, nil
}

func evaluateSavedSelectors(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	doc := in["html"].(string)
	if len(doc) > 128<<10 {
		return nil, al.Reject(al.Limit)
	}
	rules := in["rules"].([]any)
	if len(rules) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rules) > 16 {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	seen := map[string]bool{}
	for i, raw := range rules {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		name, a := r["name"].(string)
		selector, b := r["selector"].(string)
		lo, c := r["min"].(int64)
		hi, d := r["max"].(int64)
		if !a || !b || !c || !d || name == "" || !utf8.ValidString(name) || strings.ContainsAny(name, "\x00\uFFFD\r\n") || lo < 0 || hi < lo || hi > htmlSelectMaxMatches {
			return nil, al.Reject(al.Invalid)
		}
		if len(name) > 64 {
			return nil, al.Reject(al.Limit)
		}
		if seen[name] {
			return nil, al.Reject(al.Conflict)
		}
		seen[name] = true
		v, e := htmlSelectRecords(ctx, doc, selector, []string{})
		if e != nil {
			return nil, e
		}
		count := int64(len(v.([]any)))
		out = append(out, al.Inputs{"ordinal": int64(i + 1), "name": name, "matches": count, "within": count >= lo && count <= hi})
	}
	return out, nil
}

func projectSavedAncestorPaths(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	name, e := xmlQueryName(in["target"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	root, e := parseBoundedXMLProfileContext(ctx, in["text"].(string), true, false)
	if e != nil {
		return nil, e
	}
	out, ancestors := []any{}, []any{}
	bytes := 2
	var recurse func(*xn) error
	recurse = func(n *xn) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if n.name == name {
			if len(out) == 256 {
				return al.Reject(al.Limit)
			}
			r := al.Inputs{"occurrence": int64(len(out) + 1), "ancestors": append([]any{}, ancestors...)}
			b, e := json.Marshal(r)
			if e != nil {
				return al.Reject(al.Invalid)
			}
			bytes += len(b) + 1
			if bytes > 128<<10 {
				return al.Reject(al.Limit)
			}
			out = append(out, r)
		}
		ancestors = append(ancestors, al.Inputs{"local": n.name.Local, "namespace": n.name.Space})
		for _, x := range n.kids {
			if e := recurse(x); e != nil {
				return e
			}
		}
		ancestors = ancestors[:len(ancestors)-1]
		return nil
	}
	if e := recurse(root); e != nil {
		return nil, e
	}
	return out, nil
}

func projectSavedStatusIntervals(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if _, e := openAPIDeclaredSelect(in); e != nil {
		return nil, e
	}
	decoded, e := al.Decode([]byte(in["text"].(string)))
	if e != nil {
		return nil, e
	}
	op := decoded.(al.Inputs)["paths"].(al.Inputs)[in["path"].(string)].(al.Inputs)[strings.ToLower(in["method"].(string))].(al.Inputs)
	m, ok := op["responses"].(al.Inputs)
	if !ok || len(m) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(m) > 128 {
		return nil, al.Reject(al.Limit)
	}
	for k, v := range m {
		x, ok := v.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if _, ref := x["$ref"]; ref {
			return nil, al.Reject(al.Invalid)
		}
		if k != "default" && (len(k) != 3 || k[0] < '1' || k[0] > '5' || (k[1:] != "XX" && (k[1] < '0' || k[1] > '9' || k[2] < '0' || k[2] > '9'))) {
			return nil, al.Reject(al.Invalid)
		}
	}
	selector := func(s int64) any {
		for _, k := range []string{strconv.FormatInt(s, 10), strconv.FormatInt(s/100, 10) + "XX", "default"} {
			if _, ok := m[k]; ok {
				return k
			}
		}
		return nil
	}
	out := []any{}
	start := int64(100)
	prev := selector(start)
	for s := int64(101); s <= 600; s++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		next := selector(s)
		if s == 600 || next != prev {
			out = append(out, al.Inputs{"first": start, "end_exclusive": s, "selector": prev})
			start, prev = s, next
		}
	}
	return out, nil
}

func projectSavedCacheBudget(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	scope := in["scope"].(string)
	if scope != "private" && scope != "shared" {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := decodeCacheControl(ctx, in["values"].([]any))
	if e != nil {
		return nil, e
	}
	have := map[string]bool{}
	seconds := map[string]int64{}
	for _, x := range rows.([]any) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := x.(al.Inputs)
		k := row["name"].(string)
		switch k {
		case "max-age", "s-maxage", "no-cache", "no-store", "private", "public", "must-revalidate":
		default:
			continue
		}
		if have[k] {
			return nil, al.Reject(al.Conflict)
		}
		have[k] = true
		if k == "max-age" || k == "s-maxage" {
			t, ok := row["value"].(string)
			if !ok || t == "" {
				return nil, al.Reject(al.Invalid)
			}
			for i := 0; i < len(t); i++ {
				if t[i] < '0' || t[i] > '9' {
					return nil, al.Reject(al.Invalid)
				}
			}
			n, e := strconv.ParseInt(t, 10, 64)
			if e != nil {
				return nil, al.Reject(al.Limit)
			}
			seconds[k] = n
		} else if row["kind"] != "bare" {
			return nil, al.Reject(al.Invalid)
		}
	}
	if have["private"] && have["public"] {
		return nil, al.Reject(al.Conflict)
	}
	var budget any
	kind := "none"
	if scope == "shared" && have["s-maxage"] {
		budget, kind = seconds["s-maxage"], "s-maxage"
	} else if have["max-age"] {
		budget, kind = seconds["max-age"], "max-age"
	}
	return al.Inputs{"declared_budget_seconds": budget, "basis": kind, "no_store": have["no-store"], "no_cache": have["no-cache"], "private": have["private"], "must_revalidate": have["must-revalidate"]}, nil
}

func projectSavedRelations(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rel := in["relation"].(string)
	if len(rel) > 64 {
		return nil, al.Reject(al.Limit)
	}
	if rel == "" || rel[0] < 'a' || rel[0] > 'z' {
		return nil, al.Reject(al.Invalid)
	}
	for i := 0; i < len(rel); i++ {
		x := rel[i]
		if !(x >= 'a' && x <= 'z' || x >= '0' && x <= '9' || x == '-' || x == '.') {
			return nil, al.Reject(al.Invalid)
		}
	}
	if _, e := linkHeaderRelations(rel); e != nil {
		return nil, e
	}
	v, e := decodeLinkHeader(ctx, in["value"].(string))
	if e != nil {
		return nil, e
	}
	out := []any{}
	for i, x := range v.([]any) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := x.(al.Inputs)
		for _, t := range r["relations"].([]any) {
			if t == rel {
				out = append(out, al.Inputs{"field_ordinal": int64(i + 1), "href": r["href"], "media_type": r["media_type"]})
				break
			}
		}
	}
	return out, nil
}
