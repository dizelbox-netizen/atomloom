package webdata

import (
	"context"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerSavedWebReference(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"api.audit_saved_graphql_batch_shape", al.Ports{"text": al.String, "expected_count": al.Int}, al.Object, auditReferenceGraphQLBatch},
		{"http.project_saved_alt_svc_metadata", al.Ports{"values": al.Array}, al.Object, projectReferenceAltSvc},
		{"html.project_authored_iframe_sandbox_profile", al.Ports{"html": al.String}, al.Records, projectReferenceIframes},
		{"xml.project_base_declaration_trails", al.Ports{"text": al.String}, al.Records, projectReferenceXMLBase},
		{"openapi.audit_saved_discriminator_mapping", al.Ports{"text": al.String, "name": al.String}, al.Object, auditReferenceDiscriminator},
		{"http.audit_saved_etag_variants", al.Ports{"observations": al.Records}, al.Object, auditReferenceTags},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}

func referenceString(s string) bool {
	return s != "" && utf8.ValidString(s) && !strings.ContainsRune(s, '\uFFFD') && strings.IndexFunc(s, unicode.IsControl) < 0
}
func referenceComponent(s string) bool {
	if s == "" || len(s) > 128 {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func auditReferenceGraphQLBatch(ctx context.Context, in al.Inputs) (any, error) {
	t, wanted := in["text"].(string), in["expected_count"].(int64)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(t) > 256<<10 || wanted > 128 {
		return nil, al.Reject(al.Limit)
	}
	if wanted < 0 {
		return nil, al.Reject(al.Invalid)
	}
	v, e := al.Decode([]byte(t))
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	batch, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(batch) > 128 {
		return nil, al.Reject(al.Limit)
	}
	rows := []any{}
	for i, v := range batch {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		obj, ok := v.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		for k := range obj {
			if k != "data" && k != "errors" && k != "extensions" {
				return nil, al.Reject(al.Invalid)
			}
		}
		data, hasData := obj["data"]
		errRaw, hasErrors := obj["errors"]
		ext, hasExt := obj["extensions"]
		if !hasData && !hasErrors {
			return nil, al.Reject(al.Invalid)
		}
		if hasExt {
			if _, ok := ext.(al.Inputs); !ok {
				return nil, al.Reject(al.Invalid)
			}
		}
		state := "absent"
		if hasData {
			switch data.(type) {
			case nil:
				state = "null"
			case al.Inputs:
				state = "object"
			default:
				return nil, al.Reject(al.Invalid)
			}
		}
		var count int64
		if hasErrors {
			items, ok := errRaw.([]any)
			if !ok || len(items) == 0 {
				return nil, al.Reject(al.Invalid)
			}
			if len(items) > 64 {
				return nil, al.Reject(al.Limit)
			}
			for _, v := range items {
				r, ok := v.(al.Inputs)
				if !ok {
					return nil, al.Reject(al.Invalid)
				}
				message, ok := r["message"].(string)
				if !ok || message == "" {
					return nil, al.Reject(al.Invalid)
				}
				if len(message) > 2048 {
					return nil, al.Reject(al.Limit)
				}
			}
			count = int64(len(items))
		}
		rows = append(rows, al.Inputs{"ordinal": int64(i + 1), "data": state, "error_count": count, "extensions_present": hasExt})
	}
	return al.Inputs{"expected_count": wanted, "observed_count": int64(len(batch)), "count_matches": wanted == int64(len(batch)), "rows": rows}, nil
}

func referenceAltAuthority(s string) (bool, error) {
	j := strings.LastIndexByte(s, ':')
	if j < 0 {
		return false, al.Reject(al.Invalid)
	}
	same := j == 0
	h, p := s[:j], s[j+1:]
	if len(h) > 253 || len(p) > 5 {
		return false, al.Reject(al.Limit)
	}
	if !same {
		for _, label := range strings.Split(h, ".") {
			if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
				return false, al.Reject(al.Invalid)
			}
			for i := range len(label) {
				c := label[i]
				if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
					return false, al.Reject(al.Invalid)
				}
			}
		}
	}
	port, e := strconv.ParseUint(p, 10, 16)
	if e != nil || port == 0 || strconv.FormatUint(port, 10) != p {
		return false, al.Reject(al.Invalid)
	}
	return same, nil
}

