package webdata

import (
	"context"
	"slices"
	"strconv"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerSavedWebRelations(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"html.project_form_label_associations", al.Ports{"html": al.String, "form_id": al.String}, al.Records, projectSavedFormLabels},
		{"html.project_table_row_groups", al.Ports{"html": al.String, "index": al.Int}, al.Records, projectSavedTableGroups},
		{"http.audit_saved_exchange_correlation", al.Ports{"requests": al.Array, "responses": al.Records}, al.Object, auditSavedExchangeCorrelation},
		{"http.decode_saved_proxy_status_shape", al.Ports{"values": al.Array}, al.Records, decodeSavedProxyMetadata},
		{"openapi.compile_saved_scalar_query_rule", al.Ports{"text": al.String, "method": al.String, "path": al.String}, al.Object, compileSavedQueryRule},
		{"html.project_selected_boolean_attributes", al.Ports{"html": al.String, "selector": al.String, "attributes": al.Array}, al.Records, projectSavedBooleanAttributes},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}

func projectSavedFormLabels(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	form, e := savedUniqueBrowserElement(ctx, doc, in["form_id"].(string))
	if e != nil {
		return nil, e
	}
	if !htmlDocIs(form, "form") {
		return nil, al.Reject(al.Invalid)
	}
	out := []any{}
	selected := map[string]al.Inputs{}
	bytes, total := 0, 0
	e = htmlDocVisit(form, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if htmlDocSkip(n) || htmlDocIs(n, "form") {
			return false, nil
		}
		if n.Type != html.ElementNode {
			return true, nil
		}
		switch n.Data {
		case "input", "select", "textarea", "button", "output", "progress", "meter":
		default:
			return true, nil
		}
		a := selectAttrs(n)
		if _, remote := a["form"]; remote {
			return true, nil
		}
		if n.Data == "input" && strings.EqualFold(a["type"], "hidden") {
			return true, nil
		}
		id := a["id"]
		if id == "" {
			return true, nil
		}
		if len(id) > 256 || len(out) == 128 {
			return false, al.Reject(al.Limit)
		}
		if selected[id] != nil {
			return false, al.Reject(al.Conflict)
		}
		r := al.Inputs{"ordinal": int64(len(out) + 1), "tag": n.Data, "labels": []any{}}
		selected[id] = r
		out = append(out, r)
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	seen := map[string]bool{}
	e = htmlDocVisit(doc, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if htmlDocSkip(n) {
			return false, nil
		}
		if n.Type != html.ElementNode {
			return true, nil
		}
		a := selectAttrs(n)
		if k := a["id"]; selected[k] != nil {
			if seen[k] {
				return false, al.Reject(al.Conflict)
			}
			seen[k] = true
		}
		if n.Data == "label" {
			if row := selected[a["for"]]; row != nil {
				s, e := htmlDocText(n)
				if e != nil {
					return false, e
				}
				bytes += len(s)
				total++
				if total > 256 || bytes > 65536 {
					return false, al.Reject(al.Limit)
				}
				row["labels"] = append(row["labels"].([]any), s)
			}
		}
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
func projectSavedTableGroups(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	idx := in["index"].(int64)
	if idx < 0 || idx >= 256 {
		return nil, al.Reject(al.Invalid)
	}
	var table *html.Node
	e = htmlDocVisit(doc, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if table != nil || htmlDocSkip(n) {
			return false, nil
		}
		if htmlDocIs(n, "table") {
			if idx == 0 {
				table = n
			}
			idx--
			return false, nil
		}
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	if table == nil {
		return nil, al.Reject(al.Unavailable)
	}
	out := []any{}
	row, pending := int64(0), int64(0)
	add := func(kind string, count int64) error {
		if len(out) == 128 || row+count > 256 {
			return al.Reject(al.Limit)
		}
		out = append(out, al.Inputs{"kind": kind, "first_row": row, "end_exclusive": row + count, "rows": count})
		row += count
		return nil
	}
	for n := table.FirstChild; n != nil; n = n.NextSibling {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if htmlDocIs(n, "tr") {
			pending++
			continue
		}
		if pending > 0 {
			if e := add("direct", pending); e != nil {
				return nil, e
			}
			pending = 0
		}
		if htmlDocIs(n, "thead") || htmlDocIs(n, "tbody") || htmlDocIs(n, "tfoot") {
			count := int64(0)
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				if htmlDocIs(c, "tr") {
					count++
				}
			}
			if e := add(n.Data, count); e != nil {
				return nil, e
			}
		}
	}
	if pending > 0 {
		if e := add("direct", pending); e != nil {
			return nil, e
		}
	}
	return out, nil
}
func auditSavedExchangeCorrelation(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	req, res := in["requests"].([]any), in["responses"].([]any)
	if len(req) > 256 || len(res) > 512 {
		return nil, al.Reject(al.Limit)
	}
	byKey := map[string]al.Inputs{}
	rows := []any{}
	orphan := int64(0)
	for i, x := range req {
		key, e := savedFieldName(x)
		if e != nil {
			return nil, e
		}
		if byKey[key] != nil {
			return nil, al.Reject(al.Conflict)
		}
		r := al.Inputs{"request_ordinal": int64(i + 1), "informational": int64(0), "terminal_status": nil, "terminal_response_ordinal": nil}
		byKey[key] = r
		rows = append(rows, r)
	}
	for i, x := range res {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		item, ok := x.(al.Inputs)
		if !ok || len(item) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		key, e := savedFieldName(item["key"])
		if e != nil {
			return nil, e
		}
		status, ok := item["status"].(int64)
		if !ok || status < 100 || status > 599 {
			return nil, al.Reject(al.Invalid)
		}
		r := byKey[key]
		if r == nil {
			orphan++
			continue
		}
		if r["terminal_status"] != nil {
			return nil, al.Reject(al.Conflict)
		}
		if status == 101 || status >= 200 {
			r["terminal_status"] = status
			r["terminal_response_ordinal"] = int64(i + 1)
		} else {
			r["informational"] = r["informational"].(int64) + 1
		}
	}
	complete := int64(0)
	for _, x := range rows {
		if x.(al.Inputs)["terminal_status"] != nil {
			complete++
		}
	}
	return al.Inputs{"rows": rows, "requests_with_terminal": complete, "orphan_responses": orphan}, nil
}
func decodeSavedProxyMetadata(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	fields := in["values"].([]any)
	if len(fields) > 16 {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	bytes := 0
	for _, x := range fields {
		s, ok := x.(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(s) > 4096-bytes {
			return nil, al.Reject(al.Limit)
		}
		bytes += len(s)
		for i := 0; i < len(s); i++ {
			if c := s[i]; c != '\t' && (c < ' ' || c > '~') {
				return nil, al.Reject(al.Invalid)
			}
		}
		p := skipCacheOWS(s, 0)
		for {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if len(out) == 64 {
				return nil, al.Reject(al.Limit)
			}
			if p < len(s) && s[p] == '"' {
				n, j, ok := scanCacheQuoted(s, p)
				if !ok || n == "" {
					return nil, al.Reject(al.Invalid)
				}
				p = j
			} else {
				k := scanCacheToken(s, p)
				if k == p {
					return nil, al.Reject(al.Invalid)
				}
				p = k
			}
			p = skipCacheOWS(s, p)
			r := al.Inputs{"ordinal": int64(len(out) + 1), "error": nil, "received_status": nil, "details_present": false}
			seen := map[string]bool{}
			for p < len(s) && s[p] == ';' {
				p = skipCacheOWS(s, p+1)
				k := scanCacheToken(s, p)
				if k == p || k == len(s) || s[k] != '=' {
					return nil, al.Reject(al.Invalid)
				}
				key := s[p:k]
				if seen[key] {
					return nil, al.Reject(al.Conflict)
				}
				seen[key] = true
				p = k + 1
				val := ""
				quoted := false
				if p < len(s) && s[p] == '"' {
					var ok bool
					quoted = true
					val, p, ok = scanCacheQuoted(s, p)
					if !ok {
						return nil, al.Reject(al.Invalid)
					}
				} else {
					k = scanCacheToken(s, p)
					if k == p {
						return nil, al.Reject(al.Invalid)
					}
					val = s[p:k]
					p = k
				}
				switch key {
				case "error":
					if quoted {
						return nil, al.Reject(al.Invalid)
					}
					switch val {
					case "dns_timeout", "dns_error", "connection_timeout", "connection_refused", "http_protocol_error", "proxy_internal_error":
						r["error"] = val
					default:
						return nil, al.Reject(al.Invalid)
					}
				case "received-status":
					s, e := strconv.ParseInt(val, 10, 64)
					if quoted || len(val) != 3 || e != nil || s < 100 || s > 599 {
						return nil, al.Reject(al.Invalid)
					}
					r["received_status"] = s
				case "details":
					if !quoted || val == "" {
						return nil, al.Reject(al.Invalid)
					}
					r["details_present"] = true
				default:
					return nil, al.Reject(al.Invalid)
				}
				p = skipCacheOWS(s, p)
			}
			out = append(out, r)
			if p == len(s) {
				break
			}
			if s[p] != ',' {
				return nil, al.Reject(al.Invalid)
			}
			p = skipCacheOWS(s, p+1)
		}
	}
	return out, nil
}
func compileSavedQueryRule(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if _, e := openAPIDeclaredSelect(in); e != nil {
		return nil, e
	}
	raw, e := al.Decode([]byte(in["text"].(string)))
	if e != nil {
		return nil, e
	}
	item := raw.(al.Inputs)["paths"].(al.Inputs)[in["path"].(string)].(al.Inputs)
	op := item[strings.ToLower(in["method"].(string))].(al.Inputs)
	fields := al.Inputs{}
	required := map[string]bool{}
	for _, layer := range []al.Inputs{item, op} {
		if x, exists := layer["parameters"]; exists {
			a, ok := x.([]any)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			if len(a) > 64 {
				return nil, al.Reject(al.Limit)
			}
			seen := map[string]bool{}
			for _, raw := range a {
				if ctx.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				p, ok := raw.(al.Inputs)
				if !ok {
					return nil, al.Reject(al.Invalid)
				}
				if _, has := p["$ref"]; has {
					return nil, al.Reject(al.Invalid)
				}
				loc, ok := p["in"].(string)
				if !ok {
					return nil, al.Reject(al.Invalid)
				}
				if loc != "query" {
					if loc != "path" && loc != "header" && loc != "cookie" {
						return nil, al.Reject(al.Invalid)
					}
					continue
				}
				for k := range p {
					if k != "in" && k != "name" && k != "required" && k != "schema" && k != "description" {
						return nil, al.Reject(al.Invalid)
					}
				}
				name, e := savedFieldName(p["name"])
				if e != nil {
					return nil, e
				}
				if seen[name] {
					return nil, al.Reject(al.Conflict)
				}
				seen[name] = true
				req := false
				if r, has := p["required"]; has {
					var ok bool
					req, ok = r.(bool)
					if !ok {
						return nil, al.Reject(al.Invalid)
					}
				}
				s, ok := p["schema"].(al.Inputs)
				if !ok {
					return nil, al.Reject(al.Invalid)
				}
				kind, ok := s["type"].(string)
				if !ok {
					return nil, al.Reject(al.Invalid)
				}
				switch kind {
				case "string":
					if len(s) != 1 {
						return nil, al.Reject(al.Invalid)
					}
				case "boolean":
					if len(s) != 1 {
						return nil, al.Reject(al.Invalid)
					}
					kind = "bool"
				case "integer":
					if len(s) != 2 || s["format"] != "int64" {
						return nil, al.Reject(al.Invalid)
					}
					kind = "int64"
				default:
					return nil, al.Reject(al.Invalid)
				}
				fields[name] = al.Inputs{"type": kind}
				required[name] = req
			}
		}
	}
	names := []string{}
	for k, v := range required {
		if v {
			names = append(names, k)
		}
	}
	slices.Sort(names)
	req := []any{}
	for _, k := range names {
		req = append(req, k)
	}
	return al.Inputs{"type": "object", "fields": fields, "required": req, "allow_extra": false}, nil
}
func projectSavedBooleanAttributes(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw := in["attributes"].([]any)
	if len(raw) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > 12 {
		return nil, al.Reject(al.Limit)
	}
	allowed := []string{"hidden", "inert", "disabled", "required", "multiple", "selected", "checked", "readonly", "open", "autofocus", "defer", "async"}
	names := []string{}
	seen := map[string]bool{}
	for _, x := range raw {
		k, ok := x.(string)
		if !ok || !slices.Contains(allowed, k) {
			return nil, al.Reject(al.Invalid)
		}
		if seen[k] {
			return nil, al.Reject(al.Conflict)
		}
		seen[k] = true
		names = append(names, k)
	}
	v, e := htmlSelectRecords(ctx, in["html"].(string), in["selector"].(string), names)
	if e != nil {
		return nil, e
	}
	out := []any{}
	for i, x := range v.([]any) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := x.(al.Inputs)
		a := r["attributes"].(al.Inputs)
		m := al.Inputs{}
		for _, k := range names {
			m[k] = a[k] != nil
		}
		out = append(out, al.Inputs{"ordinal": int64(i + 1), "tag": r["tag"], "attributes": m})
	}
	return out, nil
}
