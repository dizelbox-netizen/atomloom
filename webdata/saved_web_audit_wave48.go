package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
	"net/netip"
	"sort"
	"strconv"
	"strings"
)

func registerWebAuditWave48(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"http.audit_saved_request_authority_observations", al.Ports{"expected": al.String, "headers": al.Records}, al.Object, authorityAuditWave48},
		{"api.audit_saved_graphql_enum_observation_coverage", al.Ports{"text": al.String, "values": al.Array}, al.Records, enumCoverageWave48},
		{"html.audit_authored_autofocus_scope_conflicts", al.Ports{"html": al.String}, al.Records, autofocusAuditWave48},
		{"openapi.audit_saved_security_inventory_coverage", al.Ports{"text": al.String, "method": al.String, "path": al.String, "inventory": al.Object}, al.Object, securityInventoryWave48},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}

type authorityWave48 struct {
	host    string
	port    uint64
	hasPort bool
}

func parseAuthorityWave48(s string) (authorityWave48, bool) {
	var a authorityWave48
	if s == "" || len(s) > 260 || !cleanTextWave43(s) {
		return a, false
	}
	host, port := "", ""
	if s[0] == '[' {
		end := strings.IndexByte(s, ']')
		if end < 2 {
			return a, false
		}
		ip, e := netip.ParseAddr(s[1:end])
		if e != nil || !ip.Is6() || ip.Zone() != "" {
			return a, false
		}
		host = "[" + ip.String() + "]"
		if end+1 < len(s) {
			if s[end+1] != ':' {
				return a, false
			}
			port = s[end+2:]
			a.hasPort = true
		}
	} else {
		var has bool
		host, port, has = strings.Cut(s, ":")
		a.hasPort = has
		if host == "" || len(host) > 253 {
			return a, false
		}
		if ip, e := netip.ParseAddr(host); e == nil {
			if !ip.Is4() {
				return a, false
			}
			host = ip.String()
		} else {
			numeric := true
			for i := range len(host) {
				c := host[i]
				if !(c >= '0' && c <= '9' || c == '.') {
					numeric = false
				}
			}
			if numeric {
				return a, false
			}
			for _, label := range strings.Split(host, ".") {
				if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
					return a, false
				}
				for i := range len(label) {
					c := label[i]
					if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
						return a, false
					}
				}
			}
			host = strings.ToLower(host)
		}
	}
	if a.hasPort {
		if len(port) == 0 || len(port) > 5 || len(port) > 1 && port[0] == '0' {
			return a, false
		}
		for i := range len(port) {
			if port[i] < '0' || port[i] > '9' {
				return a, false
			}
		}
		n, e := strconv.ParseUint(port, 10, 16)
		if e != nil || n == 0 {
			return a, false
		}
		a.port = n
	}
	a.host = host
	return a, true
}
func authorityAuditWave48(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	expected, ok := parseAuthorityWave48(in["expected"].(string))
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	headers := in["headers"].([]any)
	if len(headers) > 256 {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	var hosts, pseudo int64
	all := true
	for i, v := range headers {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := v.(al.Inputs)
		if !ok || len(row) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		name, nok := row["name"].(string)
		value, vok := row["value"].(string)
		if !nok || !vok || !headerNameWave44(name) || len(value) > 8192 || !cleanTextWave43(strings.ReplaceAll(value, "\t", " ")) {
			return nil, al.Reject(al.Invalid)
		}
		kind := ""
		if strings.EqualFold(name, "Host") {
			kind = "host"
			hosts++
		} else if name == ":authority" {
			kind = "authority"
			pseudo++
		} else if strings.EqualFold(name, ":authority") {
			return nil, al.Reject(al.Invalid)
		} else {
			continue
		}
		actual, ok := parseAuthorityWave48(value)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		match := actual == expected
		all = all && match
		out = append(out, al.Inputs{"ordinal": int64(i + 1), "field_kind": kind, "matches": match})
	}
	var result any
	if len(out) > 0 {
		result = all
	}
	return al.Inputs{"host_count": hosts, "authority_count": pseudo, "all_supplied_match": result, "observations": out}, nil
}

func enumCoverageWave48(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	values := in["values"].([]any)
	if len(values) > 256 {
		return nil, al.Reject(al.Limit)
	}
	raw, e := projectContextEnum(ctx, in)
	if e != nil {
		return nil, e
	}
	decl := map[string]al.Inputs{}
	for _, v := range raw.([]any) {
		r := v.(al.Inputs)
		name := r["name"].(string)
		if name == "true" || name == "false" || name == "null" {
			return nil, al.Reject(al.Invalid)
		}
		decl[name] = r
	}
	out := []any{}
	for i, v := range values {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		state := "null"
		var ordinal any
		if v != nil {
			name, ok := v.(string)
			if !ok || !contextGraphQLName(name) || name == "true" || name == "false" || name == "null" {
				return nil, al.Reject(al.Invalid)
			}
			state = "unknown"
			if d, has := decl[name]; has {
				state = "known"
				if d["deprecated"] == true {
					state = "deprecated"
				}
				ordinal = d["ordinal"]
			}
		}
		out = append(out, al.Inputs{"ordinal": int64(i + 1), "state": state, "declaration_ordinal": ordinal})
	}
	return out, nil
}

type focusScopeWave48 struct {
	ordinal int64
	kind    string
}

func autofocusAuditWave48(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	scopes := map[*html.Node]focusScopeWave48{}
	groups := map[focusScopeWave48][]any{}
	var ordinal, observations int64
	e = walkHTMLWave43(ctx, doc, func(n *html.Node) (bool, error) {
		ordinal++
		scope, ok := scopes[n.Parent]
		if !ok {
			scope = focusScopeWave48{0, "document"}
		}
		a := selectAttrs(n)
		_, popover := a["popover"]
		if htmlDocIs(n, "dialog") {
			scope = focusScopeWave48{ordinal, "dialog"}
		} else if popover {
			scope = focusScopeWave48{ordinal, "popover"}
		}
		scopes[n] = scope
		if _, has := a["autofocus"]; has {
			if observations == 128 {
				return false, al.Reject(al.Limit)
			}
			observations++
			if _, has := groups[scope]; !has && len(groups) == 64 {
				return false, al.Reject(al.Limit)
			}
			groups[scope] = append(groups[scope], ordinal)
		}
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	keys := make([]focusScopeWave48, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].ordinal < keys[j].ordinal })
	out := []any{}
	for _, k := range keys {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(groups[k]) > 1 {
			out = append(out, al.Inputs{"scope_kind": k.kind, "scope_element_ordinal": k.ordinal, "autofocus_ordinals": groups[k]})
		}
	}
	return out, nil
}
func securityLabelsWave48(ctx context.Context, v any, budget *int) (map[string]bool, error) {
	list, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(list) > 32 {
		return nil, al.Reject(al.Limit)
	}
	out := map[string]bool{}
	for _, v := range list {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s, ok := v.(string)
		if !ok || len(s) > 128 || strings.TrimSpace(s) == "" || !cleanTextWave43(s) {
			return nil, al.Reject(al.Invalid)
		}
		if out[s] {
			return nil, al.Reject(al.Conflict)
		}
		out[s] = true
		(*budget)++
		if *budget > 2048 {
			return nil, al.Reject(al.Limit)
		}
	}
	return out, nil
}
func securityInventoryWave48(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	m, e := jsonObjectWave43(ctx, in)
	if e != nil {
		return nil, e
	}
	if _, e = openAPIDeclaredSelect(in); e != nil {
		return nil, e
	}
	declared := al.Inputs{}
	if raw, has := m["components"]; has {
		comp, ok := raw.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if raw, has := comp["securitySchemes"]; has {
			declared, ok = raw.(al.Inputs)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
		}
	}
	if len(declared) > 128 {
		return nil, al.Reject(al.Limit)
	}
	for k, v := range declared {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(k) > 128 || strings.TrimSpace(k) == "" || !cleanTextWave43(k) {
			return nil, al.Reject(al.Invalid)
		}
		if _, ok := v.(al.Inputs); !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	budget := 0
	inventory := in["inventory"].(al.Inputs)
	if len(inventory) > 32 {
		return nil, al.Reject(al.Limit)
	}
	supplied := map[string]map[string]bool{}
	for k, v := range inventory {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if _, has := declared[k]; !has {
			return nil, al.Reject(al.Invalid)
		}
		budget++
		scopes, e := securityLabelsWave48(ctx, v, &budget)
		if e != nil {
			return nil, e
		}
		supplied[k] = scopes
	}
	op := m["paths"].(al.Inputs)[in["path"].(string)].(al.Inputs)[strings.ToLower(in["method"].(string))].(al.Inputs)
	raw, found := op["security"]
	source := "operation"
	if !found {
		raw, found = m["security"]
		source = "root"
	}
	if !found {
		return al.Inputs{"source": "absent", "status": "absent", "any_covered": nil, "alternatives": []any{}}, nil
	}
	options, ok := raw.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(options) > 64 {
		return nil, al.Reject(al.Limit)
	}
	if len(options) == 0 {
		return al.Inputs{"source": source, "status": "explicit_empty", "any_covered": nil, "alternatives": []any{}}, nil
	}
	out := []any{}
	anyCovered := false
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
		var present, requiredScopes, missingScopes int64
		for k, raw := range req {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if _, has := declared[k]; !has {
				return nil, al.Reject(al.Invalid)
			}
			budget++
			if budget > 2048 {
				return nil, al.Reject(al.Limit)
			}
			scopes, e := securityLabelsWave48(ctx, raw, &budget)
			if e != nil {
				return nil, e
			}
			available, has := supplied[k]
			if has {
				present++
			}
			requiredScopes += int64(len(scopes))
			for scope := range scopes {
				if !available[scope] {
					missingScopes++
				}
			}
		}
		covers := present == int64(len(req)) && missingScopes == 0
		anyCovered = anyCovered || covers
		out = append(out, al.Inputs{"ordinal": int64(i + 1), "required_scheme_count": int64(len(req)), "present_scheme_count": present, "required_scope_count": requiredScopes, "missing_scope_count": missingScopes, "covers": covers})
	}
	return al.Inputs{"source": source, "status": "alternatives", "any_covered": anyCovered, "alternatives": out}, nil
}
