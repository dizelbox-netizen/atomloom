package webdata

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

// matchedParts advances the bounded selector automaton for one element.
func matchedParts(n *html.Node, parts []selectPart, parent, ancestors uint32) uint32 {
	if n.Type != html.ElementNode {
		return 0
	}
	attrs := selectAttrs(n)
	classes := map[string]bool{}
	for _, name := range strings.FieldsFunc(attrs["class"], func(r rune) bool { return r <= 127 && selectorSpace(byte(r)) }) {
		classes[name] = true
	}
	var matched uint32
	for i, part := range parts {
		if i > 0 {
			before := ancestors
			if part.child {
				before = parent
			}
			if before&(1<<uint(i-1)) == 0 {
				continue
			}
		}
		if part.match(n, attrs, classes) {
			matched |= 1 << uint(i)
		}
	}
	return matched
}

func htmlSelectGroups(ctx context.Context, source, groupSelector, descendantSelector string) (any, error) {
	if len(source) > 2<<20 {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(source) {
		return nil, al.Reject(al.Invalid)
	}
	groups, e := parseHTMLSelector(groupSelector)
	if e != nil {
		return nil, e
	}
	descendants, e := parseHTMLSelector(descendantSelector)
	if e != nil {
		return nil, e
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	doc, e := boundedHTMLSelectDOM(ctx, source)
	if e != nil {
		return nil, e
	}
	b := htmlSelectBudget{ctx: ctx, outputBytes: 2}
	out := make([]any, 0)
	totalMatches := 0
	visitable := func(n *html.Node, depth int) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		b.nodes++
		if b.nodes > htmlSelectMaxNodes || depth > htmlSelectMaxDepth {
			return false, al.Reject(al.Limit)
		}
		return !htmlSelectPruned(n), nil
	}
	var scan func(*html.Node, int, uint32, uint32, *[]any) error
	scan = func(n *html.Node, depth int, parent, ancestors uint32, items *[]any) error {
		yes, e := visitable(n, depth)
		if !yes {
			return e
		}
		matched := matchedParts(n, descendants, parent, ancestors)
		if matched&(1<<uint(len(descendants)-1)) != 0 {
			totalMatches++
			if totalMatches > htmlSelectMaxMatches {
				return al.Reject(al.Limit)
			}
			var text strings.Builder
			if e := b.text(n, &text, depth); e != nil {
				return e
			}
			attrs := al.Inputs{}
			for k, v := range selectAttrs(n) {
				attrs[k] = v
			}
			item := al.Inputs{"tag": n.Data, "attributes": attrs, "text": text.String()}
			raw, e := json.Marshal(item)
			if e != nil {
				return al.Reject(al.Invalid)
			}
			b.outputBytes += len(raw) + 1
			if b.outputBytes > htmlSelectMaxOutput {
				return al.Reject(al.Limit)
			}
			*items = append(*items, item)
		}
		for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
			if e := scan(ch, depth+1, matched, ancestors|matched, items); e != nil {
				return e
			}
		}
		return nil
	}
	var visit func(*html.Node, int, uint32, uint32) error
	visit = func(n *html.Node, depth int, parent, ancestors uint32) error {
		yes, e := visitable(n, depth)
		if !yes {
			return e
		}
		matched := matchedParts(n, groups, parent, ancestors)
		if matched&(1<<uint(len(groups)-1)) != 0 {
			if len(out) >= htmlSelectMaxMatches {
				return al.Reject(al.Limit)
			}
			items := make([]any, 0)
			// The descendant selector starts inside this group. Ancestors outside
			// it never qualify an inner match, and a group never matches itself.
			for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
				if e := scan(ch, depth+1, 0, 0, &items); e != nil {
					return e
				}
			}
			row := al.Inputs{"index": int64(len(out)), "items": items}
			b.outputBytes += 32 // Maximum JSON overhead for group index and delimiters.
			if b.outputBytes > htmlSelectMaxOutput {
				return al.Reject(al.Limit)
			}
			out = append(out, row)
		}
		for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
			if e := visit(ch, depth+1, matched, ancestors|matched); e != nil {
				return e
			}
		}
		return nil
	}
	if e := visit(doc, 0, 0, 0); e != nil {
		return nil, e
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}

func registerHTMLSelectGroups(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "html.select_groups", Version: "1.0.0", Inputs: al.Ports{"html": al.String, "group_selector": al.String, "descendant_selector": al.String}, Output: al.Records, Effect: al.Pure},
		Apply: func(ctx context.Context, i al.Inputs) (any, error) {
			return htmlSelectGroups(ctx, i["html"].(string), i["group_selector"].(string), i["descendant_selector"].(string))
		},
	})
}
