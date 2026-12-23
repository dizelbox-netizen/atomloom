package webdata

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerSavedEvidenceTopologies(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"api.audit_saved_offset_pages", al.Ports{"pages": al.Records, "total": al.Int}, al.Object, auditEvidenceOffset},
		{"http.audit_saved_content_decode_stages", al.Ports{"codings": al.Array, "stages": al.Records, "wire_bytes": al.Int, "body_bytes": al.Int}, al.Object, auditEvidenceDecode},
		{"html.project_authored_popover_bindings", al.Ports{"html": al.String}, al.Records, projectEvidencePopovers},
		{"html.project_table_column_group_ranges", al.Ports{"html": al.String, "index": al.Int}, al.Records, projectEvidenceCols},
		{"html.project_authored_direction_scopes", al.Ports{"html": al.String}, al.Records, projectEvidenceDirection},
		{"openapi.project_saved_security_requirement_shape", al.Ports{"text": al.String, "method": al.String, "path": al.String}, al.Object, projectEvidenceSecurityShape},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}

func auditEvidenceOffset(ctx context.Context, in al.Inputs) (any, error) {
	total := in["total"].(int64)
	a := in["pages"].([]any)
	if total < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > 256 {
		return nil, al.Reject(al.Limit)
	}
	type span struct{ start, end int64 }
	seen := map[int64]bool{}
	spans := []span{}
	var empty int64
	for _, v := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := v.(al.Inputs)
		if !ok || len(row) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		start, x := row["offset"].(int64)
		count, y := row["observed_count"].(int64)
		if !x || !y || start < 0 || count < 0 || start > total || count > total-start {
			return nil, al.Reject(al.Invalid)
		}
		if seen[start] {
			return nil, al.Reject(al.Conflict)
		}
		seen[start] = true
		if count == 0 {
			empty++
			continue
		}
		spans = append(spans, span{start, start + count})
	}
	slices.SortFunc(spans, func(a, b span) int {
		if a.start < b.start {
			return -1
		}
		if a.start > b.start {
			return 1
		}
		return 0
	})
	end, covered, overlap := int64(0), int64(0), int64(0)
	gaps := []any{}
	for _, s := range spans {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if s.start > end {
			gaps = append(gaps, al.Inputs{"start": end, "end_exclusive": s.start})
		}
		if s.start < end {
			overlap++
		}
		if s.end > end {
			covered += s.end - max(s.start, end)
			end = s.end
		}
	}
	if end < total {
		gaps = append(gaps, al.Inputs{"start": end, "end_exclusive": total})
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"covered_slots": covered, "empty_pages": empty, "overlapping_pages": overlap, "gaps": gaps}, nil
}

func evidenceCoding(v any) (string, bool) {
	s, ok := v.(string)
	if !ok || s == "" || len(s) > 64 {
		return "", false
	}
	for i := range len(s) {
		if !linkHeaderTchar(s[i]) {
			return "", false
		}
	}
	s = strings.ToLower(s)
	return s, s != "identity" && s != "*"
}
func auditEvidenceDecode(ctx context.Context, in al.Inputs) (any, error) {
	a, b := in["codings"].([]any), in["stages"].([]any)
	wire, body := in["wire_bytes"].(int64), in["body_bytes"].(int64)
	if len(a) > 32 || len(b) > 32 {
		return nil, al.Reject(al.Limit)
	}
	if len(a) != len(b) || wire < 0 || body < 0 {
		return nil, al.Reject(al.Invalid)
	}
	names := make([]string, len(a))
	for i, v := range a {
		s, ok := evidenceCoding(v)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		names[i] = s
	}
	out := []any{}
	prev := wire
	for i, v := range b {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := v.(al.Inputs)
		if !ok || len(row) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		name, x := evidenceCoding(row["coding"])
		inCount, y := row["input_bytes"].(int64)
		outCount, z := row["output_bytes"].(int64)
		if !x || !y || !z || inCount < 0 || outCount < 0 {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, al.Inputs{"ordinal": int64(i + 1), "coding_matches": names[len(names)-1-i] == name, "input_bytes_match": inCount == prev})
		prev = outCount
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"stages": out, "final_bytes_match": prev == body}, nil
}

