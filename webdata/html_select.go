package webdata

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

const (
	htmlSelectMaxSource     = 1 << 20
	htmlSelectMaxSelector   = 512
	htmlSelectMaxParts      = 16
	htmlSelectMaxTokens     = 16000
	htmlSelectMaxDepth      = 128
	htmlSelectMaxNodes      = 16000
	htmlSelectMaxMatches    = 256
	htmlSelectMaxTextVisits = 32000
	htmlSelectMaxTextBytes  = 2 << 20
	htmlSelectMaxOutput     = 512 << 10
)

type selectTest struct {
	kind        byte
	name, value string
	exact       bool
}

type selectPart struct {
	tag   string
	child bool // Relation to the previous compound.
	tests []selectTest
}

type selectorParser struct {
	s string
	i int
}

func (p *selectorParser) peek() byte {
	if p.i == len(p.s) {
		return 0
	}
	return p.s[p.i]
}

func selectorSpace(c byte) bool {
	switch c {
	case ' ', '\t', '\n', '\r', '\f':
		return true
	}
	return false
}

func (p *selectorParser) spaces() bool {
	start := p.i
	for selectorSpace(p.peek()) {
		p.i++
	}
	return p.i != start
}

func asciiSelectorStart(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b == '_' || b == '-'
}

func (p *selectorParser) ident() string {
	start := p.i
	if !asciiSelectorStart(p.peek()) {
		return ""
	}
	p.i++
	for b := p.peek(); asciiSelectorStart(b) || b >= '0' && b <= '9'; b = p.peek() {
		p.i++
	}
	return p.s[start:p.i]
}

func (p *selectorParser) attr() (selectTest, bool) {
	p.i++
	p.spaces()
	key := p.ident()
	if key == "" {
		return selectTest{}, false
	}
	result := selectTest{kind: '[', name: strings.ToLower(key)}
	p.spaces()
	if p.peek() == '=' {
		p.i++
		p.spaces()
		quote := p.peek()
		if quote != '"' && quote != '\'' {
			return selectTest{}, false
		}
		p.i++
		start := p.i
		for p.i < len(p.s) && p.peek() != quote {
			if b := p.peek(); b < 32 || b == 127 || b == '\\' {
				return selectTest{}, false
			}
			p.i++
		}
		if p.peek() != quote {
			return selectTest{}, false
		}
		result.value, result.exact = p.s[start:p.i], true
		p.i++
		p.spaces()
	}
	if p.peek() != ']' {
		return selectTest{}, false
	}
	p.i++
	return result, true
}

func parseHTMLSelector(source string) ([]selectPart, error) {
	if len(source) > htmlSelectMaxSelector {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(source) || strings.IndexByte(source, 0) >= 0 {
		return nil, al.Reject(al.Invalid)
	}
	p := selectorParser{s: source}
	p.spaces()
	if p.i == len(p.s) {
		return nil, al.Reject(al.Invalid)
	}
	var out []selectPart
	child := false
	for {
		if len(out) == htmlSelectMaxParts {
			return nil, al.Reject(al.Limit)
		}
		part := selectPart{tag: strings.ToLower(p.ident()), child: child}
		for {
			kind := p.peek()
			if kind == '[' {
				test, ok := p.attr()
				if !ok {
					return nil, al.Reject(al.Invalid)
				}
				part.tests = append(part.tests, test)
			} else if kind == '#' || kind == '.' {
				p.i++
				name := p.ident()
				if name == "" {
					return nil, al.Reject(al.Invalid)
				}
				part.tests = append(part.tests, selectTest{kind: kind, name: name})
			} else {
				break
			}
		}
		if part.tag == "" && len(part.tests) == 0 {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, part)
		space := p.spaces()
		if p.i == len(p.s) {
			return out, nil
		}
		child = p.peek() == '>'
		if child {
			p.i++
			p.spaces()
		} else if !space {
			return nil, al.Reject(al.Invalid)
		}
	}
}

func selectAttrs(n *html.Node) map[string]string {
	if len(n.Attr) == 0 {
		return nil
	}
	attrs := make(map[string]string, len(n.Attr))
	for _, a := range n.Attr {
		if a.Namespace != "" {
			continue
		}
		if _, ok := attrs[a.Key]; !ok {
			attrs[a.Key] = a.Val
		}
	}
	return attrs
}

func (p selectPart) match(n *html.Node, attrs map[string]string, classes map[string]bool) bool {
	if p.tag != "" && n.Data != p.tag {
		return false
	}
	for _, t := range p.tests {
		switch t.kind {
		case '#':
			if attrs["id"] != t.name {
				return false
			}
		case '.':
			if !classes[t.name] {
				return false
			}
		case '[':
			value, ok := attrs[t.name]
			if !ok || (t.exact && value != t.value) {
				return false
			}
		}
	}
	return true
}

func htmlSelectPruned(n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}
	return n.Namespace != "" || n.Data == "script" || n.Data == "style" || n.Data == "template"
}

// The reader makes parsing cooperative and yields at least every 4 KiB.
type htmlSelectReader struct {
	ctx context.Context
	r   *strings.Reader
}

func (r htmlSelectReader) Read(p []byte) (int, error) {
	if r.ctx.Err() != nil {
		return 0, r.ctx.Err()
	}
	return r.r.Read(p[:min(len(p), 4096)])
}

