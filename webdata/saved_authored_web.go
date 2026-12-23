package webdata

import (
	"context"
	"encoding/xml"
	"strconv"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerSavedAuthoredWeb(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"http.project_saved_problem_metadata", al.Ports{"text": al.String, "observed_status": al.Int}, al.Object, projectSavedProblem},
		{"openapi.bind_saved_json_response_body", al.Ports{"text": al.String, "method": al.String, "path": al.String, "status": al.Int, "body": al.String}, al.Object, bindSavedResponseJSON},
		{"html.project_authored_meter_progress", al.Ports{"html": al.String}, al.Records, projectSavedMeters},
		{"xml.group_leaf_values_by_parent_name", al.Ports{"text": al.String, "target": al.Object}, al.Records, groupSavedParentLeaves},
		{"http.decode_saved_structured_boolean_dictionary", al.Ports{"values": al.Array}, al.Records, decodeSavedBooleanDictionary},
		{"html.project_authored_quotation_sources", al.Ports{"html": al.String}, al.Records, projectSavedQuotations},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func projectSavedProblem(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	src := in["text"].(string)
	if len(src) > 65536 {
		return nil, al.Reject(al.Limit)
	}
	observed := in["observed_status"].(int64)
	if observed < 100 || observed > 599 {
		return nil, al.Reject(al.Invalid)
	}
	v, e := al.Decode([]byte(src))
	if e != nil {
		return nil, e
	}
	obj, ok := v.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	kind := "implicit_about_blank"
	var status, title, statusEqual any
	if s, has := obj["type"]; has {
		x, ok := s.(string)
		if !ok || x == "" || len(x) > 2048 || strings.ContainsAny(x, "\x00\r\n\uFFFD") {
			return nil, al.Reject(al.Invalid)
		}
		kind = "explicit"
		if x == "about:blank" {
			kind = "explicit_about_blank"
		}
	}
	if s, has := obj["title"]; has {
		x, ok := s.(string)
		if !ok || strings.ContainsRune(x, '\uFFFD') {
			return nil, al.Reject(al.Invalid)
		}
		if len(x) > 512 {
			return nil, al.Reject(al.Limit)
		}
		title = x
	}
	if s, has := obj["status"]; has {
		x, ok := s.(int64)
		if !ok || x < 100 || x > 599 {
			return nil, al.Reject(al.Invalid)
		}
		status, statusEqual = x, x == observed
	}
	for _, k := range []string{"detail", "instance"} {
		if v, has := obj[k]; has {
			if _, ok := v.(string); !ok {
				return nil, al.Reject(al.Invalid)
			}
		}
	}
	return al.Inputs{"type_kind": kind, "title": title, "declared_status": status, "status_consistent": statusEqual}, nil
}
func bindSavedResponseJSON(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	status := in["status"].(int64)
	if status < 100 || status > 599 {
		return nil, al.Reject(al.Invalid)
	}
	body := in["body"].(string)
	if len(body) > 128<<10 {
		return nil, al.Reject(al.Limit)
	}
	v, e := compileLocalOpenAPIBody(ctx, al.Inputs{"text": in["text"], "method": in["method"], "path": in["path"], "body": strconv.FormatInt(status, 10)})
	if e != nil {
		return nil, e
	}
	schema := v.(al.Inputs)
	fields := schema["fields"].(al.Inputs)
	x, e := al.Decode([]byte(body))
	if e != nil {
		return nil, e
	}
	obj, ok := x.(al.Inputs)
	if !ok || len(obj) > len(fields) {
		return nil, al.Reject(al.Invalid)
	}
	for _, r := range schema["required"].([]any) {
		if _, ok := obj[r.(string)]; !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	for k, v := range obj {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		raw, ok := fields[k].(al.Inputs)
		if !ok || raw["type"] != string(al.KindOf(v)) {
			return nil, al.Reject(al.Invalid)
		}
		if s, ok := v.(string); ok && strings.ContainsRune(s, '\uFFFD') {
			return nil, al.Reject(al.Invalid)
		}
	}
	return obj, nil
}
func projectSavedMeters(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	out := []any{}
	e = htmlDocVisit(doc, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if htmlDocSkip(n) {
			return false, nil
		}
		if !htmlDocIs(n, "progress") && !htmlDocIs(n, "meter") {
			return true, nil
		}
		if len(out) == 256 {
			return false, al.Reject(al.Limit)
		}
		a := selectAttrs(n)
		vals := al.Inputs{}
		for _, k := range []string{"min", "max", "value"} {
			vals[k] = nil
			s, has := a[k]
			if !has {
				continue
			}
			if k == "min" && n.Data == "progress" {
				return false, al.Reject(al.Invalid)
			}
			if len(s) > 20 {
				return false, al.Reject(al.Limit)
			}
			x, e := strconv.ParseInt(s, 10, 64)
			if e != nil || strconv.FormatInt(x, 10) != s {
				return false, al.Reject(al.Invalid)
			}
			if n.Data == "progress" && (k == "max" && x <= 0 || k == "value" && x < 0) {
				return false, al.Reject(al.Invalid)
			}
			vals[k] = x
		}
		lo, aok := vals["min"].(int64)
		hi, bok := vals["max"].(int64)
		x, cok := vals["value"].(int64)
		if aok && bok && lo > hi || cok && (aok && x < lo || bok && x > hi) {
			return false, al.Reject(al.Invalid)
		}
		out = append(out, al.Inputs{"ordinal": int64(len(out) + 1), "kind": n.Data, "min": vals["min"], "max": vals["max"], "value": vals["value"]})
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
func groupSavedParentLeaves(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	target, e := xmlQueryName(in["target"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	root, e := parseBoundedXMLProfileContext(ctx, in["text"].(string), true, false)
	if e != nil {
		return nil, e
	}
	type group struct {
		has  bool
		name xml.Name
	}
	idx := map[group]al.Inputs{}
	out := []any{}
	total, bytes := 0, 0
	var walk func(*xn, group) error
	walk = func(n *xn, p group) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if n.name == target {
			if len(n.kids) != 0 {
				return al.Reject(al.Invalid)
			}
			if total == 256 || n.text.Len() > 8192 {
				return al.Reject(al.Limit)
			}
			total++
			bytes += n.text.Len()
			r := idx[p]
			if r == nil {
				if len(out) == 128 {
					return al.Reject(al.Limit)
				}
				var parent any
				if p.has {
					bytes += len(p.name.Local) + len(p.name.Space)
					parent = al.Inputs{"local": p.name.Local, "namespace": p.name.Space}
				}
				r = al.Inputs{"parent": parent, "values": []any{}}
				idx[p] = r
				out = append(out, r)
			}
			if bytes > 65536 {
				return al.Reject(al.Limit)
			}
			r["values"] = append(r["values"].([]any), n.text.String())
		}
		for _, c := range n.kids {
			if e := walk(c, group{has: true, name: n.name}); e != nil {
				return e
			}
		}
		return nil
	}
	if e := walk(root, group{}); e != nil {
		return nil, e
	}
	return out, nil
}
func decodeSavedBooleanDictionary(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	fields := in["values"].([]any)
	if len(fields) > 16 {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	seen := map[string]bool{}
	bytes := 0
	for _, v := range fields {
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
			key, value, eq := strings.Cut(strings.Trim(item, " \t"), "=")
			if key == "" || len(key) > 64 || !(key[0] == '*' || key[0] >= 'a' && key[0] <= 'z') {
				return nil, al.Reject(al.Invalid)
			}
			for i := 1; i < len(key); i++ {
				c := key[i]
				if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.ContainsRune("_-.*", rune(c))) {
					return nil, al.Reject(al.Invalid)
				}
			}
			if seen[key] {
				return nil, al.Reject(al.Conflict)
			}
			seen[key] = true
			b := true
			if eq {
				switch value {
				case "?0":
					b = false
				case "?1":
				default:
					return nil, al.Reject(al.Invalid)
				}
			}
			out = append(out, al.Inputs{"key": key, "value": b})
		}
	}
	return out, nil
}
func projectSavedQuotations(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	out := []any{}
	positions := map[*html.Node]int64{}
	bytes := 0
	e = htmlDocVisit(doc, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if htmlDocSkip(n) {
			return false, nil
		}
		if !htmlDocIs(n, "q") && !htmlDocIs(n, "blockquote") {
			return true, nil
		}
		if len(out) == 128 {
			return false, al.Reject(al.Limit)
		}
		var cite, parent any
		if s, ok := selectAttrs(n)["cite"]; ok {
			if len(s) > 2048 {
				return false, al.Reject(al.Limit)
			}
			if strings.ContainsAny(s, "\x00\r\n\uFFFD") {
				return false, al.Reject(al.Invalid)
			}
			bytes += len(s)
			cite = s
		}
		for a := n.Parent; a != nil; a = a.Parent {
			if x, ok := positions[a]; ok {
				parent = x
				break
			}
		}
		t, e := htmlDocText(n)
		if e != nil {
			return false, e
		}
		bytes += len(t)
		if bytes > 65536 {
			return false, al.Reject(al.Limit)
		}
		ord := int64(len(out) + 1)
		positions[n] = ord
		out = append(out, al.Inputs{"ordinal": ord, "parent_ordinal": parent, "kind": n.Data, "cite": cite, "text": t})
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
