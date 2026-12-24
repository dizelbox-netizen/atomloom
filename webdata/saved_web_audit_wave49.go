package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
	"mime"
	"strings"
)

func registerWebAuditWave49(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"http.audit_saved_accept_patch_media_coverage", al.Ports{"values": al.Array, "required": al.Array}, al.Object, acceptPatchCoverageWave49},
		{"api.audit_saved_jsonapi_relationship_cardinality", al.Ports{"text": al.String, "rules": al.Records}, al.Records, relationshipCardinalityWave49},
		{"html.audit_authored_meta_charset_conflicts", al.Ports{"html": al.String}, al.Records, metaCharsetWave49},
		{"openapi.audit_named_read_write_observation_direction", al.Ports{"text": al.String, "name": al.String, "request": al.Object, "response": al.Object}, al.Records, readWriteDirectionWave49},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}

// Concrete unparameterized media type subset. No request or capability assertion.
func patchMediaWave49(s string) (string, bool) {
	s = strings.Trim(s, " \t")
	if len(s) > 256 {
		return "", false
	}
	a, b, has := strings.Cut(s, "/")
	if !has || !headerNameWave44(a) || !headerNameWave44(b) || a[0] == ':' || b[0] == ':' || strings.ContainsAny(a+b, "*") {
		return "", false
	}
	return strings.ToLower(a + "/" + b), true
}
func acceptPatchCoverageWave49(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	lines, required := in["values"].([]any), in["required"].([]any)
	if len(lines) > 64 || len(required) > 64 {
		return nil, al.Reject(al.Limit)
	}
	counts := map[string]int64{}
	var advertised int64
	for _, v := range lines {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s, ok := v.(string)
		if !ok || len(s) > 8192 {
			return nil, al.Reject(al.Invalid)
		}
		for _, item := range strings.Split(s, ",") {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if advertised == 256 {
				return nil, al.Reject(al.Limit)
			}
			mt, ok := patchMediaWave49(item)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			advertised++
			counts[mt]++
		}
	}
	seen := map[string]bool{}
	out := []any{}
	var covered int64
	for i, v := range required {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s, ok := v.(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		mt, ok := patchMediaWave49(s)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if seen[mt] {
			return nil, al.Reject(al.Conflict)
		}
		seen[mt] = true
		n := counts[mt]
		if n > 0 {
			covered++
		}
		out = append(out, al.Inputs{"required_ordinal": int64(i + 1), "advertised_occurrences": n, "covered": n > 0})
	}
	return al.Inputs{"advertised_count": advertised, "distinct_advertised_count": int64(len(counts)), "duplicate_advertised_count": advertised - int64(len(counts)), "covered_required_count": covered, "required_count": int64(len(required)), "coverage": out}, nil
}

func relationshipCardinalityWave49(ctx context.Context, in al.Inputs) (any, error) {
	m, e := jsonObjectWave43(ctx, in)
	if e != nil {
		return nil, e
	}
	if _, has := m["errors"]; has {
		return nil, al.Reject(al.Invalid)
	}
	r, ok := m["data"].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if _, e := closureResourceID(r); e != nil {
		return nil, e
	}
	rels := al.Inputs{}
	if v, has := r["relationships"]; has {
		rels, ok = v.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	rules := in["rules"].([]any)
	if len(rules) > 128 || len(rels) > 128 {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	seen := map[string]bool{}
	for i, v := range rules {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		rule, ok := v.(al.Inputs)
		if !ok || len(rule) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		k, a := rule["relationship"].(string)
		card, b := rule["cardinality"].(string)
		if !a || !b || len(k) > 128 || !closureLabel(k) || (card != "to_one" && card != "to_many") {
			return nil, al.Reject(al.Invalid)
		}
		if seen[k] {
			return nil, al.Reject(al.Conflict)
		}
		seen[k] = true
		state := "relationship_absent"
		var count, match any
		if raw, has := rels[k]; has {
			obj, ok := raw.(al.Inputs)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			state = "data_absent"
			if data, has := obj["data"]; has {
				var targets []any
				switch x := data.(type) {
				case nil:
					state = "null"
					match = card == "to_one"
				case al.Inputs:
					state = "object"
					match = card == "to_one"
					targets = []any{x}
				case []any:
					state = "array"
					match = card == "to_many"
					targets = x
				default:
					return nil, al.Reject(al.Invalid)
				}
				if len(targets) > 128 {
					return nil, al.Reject(al.Limit)
				}
				ids := map[closureResource]bool{}
				for _, t := range targets {
					if ctx.Err() != nil {
						return nil, al.Reject(al.Canceled)
					}
					obj, ok := t.(al.Inputs)
					if !ok {
						return nil, al.Reject(al.Invalid)
					}
					id, e := closureResourceID(obj)
					if e != nil {
						return nil, e
					}
					if ids[id] {
						return nil, al.Reject(al.Conflict)
					}
					ids[id] = true
				}
				count = int64(len(targets))
			}
		}
		out = append(out, al.Inputs{"ordinal": int64(i + 1), "relationship": k, "expected": card, "state": state, "link_count": count, "matches": match})
	}
	return out, nil
}

func charsetTokenWave49(s string) (string, bool) {
	s = strings.Trim(s, " \t\n\r\f")
	if len(s) > 128 || !headerNameWave44(s) || s[0] == ':' || strings.ContainsRune(s, '*') {
		return "", false
	}
	return strings.ToLower(s), true
}
func metaCharsetWave49(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	out := []any{}
	var ordinal int64
	first := ""
	e = walkHTMLWave43(ctx, doc, func(n *html.Node) (bool, error) {
		if !htmlDocIs(n, "meta") {
			return true, nil
		}
		ordinal++
		a := selectAttrs(n)
		inHead := false
		for p := n.Parent; p != nil; p = p.Parent {
			if htmlDocIs(p, "head") {
				inHead = true
				break
			}
		}
		add := func(kind, raw string, present bool) error {
			if len(out) == 128 {
				return al.Reject(al.Limit)
			}
			var match any
			if present {
				t, ok := charsetTokenWave49(raw)
				if !ok {
					return al.Reject(al.Invalid)
				}
				if first == "" {
					first = t
				}
				match = t == first
			}
			out = append(out, al.Inputs{"meta_ordinal": ordinal, "kind": kind, "in_head": inHead, "charset_present": present, "matches_first": match})
			return nil
		}
		if v, has := a["charset"]; has {
			if e := add("direct", v, true); e != nil {
				return false, e
			}
		}
		if strings.EqualFold(strings.Trim(a["http-equiv"], " \t\n\r\f"), "content-type") {
			v, has := a["content"]
			if !has || len(v) > 8192 || !cleanTextWave43(strings.ReplaceAll(v, "\t", " ")) {
				return false, al.Reject(al.Invalid)
			}
			mt, params, e := mime.ParseMediaType(v)
			if e != nil || mt != "text/html" {
				return false, al.Reject(al.Invalid)
			}
			charset, present := params["charset"]
			if e := add("legacy", charset, present); e != nil {
				return false, e
			}
		}
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}

func readWriteDirectionWave49(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	req, resp := in["request"].(al.Inputs), in["response"].(al.Inputs)
	if len(req) > 256 || len(resp) > 256 {
		return nil, al.Reject(al.Limit)
	}
	raw, e := projectContractReadWrite(ctx, in)
	if e != nil {
		return nil, e
	}
	out := []any{}
	for _, v := range raw.([]any) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		field := v.(al.Inputs)
		k := field["field"].(string)
		readOnly := field["read_only"].(bool)
		writeOnly := field["write_only"].(bool)
		required := field["required"].(bool)
		_, requestPresent := req[k]
		_, responsePresent := resp[k]
		missingReq := required && !readOnly && !requestPresent
		missingResp := required && !writeOnly && !responsePresent
		readInReq := readOnly && requestPresent
		writeInResp := writeOnly && responsePresent
		out = append(out, al.Inputs{"field": k, "request_present": requestPresent, "response_present": responsePresent, "missing_required_request": missingReq, "missing_required_response": missingResp, "read_only_in_request": readInReq, "write_only_in_response": writeInResp})
	}
	return out, nil
}
