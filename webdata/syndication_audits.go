package webdata

import (
	"context"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerSyndicationAudits(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		apply func(context.Context, al.Inputs) (any, error)
	}{
		{"sitemap.audit_saved_topology", al.Ports{"root": al.String, "documents": al.Records}, auditSavedSitemapTopology},
		{"sitemap.compare_observed_lastmod", al.Ports{"before": al.Records, "after": al.Records}, compareSavedLastmod},
		{"feed.audit_page_overlap", al.Ports{"before": al.Array, "after": al.Array}, auditSavedFeedOverlap},
		{"feed.audit_guid_link_bindings", al.Ports{"rows": al.Records}, auditSavedGUIDLinks},
		{"feed.audit_enclosure_metadata", al.Ports{"rows": al.Records}, auditSavedEnclosures},
		{"feed.audit_timestamp_order", al.Ports{"rows": al.Records, "earliest": al.Int, "latest": al.Int}, auditSavedFeedTimes},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.Object, Effect: al.Pure}, Apply: a.apply}); e != nil {
			return e
		}
	}
	return nil
}

func syndKey(v any) (string, error) {
	s, ok := v.(string)
	if !ok || s == "" || !utf8.ValidString(s) {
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

func syndRows(ctx context.Context, v any, keys []string, apply func(al.Inputs) error) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	rows, ok := v.([]any)
	if !ok {
		return al.Reject(al.Invalid)
	}
	if len(rows) > 256 {
		return al.Reject(al.Limit)
	}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != len(keys) {
			return al.Reject(al.Invalid)
		}
		for _, key := range keys {
			if _, ok := r[key]; !ok {
				return al.Reject(al.Invalid)
			}
		}
		if e := apply(r); e != nil {
			return e
		}
	}
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	return nil
}

func auditSavedSitemapTopology(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	root, e := syndKey(in["root"])
	if e != nil {
		return nil, e
	}
	graph := map[string][]string{}
	edges := 0
	e = syndRows(ctx, in["documents"], []string{"document", "children"}, func(r al.Inputs) error {
		id, e := syndKey(r["document"])
		if e != nil {
			return e
		}
		if _, seen := graph[id]; seen {
			return al.Reject(al.Conflict)
		}
		raw, ok := r["children"].([]any)
		if !ok {
			return al.Reject(al.Invalid)
		}
		if len(raw) > 512-edges {
			return al.Reject(al.Limit)
		}
		edges += len(raw)
		kids := make([]string, 0, len(raw))
		seen := map[string]bool{}
		for _, v := range raw {
			if ctx.Err() != nil {
				return al.Reject(al.Canceled)
			}
			k, e := syndKey(v)
			if e != nil {
				return e
			}
			if seen[k] {
				return al.Reject(al.Conflict)
			}
			seen[k] = true
			kids = append(kids, k)
		}
		graph[id] = kids
		return nil
	})
	if e != nil {
		return nil, e
	}
	colors := map[string]int{}
	missing := map[string]bool{}
	cycle := false
	reached := int64(0)
	var visit func(string)
	visit = func(id string) {
		if ctx.Err() != nil {
			return
		}
		if colors[id] == 1 {
			cycle = true
			return
		}
		if colors[id] == 2 {
			return
		}
		kids, ok := graph[id]
		if !ok {
			missing[id] = true
			return
		}
		colors[id] = 1
		reached++
		for _, k := range kids {
			visit(k)
		}
		colors[id] = 2
	}
	visit(root)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	_, rootPresent := graph[root]
	return al.Inputs{"root_present": rootPresent, "reachable_documents": reached, "unreachable_documents": int64(len(graph)) - reached, "missing_references": int64(len(missing)), "reachable_cycle": cycle}, nil
}

func compareSavedLastmod(ctx context.Context, in al.Inputs) (any, error) {
	parse := func(v any) (map[string]any, error) {
		m := map[string]any{}
		e := syndRows(ctx, v, []string{"location", "lastmod"}, func(r al.Inputs) error {
			k, e := syndKey(r["location"])
			if e != nil {
				return e
			}
			if _, ok := m[k]; ok {
				return al.Reject(al.Conflict)
			}
			x := r["lastmod"]
			if x != nil {
				if _, ok := x.(int64); !ok {
					return al.Reject(al.Invalid)
				}
			}
			m[k] = x
			return nil
		})
		return m, e
	}
	a, e := parse(in["before"])
	if e != nil {
		return nil, e
	}
	b, e := parse(in["after"])
	if e != nil {
		return nil, e
	}
	out := al.Inputs{"before_only": int64(0), "after_only": int64(0), "unchanged": int64(0), "advanced": int64(0), "regressed": int64(0), "unknown": int64(0)}
	for k, x := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		state := "unknown"
		y, ok := b[k]
		switch {
		case !ok:
			state = "before_only"
		case x == nil || y == nil:
		case x == y:
			state = "unchanged"
		case x.(int64) < y.(int64):
			state = "advanced"
		default:
			state = "regressed"
		}
		out[state] = out[state].(int64) + 1
	}
	for k := range b {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if _, ok := a[k]; !ok {
			out["after_only"] = out["after_only"].(int64) + 1
		}
	}
	return out, nil
}

