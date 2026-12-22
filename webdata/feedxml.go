package webdata

import (
	"context"
	"encoding/json"
	"encoding/xml"
	al "github.com/dizelbox-netizen/atomloom"
	"io"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

const atomNS = "http://www.w3.org/2005/Atom"

type xn struct {
	name xml.Name
	a    []xml.Attr
	text strings.Builder
	kids []*xn
}

func xmlBad() error   { return al.Reject(al.Invalid) }
func xmlLimit() error { return al.Reject(al.Limit) }
func parseFeedXML(src string) (*xn, error) {
	return parseBoundedXML(src, false)
}

func parseBoundedXML(src string, strictDocument bool) (*xn, error) {
	return parseBoundedXMLProfile(src, strictDocument, false)
}

func parseBoundedXMLProfile(src string, strictDocument, forbidNamespaces bool) (*xn, error) {
	return parseBoundedXMLProfileContext(context.Background(), src, strictDocument, forbidNamespaces)
}

func parseBoundedXMLProfileContext(ctx context.Context, src string, strictDocument, forbidNamespaces bool) (*xn, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(src) > 1<<20 {
		return nil, xmlLimit()
	}
	if !utf8.ValidString(src) {
		return nil, xmlBad()
	}
	src = strings.TrimPrefix(src, "\ufeff")
	d := xml.NewDecoder(strings.NewReader(src))
	var root *xn
	var stack []*xn
	var scopes []map[string]string
	var rawNames []xml.Name
	for i := 0; ; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		start := d.InputOffset()
		t, e := d.RawToken()
		if e == io.EOF {
			break
		}
		if e != nil {
			return nil, xmlBad()
		}
		if i >= 25000 {
			return nil, xmlLimit()
		}
		switch t := t.(type) {
		case xml.StartElement:
			if len(stack) >= 32 || len(t.Attr) > 64 || len(t.Name.Local) > 8192 || len(t.Name.Space) > 8192 {
				return nil, xmlLimit()
			}
			scope := map[string]string{"xml": xmlPrefixURI}
			if len(scopes) > 0 {
				for k, v := range scopes[len(scopes)-1] {
					scope[k] = v
				}
			}
			declarations := map[string]bool{}
			for _, a := range t.Attr {
				prefix, decl := declaration(a.Name)
				if !decl {
					continue
				}
				if forbidNamespaces || strings.Contains(prefix, ":") || declarations[prefix] || prefix == "xmlns" || a.Value == xmlnsPrefixURI || (prefix == "xml") != (a.Value == xmlPrefixURI) || (prefix != "" && a.Value == "") {
					return nil, xmlBad()
				}
				declarations[prefix] = true
				scope[prefix] = a.Value
			}
			expanded, ok := resolveXMLName(t.Name, scope, true)
			if !ok {
				return nil, xmlBad()
			}
			attrs := make([]xml.Attr, 0, len(t.Attr))
			seen := map[xml.Name]bool{}
			for _, a := range t.Attr {
				if len(a.Value) > 8192 || len(a.Name.Local) > 8192 {
					return nil, xmlLimit()
				}
				if _, decl := declaration(a.Name); decl {
					continue
				}
				name, ok := resolveXMLName(a.Name, scope, false)
				if !ok {
					return nil, xmlBad()
				}
				a.Name = name
				attrs = append(attrs, a)
				if seen[a.Name] {
					return nil, xmlBad()
				}
				seen[a.Name] = true
				if len(a.Value) > 8192 || len(a.Name.Local) > 8192 || len(a.Name.Space) > 8192 {
					return nil, xmlLimit()
				}
			}
			n := &xn{name: expanded, a: attrs}
			scopes = append(scopes, scope)
			rawNames = append(rawNames, t.Name)
			if len(stack) == 0 {
				if root != nil {
					return nil, xmlBad()
				}
				root = n
			} else {
				p := stack[len(stack)-1]
				p.kids = append(p.kids, n)
			}
			stack = append(stack, n)
		case xml.EndElement:
			if len(stack) == 0 || rawNames[len(rawNames)-1] != t.Name {
				return nil, xmlBad()
			}
			stack = stack[:len(stack)-1]
			rawNames = rawNames[:len(rawNames)-1]
			scopes = scopes[:len(scopes)-1]
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].text.Write(t)
			} else if strings.Trim(src[start:d.InputOffset()], " \r\n\t") != "" {
				return nil, xmlBad()
			}
		case xml.Directive:
			return nil, xmlBad()
		case xml.Comment:
			if strictDocument {
				return nil, xmlBad()
			}
		case xml.ProcInst:
			if strictDocument || i != 0 || t.Target != "xml" {
				return nil, xmlBad()
			}
		}
	}
	if root == nil || len(stack) != 0 {
		return nil, xmlBad()
	}
	return root, nil
}

