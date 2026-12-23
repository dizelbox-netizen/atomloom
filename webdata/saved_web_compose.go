package webdata

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerSavedWebCompose(r *al.Registry) error {
	for _, s := range []struct {
		name   string
		ports  al.Ports
		output al.Kind
		apply  func(context.Context, al.Inputs) (any, error)
	}{
		{"openapi.resolve_declared_status_selector", al.Ports{"text": al.String, "method": al.String, "path": al.String, "status": al.Int}, al.Object, resolveLocalStatusSelector},
		{"openapi.bind_declared_path_segments", al.Ports{"template": al.String, "parameters": al.Object}, al.String, bindLocalPathSegments},
		{"openapi.match_saved_path_segments", al.Ports{"template": al.String, "path": al.String}, al.Object, matchLocalPathSegments},
		{"html.project_table_body_records", al.Ports{"html": al.String, "index": al.Int, "skip_rows": al.Int, "columns": al.Array}, al.Records, projectLocalTableBody},
		{"xml.project_expanded_tree_index", al.Ports{"text": al.String}, al.Records, projectLocalXMLIndex},
		{"http.choose_offered_content_coding", al.Ports{"values": al.Array, "offers": al.Array}, al.Object, chooseLocalCoding},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: s.name, Version: "1.0.0", Inputs: s.ports, Output: s.output, Effect: al.Pure}, Apply: s.apply}); e != nil {
			return e
		}
	}
	return nil
}
func resolveLocalStatusSelector(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	status := in["status"].(int64)
	if status < 100 || status > 599 {
		return nil, al.Reject(al.Invalid)
	}
	if _, e := openAPIDeclaredSelect(in); e != nil {
		return nil, e
	}
	v, e := al.Decode([]byte(in["text"].(string)))
	if e != nil {
		return nil, e
	}
	op := v.(al.Inputs)["paths"].(al.Inputs)[in["path"].(string)].(al.Inputs)[strings.ToLower(in["method"].(string))].(al.Inputs)
	m, ok := op["responses"].(al.Inputs)
	if !ok || len(m) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(m) > 128 {
		return nil, al.Reject(al.Limit)
	}
	for k, row := range m {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		x, ok := row.(al.Inputs)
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
	for i, k := range []string{strconv.FormatInt(status, 10), strconv.FormatInt(status/100, 10) + "XX", "default"} {
		if _, ok := m[k]; ok {
			return al.Inputs{"selector": k, "basis": []string{"exact", "range", "default"}[i]}, nil
		}
	}
	return al.Inputs{"selector": nil, "basis": "none"}, nil
}

type localPathPart struct {
	value string
	param bool
}

func localUnreserved(s string) bool {
	if s == "" || s == "." || s == ".." {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.ContainsRune("-._~", rune(c))) {
			return false
		}
	}
	return true
}
func localPathParts(path string, templated bool) ([]localPathPart, error) {
	if len(path) > 2048 {
		return nil, al.Reject(al.Limit)
	}
	if !strings.HasPrefix(path, "/") {
		return nil, al.Reject(al.Invalid)
	}
	out := []localPathPart{}
	seen := map[string]bool{}
	if path == "/" {
		return out, nil
	}
	for s := range strings.SplitSeq(path[1:], "/") {
		if len(out) == 32 || len(s) > 256 {
			return nil, al.Reject(al.Limit)
		}
		part := localPathPart{value: s}
		if templated && strings.HasPrefix(s, "{") && strings.HasSuffix(s, "}") {
			key := s[1 : len(s)-1]
			if !localUnreserved(key) || len(key) > 64 {
				return nil, al.Reject(al.Invalid)
			}
			if seen[key] {
				return nil, al.Reject(al.Conflict)
			}
			seen[key] = true
			part = localPathPart{value: key, param: true}
		} else if !localUnreserved(s) {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, part)
	}
	return out, nil
}
func bindLocalPathSegments(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	parts, e := localPathParts(in["template"].(string), true)
	if e != nil {
		return nil, e
	}
	values := in["parameters"].(al.Inputs)
	if len(values) > 32 {
		return nil, al.Reject(al.Limit)
	}
	used := 0
	out := []string{}
	for _, p := range parts {
		s := p.value
		if p.param {
			v, ok := values[p.value].(string)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			if len(v) > 256 {
				return nil, al.Reject(al.Limit)
			}
			if !localUnreserved(v) {
				return nil, al.Reject(al.Invalid)
			}
			s = v
			used++
		}
		out = append(out, s)
	}
	if used != len(values) {
		return nil, al.Reject(al.Invalid)
	}
	result := "/" + strings.Join(out, "/")
	if len(result) > 2048 {
		return nil, al.Reject(al.Limit)
	}
	return result, nil
}
func matchLocalPathSegments(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	template, e := localPathParts(in["template"].(string), true)
	if e != nil {
		return nil, e
	}
	path, e := localPathParts(in["path"].(string), false)
	if e != nil {
		return nil, e
	}
	nope := al.Inputs{"matched": false, "parameters": al.Inputs{}}
	if len(template) != len(path) {
		return nope, nil
	}
	m := al.Inputs{}
	for i, p := range template {
		if p.param {
			m[p.value] = path[i].value
		} else if p.value != path[i].value {
			return nope, nil
		}
	}
	return al.Inputs{"matched": true, "parameters": m}, nil
}