func auditSavedFeedOverlap(ctx context.Context, in al.Inputs) (any, error) {
	decode := func(v any) ([]string, map[string]bool, error) {
		if ctx.Err() != nil {
			return nil, nil, al.Reject(al.Canceled)
		}
		a, ok := v.([]any)
		if !ok {
			return nil, nil, al.Reject(al.Invalid)
		}
		if len(a) > 256 {
			return nil, nil, al.Reject(al.Limit)
		}
		out := make([]string, 0, len(a))
		seen := map[string]bool{}
		for _, x := range a {
			if ctx.Err() != nil {
				return nil, nil, al.Reject(al.Canceled)
			}
			k, e := syndKey(x)
			if e != nil {
				return nil, nil, e
			}
			if seen[k] {
				return nil, nil, al.Reject(al.Conflict)
			}
			seen[k] = true
			out = append(out, k)
		}
		return out, seen, nil
	}
	a, _, e := decode(in["before"])
	if e != nil {
		return nil, e
	}
	b, seen, e := decode(in["after"])
	if e != nil {
		return nil, e
	}
	common, boundary := int64(0), int64(0)
	for i, k := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if seen[k] {
			common++
		}
		if len(b) > 0 && k == b[0] && len(a)-i <= len(b) {
			n := len(a) - i
			j := 0
			for j < n && a[i+j] == b[j] {
				j++
			}
			if j == n {
				boundary = int64(n)
			}
		}
	}
	return al.Inputs{"shared": common, "boundary_overlap": boundary, "shared_outside_boundary": common - boundary, "disjoint": common == 0}, nil
}

func auditSavedGUIDLinks(ctx context.Context, in al.Inputs) (any, error) {
	byGUID := map[string]map[string]bool{}
	byLink := map[string]map[string]bool{}
	dups := int64(0)
	e := syndRows(ctx, in["rows"], []string{"guid", "link"}, func(r al.Inputs) error {
		g, e := syndKey(r["guid"])
		if e != nil {
			return e
		}
		l, e := syndKey(r["link"])
		if e != nil {
			return e
		}
		if byGUID[g] == nil {
			byGUID[g] = map[string]bool{}
		}
		if byLink[l] == nil {
			byLink[l] = map[string]bool{}
		}
		if byGUID[g][l] {
			dups++
		}
		byGUID[g][l] = true
		byLink[l][g] = true
		return nil
	})
	if e != nil {
		return nil, e
	}
	g, l := int64(0), int64(0)
	for _, m := range byGUID {
		if len(m) > 1 {
			g++
		}
	}
	for _, m := range byLink {
		if len(m) > 1 {
			l++
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"guid_count": int64(len(byGUID)), "link_count": int64(len(byLink)), "multi_link_guids": g, "multi_guid_links": l, "repeated_pairs": dups}, nil
}

func auditSavedEnclosures(ctx context.Context, in al.Inputs) (any, error) {
	out := al.Inputs{"rows": int64(0), "length_match": int64(0), "length_mismatch": int64(0), "length_unknown": int64(0), "media_match": int64(0), "media_mismatch": int64(0), "media_unknown": int64(0)}
	e := syndRows(ctx, in["rows"], []string{"declared_bytes", "observed_bytes", "declared_media", "observed_media"}, func(r al.Inputs) error {
		a, b := r["declared_bytes"], r["observed_bytes"]
		for _, x := range []any{a, b} {
			if x != nil {
				n, ok := x.(int64)
				if !ok || n < 0 {
					return al.Reject(al.Invalid)
				}
			}
		}
		m := []string{}
		for _, k := range []string{"declared_media", "observed_media"} {
			if r[k] == nil {
				m = append(m, "")
				continue
			}
			x, e := decodeSavedContentType(ctx, []any{r[k]})
			if e != nil {
				return e
			}
			m = append(m, x.(al.Inputs)["media_type"].(string))
		}
		size, media := "length_unknown", "media_unknown"
		if a != nil && b != nil {
			if a == b {
				size = "length_match"
			} else {
				size = "length_mismatch"
			}
		}
		if m[0] != "" && m[1] != "" {
			if m[0] == m[1] {
				media = "media_match"
			} else {
				media = "media_mismatch"
			}
		}
		for _, k := range []string{"rows", size, media} {
			out[k] = out[k].(int64) + 1
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}

func auditSavedFeedTimes(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	lo, lok := in["earliest"].(int64)
	hi, hok := in["latest"].(int64)
	if !lok || !hok || lo > hi {
		return nil, al.Reject(al.Invalid)
	}
	out := al.Inputs{"omitted": int64(0), "malformed": int64(0), "earlier": int64(0), "later": int64(0), "within": int64(0), "descending_edges": int64(0)}
	prev := int64(0)
	hasPrev := false
	e := syndRows(ctx, in["rows"], []string{"timestamp"}, func(r al.Inputs) error {
		state := "omitted"
		if v := r["timestamp"]; v != nil {
			s, ok := v.(string)
			if !ok {
				return al.Reject(al.Invalid)
			}
			if len(s) > 32 {
				return al.Reject(al.Limit)
			}
			state = "malformed"
			t, err := time.Parse("2006-01-02T15:04:05Z", s)
			if err == nil && t.Format("2006-01-02T15:04:05Z") == s {
				n := t.Unix()
				switch {
				case n < lo:
					state = "earlier"
				case n > hi:
					state = "later"
				default:
					state = "within"
				}
				if hasPrev && n < prev {
					out["descending_edges"] = out["descending_edges"].(int64) + 1
				}
				prev, hasPrev = n, true
			}
		}
		if state == "omitted" || state == "malformed" {
			hasPrev = false
		}
		out[state] = out[state].(int64) + 1
		return nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