const xmlPrefixURI = "http://www.w3.org/XML/1998/namespace"
const xmlnsPrefixURI = "http://www.w3.org/2000/xmlns/"

func declaration(n xml.Name) (string, bool) {
	if n.Space == "xmlns" {
		return n.Local, true
	}
	if n.Space == "" && n.Local == "xmlns" {
		return "", true
	}
	return "", false
}
func resolveXMLName(n xml.Name, scope map[string]string, element bool) (xml.Name, bool) {
	if strings.Contains(n.Local, ":") || n.Local == "" || strings.Contains(n.Space, ":") {
		return xml.Name{}, false
	}
	if n.Space != "" {
		uri, ok := scope[n.Space]
		if !ok || uri == "" {
			return xml.Name{}, false
		}
		n.Space = uri
	} else if element {
		n.Space = scope[""]
	}
	return n, true
}
func (n *xn) is(ns, k string) bool { return n.name == (xml.Name{Space: ns, Local: k}) }
func (n *xn) attr(k string) string {
	for _, a := range n.a {
		if a.Name == (xml.Name{Local: k}) {
			return a.Value
		}
	}
	return ""
}
func (n *xn) one(ns, k string) (*xn, error) {
	var found *xn
	for _, c := range n.kids {
		if c.is(ns, k) {
			if found != nil {
				return nil, xmlBad()
			}
			found = c
		}
	}
	return found, nil
}
func (n *xn) leaf() (string, error) {
	if len(n.kids) != 0 {
		return "", xmlBad()
	}
	if n.text.Len() > 8192 {
		return "", xmlLimit()
	}
	return strings.TrimSpace(n.text.String()), nil
}
func (n *xn) field(ns, k string, atomText bool) (string, error) {
	c, e := n.one(ns, k)
	if c == nil || e != nil {
		return "", e
	}
	if atomText && (c.attr("src") != "" || (c.attr("type") != "" && c.attr("type") != "text")) {
		return "", nil
	}
	return c.leaf()
}
func feedHTTP(s string) bool {
	u, e := url.Parse(s)
	return e == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "" && u.User == nil
}
func xmlAppend(out *[]any, size *int, v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return xmlBad()
	}
	*size += len(b)
	if len(*out) > 0 {
		*size++
	}
	if *size > 1<<20 {
		return xmlLimit()
	}
	*out = append(*out, v)
	return nil
}
func xmlFeedDate(s string, rss bool) (string, error) {
	if s == "" {
		return "", nil
	}
	layouts := []string{time.RFC3339Nano}
	if rss {
		layouts = []string{time.RFC1123Z, "Mon, 2 Jan 2006 15:04:05 -0700", "2 Jan 2006 15:04:05 -0700", "Mon, 2 Jan 2006 15:04:05 GMT", "2 Jan 2006 15:04:05 GMT"}
	}
	for _, layout := range layouts {
		if t, e := time.Parse(layout, s); e == nil {
			return t.UTC().Format(time.RFC3339Nano), nil
		}
	}
	return "", xmlBad()
}
func feedDecodeXML(n *xn, source string, rss bool) (any, error) {
	if len(source) > 512 {
		return nil, xmlLimit()
	}
	if strings.TrimSpace(source) == "" {
		return nil, xmlBad()
	}
	ns, entry, idKey, pubKey := atomNS, "entry", "id", "published"
	if rss {
		if !n.is("", "rss") || n.attr("version") != "2.0" {
			return nil, xmlBad()
		}
		var e error
		n, e = n.one("", "channel")
		if e != nil || n == nil {
			return nil, xmlBad()
		}
		ns, entry, idKey, pubKey = "", "item", "guid", "pubDate"
	} else if !n.is(atomNS, "feed") {
		return nil, xmlBad()
	}
	out := []any{}
	seenIDs := map[string]bool{}
	size := 2
	for _, c := range n.kids {
		if !c.is(ns, entry) {
			continue
		}
		if len(out) >= 1000 {
			return nil, xmlLimit()
		}
		idNode, e := c.one(ns, idKey)
		if e != nil {
			return nil, e
		}
		if idNode == nil || len(idNode.kids) != 0 {
			return nil, xmlBad()
		}
		id := idNode.text.String()
		if strings.TrimSpace(id) == "" {
			return nil, xmlBad()
		}
		if len(id) > 1024 {
			return nil, xmlLimit()
		}
		if seenIDs[id] {
			return nil, al.Reject(al.Conflict)
		}
		seenIDs[id] = true
		title, e := c.field(ns, "title", !rss)
		if e != nil {
			return nil, e
		}
		pub, e := c.field(ns, pubKey, false)
		if e != nil {
			return nil, e
		}
		pub, e = xmlFeedDate(pub, rss)
		if e != nil {
			return nil, e
		}
		href, body := "", ""
		if rss {
			href, e = c.field(ns, "link", false)
			if e != nil {
				return nil, e
			}
			if _, e = c.one(ns, "description"); e != nil {
				return nil, e
			}
		} else {
			for _, l := range c.kids {
				if !l.is(ns, "link") || (l.attr("rel") != "" && l.attr("rel") != "alternate") {
					continue
				}
				if href != "" || l.attr("href") == "" {
					return nil, xmlBad()
				}
				href = l.attr("href")
			}
			body, e = c.field(ns, "summary", true)
			if e != nil {
				return nil, e
			}
			content, e := c.field(ns, "content", true)
			if e != nil {
				return nil, e
			}
			if body == "" {
				body = content
			}
		}
		if len(title) > 4096 || len(href) > 4096 || len(pub) > 64 {
			return nil, xmlLimit()
		}
		if href != "" && !feedHTTP(href) {
			return nil, xmlBad()
		}
		if e := xmlAppend(&out, &size, al.Inputs{"source": source, "id": id, "title": title, "url": href, "published": pub, "text": body}); e != nil {
			return nil, e
		}
	}
	return out, nil
}
func xmlOPML(n *xn) (any, error) {
	if !n.is("", "opml") || (n.attr("version") != "1.0" && n.attr("version") != "2.0") {
		return nil, xmlBad()
	}
	b, e := n.one("", "body")
	if b == nil || e != nil {
		return nil, xmlBad()
	}
	out := []any{}
	size := 2
	var visit func(*xn, []any) error
	visit = func(p *xn, folders []any) error {
		for _, o := range p.kids {
			if !o.is("", "outline") {
				continue
			}
			title := o.attr("title")
			if title == "" {
				title = o.attr("text")
			}
			if h := o.attr("xmlUrl"); h != "" {
				if !feedHTTP(h) || len(o.kids) != 0 {
					return xmlBad()
				}
				if len(out) >= 1000 {
					return xmlLimit()
				}
				if len(h) > 4096 || len(title) > 4096 {
					return xmlLimit()
				}
				if e := xmlAppend(&out, &size, al.Inputs{"folder": append([]any{}, folders...), "title": title, "url": h}); e != nil {
					return e
				}
				continue
			}
			next := folders
			if title != "" {
				next = append(append([]any{}, folders...), title)
			}
			if e := visit(o, next); e != nil {
				return e
			}
		}
		return nil
	}
	if e := visit(b, nil); e != nil {
		return nil, e
	}
	return out, nil
}
func xmlQueryName(m al.Inputs) (xml.Name, error) {
	ns, a := m["namespace"].(string)
	local, b := m["local"].(string)
	if len(m) != 2 || !a || !b || local == "" || strings.ContainsAny(local, " :\t\r\n/[]*@") {
		return xml.Name{}, xmlBad()
	}
	if len(ns) > 8192 || len(local) > 8192 {
		return xml.Name{}, xmlLimit()
	}
	return xml.Name{Space: ns, Local: local}, nil
}
func xmlSelect(n *xn, path []any, read func(*xn) (any, error)) (any, error) {
	if len(path) == 0 {
		return nil, xmlBad()
	}
	if len(path) > 32 {
		return nil, xmlLimit()
	}
	names := make([]xml.Name, 0, len(path))
	for _, entry := range path {
		name, e := xmlQueryName(entry.(al.Inputs))
		if e != nil {
			return nil, e
		}
		names = append(names, name)
	}
	out := []any{}
	size := 2
	var visit func(*xn, int) error
	visit = func(p *xn, i int) error {
		if p.name != names[i] {
			return nil
		}
		if i == len(names)-1 {
			if len(out) >= 1000 {
				return xmlLimit()
			}
			v, e := read(p)
			if e != nil {
				return e
			}
			return xmlAppend(&out, &size, v)
		}
		for _, c := range p.kids {
			if e := visit(c, i+1); e != nil {
				return e
			}
		}
		return nil
	}
	if e := visit(n, 0); e != nil {
		return nil, e
	}
	return out, nil
}
func xmlAttributeRows(n *xn, inputs al.Inputs) (any, error) {
	raw := inputs["columns"].([]any)
	if len(raw) == 0 {
		return nil, xmlBad()
	}
	if len(raw) > 32 {
		return nil, xmlLimit()
	}
	type column struct {
		field string
		attr  xml.Name
	}
	columns := make([]column, 0, len(raw))
	seen := map[string]bool{}
	for _, item := range raw {
		m := item.(al.Inputs)
		field, ok := m["field"].(string)
		if len(m) != 3 || !ok || strings.TrimSpace(field) == "" || seen[field] {
			return nil, xmlBad()
		}
		if len(field) > 128 {
			return nil, xmlLimit()
		}
		name, e := xmlQueryName(al.Inputs{"namespace": m["namespace"], "local": m["local"]})
		if e != nil {
			return nil, e
		}
		seen[field] = true
		columns = append(columns, column{field, name})
	}
	return xmlSelect(n, inputs["path"].([]any), func(p *xn) (any, error) {
		row := al.Inputs{}
		attrs := make(map[xml.Name]string, len(p.a))
		for _, a := range p.a {
			attrs[a.Name] = a.Value
		}
		for _, c := range columns {
			if value, exists := attrs[c.attr]; exists {
				row[c.field] = value
			} else {
				row[c.field] = nil
			}
		}
		return row, nil
	})
}