func projectLocalTableBody(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	source := in["html"].(string)
	if len(source) > 256<<10 {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(source) {
		return nil, al.Reject(al.Invalid)
	}
	skip := in["skip_rows"].(int64)
	if skip < 0 || skip > spanTableRows {
		return nil, al.Reject(al.Invalid)
	}
	raw := in["columns"].([]any)
	if len(raw) == 0 || len(raw) > spanTableCols {
		return nil, al.Reject(al.Invalid)
	}
	names := []string{}
	seen := map[string]bool{}
	for _, v := range raw {
		s, ok := v.(string)
		if !ok || s == "" || !utf8.ValidString(s) || strings.ContainsAny(s, "\x00\uFFFD\r\n") {
			return nil, al.Reject(al.Invalid)
		}
		if len(s) > 512 {
			return nil, al.Reject(al.Limit)
		}
		if seen[s] {
			return nil, al.Reject(al.Conflict)
		}
		seen[s] = true
		names = append(names, s)
	}
	root, e := boundedHTMLSelectDOM(ctx, source)
	if e != nil {
		return nil, e
	}
	v, e := htmlSpanTable(root, in)
	if e != nil {
		return nil, e
	}
	grid, cells := v.(al.Inputs)["owners"].([]any), v.(al.Inputs)["cells"].([]any)
	if skip > int64(len(grid)) || len(grid[0].([]any)) != len(names) {
		return nil, al.Reject(al.Invalid)
	}
	out := []any{}
	bytes := 2
	for _, row := range grid[skip:] {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := al.Inputs{}
		for c, x := range row.([]any) {
			cell := cells[x.(int64)].(al.Inputs)
			if cell["kind"] != "td" || cell["row"].(int64) < skip {
				return nil, al.Reject(al.Invalid)
			}
			r[names[c]] = cell["text"]
		}
		wire, e := json.Marshal(r)
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		bytes += len(wire) + 1
		if bytes > 256<<10 {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, r)
	}
	return out, nil
}
func projectLocalXMLIndex(ctx context.Context, in al.Inputs) (any, error) {
	root, e := parseBoundedXMLProfileContext(ctx, in["text"].(string), true, false)
	if e != nil {
		return nil, e
	}
	out := []any{}
	bytes := 2
	var visit func(*xn, any, int64) error
	visit = func(n *xn, parent any, sib int64) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if len(out) == 256 {
			return al.Reject(al.Limit)
		}
		ord := int64(len(out) + 1)
		row := al.Inputs{"ordinal": ord, "parent_ordinal": parent, "sibling_ordinal": sib, "local": n.name.Local, "namespace": n.name.Space}
		wire, e := json.Marshal(row)
		if e != nil {
			return al.Reject(al.Invalid)
		}
		bytes += len(wire) + 1
		if bytes > 128<<10 {
			return al.Reject(al.Limit)
		}
		out = append(out, row)
		for i, k := range n.kids {
			if e := visit(k, ord, int64(i+1)); e != nil {
				return e
			}
		}
		return nil
	}
	if e := visit(root, nil, 1); e != nil {
		return nil, e
	}
	return out, nil
}

func chooseLocalCoding(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	values, offers := in["values"].([]any), in["offers"].([]any)
	if len(offers) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(values) > 16 || len(offers) > 64 {
		return nil, al.Reject(al.Limit)
	}
	q := map[string]int64{}
	total := 0
	empty := len(values) == 1
	if empty {
		s, ok := values[0].(string)
		empty = ok && len(s) <= 4096 && strings.Trim(s, " \t") == ""
	}
	for _, raw := range values {
		if empty {
			break
		}
		s, ok := raw.(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(s) > 4096-total {
			return nil, al.Reject(al.Limit)
		}
		total += len(s)
		for item := range strings.SplitSeq(s, ",") {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if len(q) == 64 {
				return nil, al.Reject(al.Limit)
			}
			a, p, has := strings.Cut(item, ";")
			a = strings.Trim(a, " \t")
			if a == "" || len(a) > 64 || scanCacheToken(a, 0) != len(a) {
				return nil, al.Reject(al.Invalid)
			}
			a = strings.ToLower(a)
			if _, dup := q[a]; dup {
				return nil, al.Reject(al.Conflict)
			}
			w := int64(1000)
			if has {
				v, ok := strings.CutPrefix(strings.Trim(p, " \t"), "q=")
				if !ok {
					return nil, al.Reject(al.Invalid)
				}
				n, e := savedAcceptQuality(v)
				if e != nil {
					return nil, e
				}
				w = n
			}
			q[a] = w
		}
	}
	seen := map[string]bool{}
	best, winner := int64(0), int64(-1)
	for i, v := range offers {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s, ok := v.(string)
		if !ok || s == "" || len(s) > 64 || scanCacheToken(s, 0) != len(s) || s == "*" {
			return nil, al.Reject(al.Invalid)
		}
		s = strings.ToLower(s)
		if seen[s] {
			return nil, al.Reject(al.Conflict)
		}
		seen[s] = true
		score, explicit := q[s]
		wild, wildSet := q["*"]
		if !explicit {
			switch {
			case len(values) == 0:
				score = 1000
			case s == "identity":
				if !wildSet || wild != 0 {
					score = 1000
				}
			case wildSet:
				score = wild
			}
		}
		if score > best {
			best, winner = score, int64(i)
		}
	}
	if winner < 0 {
		return al.Inputs{"selected": false, "offer_index": nil, "quality_milli": nil}, nil
	}
	return al.Inputs{"selected": true, "offer_index": winner, "quality_milli": best}, nil
}
