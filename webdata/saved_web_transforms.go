package webdata

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerSavedWebTransforms(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"http.decode_accept_ranges", al.Ports{"values": al.Array}, al.Records, decodeSavedAcceptRanges},
		{"http.choose_offered_media_type", al.Ports{"values": al.Array, "offers": al.Array}, al.Object, chooseSavedMediaOffer},
		{"http.normalize_rate_limit_counters", al.Ports{"limit": al.Int, "remaining": al.Int, "reset": al.Int, "reference_unix": al.Int, "reset_kind": al.String}, al.Object, normalizeSavedRateCounters},
		{"html.extract_time_values", al.Ports{"html": al.String}, al.Records, extractSavedHTMLTimes},
		{"html.extract_schema_type_records", al.Ports{"html": al.String}, al.Records, extractSavedSchemaTypes},
		{"xml.project_direct_child_text", al.Ports{"text": al.String, "parent": al.Object, "columns": al.Records}, al.Records, projectXMLChildText},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}

type savedAcceptRange struct {
	major, minor string
	q            int64
}

func savedMediaPair(s string, wild bool) (string, string, error) {
	a, b, ok := strings.Cut(s, "/")
	if !ok || a == "" || b == "" || scanCacheToken(a, 0) != len(a) || scanCacheToken(b, 0) != len(b) {
		return "", "", al.Reject(al.Invalid)
	}
	if strings.ContainsRune(a, '*') || strings.ContainsRune(b, '*') {
		if !wild || (strings.ContainsRune(a, '*') && a != "*") || (strings.ContainsRune(b, '*') && b != "*") || (a == "*" && b != "*") {
			return "", "", al.Reject(al.Invalid)
		}
	}
	if len(a) > 127 || len(b) > 127 {
		return "", "", al.Reject(al.Limit)
	}
	return strings.ToLower(a), strings.ToLower(b), nil
}

