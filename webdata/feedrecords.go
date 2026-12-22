package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"net/url"
	"strings"
	"time"
)

const feedRecordMax = 1024

var feedRecordFields = []string{"published", "text", "title", "url"}

type feedRecordKey struct{ s, id string }

func registerRecordFeeds(r *al.Registry) error {
	for _, a := range []struct {
		name string
		p    al.Ports
		f    func(al.Inputs) (any, error)
	}{
		{"jsonfeed.decode", al.Ports{"text": al.String, "source": al.String}, jsonFeedDecode},
		{"feed.merge_identity", al.Ports{"first": al.Records, "second": al.Records}, feedRecordMerge},
		{"feed.changed_content", al.Ports{"before": al.Records, "after": al.Records}, feedRecordChanged},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.p, Output: al.Records, Effect: al.Pure}, Apply: func(_ context.Context, in al.Inputs) (any, error) { return a.f(in) }}); e != nil {
			return e
		}
	}
	return nil
}
func feedRecordString(o al.Inputs, k string, need bool, max int) (string, error) {
	v, p := o[k]
	if !p && !need {
		return "", nil
	}
	s, ok := v.(string)
	if !ok || need && strings.TrimSpace(s) == "" {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > max {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}

// jsonFeedDecode projects structured JSON Feed items, not a full feed schema validator.
func jsonFeedDecode(in al.Inputs) (any, error) {
	raw := in["text"].(string)
	if len(raw) > 1<<20 {
		return nil, al.Reject(al.Limit)
	}
	source, e := feedRecordString(in, "source", true, 512)
	if e != nil {
		return nil, e
	}
	v, e := al.Decode([]byte(raw))
	if e != nil {
		return nil, e
	}
	doc, ok := v.(al.Inputs)
	if !ok || doc["version"] != "https://jsonfeed.org/version/1.1" {
		return nil, al.Reject(al.Invalid)
	}
	items, ok := doc["items"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(items) > feedRecordMax {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	seen := map[string]bool{}
	budget := 0
	for _, raw := range items {
		item, ok := raw.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		o := al.Inputs{"source": source}
		for _, f := range []struct {
			out, in string
			max     int
		}{{"id", "id", 1024}, {"title", "title", 4096}, {"text", "content_text", 65536}, {"url", "url", 4096}, {"published", "date_published", 64}} {
			s, e := feedRecordString(item, f.in, f.in == "id", f.max)
			if e != nil {
				return nil, e
			}
			o[f.out] = s
		}
		id := o["id"].(string)
		if seen[id] {
			return nil, al.Reject(al.Conflict)
		}
		seen[id] = true
		if s := o["url"].(string); s != "" {
			u, e := url.Parse(s)
			if e != nil || u.Hostname() == "" || u.User != nil || !(strings.EqualFold(u.Scheme, "http") || strings.EqualFold(u.Scheme, "https")) {
				return nil, al.Reject(al.Invalid)
			}
		}
		if s := o["published"].(string); s != "" {
			t, e := time.Parse(time.RFC3339Nano, s)
			if e != nil || t.UTC().Year() < 1 || t.UTC().Year() > 9999 {
				return nil, al.Reject(al.Invalid)
			}
			o["published"] = t.UTC().Format(time.RFC3339Nano)
		}
		_, _, n, e := feedRecordParse(o)
		if e != nil {
			return nil, e
		}
		budget += n
		if budget > 768<<10 {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, o)
	}
	return out, nil
}
func feedRecordParse(raw any) (feedRecordKey, al.Inputs, int, error) {
	o, ok := raw.(al.Inputs)
	if !ok || len(o) != 6 {
		return feedRecordKey{}, nil, 0, al.Reject(al.Invalid)
	}
	n := 80
	for k, m := range map[string]int{"source": 512, "id": 1024, "published": 64, "text": 65536, "title": 4096, "url": 4096} {
		if _, exists := o[k]; !exists {
			return feedRecordKey{}, nil, 0, al.Reject(al.Invalid)
		}
		s, e := feedRecordString(o, k, k == "id" || k == "source", m)
		if e != nil {
			return feedRecordKey{}, nil, 0, e
		}
		n += len(s)
	}
	return feedRecordKey{o["source"].(string), o["id"].(string)}, o, n, nil
}
func feedRecordMerge(i al.Inputs) (any, error)   { return feedRecordCombine(i, false) }
func feedRecordChanged(i al.Inputs) (any, error) { return feedRecordCombine(i, true) }
func feedRecordCombine(in al.Inputs, changed bool) (any, error) {
	keys := []string{"first", "second"}
	if changed {
		keys = []string{"before", "after"}
	}
	out := []any{}
	prior := map[feedRecordKey]al.Inputs{}
	total := 0
	for pos, key := range keys {
		list := in[key].([]any)
		if len(list) > feedRecordMax {
			return nil, al.Reject(al.Limit)
		}
		seen := map[feedRecordKey]bool{}
		budget := 0
		for _, raw := range list {
			k, o, n, e := feedRecordParse(raw)
			if e != nil {
				return nil, e
			}
			budget += n
			if budget > 768<<10 {
				return nil, al.Reject(al.Limit)
			}
			old, exists := prior[k]
			fields := []any{}
			if exists {
				for _, f := range feedRecordFields {
					if old[f] != o[f] {
						fields = append(fields, f)
					}
				}
			}
			if changed {
				if seen[k] {
					return nil, al.Reject(al.Conflict)
				}
				seen[k] = true
				if pos == 0 {
					prior[k] = o
				} else if exists && len(fields) > 0 {
					_, _, oldSize, _ := feedRecordParse(old)
					total += n + oldSize + len(k.s) + len(k.id) + 96
					if total > 768<<10 {
						return nil, al.Reject(al.Limit)
					}
					out = append(out, al.Inputs{"source": k.s, "id": k.id, "before": old, "after": o, "fields": fields})
				}
				continue
			}
			if exists {
				if len(fields) > 0 {
					return nil, al.Reject(al.Conflict)
				}
				continue
			}
			total += n
			if total > 768<<10 || len(out) >= feedRecordMax {
				return nil, al.Reject(al.Limit)
			}
			prior[k] = o
			out = append(out, o)
		}
	}
	return out, nil
}