func projectReferenceAltSvc(ctx context.Context, in al.Inputs) (any, error) {
	a := in["values"].([]any)
	if len(a) > 32 {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	seen := map[[2]string]bool{}
	for _, v := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s, ok := v.(string)
		if !ok || s == "" {
			return nil, al.Reject(al.Invalid)
		}
		if len(s) > 1024 {
			return nil, al.Reject(al.Limit)
		}
		s = strings.Trim(s, " \t")
		if s == "clear" {
			if len(a) != 1 {
				return nil, al.Reject(al.Conflict)
			}
			return al.Inputs{"clear": true, "alternatives": out}, nil
		}
		protocol, rest, ok := strings.Cut(s, "=")
		if !ok || protocol != "h2" && protocol != "h3" && protocol != "http%2F1.1" {
			return nil, al.Reject(al.Invalid)
		}
		if len(rest) < 2 || rest[0] != '"' {
			return nil, al.Reject(al.Invalid)
		}
		end := strings.IndexByte(rest[1:], '"')
		if end < 0 {
			return nil, al.Reject(al.Invalid)
		}
		authority := rest[1 : 1+end]
		same, e := referenceAltAuthority(authority)
		if e != nil {
			return nil, e
		}
		key := [2]string{protocol, strings.ToLower(authority)}
		if seen[key] {
			return nil, al.Reject(al.Conflict)
		}
		seen[key] = true
		age, persist := int64(86400), false
		maSeen, pSeen := false, false
		tail := strings.Trim(rest[2+end:], " \t")
		if tail != "" {
			if tail[0] != ';' {
				return nil, al.Reject(al.Invalid)
			}
			for param := range strings.SplitSeq(tail[1:], ";") {
				k, v, ok := strings.Cut(strings.Trim(param, " \t"), "=")
				if !ok {
					return nil, al.Reject(al.Invalid)
				}
				switch k {
				case "ma":
					if maSeen {
						return nil, al.Reject(al.Conflict)
					}
					maSeen = true
					n, e := strconv.ParseInt(v, 10, 64)
					if e != nil || n < 0 || strconv.FormatInt(n, 10) != v {
						return nil, al.Reject(al.Invalid)
					}
					age = n
				case "persist":
					if pSeen {
						return nil, al.Reject(al.Conflict)
					}
					pSeen = true
					if v != "1" {
						return nil, al.Reject(al.Invalid)
					}
					persist = true
				default:
					return nil, al.Reject(al.Invalid)
				}
			}
		}
		out = append(out, al.Inputs{"ordinal": int64(len(out) + 1), "protocol": protocol, "authority_omitted": same, "max_age": age, "persist": persist})
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"clear": false, "alternatives": out}, nil
}

func projectReferenceIframes(ctx context.Context, in al.Inputs) (any, error) {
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
		if !htmlDocIs(n, "iframe") {
			return true, nil
		}
		if len(out) == 128 {
			return false, al.Reject(al.Limit)
		}
		a := selectAttrs(n)
		raw, present := a["sandbox"]
		if len(raw) > 512 {
			return false, al.Reject(al.Limit)
		}
		tokens := []any{}
		seen := map[string]bool{}
		for _, t := range strings.FieldsFunc(raw, func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' }) {
			for i := range len(t) {
				if t[i] >= 128 {
					return false, al.Reject(al.Invalid)
				}
			}
			t = strings.ToLower(t)
			switch t {
			case "allow-downloads", "allow-forms", "allow-modals", "allow-orientation-lock", "allow-pointer-lock", "allow-popups", "allow-popups-to-escape-sandbox", "allow-presentation", "allow-same-origin", "allow-scripts", "allow-storage-access-by-user-activation", "allow-top-navigation", "allow-top-navigation-by-user-activation", "allow-top-navigation-to-custom-protocols":
			default:
				return false, al.Reject(al.Invalid)
			}
			if seen[t] {
				return false, al.Reject(al.Conflict)
			}
			seen[t] = true
			tokens = append(tokens, t)
		}
		_, src := a["src"]
		_, srcdoc := a["srcdoc"]
		out = append(out, al.Inputs{"ordinal": int64(len(out) + 1), "sandbox_present": present, "tokens": tokens, "src_present": src, "srcdoc_present": srcdoc})
		return false, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}

