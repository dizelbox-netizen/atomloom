package webdata

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerSavedWebShapes(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"http.audit_saved_vary_coverage", al.Ports{"vary": al.Array, "observed_names": al.Array}, auditVaryCoverage},
		{"http.audit_saved_header_shape", al.Ports{"names": al.Array, "rules": al.Records}, auditHeaderShape},
		{"http.compare_content_coding_chains", al.Ports{"before": al.Array, "after": al.Array}, compareCodingChains},
		{"html.compare_selector_coverage", al.Ports{"before": al.String, "after": al.String, "selector": al.String, "min_matches": al.Int, "max_matches": al.Int}, compareSelectorCoverage},
		{"xml.audit_expanded_namespace_usage", al.Ports{"text": al.String, "allowed_namespaces": al.Array}, auditExpandedNamespaces},
		{"url.audit_query_key_shape", al.Ports{"query": al.String, "rules": al.Records}, auditQueryShape},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.Object, Effect: al.Pure}, Apply: a.fn}); e != nil {
			return e
		}
	}
	return nil
}

func savedShapeToken(x any) (string, error) {
	s, ok := x.(string)
	if !ok || s == "" {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > 128 {
		return "", al.Reject(al.Limit)
	}
	if scanCacheToken(s, 0) != len(s) {
		return "", al.Reject(al.Invalid)
	}
	return strings.ToLower(s), nil
}

func savedShapeText(x any) (string, error) {
	s, ok := x.(string)
	if !ok || !utf8.ValidString(s) {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > 1024 {
		return "", al.Reject(al.Limit)
	}
	if strings.ContainsRune(s, '\uFFFD') || strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return "", al.Reject(al.Invalid)
	}
	return s, nil
}

func savedShapeList(ctx context.Context, lines []any) ([]string, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(lines) > 16 {
		return nil, al.Reject(al.Limit)
	}
	out := []string{}
	bytes := 0
	for _, v := range lines {
		s, ok := v.(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(s) > 4096-bytes {
			return nil, al.Reject(al.Limit)
		}
		bytes += len(s)
		for part := range strings.SplitSeq(s, ",") {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if len(out) == 64 {
				return nil, al.Reject(al.Limit)
			}
			key, e := savedShapeToken(strings.Trim(part, " \t"))
			if e != nil {
				return nil, e
			}
			out = append(out, key)
		}
	}
	return out, nil
}

func auditVaryCoverage(ctx context.Context, in al.Inputs) (any, error) {
	declared, e := savedShapeList(ctx, in["vary"].([]any))
	if e != nil {
		return nil, e
	}
	names := in["observed_names"].([]any)
	if len(names) > 256 {
		return nil, al.Reject(al.Limit)
	}
	present := map[string]bool{}
	for _, raw := range names {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		name, e := savedShapeToken(raw)
		if e != nil {
			return nil, e
		}
		if name == "*" {
			return nil, al.Reject(al.Invalid)
		}
		present[name] = true
	}
	wildcard := len(declared) == 1 && declared[0] == "*"
	missing, covered := int64(0), int64(0)
	unique := map[string]bool{}
	for _, name := range declared {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if name == "*" {
			if !wildcard {
				return nil, al.Reject(al.Invalid)
			}
			continue
		}
		if unique[name] {
			continue
		}
		unique[name] = true
		if present[name] {
			covered++
		} else {
			missing++
		}
	}
	return al.Inputs{"wildcard": wildcard, "covered": covered, "missing": missing, "all_named_fields_present": !wildcard && missing == 0}, nil
}

func compareCodingChains(ctx context.Context, in al.Inputs) (any, error) {
	a, e := savedShapeList(ctx, in["before"].([]any))
	if e != nil {
		return nil, e
	}
	b, e := savedShapeList(ctx, in["after"].([]any))
	if e != nil {
		return nil, e
	}
	for _, list := range [][]string{a, b} {
		for _, key := range list {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			// No wildcard or identity alias in this explicit applied-coding profile.
			if key == "*" || key == "identity" {
				return nil, al.Reject(al.Invalid)
			}
		}
	}
	n := 0
	for n < len(a) && n < len(b) && a[n] == b[n] {
		n++
	}
	equal := n == len(a) && n == len(b)
	var divergence any
	if !equal {
		divergence = int64(n)
	}
	return al.Inputs{"before_stages": int64(len(a)), "after_stages": int64(len(b)), "common_prefix": int64(n), "equal": equal, "first_difference": divergence}, nil
}

func auditHeaderShape(ctx context.Context, in al.Inputs) (any, error) {
	return savedShapeCounts(ctx, in["names"].([]any), in["rules"].([]any), func(v any) (string, error) {
		k, e := savedShapeToken(v)
		if e == nil && k == "*" {
			return "", al.Reject(al.Invalid)
		}
		return k, e
	})
}

func auditQueryShape(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw, e := urlDataQueryPairs(al.Inputs{"query": in["query"]})
	if e != nil {
		return nil, e
	}
	keys := []any{}
	for _, pair := range raw.([]any) {
		keys = append(keys, pair.(al.Inputs)["key"])
	}
	return savedShapeCounts(ctx, keys, in["rules"].([]any), savedShapeText)
}

func savedShapeCounts(ctx context.Context, names, rules []any, normalize func(any) (string, error)) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(names) > 256 || len(rules) > 128 {
		return nil, al.Reject(al.Limit)
	}
	counts := map[string]int64{}
	for _, x := range names {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		k, e := normalize(x)
		if e != nil {
			return nil, e
		}
		counts[k]++
	}
	out := al.Inputs{"within": int64(0), "below": int64(0), "above": int64(0), "unlisted_occurrences": int64(0)}
	used := map[string]bool{}
	for _, x := range rules {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		k, e := normalize(r["name"])
		if e != nil {
			return nil, e
		}
		lo, lok := r["min"].(int64)
		hi, hok := r["max"].(int64)
		if !lok || !hok || lo < 0 || hi < lo || hi > 256 {
			return nil, al.Reject(al.Invalid)
		}
		if used[k] {
			return nil, al.Reject(al.Conflict)
		}
		used[k] = true
		kind := "within"
		if counts[k] < lo {
			kind = "below"
		} else if counts[k] > hi {
			kind = "above"
		}
		out[kind] = out[kind].(int64) + 1
	}
	for k, count := range counts {
		if !used[k] {
			out["unlisted_occurrences"] = out["unlisted_occurrences"].(int64) + count
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}

func compareSelectorCoverage(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	min, max := in["min_matches"].(int64), in["max_matches"].(int64)
	if min < 0 || max < min || max > htmlSelectMaxMatches {
		return nil, al.Reject(al.Invalid)
	}
	selector := in["selector"].(string)
	a, e := htmlSelectRecords(ctx, in["before"].(string), selector, []string{})
	if e != nil {
		return nil, e
	}
	b, e := htmlSelectRecords(ctx, in["after"].(string), selector, []string{})
	if e != nil {
		return nil, e
	}
	left, right := int64(len(a.([]any))), int64(len(b.([]any)))
	return al.Inputs{"before_matches": left, "after_matches": right, "before_in_range": left >= min && left <= max, "after_in_range": right >= min && right <= max}, nil
}

func auditExpandedNamespaces(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	a := in["allowed_namespaces"].([]any)
	if len(a) > 128 {
		return nil, al.Reject(al.Limit)
	}
	okNames := map[string]bool{}
	for _, raw := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		k, e := savedShapeText(raw)
		if e != nil {
			return nil, e
		}
		if okNames[k] {
			return nil, al.Reject(al.Conflict)
		}
		okNames[k] = true
	}
	root, e := parseBoundedXMLProfileContext(ctx, in["text"].(string), true, false)
	if e != nil {
		return nil, e
	}
	elems, attrs, badElems, badAttrs := int64(0), int64(0), int64(0), int64(0)
	seen := map[string]bool{}
	stack := []*xn{root}
	for len(stack) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		elems++
		seen[n.name.Space] = true
		if !okNames[n.name.Space] {
			badElems++
		}
		for _, a := range n.a {
			attrs++
			seen[a.Name.Space] = true
			if !okNames[a.Name.Space] {
				badAttrs++
			}
		}
		stack = append(stack, n.kids...)
	}
	return al.Inputs{"elements": elems, "attributes": attrs, "distinct_namespaces": int64(len(seen)), "unlisted_elements": badElems, "unlisted_attributes": badAttrs}, nil
}
