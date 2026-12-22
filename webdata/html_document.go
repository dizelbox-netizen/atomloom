package webdata

import (
	"context"
	"strings"
	"unicode"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

const htmlDocMaxField = 8192
const htmlDocMaxValues = 1024
const htmlDocMaxTextBytes = 512 << 10
const htmlDocMaxRows = 512
const htmlDocMaxColumns = 128
const htmlDocMaxCells = 16384

func registerHTMLDocument(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		in    al.Ports
		out   al.Kind
		apply func(*html.Node, al.Inputs) (any, error)
	}{
		{"html.document_metadata", al.Ports{"html": al.String}, al.Object, htmlDocMetadata},
		{"html.inline_script_text", al.Ports{"html": al.String, "type": al.String}, al.Records, htmlInlineScriptText},
		{"html.jsonld_blocks", al.Ports{"html": al.String}, al.Records, htmlJSONLDBlocks},
		{"html.outline", al.Ports{"html": al.String}, al.Records, htmlDocOutline},
		{"html.table_grid", al.Ports{"html": al.String, "index": al.Int}, al.Object, htmlDocTable},
		{"html.table_grid_spans", al.Ports{"html": al.String, "index": al.Int}, al.Object, htmlSpanTable},
	} {
		err := r.Register(al.Func{Descriptor: al.Spec{Name: op.name, Version: "1.0.0", Inputs: op.in, Output: op.out, Effect: al.Pure}, Apply: func(_ context.Context, in al.Inputs) (any, error) {
			root, e := Parse(in["html"].(string))
			if e != nil {
				return nil, e
			}
			return op.apply(root, in)
		}})
		if err != nil {
			return err
		}
	}
	return nil
}

func htmlDocIs(n *html.Node, name string) bool {
	return n.Type == html.ElementNode && n.Namespace == "" && n.Data == name
}

func htmlDocAttr(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if a.Namespace == "" && a.Key == name {
			return a.Val
		}
	}
	return ""
}

// htmlDocVisit walks descendants iteratively without allocating a traversal stack.
// A false visit skips the current subtree but continues with following siblings.
func htmlDocVisit(root *html.Node, visit func(*html.Node) (bool, error)) error {
	for n := root.FirstChild; n != nil; {
		descend, e := visit(n)
		if e != nil {
			return e
		}
		if descend && n.FirstChild != nil {
			n = n.FirstChild
			continue
		}
		for n != root && n.NextSibling == nil {
			n = n.Parent
		}
		if n == root {
			break
		}
		n = n.NextSibling
	}
	return nil
}

func htmlDocSkip(n *html.Node) bool {
	return n.Type == html.ElementNode && (n.Namespace != "" || n.Data == "script" || n.Data == "style" || n.Data == "template" || n.Data == "noscript")
}

func htmlDocText(root *html.Node) (string, error) {
	var b strings.Builder
	pendingSpace := false
	e := htmlDocVisit(root, func(n *html.Node) (bool, error) {
		if htmlDocSkip(n) || htmlDocIs(n, "table") {
			return false, nil
		}
		if htmlDocIs(n, "br") {
			pendingSpace = true
		}
		if n.Type == html.TextNode {
			for _, r := range n.Data {
				if unicode.IsSpace(r) {
					pendingSpace = true
					continue
				}
				if pendingSpace && b.Len() > 0 {
					b.WriteByte(' ')
				}
				pendingSpace = false
				b.WriteRune(r)
				if b.Len() > htmlDocMaxField {
					return false, al.Reject(al.Limit)
				}
			}
		}
		return true, nil
	})
	return b.String(), e
}

func htmlDocAddBytes(total *int, values ...string) error {
	for _, s := range values {
		if len(s) > htmlDocMaxField {
			return al.Reject(al.Limit)
		}
		*total += len(s)
	}
	if *total > htmlDocMaxTextBytes {
		return al.Reject(al.Limit)
	}
	return nil
}