func projectReferenceXMLBase(ctx context.Context, in al.Inputs) (any, error) {
	root, e := parseBoundedXMLProfileContext(ctx, in["text"].(string), true, false)
	if e != nil {
		return nil, e
	}
	type frame struct {
		n         *xn
		inherited any
		depth     int64
	}
	pending := []frame{{root, nil, 0}}
	out := []any{}
	var ordinal int64
	for len(pending) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		f := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		ordinal++
		scope := f.inherited
		for _, a := range f.n.a {
			if a.Name.Space != "http://www.w3.org/XML/1998/namespace" || a.Name.Local != "base" {
				continue
			}
			if len(a.Value) > 2048 || len(out) == 256 {
				return nil, al.Reject(al.Limit)
			}
			raw := a.Value
			kind := "empty"
			if raw != "" {
				if !referenceString(raw) || strings.IndexFunc(raw, unicode.IsSpace) >= 0 {
					return nil, al.Reject(al.Invalid)
				}
				u, e := url.Parse(raw)
				if e != nil || u.User != nil || u.Fragment != "" || strings.Contains(raw, "#") || u.Opaque != "" {
					return nil, al.Reject(al.Invalid)
				}
				switch {
				case u.IsAbs():
					if u.Host == "" || u.Scheme != "http" && u.Scheme != "https" {
						return nil, al.Reject(al.Invalid)
					}
					kind = "absolute"
				case u.Host != "":
					kind = "network_path"
				default:
					kind = "relative"
				}
			}
			out = append(out, al.Inputs{"element_ordinal": ordinal, "depth": f.depth, "kind": kind, "prior_declaration_ordinal": scope})
			scope = int64(len(out))
		}
		for i := len(f.n.kids) - 1; i >= 0; i-- {
			pending = append(pending, frame{f.n.kids[i], scope, f.depth + 1})
		}
	}
	return out, nil
}

func auditReferenceDiscriminator(ctx context.Context, in al.Inputs) (any, error) {
	t, name := in["text"].(string), in["name"].(string)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(t) > 256<<10 {
		return nil, al.Reject(al.Limit)
	}
	if !referenceComponent(name) {
		return nil, al.Reject(al.Invalid)
	}
	raw, e := al.Decode([]byte(t))
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	doc, ok := raw.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	ver, ok := doc["openapi"].(string)
	if !ok || !strings.HasPrefix(ver, "3.1.") || !openAPIDeclaredVersion(ver) {
		return nil, al.Reject(al.Version)
	}
	comps, ok := doc["components"].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	schemas, ok := comps["schemas"].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	v, has := schemas[name]
	if !has {
		return nil, al.Reject(al.Unavailable)
	}
	schema, ok := v.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if _, has := schema["$ref"]; has {
		return nil, al.Reject(al.Invalid)
	}
	v, has = schema["discriminator"]
	out := []any{}
	if !has {
		return al.Inputs{"declared": false, "mappings": out}, nil
	}
	d, ok := v.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	prop, ok := d["propertyName"].(string)
	if !ok || !referenceString(prop) || len(prop) > 128 {
		return nil, al.Reject(al.Invalid)
	}
	v, has = d["mapping"]
	if !has {
		return al.Inputs{"declared": true, "mappings": out}, nil
	}
	m, ok := v.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(m) > 128 {
		return nil, al.Reject(al.Limit)
	}
	for i, k := range slices.Sorted(maps.Keys(m)) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		target, ok := m[k].(string)
		if !ok || !referenceString(k) || len(k) > 128 {
			return nil, al.Reject(al.Invalid)
		}
		target, isRef := strings.CutPrefix(target, "#/components/schemas/")
		if !referenceComponent(target) {
			return nil, al.Reject(al.Invalid)
		}
		definition, present := schemas[target]
		_, obj := definition.(al.Inputs)
		_, boolean := definition.(bool)
		if present && !obj && !boolean {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, al.Inputs{"ordinal": int64(i + 1), "local_pointer": isRef, "target_exists": present, "self_target": name == target})
	}
	return al.Inputs{"declared": true, "mappings": out}, nil
}

func auditReferenceTags(ctx context.Context, in al.Inputs) (any, error) {
	a := in["observations"].([]any)
	if len(a) > 256 {
		return nil, al.Reject(al.Limit)
	}
	type group struct {
		ordinal int64
		first   savedEntityTag
	}
	groups := map[string]group{}
	firstStrong := map[string]string{}
	out := []any{}
	for i, v := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := v.(al.Inputs)
		if !ok || len(row) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		variant, x := row["variant"].(string)
		etag, y := row["etag"].(string)
		if !x || !y || !referenceString(variant) {
			return nil, al.Reject(al.Invalid)
		}
		if len(variant) > 256 {
			return nil, al.Reject(al.Limit)
		}
		tag, e := oneSavedEntityTag([]any{etag})
		if e != nil {
			return nil, e
		}
		g, seen := groups[variant]
		if !seen {
			g = group{int64(i + 1), tag}
			groups[variant] = g
		}
		cross := false
		if !tag.weak {
			holder, known := firstStrong[tag.opaque]
			cross = known && holder != variant
			if !known {
				firstStrong[tag.opaque] = variant
			}
		}
		out = append(out, al.Inputs{"ordinal": int64(i + 1), "variant_first_ordinal": g.ordinal, "same_exact_tag_as_first": g.first == tag, "weak": tag.weak, "strong_token_seen_first_on_other_variant": cross})
	}
	return al.Inputs{"variant_count": int64(len(groups)), "rows": out}, nil
}
