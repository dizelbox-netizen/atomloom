package webdata

import (
	"context"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

const (
	formInventoryBytes     = 256 << 10
	formInventoryIDBytes   = 128
	formInventoryNameBytes = 256
	formInventoryRows      = 128
)

func registerHTMLFormInventory(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "html.inspect_form_controls", Version: "1.0.0",
			Inputs: al.Ports{"html": al.String, "form_id": al.String}, Output: al.Records, Effect: al.Pure},
		Apply: inspectHTMLFormControls,
	})
}

func formInventoryDeclaredType(tag, raw string) string {
	// Only emit a known word, never an arbitrary attribute value.
	for i := range len(raw) {
		b := raw[i]
		if !(b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b == '-') {
			return "other"
		}
	}
	kind := strings.ToLower(raw)
	switch tag {
	case "input":
		switch kind {
		case "button", "checkbox", "color", "date", "datetime-local", "email", "file", "hidden",
			"image", "month", "number", "password", "radio", "range", "reset", "search", "submit",
			"tel", "text", "time", "url", "week":
			return kind
		}
	case "button":
		switch kind {
		case "button", "reset", "submit":
			return kind
		}
	}
	return "other"
}

func inspectHTMLFormControls(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	source, h := in["html"].(string)
	id, i := in["form_id"].(string)
	if len(in) != 2 || !h || !i || id == "" {
		return nil, al.Reject(al.Invalid)
	}
	if len(source) > formInventoryBytes || len(id) > formInventoryIDBytes {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(source) || !utf8.ValidString(id) || strings.IndexFunc(id, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r) || r == utf8.RuneError
	}) >= 0 {
		return nil, al.Reject(al.Invalid)
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	doc, err := boundedHTMLSelectDOM(ctx, source)
	if err != nil {
		return nil, err
	}
	nodes, hits := 0, 0
	foundForm := false
	rows := make([]any, 0)
	var visit func(n *html.Node, depth int, inside bool) error
	visit = func(n *html.Node, depth int, inside bool) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		nodes++
		if nodes > htmlSelectMaxNodes || depth > htmlSelectMaxDepth {
			return al.Reject(al.Limit)
		}
		if htmlSelectPruned(n) || (n.Type == html.ElementNode && n.Data == "noscript") {
			return nil
		}
		if n.Type == html.ElementNode {
			a := selectAttrs(n)
			selected := a["id"] == id
			if selected {
				hits++
				if hits > 1 {
					return al.Reject(al.Conflict)
				}
			}
			if n.Data == "form" {
				inside = selected
				foundForm = foundForm || selected
			}
			_, reassigned := a["form"]
			if inside && !reassigned {
				switch n.Data {
				case "input", "select", "textarea", "button":
					if len(rows) == formInventoryRows {
						return al.Reject(al.Limit)
					}
					row := al.Inputs{"ordinal": int64(len(rows) + 1), "tag": n.Data,
						"name": nil, "declared_type": nil}
					if name, exists := a["name"]; exists {
						if len(name) > formInventoryNameBytes {
							return al.Reject(al.Limit)
						}
						if strings.IndexFunc(name, unicode.IsControl) >= 0 {
							return al.Reject(al.Invalid)
						}
						row["name"] = name
					}
					if raw, exists := a["type"]; exists && (n.Data == "input" || n.Data == "button") {
						row["declared_type"] = formInventoryDeclaredType(n.Data, raw)
					}
					_, row["required_attribute"] = a["required"]
					_, row["disabled_attribute"] = a["disabled"]
					_, row["multiple_attribute"] = a["multiple"]
					rows = append(rows, row)
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if err := visit(c, depth+1, inside); err != nil {
				return err
			}
		}
		return nil
	}
	if err := visit(doc, 0, false); err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if !foundForm {
		return nil, al.Reject(al.Invalid)
	}
	return rows, nil
}
