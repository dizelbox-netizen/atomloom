package webdata

import (
	"context"
	"strconv"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerSavedWebAudits(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"http.audit_saved_content_length", al.Ports{"values": al.Array, "body_bytes": al.Int}, auditSavedLength},
		{"http.audit_saved_age_budget", al.Ports{"values": al.Array, "budget_seconds": al.Int, "elapsed_seconds": al.Int}, auditSavedAge},
		{"http.audit_saved_media_type", al.Ports{"before": al.Array, "after": al.Array}, auditSavedMedia},
		{"http.inventory_allow_methods", al.Ports{"values": al.Array}, inventorySavedAllow},
		{"html.audit_document_ids", al.Ports{"html": al.String}, auditSavedIDs},
		{"html.audit_id_references", al.Ports{"html": al.String}, auditSavedIDRefs},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.Object, Effect: al.Pure}, Apply: a.fn}); e != nil {
			return e
		}
	}
	return nil
}

// Deliberately refuse ambiguous duplicates and comma-list alternatives.
func savedUnsignedField(values []any) (int64, error) {
	if len(values) != 1 {
		return 0, al.Reject(al.Invalid)
	}
	raw, ok := values[0].(string)
	if !ok {
		return 0, al.Reject(al.Invalid)
	}
	if len(raw) > 128 {
		return 0, al.Reject(al.Limit)
	}
	s := strings.Trim(raw, " \t")
	if s == "" {
		return 0, al.Reject(al.Invalid)
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, al.Reject(al.Invalid)
		}
	}
	n, e := strconv.ParseInt(s, 10, 64)
	if e != nil {
		return 0, al.Reject(al.Invalid)
	}
	return n, nil
}

func auditSavedLength(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	n, e := savedUnsignedField(in["values"].([]any))
	observed := in["body_bytes"].(int64)
	if e != nil {
		return nil, e
	}
	if observed < 0 {
		return nil, al.Reject(al.Invalid)
	}
	return al.Inputs{"matches": n == observed, "observed_short": observed < n, "observed_long": observed > n}, nil
}

func auditSavedAge(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	n, e := savedUnsignedField(in["values"].([]any))
	budget := in["budget_seconds"].(int64)
	elapsed := in["elapsed_seconds"].(int64)
	if e != nil {
		return nil, e
	}
	if budget < 0 || elapsed < 0 {
		return nil, al.Reject(al.Invalid)
	}
	remaining := int64(0)
	over, at := n > budget, false
	if !over {
		available := budget - n
		over, at = elapsed > available, elapsed == available
		if elapsed < available {
			remaining = available - elapsed
		}
	}
	return al.Inputs{"within_budget": !over && !at, "at_budget": at, "over_budget": over, "remaining_seconds": remaining}, nil
}

func auditSavedMedia(ctx context.Context, in al.Inputs) (any, error) {
	left, e := decodeSavedContentType(ctx, in["before"].([]any))
	if e != nil {
		return nil, e
	}
	right, e := decodeSavedContentType(ctx, in["after"].([]any))
	if e != nil {
		return nil, e
	}
	a, b := left.(al.Inputs), right.(al.Inputs)
	ca, pa := a["parameters"].(al.Inputs)["charset"]
	cb, pb := b["parameters"].(al.Inputs)["charset"]
	for _, c := range []any{ca, cb} {
		if c != nil {
			s := c.(string)
			if s == "" || scanCacheToken(s, 0) != len(s) {
				return nil, al.Reject(al.Invalid)
			}
		}
	}
	return al.Inputs{"same_media_type": a["media_type"] == b["media_type"], "before_has_charset": pa, "after_has_charset": pb, "same_declared_charset": pa && pb && strings.EqualFold(ca.(string), cb.(string))}, nil
}

