package webdata

import (
	"context"
	"encoding/xml"
	"strconv"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerSavedReplayEvidence(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"http.project_saved_har_timings", al.Ports{"text": al.String}, al.Records, projectSavedHARTimings},
		{"http.group_saved_content_type_observations", al.Ports{"rows": al.Records}, al.Object, groupSavedMediaObservations},
		{"openapi.audit_saved_operation_observations", al.Ports{"text": al.String, "rows": al.Records}, al.Records, auditSavedOperations},
		{"api.audit_saved_replay_outcomes", al.Ports{"expected": al.Records, "observed": al.Records}, al.Object, auditSavedReplayOutcomes},
		{"html.project_saved_text_blocks", al.Ports{"html": al.String}, al.Records, projectSavedTextBlocks},
		{"xml.project_qualified_path_attribute_presence", al.Ports{"text": al.String, "path": al.Array, "columns": al.Records}, al.Records, projectSavedAttributePresence},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func projectSavedHARTimings(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	src := in["text"].(string)
	if len(src) > 256<<10 {
		return nil, al.Reject(al.Limit)
	}
	raw, e := al.Decode([]byte(src))
	if e != nil {
		return nil, e
	}
	root, ok := raw.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	log, ok := root["log"].(al.Inputs)
	if !ok || log["version"] != "1.2" {
		return nil, al.Reject(al.Invalid)
	}
	rows, ok := log["entries"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > 256 {
		return nil, al.Reject(al.Limit)
	}
	phases := []string{"blocked", "dns", "connect", "send", "wait", "receive", "ssl"}
	out := []any{}
	for i, x := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := x.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		total, ok := row["time"].(int64)
		if !ok || total < 0 {
			return nil, al.Reject(al.Invalid)
		}
		t, ok := row["timings"].(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		outPhases := al.Inputs{}
		for _, k := range phases {
			outPhases[k] = nil
			v, exists := t[k]
			if !exists {
				if k == "send" || k == "wait" || k == "receive" {
					return nil, al.Reject(al.Invalid)
				}
				continue
			}
			n, ok := v.(int64)
			if !ok || n < -1 || n == -1 && (k == "send" || k == "wait" || k == "receive") {
				return nil, al.Reject(al.Invalid)
			}
			if n != -1 {
				outPhases[k] = n
			}
		}
		out = append(out, al.Inputs{"ordinal": int64(i + 1), "total_ms": total, "phases_ms": outPhases})
	}
	return out, nil
}
func groupSavedMediaObservations(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows := in["rows"].([]any)
	if len(rows) > 256 {
		return nil, al.Reject(al.Limit)
	}
	groups := map[string]al.Inputs{}
	out := []any{}
	absent := int64(0)
	for _, x := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 1 {
			return nil, al.Reject(al.Invalid)
		}
		fields, ok := r["values"].([]any)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(fields) == 0 {
			absent++
			continue
		}
		v, e := decodeSavedContentType(ctx, fields)
		if e != nil {
			return nil, e
		}
		m := v.(al.Inputs)["media_type"].(string)
		g := groups[m]
		if g == nil {
			g = al.Inputs{"media_type": m, "occurrences": int64(0)}
			groups[m] = g
			out = append(out, g)
		}
		g["occurrences"] = g["occurrences"].(int64) + 1
	}
	return al.Inputs{"absent": absent, "groups": out}, nil
}
func auditSavedOperations(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	text := in["text"].(string)
	if _, e := openAPIDeclaredScan(text); e != nil {
		return nil, e
	}
	raw, e := al.Decode([]byte(text))
	if e != nil {
		return nil, e
	}
	paths := raw.(al.Inputs)["paths"].(al.Inputs)
	observations := in["rows"].([]any)
	if len(observations) > 256 {
		return nil, al.Reject(al.Limit)
	}
	type opID struct{ method, path string }
	index := map[opID]map[string]bool{}
	out := []any{}
	for i, x := range observations {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		method, a := r["method"].(string)
		path, b := r["path"].(string)
		status, c := r["status"].(int64)
		if !a || !b || !c || !openAPIDeclaredMethod(method) || status < 100 || status > 599 {
			return nil, al.Reject(al.Invalid)
		}
		if e := openAPIDeclaredPath(path); e != nil {
			return nil, e
		}
		p, _ := paths[path].(al.Inputs)
		o, known := p[strings.ToLower(method)].(al.Inputs)
		basis := "operation_absent"
		if known {
			basis = "status_absent"
			k := opID{method, path}
			valid := index[k]
			if valid == nil {
				resp, ok := o["responses"].(al.Inputs)
				if !ok || len(resp) == 0 {
					return nil, al.Reject(al.Invalid)
				}
				if len(resp) > 128 {
					return nil, al.Reject(al.Limit)
				}
				valid = map[string]bool{}
				for key, raw := range resp {
					value, ok := raw.(al.Inputs)
					if !ok {
						return nil, al.Reject(al.Invalid)
					}
					if _, ref := value["$ref"]; ref {
						return nil, al.Reject(al.Invalid)
					}
					if key != "default" && (len(key) != 3 || key[0] < '1' || key[0] > '5' || (key[1:] != "XX" && (key[1] < '0' || key[1] > '9' || key[2] < '0' || key[2] > '9'))) {
						return nil, al.Reject(al.Invalid)
					}
					valid[key] = true
				}
				index[k] = valid
			}
			switch {
			case valid[strconv.FormatInt(status, 10)]:
				basis = "exact"
			case valid[strconv.FormatInt(status/100, 10)+"XX"]:
				basis = "range"
			case valid["default"]:
				basis = "default"
			}
		}
		out = append(out, al.Inputs{"ordinal": int64(i + 1), "basis": basis, "operation_declared": known, "status_declared": basis == "exact" || basis == "range" || basis == "default"})
	}
	return out, nil
}
func auditSavedReplayOutcomes(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	type expect struct {
		id                string
		status, low, high int64
	}
	type observed struct{ status, bytes int64 }
	key := func(x any) (string, error) {
		s, ok := x.(string)
		if !ok || s == "" || len(s) > 256 || !utf8.ValidString(s) || strings.ContainsAny(s, "\x00\r\n\uFFFD") {
			return "", al.Reject(al.Invalid)
		}
		return s, nil
	}
	a, b := in["expected"].([]any), in["observed"].([]any)
	if len(a) > 256 || len(b) > 256 {
		return nil, al.Reject(al.Limit)
	}
	exp := []expect{}
	known := map[string]bool{}
	obs := map[string]observed{}
	for _, x := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		id, e := key(r["case"])
		if e != nil {
			return nil, e
		}
		if known[id] {
			return nil, al.Reject(al.Conflict)
		}
		status, s := r["status"].(int64)
		lo, l := r["min_bytes"].(int64)
		hi, h := r["max_bytes"].(int64)
		if !s || !l || !h || status < 100 || status > 599 || lo < 0 || hi < lo {
			return nil, al.Reject(al.Invalid)
		}
		known[id] = true
		exp = append(exp, expect{id, status, lo, hi})
	}
	unexpected := int64(0)
	for _, x := range b {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		id, e := key(r["case"])
		if e != nil {
			return nil, e
		}
		if _, dup := obs[id]; dup {
			return nil, al.Reject(al.Conflict)
		}
		status, s := r["status"].(int64)
		n, v := r["body_bytes"].(int64)
		if !s || !v || status < 100 || status > 599 || n < 0 {
			return nil, al.Reject(al.Invalid)
		}
		obs[id] = observed{status, n}
		if !known[id] {
			unexpected++
		}
	}
	pass, miss, mismatch := int64(0), int64(0), int64(0)
	results := []any{}
	for i, r := range exp {
		x, ok := obs[r.id]
		var stat, body any
		if !ok {
			miss++
		} else {
			s, bb := x.status == r.status, x.bytes >= r.low && x.bytes <= r.high
			stat, body = s, bb
			if s && bb {
				pass++
			} else {
				mismatch++
			}
		}
		results = append(results, al.Inputs{"ordinal": int64(i + 1), "observed": ok, "status_matches": stat, "body_in_range": body})
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"passed": pass, "missing": miss, "mismatched": mismatch, "unexpected": unexpected, "rows": results}, nil
}
func projectSavedTextBlocks(ctx context.Context, in al.Inputs) (any, error) {
	root, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	out := []any{}
	bytes := 0
	e = htmlDocVisit(root, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if htmlDocSkip(n) || htmlDocIs(n, "head") {
			return false, nil
		}
		if n.Type != html.ElementNode {
			return true, nil
		}
		switch n.Data {
		case "h1", "h2", "h3", "h4", "h5", "h6", "p", "li", "pre", "blockquote":
		default:
			return true, nil
		}
		s, e := htmlDocText(n)
		if e != nil {
			return false, e
		}
		bytes += len(s)
		if bytes > 65536 || len(out) == 256 {
			return false, al.Reject(al.Limit)
		}
		out = append(out, al.Inputs{"ordinal": int64(len(out) + 1), "tag": n.Data, "text": s})
		return false, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
func projectSavedAttributePresence(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rawPath, cols := in["path"].([]any), in["columns"].([]any)
	if len(rawPath) == 0 || len(cols) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rawPath) > 16 || len(cols) > 32 {
		return nil, al.Reject(al.Limit)
	}
	path := []xml.Name{}
	fields := map[xml.Name]string{}
	outputs := map[string]bool{}
	for _, x := range rawPath {
		m, ok := x.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		n, e := xmlQueryName(m)
		if e != nil {
			return nil, e
		}
		path = append(path, n)
	}
	for _, x := range cols {
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		v, ok := m["attribute"].(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		n, e := xmlQueryName(v)
		if e != nil {
			return nil, e
		}
		key, e := savedFieldName(m["output"])
		if e != nil {
			return nil, e
		}
		if _, seen := fields[n]; seen || outputs[key] {
			return nil, al.Reject(al.Conflict)
		}
		fields[n] = key
		outputs[key] = true
	}
	root, e := parseBoundedXMLProfileContext(ctx, in["text"].(string), true, false)
	if e != nil {
		return nil, e
	}
	out := []any{}
	var walk func(*xn, int) error
	walk = func(n *xn, depth int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if n.name != path[depth] {
			return nil
		}
		if depth+1 == len(path) {
			if len(out) == 256 {
				return al.Reject(al.Limit)
			}
			row := al.Inputs{}
			for key := range outputs {
				row[key] = "absent"
			}
			for _, a := range n.a {
				if key, ok := fields[a.Name]; ok {
					if a.Value == "" {
						row[key] = "empty"
					} else {
						row[key] = "present"
					}
				}
			}
			out = append(out, row)
			return nil
		}
		for _, c := range n.kids {
			if e := walk(c, depth+1); e != nil {
				return e
			}
		}
		return nil
	}
	if e := walk(root, 0); e != nil {
		return nil, e
	}
	return out, nil
}
