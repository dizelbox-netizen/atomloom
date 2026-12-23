package webdata

import (
	"context"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerSavedDocumentComposition(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		run   func(context.Context, al.Inputs) (any, error)
	}{
		{"html.extract_definition_list_groups", al.Ports{"html": al.String, "index": al.Int}, al.Records, extractDefinitionGroups},
		{"html.build_heading_hierarchy", al.Ports{"html": al.String}, al.Records, buildHeadingHierarchy},
		{"http.decode_accept_language_ranges", al.Ports{"values": al.Array}, al.Records, decodeSavedLanguageRanges},
		{"http.evaluate_saved_retry_window", al.Ports{"values": al.Array, "reference_unix": al.Int, "earliest": al.Int, "deadline": al.Int}, al.Object, evaluateSavedRetryWindow},
		{"openapi.project_declared_response_headers", al.Ports{"text": al.String, "method": al.String, "path": al.String, "status_selector": al.String}, al.Records, projectSavedResponseHeaders},
		{"xml.project_expanded_child_sequence", al.Ports{"text": al.String, "parent": al.Object}, al.Records, projectExpandedChildren},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.run}); e != nil {
			return e
		}
	}
	return nil
}
func boundedCompositionHTML(ctx context.Context, source string) (*html.Node, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(source) > 256<<10 {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(source) || strings.ContainsAny(source, "\x00\uFFFD") {
		return nil, al.Reject(al.Invalid)
	}
	return boundedHTMLSelectDOM(ctx, source)
}
func extractDefinitionGroups(ctx context.Context, in al.Inputs) (any, error) {
	index := in["index"].(int64)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if index < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if index >= 256 {
		return nil, al.Reject(al.Limit)
	}
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	var selected *html.Node
	if e := htmlDocVisit(doc, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if selected != nil || htmlDocSkip(n) {
			return false, nil
		}
		if htmlDocIs(n, "dl") {
			if index == 0 {
				selected = n
				return false, nil
			}
			index--
		}
		return true, nil
	}); e != nil {
		return nil, e
	}
	if selected == nil {
		return nil, al.Reject(al.Unavailable)
	}
	out, terms, defs := []any{}, []any{}, []any{}
	bytes := 0
	flush := func() error {
		if len(terms) == 0 || len(defs) == 0 {
			return al.Reject(al.Invalid)
		}
		if len(out) == 128 {
			return al.Reject(al.Limit)
		}
		out = append(out, al.Inputs{"terms": terms, "definitions": defs})
		terms, defs = []any{}, []any{}
		return nil
	}
	for n := selected.FirstChild; n != nil; n = n.NextSibling {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if n.Type == html.CommentNode || (n.Type == html.TextNode && strings.Trim(n.Data, " \t\n\r\f") == "") {
			continue
		}
		if !htmlDocIs(n, "dt") && !htmlDocIs(n, "dd") {
			return nil, al.Reject(al.Invalid)
		}
		if e := htmlDocVisit(n, func(x *html.Node) (bool, error) {
			if ctx.Err() != nil {
				return false, al.Reject(al.Canceled)
			}
			if htmlDocIs(x, "dl") || htmlDocIs(x, "dt") || htmlDocIs(x, "dd") {
				return false, al.Reject(al.Invalid)
			}
			return !htmlDocSkip(x), nil
		}); e != nil {
			return nil, e
		}
		text, e := htmlDocText(n)
		if e != nil {
			return nil, e
		}
		bytes += len(text)
		if bytes > 64<<10 {
			return nil, al.Reject(al.Limit)
		}
		if n.Data == "dt" {
			if len(defs) > 0 {
				if e := flush(); e != nil {
					return nil, e
				}
			}
			if len(terms) == 32 {
				return nil, al.Reject(al.Limit)
			}
			terms = append(terms, text)
		} else {
			if len(terms) == 0 {
				return nil, al.Reject(al.Invalid)
			}
			if len(defs) == 32 {
				return nil, al.Reject(al.Limit)
			}
			defs = append(defs, text)
		}
	}
	if len(terms) != 0 || len(defs) != 0 {
		if e := flush(); e != nil {
			return nil, e
		}
	}
	return out, nil
}
func buildHeadingHierarchy(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	raw, e := htmlDocOutline(doc, in)
	if e != nil {
		return nil, e
	}
	rows := raw.([]any)
	if len(rows) > 256 {
		return nil, al.Reject(al.Limit)
	}
	type node struct{ ordinal, level int64 }
	var stack []node
	out := []any{}
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		level := r["level"].(int64)
		for len(stack) > 0 && stack[len(stack)-1].level >= level {
			stack = stack[:len(stack)-1]
		}
		var parent any
		if len(stack) > 0 {
			parent = stack[len(stack)-1].ordinal
		}
		ord := int64(i + 1)
		out = append(out, al.Inputs{"ordinal": ord, "level": level, "text": r["text"], "parent_ordinal": parent})
		stack = append(stack, node{ord, level})
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}
func decodeSavedLanguageRanges(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	values := in["values"].([]any)
	if len(values) > 16 {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	seen := map[string]bool{}
	bytes := 0
	for _, v := range values {
		s, ok := v.(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(s) > 4096-bytes {
			return nil, al.Reject(al.Limit)
		}
		bytes += len(s)
		for item := range strings.SplitSeq(s, ",") {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if len(out) == 64 {
				return nil, al.Reject(al.Limit)
			}
			tag, weight, eq := strings.Cut(item, ";")
			tag = strings.Trim(tag, " \t")
			if len(tag) > 63 {
				return nil, al.Reject(al.Limit)
			}
			if tag != "*" {
				for i, part := range strings.Split(tag, "-") {
					if len(part) == 0 || len(part) > 8 {
						return nil, al.Reject(al.Invalid)
					}
					for j := 0; j < len(part); j++ {
						c := part[j]
						if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || i > 0 && c >= '0' && c <= '9') {
							return nil, al.Reject(al.Invalid)
						}
					}
				}
			}
			q := int64(1000)
			if eq {
				w, ok := strings.CutPrefix(strings.Trim(weight, " \t"), "q=")
				if !ok {
					return nil, al.Reject(al.Invalid)
				}
				h, f, _ := strings.Cut(w, ".")
				if (h != "0" && h != "1") || len(f) > 3 {
					return nil, al.Reject(al.Invalid)
				}
				for i := 0; i < len(f); i++ {
					if f[i] < '0' || f[i] > '9' || h == "1" && f[i] != '0' {
						return nil, al.Reject(al.Invalid)
					}
				}
				if h == "0" {
					q, _ = strconv.ParseInt(f+strings.Repeat("0", 3-len(f)), 10, 64)
				}
			}
			tag = strings.ToLower(tag)
			if seen[tag] {
				return nil, al.Reject(al.Conflict)
			}
			seen[tag] = true
			out = append(out, al.Inputs{"range": tag, "quality_milli": q})
		}
	}
	return out, nil
}
func evaluateSavedRetryWindow(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	ref, earliest, deadline := in["reference_unix"].(int64), in["earliest"].(int64), in["deadline"].(int64)
	if ref < 0 || earliest < ref || deadline < earliest {
		return nil, al.Reject(al.Invalid)
	}
	v, e := decodeSavedRetryAfter(in["values"].([]any), ref)
	if e != nil {
		return nil, e
	}
	delay := v.(al.Inputs)["delay_seconds"].(int64)
	var attempt any
	if delay <= math.MaxInt64-ref {
		when := max(earliest, ref+delay)
		if when <= deadline {
			attempt = when
		}
	}
	return al.Inputs{"within_window": attempt != nil, "earliest_admissible_unix": attempt}, nil
}
func projectSavedResponseHeaders(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	k := in["status_selector"].(string)
	if k != "default" && (len(k) != 3 || k[0] < '1' || k[0] > '5' || (k[1:] != "XX" && (k[1] < '0' || k[1] > '9' || k[2] < '0' || k[2] > '9'))) {
		return nil, al.Reject(al.Invalid)
	}
	if _, e := openAPIDeclaredSelect(in); e != nil {
		return nil, e
	}
	v, e := al.Decode([]byte(in["text"].(string)))
	if e != nil {
		return nil, e
	}
	item := v.(al.Inputs)["paths"].(al.Inputs)[in["path"].(string)].(al.Inputs)
	op := item[strings.ToLower(in["method"].(string))].(al.Inputs)
	responses, ok := op["responses"].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(responses) > 128 {
		return nil, al.Reject(al.Limit)
	}
	raw, exists := responses[k]
	if !exists {
		return nil, al.Reject(al.Unavailable)
	}
	r, ok := raw.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if _, ref := r["$ref"]; ref {
		return nil, al.Reject(al.Invalid)
	}
	h, exists := r["headers"]
	if !exists {
		return []any{}, nil
	}
	m, ok := h.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(m) > 128 {
		return nil, al.Reject(al.Limit)
	}
	fields := map[string]bool{}
	names := []string{}
	for name, raw := range m {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(name) > 128 {
			return nil, al.Reject(al.Limit)
		}
		if name == "" || scanCacheToken(name, 0) != len(name) {
			return nil, al.Reject(al.Invalid)
		}
		n := strings.ToLower(name)
		if _, seen := fields[n]; seen {
			return nil, al.Reject(al.Conflict)
		}
		o, ok := raw.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if _, ref := o["$ref"]; ref {
			return nil, al.Reject(al.Invalid)
		}
		required := false
		if x, has := o["required"]; has {
			var valid bool
			required, valid = x.(bool)
			if !valid {
				return nil, al.Reject(al.Invalid)
			}
		}
		fields[n] = required
		names = append(names, n)
	}
	slices.Sort(names)
	out := []any{}
	for _, n := range names {
		out = append(out, al.Inputs{"name": n, "required": fields[n]})
	}
	return out, nil
}
func projectExpandedChildren(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	p, e := xmlQueryName(in["parent"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	root, e := parseBoundedXMLProfileContext(ctx, in["text"].(string), true, false)
	if e != nil {
		return nil, e
	}
	out := []any{}
	bytes := 0
	var visit func(*xn) error
	visit = func(n *xn) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if n.name == p {
			if len(out) == 256 || len(n.kids) > 256 {
				return al.Reject(al.Limit)
			}
			rows := []any{}
			for _, c := range n.kids {
				if ctx.Err() != nil {
					return al.Reject(al.Canceled)
				}
				bytes += len(c.name.Local) + len(c.name.Space) + 32
				if bytes > 64<<10 {
					return al.Reject(al.Limit)
				}
				rows = append(rows, al.Inputs{"local": c.name.Local, "namespace": c.name.Space})
			}
			out = append(out, al.Inputs{"parent_ordinal": int64(len(out) + 1), "children": rows})
		}
		for _, c := range n.kids {
			if e := visit(c); e != nil {
				return e
			}
		}
		return nil
	}
	if e := visit(root); e != nil {
		return nil, e
	}
	return out, nil
}