func inventorySavedAllow(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	lines := in["values"].([]any)
	if len(lines) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(lines) > 16 {
		return nil, al.Reject(al.Limit)
	}
	known := al.Inputs{"GET": false, "HEAD": false, "POST": false, "PUT": false, "DELETE": false, "CONNECT": false, "OPTIONS": false, "TRACE": false, "PATCH": false}
	seen := map[string]bool{}
	total := 0
	ext := int64(0)
	for _, raw := range lines {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		line, ok := raw.(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(line) > 4096-total {
			return nil, al.Reject(al.Limit)
		}
		total += len(line)
		// A sole blank Allow field explicitly advertises no methods.
		if len(lines) == 1 && strings.Trim(line, " \t") == "" {
			break
		}
		for _, part := range strings.Split(line, ",") {
			s := strings.Trim(part, " \t")
			if s == "" || scanCacheToken(s, 0) != len(s) {
				return nil, al.Reject(al.Invalid)
			}
			if len(s) > 64 || len(seen) == 64 && !seen[s] {
				return nil, al.Reject(al.Limit)
			}
			if seen[s] {
				continue
			}
			seen[s] = true
			if _, ok := known[s]; ok {
				known[s] = true
			} else {
				ext++
			}
		}
	}
	return al.Inputs{"standard": known, "extension_count": ext}, nil
}

type savedDOMAudit struct {
	ids  map[string]int64
	refs []string
}

func savedDOMInventory(ctx context.Context, src string, refs bool) (savedDOMAudit, error) {
	out := savedDOMAudit{ids: map[string]int64{}}
	if ctx.Err() != nil {
		return out, al.Reject(al.Canceled)
	}
	if len(src) > 256<<10 {
		return out, al.Reject(al.Limit)
	}
	if !utf8.ValidString(src) || strings.ContainsRune(src, '\x00') || strings.ContainsRune(src, '\uFFFD') {
		return out, al.Reject(al.Invalid)
	}
	root, e := Parse(src)
	if e != nil {
		return out, e
	}
	// Iterative preorder, pruning inert HTML template contents. Foreign nodes
	// have a distinct namespace; neither IDs nor attributes there are counted.
	nodes := 0
	for n := root; n != nil; {
		if ctx.Err() != nil {
			return out, al.Reject(al.Canceled)
		}
		nodes++
		if nodes > 8192 {
			return out, al.Reject(al.Limit)
		}
		prune := n.Type == html.ElementNode && n.Namespace == "" && n.Data == "template"
		if n.Type == html.ElementNode && n.Namespace == "" && !prune {
			if id := Attr(n, "id"); id != "" {
				if len(id) > 512 {
					return out, al.Reject(al.Limit)
				}
				out.ids[id]++
			}
			if refs {
				for _, k := range []string{"aria-labelledby", "aria-describedby", "aria-controls"} {
					val := Attr(n, k)
					if len(val) > 4096 {
						return out, al.Reject(al.Limit)
					}
					for _, s := range strings.FieldsFunc(val, func(r rune) bool { return strings.ContainsRune(" \t\n\r\f", r) }) {
						if len(s) > 512 || len(out.refs) == 4096 {
							return out, al.Reject(al.Limit)
						}
						out.refs = append(out.refs, s)
					}
				}
			}
		}
		if !prune && n.FirstChild != nil {
			n = n.FirstChild
			continue
		}
		for n != nil && n.NextSibling == nil {
			n = n.Parent
		}
		if n != nil {
			n = n.NextSibling
		}
	}
	return out, nil
}

func auditSavedIDs(ctx context.Context, in al.Inputs) (any, error) {
	inv, e := savedDOMInventory(ctx, in["html"].(string), false)
	if e != nil {
		return nil, e
	}
	total, dup := int64(0), int64(0)
	for _, n := range inv.ids {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		total += n
		if n > 1 {
			dup++
		}
	}
	return al.Inputs{"id_count": total, "distinct_id_count": int64(len(inv.ids)), "duplicate_id_count": dup}, nil
}
func auditSavedIDRefs(ctx context.Context, in al.Inputs) (any, error) {
	inv, e := savedDOMInventory(ctx, in["html"].(string), true)
	if e != nil {
		return nil, e
	}
	unique, missing, ambiguous := int64(0), int64(0), int64(0)
	for _, s := range inv.refs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		switch inv.ids[s] {
		case 0:
			missing++
		case 1:
			unique++
		default:
			ambiguous++
		}
	}
	return al.Inputs{"references": int64(len(inv.refs)), "unique": unique, "missing": missing, "ambiguous": ambiguous}, nil
}
