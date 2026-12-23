package webdata

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerSavedInventoryComposition(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"html.project_jsonld_offer_price_records", al.Ports{"html": al.String}, al.Records, projectSavedOfferPrices},
		{"html.project_scoped_microdata_properties", al.Ports{"html": al.String, "id": al.String, "properties": al.Array}, al.Object, projectSavedMicrodata},
		{"xml.project_schema_location_declarations", al.Ports{"text": al.String}, al.Records, projectSavedSchemaLocations},
		{"http.reconcile_saved_rate_limit_observations", al.Ports{"rows": al.Records}, al.Records, reconcileSavedQuotaRows},
		{"http.compare_saved_content_language_sets", al.Ports{"before": al.Array, "after": al.Array}, al.Object, compareSavedLanguageSets},
		{"openapi.compare_declared_request_media_profiles", al.Ports{"before": al.String, "after": al.String, "method": al.String, "path": al.String}, al.Object, compareSavedRequestMediaProfiles},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func projectSavedOfferPrices(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	raw, e := htmlJSONLDBlocks(doc, in)
	if e != nil {
		return nil, e
	}
	out := []any{}
	total := 0
	for _, block := range raw.([]any) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v, e := al.Decode([]byte(block.(al.Inputs)["json"].(string)))
		if e != nil {
			return nil, e
		}
		var nodes []any
		switch x := v.(type) {
		case []any:
			nodes = x
		case al.Inputs:
			nodes = []any{x}
			if g, yes := x["@graph"]; yes {
				a, ok := g.([]any)
				if !ok {
					return nil, al.Reject(al.Invalid)
				}
				nodes = append(nodes, a...)
			}
		default:
			return nil, al.Reject(al.Invalid)
		}
		for _, x := range nodes {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			total++
			if total > 256 {
				return nil, al.Reject(al.Limit)
			}
			obj, ok := x.(al.Inputs)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			if obj["@type"] != "Offer" {
				continue
			}
			if len(out) == 128 {
				return nil, al.Reject(al.Limit)
			}
			currency, ok := obj["priceCurrency"].(string)
			if !ok || len(currency) != 3 {
				return nil, al.Reject(al.Invalid)
			}
			for i := 0; i < 3; i++ {
				if currency[i] < 'A' || currency[i] > 'Z' {
					return nil, al.Reject(al.Invalid)
				}
			}
			var price string
			switch v := obj["price"].(type) {
			case string:
				price = v
			case int64:
				price = strconv.FormatInt(v, 10)
			default:
				return nil, al.Reject(al.Invalid)
			}
			if len(price) > 32 {
				return nil, al.Reject(al.Limit)
			}
			a, b, dot := strings.Cut(price, ".")
			if a == "" || dot && b == "" || len(b) > 9 {
				return nil, al.Reject(al.Invalid)
			}
			for _, part := range []string{a, b} {
				for i := 0; i < len(part); i++ {
					if part[i] < '0' || part[i] > '9' {
						return nil, al.Reject(al.Invalid)
					}
				}
			}
			out = append(out, al.Inputs{"ordinal": int64(len(out) + 1), "amount_decimal": price, "currency": currency})
		}
	}
	return out, nil
}
func projectSavedMicrodata(ctx context.Context, in al.Inputs) (any, error) {
	root, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	id := in["id"].(string)
	if id == "" || len(id) > 256 || !utf8.ValidString(id) || strings.ContainsAny(id, " \t\r\n\f\x00\uFFFD") {
		return nil, al.Reject(al.Invalid)
	}
	properties := in["properties"].([]any)
	if len(properties) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(properties) > 32 {
		return nil, al.Reject(al.Limit)
	}
	out := al.Inputs{}
	for _, x := range properties {
		k, ok := x.(string)
		if !ok || k == "" || len(k) > 64 || scanCacheToken(k, 0) != len(k) {
			return nil, al.Reject(al.Invalid)
		}
		if _, has := out[k]; has {
			return nil, al.Reject(al.Conflict)
		}
		out[k] = []any{}
	}
	var target *html.Node
	e = htmlDocVisit(root, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if htmlDocSkip(n) {
			return false, nil
		}
		if n.Type == html.ElementNode && htmlDocAttr(n, "id") == id {
			if target != nil {
				return false, al.Reject(al.Conflict)
			}
			target = n
		}
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	if target == nil {
		return nil, al.Reject(al.Unavailable)
	}
	if _, ok := selectAttrs(target)["itemscope"]; !ok {
		return nil, al.Reject(al.Invalid)
	}
	if _, ref := selectAttrs(target)["itemref"]; ref {
		return nil, al.Reject(al.Invalid)
	}
	bytes, occ := 0, 0
	e = htmlDocVisit(target, func(n *html.Node) (bool, error) {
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
		if _, nested := a["itemscope"]; nested {
			return false, nil
		}
		keys := []string{}
		seen := map[string]bool{}
		for _, k := range strings.FieldsFunc(a["itemprop"], func(r rune) bool { return strings.ContainsRune(" \t\r\n\f", r) }) {
			if _, ok := out[k]; ok && !seen[k] {
				seen[k] = true
				keys = append(keys, k)
			}
		}
		if len(keys) == 0 {
			return true, nil
		}
		var val string
		switch n.Data {
		case "meta":
			v, ok := a["content"]
			if !ok {
				return false, al.Reject(al.Invalid)
			}
			val = v
		case "time":
			v, ok := a["datetime"]
			if !ok {
				return false, al.Reject(al.Invalid)
			}
			val = v
		case "data", "meter":
			v, ok := a["value"]
			if !ok {
				return false, al.Reject(al.Invalid)
			}
			val = v
		case "span", "div", "p", "strong", "em", "b", "i":
			var b strings.Builder
			if e := htmlDocVisit(n, func(x *html.Node) (bool, error) {
				if ctx.Err() != nil {
					return false, al.Reject(al.Canceled)
				}
				if htmlDocSkip(x) {
					return false, nil
				}
				if x.Type == html.ElementNode {
					if _, nested := selectAttrs(x)["itemscope"]; nested {
						return false, nil
					}
				}
				if x.Type == html.TextNode {
					if len(x.Data) > 8192-b.Len() {
						return false, al.Reject(al.Limit)
					}
					b.WriteString(x.Data)
				}
				return true, nil
			}); e != nil {
				return false, e
			}
			val = strings.Join(strings.Fields(b.String()), " ")
		default:
			return false, al.Reject(al.Invalid)
		}
		if len(val) > 8192 {
			return false, al.Reject(al.Limit)
		}
		if strings.ContainsAny(val, "\x00\uFFFD") {
			return false, al.Reject(al.Invalid)
		}
		for _, k := range keys {
			occ++
			bytes += len(val)
			if occ > 256 || bytes > 65536 {
				return false, al.Reject(al.Limit)
			}
			out[k] = append(out[k].([]any), val)
		}
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
func projectSavedSchemaLocations(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := parseBoundedXMLProfileContext(ctx, in["text"].(string), true, false)
	if e != nil {
		return nil, e
	}
	const instance = "http://www.w3.org/2001/XMLSchema-instance"
	out := []any{}
	bytes := 0
	ordinal := int64(0)
	add := func(ns, where string) error {
		if ns == "" && where == "" || strings.ContainsAny(ns, "\x00\uFFFD") || where == "" || strings.ContainsAny(where, "\x00\uFFFD") {
			return al.Reject(al.Invalid)
		}
		bytes += len(ns) + len(where)
		if len(out) == 256 || len(ns) > 1024 || len(where) > 2048 || bytes > 65536 {
			return al.Reject(al.Limit)
		}
		var nsField any
		if ns != "" {
			nsField = ns
		}
		out = append(out, al.Inputs{"element_ordinal": ordinal, "namespace": nsField, "location": where})
		return nil
	}
	var walk func(*xn) error
	walk = func(n *xn) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		ordinal++
		for _, a := range n.a {
			if a.Name.Space != instance {
				continue
			}
			if a.Name.Local != "schemaLocation" && a.Name.Local != "noNamespaceSchemaLocation" {
				continue
			}
			t := strings.FieldsFunc(a.Value, func(r rune) bool { return strings.ContainsRune(" \t\r\n", r) })
			if a.Name.Local == "schemaLocation" {
				if len(t) == 0 || len(t)%2 != 0 {
					return al.Reject(al.Invalid)
				}
				for i := 0; i < len(t); i += 2 {
					if e := add(t[i], t[i+1]); e != nil {
						return e
					}
				}
			} else {
				if len(t) != 1 {
					return al.Reject(al.Invalid)
				}
				if e := add("", t[0]); e != nil {
					return e
				}
			}
		}
		for _, c := range n.kids {
			if e := walk(c); e != nil {
				return e
			}
		}
		return nil
	}
	if e := walk(doc); e != nil {
		return nil, e
	}
	return out, nil
}
func reconcileSavedQuotaRows(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows := in["rows"].([]any)
	if len(rows) > 256 {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	var beforeAt, beforeReset, beforeRemaining int64
	for i, x := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		at, a := r["observed"].(int64)
		reset, b := r["reset"].(int64)
		limit, c := r["limit"].(int64)
		remaining, d := r["remaining"].(int64)
		if !a || !b || !c || !d || at < 0 || reset < at || remaining < 0 || limit < remaining || i > 0 && at <= beforeAt {
			return nil, al.Reject(al.Invalid)
		}
		relation := "first"
		var delta any
		if i > 0 {
			switch {
			case beforeReset == reset:
				relation = "same_reset"
				delta = remaining - beforeRemaining
			case beforeReset < reset:
				relation = "later_reset"
			default:
				relation = "earlier_reset"
			}
		}
		out = append(out, al.Inputs{"ordinal": int64(i + 1), "reset_relation": relation, "remaining_delta": delta, "used": limit - remaining})
		beforeAt, beforeReset, beforeRemaining = at, reset, remaining
	}
	return out, nil
}
func compareSavedLanguageSets(ctx context.Context, in al.Inputs) (any, error) {
	a, e := decodeSavedContentLanguages(ctx, al.Inputs{"values": in["before"]})
	if e != nil {
		return nil, e
	}
	b, e := decodeSavedContentLanguages(ctx, al.Inputs{"values": in["after"]})
	if e != nil {
		return nil, e
	}
	l, r := a.([]any), b.([]any)
	left, right := map[string]bool{}, map[string]bool{}
	for _, x := range l {
		left[x.(string)] = true
	}
	for _, x := range r {
		right[x.(string)] = true
	}
	removed, added, beforeCommon, afterCommon := []string{}, []string{}, []string{}, []string{}
	for _, x := range l {
		k := x.(string)
		if right[k] {
			beforeCommon = append(beforeCommon, k)
		} else {
			removed = append(removed, k)
		}
	}
	for _, x := range r {
		k := x.(string)
		if left[k] {
			afterCommon = append(afterCommon, k)
		} else {
			added = append(added, k)
		}
	}
	// Build native array values explicitly, including empty arrays.
	array := func(s []string) []any {
		a := []any{}
		for _, x := range s {
			a = append(a, x)
		}
		return a
	}
	return al.Inputs{"added": array(added), "removed": array(removed), "retained": array(beforeCommon), "retained_order_changed": !slices.Equal(beforeCommon, afterCommon)}, nil
}
func compareSavedRequestMediaProfiles(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	parse := func(k string) (al.Inputs, error) {
		v, e := projectDeclaredRequestMedia(ctx, al.Inputs{"text": in[k], "method": in["method"], "path": in["path"]})
		if e != nil {
			return nil, e
		}
		return v.(al.Inputs), nil
	}
	a, e := parse("before")
	if e != nil {
		return nil, e
	}
	b, e := parse("after")
	if e != nil {
		return nil, e
	}
	permits := func(left, right al.Inputs) bool {
		if left["required"] == false && right["required"] == true {
			return false
		}
		allow := map[string]bool{}
		for _, x := range right["media_types"].([]any) {
			allow[x.(string)] = true
		}
		for _, x := range left["media_types"].([]any) {
			if !allow[x.(string)] {
				return false
			}
		}
		return true
	}
	return al.Inputs{"before_in_after": permits(a, b), "after_in_before": permits(b, a)}, nil
}