func evidenceHTMLWalk(ctx context.Context, n *html.Node, f func(*html.Node) (bool, error)) error {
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
func evidenceClean(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, '\uFFFD') && strings.IndexFunc(s, unicode.IsControl) < 0
}

func evidenceASCIILower(s string) (string, error) {
	for i := range len(s) {
		if s[i] >= 128 {
			return "", al.Reject(al.Invalid)
		}
	}
	return strings.ToLower(s), nil
}

func projectEvidencePopovers(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	nodes := []*html.Node{}
	ids := map[string]int{}
	e = evidenceHTMLWalk(ctx, doc, func(n *html.Node) (bool, error) {
		nodes = append(nodes, n)
		if id := htmlDocAttr(n, "id"); id != "" {
			if _, found := ids[id]; found {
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
		if n.Data != "button" && n.Data != "input" {
			continue
		}
		a := selectAttrs(n)
		id, has := a["popovertarget"]
		if !has {
			continue
		}
		if len(id) > 256 || len(out) == 128 {
			return nil, al.Reject(al.Limit)
		}
		if id == "" || !evidenceClean(id) || strings.IndexFunc(id, unicode.IsSpace) >= 0 {
			return nil, al.Reject(al.Invalid)
		}
		action, e := evidenceASCIILower(a["popovertargetaction"])
		if e != nil {
			return nil, e
		}
		switch action {
		case "":
			action = "toggle"
		case "toggle", "show", "hide":
		default:
			return nil, al.Reject(al.Invalid)
		}
		state := "missing"
		var position, mode any
		j := ids[id]
		if j < 0 {
			return nil, al.Reject(al.Conflict)
		}
		if j > 0 {
			position = int64(j)
			raw, present := selectAttrs(nodes[j-1])["popover"]
			state = "not_popover"
			if present {
				state = "popover"
				keyword, e := evidenceASCIILower(raw)
				if e != nil {
					return nil, e
				}
				switch keyword {
				case "", "auto":
					mode = "auto"
				case "manual":
					mode = "manual"
				case "hint":
					mode = "hint"
				default:
					return nil, al.Reject(al.Invalid)
				}
			}
		}
		out = append(out, al.Inputs{"invoker_ordinal": int64(i + 1), "target_ordinal": position, "action": action, "state": state, "mode": mode})
	}
	return out, nil
}

func evidenceSpan(n *html.Node) (int64, bool, error) {
	raw, present := selectAttrs(n)["span"]
	if !present {
		return 1, false, nil
	}
	if len(raw) > 4 {
		return 0, true, al.Reject(al.Limit)
	}
	v, e := strconv.ParseInt(raw, 10, 64)
	if e != nil || v < 1 || v > 1000 || strconv.FormatInt(v, 10) != raw {
		return 0, true, al.Reject(al.Invalid)
	}
	return v, true, nil
}
func projectEvidenceCols(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	index := in["index"].(int64)
	if index < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if index >= 256 {
		return nil, al.Reject(al.Limit)
	}
	at := int64(0)
	var target *html.Node
	e = evidenceHTMLWalk(ctx, doc, func(n *html.Node) (bool, error) {
		if target != nil {
			return false, nil
		}
		if htmlDocIs(n, "table") {
			if at == index {
				target = n
				return false, nil
			}
			at++
		}
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	if target == nil {
		return nil, al.Reject(al.Unavailable)
	}
	out := []any{}
	var start int64
	for g := target.FirstChild; g != nil; g = g.NextSibling {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if !htmlDocIs(g, "colgroup") {
			continue
		}
		if len(out) == 128 {
			return nil, al.Reject(al.Limit)
		}
		span, groupSpan, e := evidenceSpan(g)
		if e != nil {
			return nil, e
		}
		var cols, width int64
		for c := g.FirstChild; c != nil; c = c.NextSibling {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if !htmlDocIs(c, "col") {
				continue
			}
			if groupSpan {
				return nil, al.Reject(al.Conflict)
			}
			v, _, e := evidenceSpan(c)
			if e != nil {
				return nil, e
			}
			cols++
			width += v
			if width > 4096 {
				return nil, al.Reject(al.Limit)
			}
		}
		if cols == 0 {
			width = span
		}
		if start+width > 4096 {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, al.Inputs{"ordinal": int64(len(out) + 1), "start": start, "end_exclusive": start + width, "columns": width, "source": map[bool]string{true: "children", false: "group"}[cols > 0]})
		start += width
	}
	return out, nil
}

func projectEvidenceDirection(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	type scope struct {
		source  any
		mode    any
		ordinal int64
	}
	byNode := map[*html.Node]scope{}
	out := []any{}
	e = evidenceHTMLWalk(ctx, doc, func(n *html.Node) (bool, error) {
		if len(out) == 512 {
			return false, al.Reject(al.Limit)
		}
		p := byNode[n.Parent]
		state := scope{source: p.source, mode: p.mode, ordinal: int64(len(out) + 1)}
		var authored any
		raw, present := selectAttrs(n)["dir"]
		if present {
			value, e := evidenceASCIILower(raw)
			if e != nil {
				return false, e
			}
			if value != "ltr" && value != "rtl" && value != "auto" {
				return false, al.Reject(al.Invalid)
			}
			authored = value
			state.source, state.mode = state.ordinal, value
		}
		var parent any
		if p.ordinal != 0 {
			parent = p.ordinal
		}
		out = append(out, al.Inputs{"ordinal": state.ordinal, "parent_ordinal": parent, "tag": n.Data, "authored": authored, "scope_ordinal": state.source, "mode": state.mode})
		byNode[n] = state
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}

func projectEvidenceSecurityShape(ctx context.Context, in al.Inputs) (any, error) {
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
	doc := v.(al.Inputs)
	op := doc["paths"].(al.Inputs)[in["path"].(string)].(al.Inputs)[strings.ToLower(in["method"].(string))].(al.Inputs)
	raw, found := op["security"]
	origin := "operation"
	if !found {
		raw, found = doc["security"]
		origin = "root"
	}
	out := []any{}
	if !found {
		return al.Inputs{"source": "absent", "alternatives": out}, nil
	}
	options, ok := raw.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(options) > 64 {
		return nil, al.Reject(al.Limit)
	}
	for i, v := range options {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		req, ok := v.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(req) > 32 {
			return nil, al.Reject(al.Limit)
		}
		sizes := []int64{}
		for key, list := range req {
			if len(key) > 128 {
				return nil, al.Reject(al.Limit)
			}
			if strings.TrimSpace(key) == "" || !evidenceClean(key) {
				return nil, al.Reject(al.Invalid)
			}
			a, ok := list.([]any)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			if len(a) > 32 {
				return nil, al.Reject(al.Limit)
			}
			seen := map[string]bool{}
			for _, v := range a {
				if ctx.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				s, ok := v.(string)
				if !ok || strings.TrimSpace(s) == "" || !evidenceClean(s) {
					return nil, al.Reject(al.Invalid)
				}
				if len(s) > 128 {
					return nil, al.Reject(al.Limit)
				}
				if seen[s] {
					return nil, al.Reject(al.Conflict)
				}
				seen[s] = true
			}
			sizes = append(sizes, int64(len(a)))
		}
		slices.Sort(sizes)
		counts := make([]any, len(sizes))
		for j, s := range sizes {
			counts[j] = s
		}
		out = append(out, al.Inputs{"ordinal": int64(i + 1), "all_of_scheme_count": int64(len(req)), "scope_counts_sorted": counts, "empty_requirement": len(req) == 0})
	}
	return al.Inputs{"source": origin, "alternatives": out}, nil
}