func htmlDocMetadata(root *html.Node, _ al.Inputs) (any, error) {
	title, language := "", ""
	haveTitle := false
	used := 0
	rows := []any{}
	e := htmlDocVisit(root, func(n *html.Node) (bool, error) {
		if htmlDocSkip(n) || htmlDocIs(n, "body") {
			return false, nil
		}
		if htmlDocIs(n, "html") {
			language = strings.TrimSpace(htmlDocAttr(n, "lang"))
			if e := htmlDocAddBytes(&used, language); e != nil {
				return false, e
			}
		}
		if n.Parent == nil || !htmlDocIs(n.Parent, "head") {
			return true, nil
		}
		switch {
		case htmlDocIs(n, "title") && !haveTitle:
			var e error
			title, e = htmlDocText(n)
			if e != nil {
				return false, e
			}
			if e = htmlDocAddBytes(&used, title); e != nil {
				return false, e
			}
			haveTitle = true
		case htmlDocIs(n, "meta"):
			kind, key := "name", strings.TrimSpace(htmlDocAttr(n, "name"))
			if key == "" {
				kind, key = "property", strings.TrimSpace(htmlDocAttr(n, "property"))
			}
			if key == "" {
				return false, nil
			}
			if len(rows) >= htmlDocMaxValues {
				return false, al.Reject(al.Limit)
			}
			value := htmlDocAttr(n, "content")
			if e := htmlDocAddBytes(&used, key, value); e != nil {
				return false, e
			}
			rows = append(rows, al.Inputs{"kind": kind, "key": key, "content": value})
		}
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	return al.Inputs{"title": title, "language": language, "meta": rows}, nil
}

func htmlDocOutline(root *html.Node, _ al.Inputs) (any, error) {
	rows := []any{}
	used := 0
	e := htmlDocVisit(root, func(n *html.Node) (bool, error) {
		if htmlDocSkip(n) || htmlDocIs(n, "head") {
			return false, nil
		}
		if n.Type != html.ElementNode || len(n.Data) != 2 || n.Data[0] != 'h' || n.Data[1] < '1' || n.Data[1] > '6' {
			return true, nil
		}
		if len(rows) >= htmlDocMaxValues {
			return false, al.Reject(al.Limit)
		}
		text, e := htmlDocText(n)
		if e != nil {
			return false, e
		}
		id := htmlDocAttr(n, "id")
		if e = htmlDocAddBytes(&used, text, id); e != nil {
			return false, e
		}
		rows = append(rows, al.Inputs{"level": int64(n.Data[1] - '0'), "text": text, "id": id})
		return false, nil
	})
	if e != nil {
		return nil, e
	}
	return rows, nil
}

func htmlDocTable(root *html.Node, in al.Inputs) (any, error) {
	index := in["index"].(int64)
	if index < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if index >= htmlDocMaxValues {
		return nil, al.Reject(al.Limit)
	}
	remaining := index
	var selected *html.Node
	if e := htmlDocVisit(root, func(n *html.Node) (bool, error) {
		if selected != nil || htmlDocSkip(n) {
			return false, nil
		}
		if !htmlDocIs(n, "table") {
			return true, nil
		}
		if remaining == 0 {
			selected = n
		}
		remaining--
		return false, nil
	}); e != nil {
		return nil, e
	}
	if selected == nil {
		return nil, al.Reject(al.Invalid)
	}
	rows, headers := []any{}, []any{}
	width, count, totalCells, totalBytes := 0, 0, 0, 0
	addRow := func(row *html.Node) error {
		if count >= htmlDocMaxRows {
			return al.Reject(al.Limit)
		}
		values := []any{}
		allHeaders := true
		for n := row.FirstChild; n != nil; n = n.NextSibling {
			header := htmlDocIs(n, "th")
			if !header && !htmlDocIs(n, "td") {
				continue
			}
			if len(values) >= htmlDocMaxColumns || totalCells >= htmlDocMaxCells {
				return al.Reject(al.Limit)
			}
			for _, a := range n.Attr {
				if a.Namespace == "" && (a.Key == "rowspan" || a.Key == "colspan") && strings.TrimSpace(a.Val) != "1" {
					return al.Reject(al.Invalid)
				}
			}
			text, e := htmlDocText(n)
			if e != nil {
				return e
			}
			if e = htmlDocAddBytes(&totalBytes, text); e != nil {
				return e
			}
			allHeaders = allHeaders && header
			values = append(values, text)
			totalCells++
		}
		if len(values) == 0 || (width != 0 && len(values) != width) {
			return al.Reject(al.Invalid)
		}
		if count == 0 {
			width = len(values)
			if allHeaders {
				headers = values
			} else {
				rows = append(rows, values)
			}
		} else {
			rows = append(rows, values)
		}
		count++
		return nil
	}
	for n := selected.FirstChild; n != nil; n = n.NextSibling {
		switch {
		case htmlDocIs(n, "tr"):
			if e := addRow(n); e != nil {
				return nil, e
			}
		case htmlDocIs(n, "thead") || htmlDocIs(n, "tbody") || htmlDocIs(n, "tfoot"):
			for row := n.FirstChild; row != nil; row = row.NextSibling {
				if htmlDocIs(row, "tr") {
					if e := addRow(row); e != nil {
						return nil, e
					}
				}
			}
		}
	}
	if count == 0 {
		return nil, al.Reject(al.Invalid)
	}
	return al.Inputs{"headers": headers, "rows": rows}, nil
}