func savedAcceptQuality(s string) (int64, error) {
	head, frac, dot := strings.Cut(s, ".")
	if (head != "0" && head != "1") || len(frac) > 3 {
		return 0, al.Reject(al.Invalid)
	}
	for i := 0; i < len(frac); i++ {
		if frac[i] < '0' || frac[i] > '9' || (head == "1" && frac[i] != '0') {
			return 0, al.Reject(al.Invalid)
		}
	}
	if head == "1" {
		return 1000, nil
	}
	if !dot || frac == "" {
		return 0, nil
	}
	n, _ := strconv.ParseInt(frac+strings.Repeat("0", 3-len(frac)), 10, 64)
	return n, nil
}
func parseSavedAccept(ctx context.Context, lines []any) ([]savedAcceptRange, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(lines) > 16 {
		return nil, al.Reject(al.Limit)
	}
	out := []savedAcceptRange{}
	seen := map[[2]string]bool{}
	bytes := 0
	for _, raw := range lines {
		s, ok := raw.(string)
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
			term, param, hasParam := strings.Cut(item, ";")
			a, b, e := savedMediaPair(strings.Trim(term, " \t"), true)
			if e != nil {
				return nil, e
			}
			q := int64(1000)
			if hasParam {
				k, v, ok := strings.Cut(strings.Trim(param, " \t"), "=")
				if !ok || k != "q" {
					return nil, al.Reject(al.Invalid)
				}
				q, e = savedAcceptQuality(v)
				if e != nil {
					return nil, e
				}
			}
			key := [2]string{a, b}
			if seen[key] {
				return nil, al.Reject(al.Conflict)
			}
			seen[key] = true
			out = append(out, savedAcceptRange{a, b, q})
		}
	}
	return out, nil
}
func decodeSavedAcceptRanges(ctx context.Context, in al.Inputs) (any, error) {
	ranges, e := parseSavedAccept(ctx, in["values"].([]any))
	if e != nil {
		return nil, e
	}
	out := []any{}
	for _, r := range ranges {
		out = append(out, al.Inputs{"type": r.major, "subtype": r.minor, "quality_milli": r.q})
	}
	return out, nil
}
func chooseSavedMediaOffer(ctx context.Context, in al.Inputs) (any, error) {
	ranges, e := parseSavedAccept(ctx, in["values"].([]any))
	if e != nil {
		return nil, e
	}
	offers := in["offers"].([]any)
	if len(offers) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(offers) > 64 {
		return nil, al.Reject(al.Limit)
	}
	bestIndex, bestQ, bestSpecificity := int64(-1), int64(0), -1
	seen := map[[2]string]bool{}
	for i, raw := range offers {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s, ok := raw.(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(s) > 255 {
			return nil, al.Reject(al.Limit)
		}
		a, b, e := savedMediaPair(s, false)
		if e != nil {
			return nil, e
		}
		k := [2]string{a, b}
		if seen[k] {
			return nil, al.Reject(al.Conflict)
		}
		seen[k] = true
		specificity, q := -1, int64(0)
		if len(ranges) == 0 {
			specificity, q = 0, 1000
		}
		for _, r := range ranges {
			n := -1
			switch {
			case r.major == "*":
				n = 0
			case r.major == a && r.minor == "*":
				n = 1
			case r.major == a && r.minor == b:
				n = 2
			}
			if n > specificity {
				specificity, q = n, r.q
			}
		}
		if q > 0 && (q > bestQ || (q == bestQ && specificity > bestSpecificity)) {
			bestIndex, bestQ, bestSpecificity = int64(i), q, specificity
		}
	}
	if bestIndex < 0 {
		return al.Inputs{"selected": false, "offer_index": nil, "quality_milli": nil, "specificity": nil}, nil
	}
	return al.Inputs{"selected": true, "offer_index": bestIndex, "quality_milli": bestQ, "specificity": int64(bestSpecificity)}, nil
}
func normalizeSavedRateCounters(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	limit, left, reset, ref := in["limit"].(int64), in["remaining"].(int64), in["reset"].(int64), in["reference_unix"].(int64)
	if limit < 0 || left < 0 || left > limit || reset < 0 || ref < 0 {
		return nil, al.Reject(al.Invalid)
	}
	at := reset
	switch in["reset_kind"] {
	case "unix_seconds":
	case "delay_seconds":
		if reset > math.MaxInt64-ref {
			return nil, al.Reject(al.Limit)
		}
		at = ref + reset
	default:
		return nil, al.Reject(al.Invalid)
	}
	wait := int64(0)
	if at > ref {
		wait = at - ref
	}
	return al.Inputs{"limit": limit, "remaining": left, "used": limit - left, "reset_unix": at, "seconds_until_reset": wait, "reset_reached": at <= ref}, nil
}

// Use the existing bounded tolerance profile without relying on another donor overlay.
func savedTransformDOM(ctx context.Context, src string, apply func(*html.Node, map[string]string) error) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(src) > 256<<10 {
		return al.Reject(al.Limit)
	}
	if !utf8.ValidString(src) || strings.ContainsAny(src, "\x00\uFFFD") {
		return al.Reject(al.Invalid)
	}
	root, e := boundedHTMLSelectDOM(ctx, src)
	if e != nil {
		return e
	}
	nodes := 0
	var walk func(*html.Node, int) error
	walk = func(n *html.Node, depth int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		nodes++
		if nodes > 8192 || depth > htmlSelectMaxDepth {
			return al.Reject(al.Limit)
		}
		if htmlSelectPruned(n) {
			return nil
		}
		if n.Type == html.ElementNode {
			if e := apply(n, selectAttrs(n)); e != nil {
				return e
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if e := walk(c, depth+1); e != nil {
				return e
			}
		}
		return nil
	}
	return walk(root, 0)
}
func extractSavedHTMLTimes(ctx context.Context, in al.Inputs) (any, error) {
	out := []any{}
	e := savedTransformDOM(ctx, in["html"].(string), func(n *html.Node, a map[string]string) error {
		if n.Data != "time" {
			return nil
		}
		if len(out) == 256 {
			return al.Reject(al.Limit)
		}
		x, ok := a["datetime"]
		if !ok {
			out = append(out, al.Inputs{"kind": "unspecified", "value": nil})
			return nil
		}
		if len(x) > 32 {
			return al.Reject(al.Limit)
		}
		kind, layout := "utc_second", "2006-01-02T15:04:05Z"
		if len(x) == 10 {
			kind, layout = "date", "2006-01-02"
		}
		t, e := time.Parse(layout, x)
		if e != nil || t.Format(layout) != x {
			return al.Reject(al.Invalid)
		}
		out = append(out, al.Inputs{"kind": kind, "value": x})
		return nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
func extractSavedSchemaTypes(ctx context.Context, in al.Inputs) (any, error) {
	out := []any{}
	e := savedTransformDOM(ctx, in["html"].(string), func(_ *html.Node, a map[string]string) error {
		if _, ok := a["itemscope"]; !ok {
			return nil
		}
		if len(out) == 256 {
			return al.Reject(al.Limit)
		}
		s := a["itemtype"]
		if len(s) > 2048 {
			return al.Reject(al.Limit)
		}
		ts := []any{}
		seen := map[string]bool{}
		for _, v := range strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune(" \t\r\n\f", r) }) {
			t, ok := strings.CutPrefix(v, "https://schema.org/")
			if !ok {
				t, ok = strings.CutPrefix(v, "http://schema.org/")
			}
			if !ok || len(t) == 0 || len(t) > 80 {
				return al.Reject(al.Invalid)
			}
			for i := 0; i < len(t); i++ {
				c := t[i]
				if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || i > 0 && c >= '0' && c <= '9') {
					return al.Reject(al.Invalid)
				}
			}
			if seen[t] {
				return al.Reject(al.Conflict)
			}
			seen[t] = true
			if len(ts) == 16 {
				return al.Reject(al.Limit)
			}
			ts = append(ts, t)
		}
		out = append(out, al.Inputs{"scope_ordinal": int64(len(out) + 1), "types": ts})
		return nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
func projectXMLChildText(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	p, e := xmlQueryName(in["parent"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	rules := in["columns"].([]any)
	if len(rules) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rules) > 32 {
		return nil, al.Reject(al.Limit)
	}
	fields := map[xml.Name]string{}
	seen := map[string]bool{}
	for _, v := range rules {
		m, ok := v.(al.Inputs)
		if !ok || len(m) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		output, ok := m["output"].(string)
		if !ok || output == "" || len(output) > 64 || !utf8.ValidString(output) || strings.ContainsAny(output, "\r\n\x00\uFFFD") {
			return nil, al.Reject(al.Invalid)
		}
		o, ok := m["name"].(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		k, e := xmlQueryName(o)
		if e != nil {
			return nil, e
		}
		if _, ok := fields[k]; ok || seen[output] {
			return nil, al.Reject(al.Conflict)
		}
		fields[k] = output
		seen[output] = true
	}
	root, e := parseBoundedXMLProfileContext(ctx, in["text"].(string), true, false)
	if e != nil {
		return nil, e
	}
	out := []any{}
	bytes := 2
	var walk func(*xn) error
	walk = func(n *xn) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if n.name == p {
			if len(out) == 256 {
				return al.Reject(al.Limit)
			}
			r := al.Inputs{}
			for _, o := range fields {
				r[o] = nil
			}
			for _, c := range n.kids {
				o, ok := fields[c.name]
				if !ok {
					continue
				}
				if len(c.kids) != 0 {
					return al.Reject(al.Invalid)
				}
				if r[o] != nil {
					return al.Reject(al.Conflict)
				}
				if c.text.Len() > 8192 {
					return al.Reject(al.Limit)
				}
				r[o] = c.text.String()
			}
			b, e := json.Marshal(r)
			if e != nil {
				return al.Reject(al.Invalid)
			}
			bytes += len(b) + 1
			if bytes > 256<<10 {
				return al.Reject(al.Limit)
			}
			out = append(out, r)
		}
		for _, c := range n.kids {
			if e := walk(c); e != nil {
				return e
			}
		}
		return nil
	}
	if e := walk(root); e != nil {
		return nil, e
	}
	return out, nil
}
