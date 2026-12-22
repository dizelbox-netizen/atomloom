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

const (
	htmlCardMaxCards  = 128
	htmlCardMaxFields = 16
	htmlCardMaxValue  = 8192
)

type htmlCardField struct {
	name, attribute string
	required        bool
	parts           []selectPart
}

func registerHTMLCards(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "html.card_fields", Version: "1.0.0", Inputs: al.Ports{"html": al.String, "card_selector": al.String, "fields": al.Records}, Output: al.Records, Effect: al.Pure},
		Apply:      htmlCardFields,
	})
}

func htmlCardIdent(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if !asciiSelectorStart(c) && (i == 0 || c < '0' || c > '9') {
			return false
		}
	}
	return true
}

func parseHTMLCardFields(raw []any) ([]htmlCardField, error) {
	if len(raw) > htmlCardMaxFields {
		return nil, al.Reject(al.Limit)
	}
	if len(raw) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	fields := make([]htmlCardField, 0, len(raw))
	names := map[string]bool{}
	for _, v := range raw {
		row := v.(al.Inputs)
		name, nOK := row["name"].(string)
		selector, sOK := row["selector"].(string)
		required, rOK := row["required"].(bool)
		rawAttr, haveAttr := row["attribute"]
		if !nOK || !sOK || !rOK || !htmlCardIdent(name) || names[name] {
			return nil, al.Reject(al.Invalid)
		}
		attribute := ""
		n := 3
		if haveAttr {
			n++
			val, ok := rawAttr.(string)
			if !ok || !htmlCardIdent(val) {
				return nil, al.Reject(al.Invalid)
			}
			attribute = strings.ToLower(val)
			if attribute != "href" && attribute != "src" && (!strings.HasPrefix(attribute, "data-") || len(attribute) == 5) {
				return nil, al.Reject(al.Invalid)
			}
		}
		if len(row) != n {
			return nil, al.Reject(al.Invalid)
		}
		parts, err := parseHTMLSelector(selector)
		if err != nil {
			return nil, err
		}
		names[name] = true
		fields = append(fields, htmlCardField{name, attribute, required, parts})
	}
	return fields, nil
}

func htmlCardClasses(value string) map[string]bool {
	classes := map[string]bool{}
	for _, s := range strings.FieldsFunc(value, func(r rune) bool { return r < 128 && selectorSpace(byte(r)) }) {
		classes[s] = true
	}
	return classes
}

func htmlCardAdvance(n *html.Node, attrs map[string]string, classes map[string]bool, parts []selectPart, parent, ancestors uint32) uint32 {
	if n.Type != html.ElementNode {
		return 0
	}
	var matched uint32
	for i, p := range parts {
		if i > 0 {
			prior := ancestors
			if p.child {
				prior = parent
			}
			if prior&(1<<uint(i-1)) == 0 {
				continue
			}
		}
		if p.match(n, attrs, classes) {
			matched |= 1 << uint(i)
		}
	}
	return matched
}

func htmlCardFields(ctx context.Context, in al.Inputs) (any, error) {
	source := in["html"].(string)
	if len(source) > htmlSelectMaxSource {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(source) {
		return nil, al.Reject(al.Invalid)
	}
	fields, err := parseHTMLCardFields(in["fields"].([]any))
	if err != nil {
		return nil, err
	}
	cardParts, err := parseHTMLSelector(in["card_selector"].(string))
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	doc, err := boundedHTMLSelectDOM(ctx, source)
	if err != nil {
		return nil, err
	}
	budget := htmlSelectBudget{ctx: ctx, outputBytes: 2}
	cards := make([]*html.Node, 0)
	var collect func(*html.Node, int, uint32, uint32, bool) error
	collect = func(n *html.Node, depth int, parent, ancestors uint32, inCard bool) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		budget.nodes++
		if budget.nodes > htmlSelectMaxNodes || depth > htmlSelectMaxDepth {
			return al.Reject(al.Limit)
		}
		if htmlSelectPruned(n) {
			return nil
		}
		attrs := selectAttrs(n)
		next := htmlCardAdvance(n, attrs, htmlCardClasses(attrs["class"]), cardParts, parent, ancestors)
		if next&(1<<uint(len(cardParts)-1)) != 0 {
			if inCard {
				return al.Reject(al.Conflict)
			}
			if len(cards) == htmlCardMaxCards {
				return al.Reject(al.Limit)
			}
			cards = append(cards, n)
			inCard = true
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			if err := collect(child, depth+1, next, ancestors|next, inCard); err != nil {
				return err
			}
		}
		return nil
	}
	if err := collect(doc, 0, 0, 0, false); err != nil {
		return nil, err
	}
	out := make([]any, 0, len(cards))
	for _, card := range cards {
		matches := [htmlCardMaxFields]*html.Node{}
		var selectInside func(*html.Node, [htmlCardMaxFields]uint32, [htmlCardMaxFields]uint32) error
		selectInside = func(n *html.Node, parent, ancestors [htmlCardMaxFields]uint32) error {
			if ctx.Err() != nil {
				return al.Reject(al.Canceled)
			}
			if htmlSelectPruned(n) {
				return nil
			}
			attrs := selectAttrs(n)
			classes := htmlCardClasses(attrs["class"])
			var next [htmlCardMaxFields]uint32
			for i, f := range fields {
				next[i] = htmlCardAdvance(n, attrs, classes, f.parts, parent[i], ancestors[i])
				if next[i]&(1<<uint(len(f.parts)-1)) != 0 {
					if matches[i] != nil {
						return al.Reject(al.Conflict)
					}
					matches[i] = n
				}
				ancestors[i] |= next[i]
			}
			for child := n.FirstChild; child != nil; child = child.NextSibling {
				if err := selectInside(child, next, ancestors); err != nil {
					return err
				}
			}
			return nil
		}
		if err := selectInside(card, [htmlCardMaxFields]uint32{}, [htmlCardMaxFields]uint32{}); err != nil {
			return nil, err
		}
		row := al.Inputs{}
		for i, f := range fields {
			n := matches[i]
			if n == nil {
				if f.required {
					return nil, al.Reject(al.Invalid)
				}
				continue
			}
			var val string
			if f.attribute != "" {
				var ok bool
				val, ok = selectAttrs(n)[f.attribute]
				if !ok {
					if f.required {
						return nil, al.Reject(al.Invalid)
					}
					continue
				}
			} else {
				var b strings.Builder
				if err := budget.text(n, &b, 0); err != nil {
					return nil, err
				}
				val = b.String()
			}
			if len(val) > htmlCardMaxValue {
				return nil, al.Reject(al.Limit)
			}
			if f.required && strings.TrimSpace(val) == "" {
				return nil, al.Reject(al.Invalid)
			}
			row[f.name] = val
		}
		raw, err := json.Marshal(row)
		if err != nil {
			return nil, al.Reject(al.Invalid)
		}
		budget.outputBytes += len(raw)
		if len(out) > 0 {
			budget.outputBytes++
		}
		if budget.outputBytes > htmlSelectMaxOutput {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, row)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}