func boundedHTMLSelectDOM(ctx context.Context, source string) (*html.Node, error) {
	// Bound tokenizer complexity before asking the tolerant HTML parser to
	// construct a tree. The DOM is also bounded independently below.
	z := html.NewTokenizer(htmlSelectReader{ctx, strings.NewReader(source)})
	for count := 0; ; count++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		kind := z.Next()
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if kind == html.ErrorToken {
			if z.Err() != io.EOF {
				return nil, al.Reject(al.Invalid)
			}
			break
		}
		if count >= htmlSelectMaxTokens {
			return nil, al.Reject(al.Limit)
		}
		if kind == html.StartTagToken || kind == html.SelfClosingTagToken {
			_, more := z.TagName()
			for attrs := 0; more; attrs++ {
				if attrs >= 128 {
					return nil, al.Reject(al.Limit)
				}
				_, _, more = z.TagAttr()
			}
		}
	}
	doc, err := html.Parse(htmlSelectReader{ctx, strings.NewReader(source)})
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if err != nil {
		return nil, al.Reject(al.Invalid)
	}
	return doc, nil
}

type htmlSelectBudget struct {
	nodes, textVisits, textBytes, outputBytes int
	ctx                                       context.Context
}

func (b *htmlSelectBudget) text(n *html.Node, dst *strings.Builder, depth int) error {
	if b.ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	b.textVisits++
	if b.textVisits > htmlSelectMaxTextVisits || depth > htmlSelectMaxDepth {
		return al.Reject(al.Limit)
	}
	if htmlSelectPruned(n) {
		return nil
	}
	if n.Type == html.TextNode {
		b.textBytes += len(n.Data)
		if b.textBytes > htmlSelectMaxTextBytes {
			return al.Reject(al.Limit)
		}
		for _, word := range strings.FieldsFunc(n.Data, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
			if dst.Len()+len(word)+1 > htmlSelectMaxOutput {
				return al.Reject(al.Limit)
			}
			if dst.Len() > 0 {
				dst.WriteByte(' ')
			}
			dst.WriteString(word)
		}
	}
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		if err := b.text(ch, dst, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func htmlSelectElements(ctx context.Context, source, selector string) (any, error) {
	return htmlSelectRecords(ctx, source, selector, nil)
}

// A nil projection preserves the original all-attributes-and-text result.
func htmlSelectRecords(ctx context.Context, source, selector string, projection []string) (any, error) {
	if len(source) > htmlSelectMaxSource {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(source) {
		return nil, al.Reject(al.Invalid)
	}
	parts, err := parseHTMLSelector(selector)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	doc, err := boundedHTMLSelectDOM(ctx, source)
	if err != nil {
		return nil, err
	}
	out := make([]any, 0)
	b := htmlSelectBudget{ctx: ctx, outputBytes: 2}
	var visit func(*html.Node, int, uint32, uint32) error
	visit = func(n *html.Node, depth int, parent, ancestors uint32) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		b.nodes++
		if b.nodes > htmlSelectMaxNodes || depth > htmlSelectMaxDepth {
			return al.Reject(al.Limit)
		}
		if htmlSelectPruned(n) {
			return nil
		}
		var matched uint32
		if n.Type == html.ElementNode {
			attrs := selectAttrs(n)
			classes := map[string]bool{}
			for i := 0; i < len(attrs["class"]); {
				s := attrs["class"]
				if selectorSpace(s[i]) {
					i++
					continue
				}
				start := i
				for i < len(s) && !selectorSpace(s[i]) {
					i++
				}
				classes[s[start:i]] = true
			}
			for i, part := range parts {
				if i > 0 {
					preceding := ancestors
					if part.child {
						preceding = parent
					}
					if preceding&(1<<uint(i-1)) == 0 {
						continue
					}
				}
				if part.match(n, attrs, classes) {
					matched |= 1 << uint(i)
				}
			}
			if matched&(1<<uint(len(parts)-1)) != 0 {
				if len(out) >= htmlSelectMaxMatches {
					return al.Reject(al.Limit)
				}
				values := al.Inputs{}
				record := al.Inputs{"tag": n.Data, "attributes": values}
				if projection == nil {
					var text strings.Builder
					if err := b.text(n, &text, depth); err != nil {
						return err
					}
					for k, v := range attrs {
						values[k] = v
					}
					record["text"] = text.String()
				} else {
					for _, name := range projection {
						if value, present := attrs[name]; present {
							if len(value) > htmlAttributeProjectionValueBytes {
								return al.Reject(al.Limit)
							}
							values[name] = value
						} else {
							values[name] = nil
						}
					}
				}
				raw, err := json.Marshal(record)
				if err != nil {
					return al.Reject(al.Invalid)
				}
				b.outputBytes += len(raw)
				if len(out) > 0 {
					b.outputBytes++
				}
				if b.outputBytes > htmlSelectMaxOutput {
					return al.Reject(al.Limit)
				}
				out = append(out, record)
			}
		}
		for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
			if err := visit(ch, depth+1, matched, ancestors|matched); err != nil {
				return err
			}
		}
		return nil
	}
	if err = visit(doc, 0, 0, 0); err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}

func registerHTMLSelect(r *al.Registry) error {
	if err := r.Register(al.Func{
		Descriptor: al.Spec{Name: "html.select_elements", Version: "1.0.0", Inputs: al.Ports{"html": al.String, "selector": al.String}, Output: al.Records, Effect: al.Pure},
		Apply: func(ctx context.Context, i al.Inputs) (any, error) {
			return htmlSelectElements(ctx, i["html"].(string), i["selector"].(string))
		},
	}); err != nil {
		return err
	}
	return registerHTMLAttributeProjection(r)
}