func registerXMLFeeds(r *al.Registry) error {
	if e := registerXMLPathProfile(r); e != nil {
		return e
	}
	for _, d := range []struct {
		name  string
		ports al.Ports
		kind  al.Kind
		fn    func(*xn, al.Inputs) (any, error)
	}{
		{"rss.decode", al.Ports{"text": al.String, "source": al.String}, al.Records, func(n *xn, i al.Inputs) (any, error) { return feedDecodeXML(n, i["source"].(string), true) }},
		{"atomfeed.decode", al.Ports{"text": al.String, "source": al.String}, al.Records, func(n *xn, i al.Inputs) (any, error) { return feedDecodeXML(n, i["source"].(string), false) }},
		{"opml.subscriptions", al.Ports{"text": al.String}, al.Records, func(n *xn, _ al.Inputs) (any, error) { return xmlOPML(n) }},
		{"xml.root_name", al.Ports{"text": al.String}, al.Object, func(n *xn, _ al.Inputs) (any, error) {
			return al.Inputs{"namespace": n.name.Space, "local": n.name.Local}, nil
		}},
		{"xml.select_text", al.Ports{"text": al.String, "path": al.Records}, al.Array, func(n *xn, i al.Inputs) (any, error) {
			return xmlSelect(n, i["path"].([]any), func(p *xn) (any, error) { return p.leaf() })
		}},
		{"xml.attribute_rows", al.Ports{"text": al.String, "path": al.Records, "columns": al.Records}, al.Records, xmlAttributeRows},
		{"xml.select_attribute", al.Ports{"text": al.String, "path": al.Records, "attribute": al.Object}, al.Array, func(n *xn, i al.Inputs) (any, error) {
			name, e := xmlQueryName(i["attribute"].(al.Inputs))
			if e != nil {
				return nil, e
			}
			return xmlSelect(n, i["path"].([]any), func(p *xn) (any, error) {
				for _, a := range p.a {
					if a.Name == name {
						return a.Value, nil
					}
				}
				return nil, nil
			})
		}},
	} {
		e := r.Register(al.Func{Descriptor: al.Spec{Name: d.name, Version: "1.0.0", Inputs: d.ports, Output: d.kind, Effect: al.Pure}, Apply: func(_ context.Context, i al.Inputs) (any, error) {
			n, e := parseFeedXML(i["text"].(string))
			if e != nil {
				return nil, e
			}
			return d.fn(n, i)
		}})
		if e != nil {
			return e
		}
	}
	return nil
}
