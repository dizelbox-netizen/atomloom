package std

import (
	"context"
	"encoding/xml"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const wordMLNS = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"

func registerWordML(r *al.Registry) error {
	if err := add(r, "wordml.direct_body_paragraphs", al.Ports{"text": al.String}, al.Records, wordMLDirectBody); err != nil {
		return err
	}
	return r.Register(al.Func{Descriptor: al.Spec{Name: "wordml.direct_body_table_cells", Version: "1.0.0",
		Inputs: al.Ports{"text": al.String}, Output: al.Records, Effect: al.Pure},
		Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			return wordMLParseBody(ctx, in["text"].(string), newWordMLTableState())
		}})
}

const wordMLMC = "http://schemas.openxmlformats.org/markup-compatibility/2006"

type wordMLFrame struct {
	name     string
	seen     map[string]bool
	metadata bool
}

// Accept only one fixed, text-free metadata profile observed in plain Writer
// export. These attributes are never interpreted as references or directives.
func wordMLMetadata(name, parent string, attrs map[xml.Name]string) bool {
	exact := func(key, value string) bool {
		return len(attrs) == 1 && attrs[xml.Name{Space: wordMLNS, Local: key}] == value
	}
	numbers := func(keys ...string) bool {
		if len(attrs) != len(keys) {
			return false
		}
		for _, key := range keys {
			value := attrs[xml.Name{Space: wordMLNS, Local: key}]
			n, e := strconv.ParseUint(value, 10, 20)
			if e != nil || strconv.FormatUint(n, 10) != value {
				return false
			}
		}
		return true
	}
	switch {
	case name == "pPr" && parent == "p", name == "rPr" && (parent == "pPr" || parent == "r"), name == "sectPr" && parent == "body":
		return len(attrs) == 0
	case parent == "pPr":
		return name == "pStyle" && exact("val", "PreformattedText") || name == "bidi" && exact("val", "0")
	case parent == "sectPr":
		switch name {
		case "type":
			return exact("val", "nextPage")
		case "pgSz":
			return numbers("w", "h")
		case "pgMar":
			return numbers("left", "right", "gutter", "header", "top", "footer", "bottom")
		case "pgNumType":
			return exact("fmt", "decimal")
		case "formProt":
			return exact("val", "false")
		case "textDirection":
			return exact("val", "lrTb")
		}
	}
	return false
}

// The explicit language is document(body(p(r(t|tab|br|cr)* )*)*).
// Formatting, embedded data and alternative text-bearing constructs are not traversed.
func wordMLDirectBody(in al.Inputs) (any, error) {
	return wordMLParseBody(context.Background(), in["text"].(string), nil)
}

// A nil table state retains the original paragraph-only grammar. The table
// mode reuses that exact paragraph and metadata grammar and adds a strictly
// bounded direct rectangular table grammar; no unsupported nodes are skipped.
func wordMLParseBody(ctx context.Context, raw string, tables *wordMLTableState) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(raw) > 256<<10 {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(raw) {
		return nil, al.Reject(al.Invalid)
	}
	d := xml.NewDecoder(strings.NewReader(raw))
	var stack []wordMLFrame
	finalSection := false
	var paragraph strings.Builder
	rows := []any{}
	root, body, tokens := false, false, 0
	paragraphCount := 0
	for {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		tok, e := d.Token()
		if e == io.EOF {
			break
		}
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		tokens++
		if tokens > 32768 {
			return nil, al.Reject(al.Limit)
		}
		parent := ""
		if len(stack) > 0 {
			parent = stack[len(stack)-1].name
		}
		switch v := tok.(type) {
		case xml.StartElement:
			if len(stack) >= 16 {
				return nil, al.Reject(al.Limit)
			}
			if v.Name.Space != wordMLNS {
				return nil, al.Reject(al.Invalid)
			}
			name := v.Name.Local
			attrs := map[xml.Name]string{}
			seen := map[xml.Name]bool{}
			for _, a := range v.Attr {
				if seen[a.Name] {
					return nil, al.Reject(al.Invalid)
				}
				seen[a.Name] = true
				if a.Name.Space == "xmlns" || a.Name.Space == "" && a.Name.Local == "xmlns" {
					// encoding/xml resolves element/attribute namespaces, but does
					// not reject all illegal namespace declarations. The new
					// table profile checks reserved bindings before ignoring
					// declaration metadata; preserve the legacy paragraph mode.
					if tables != nil && !validWordMLTableNamespaceDecl(a) {
						return nil, al.Reject(al.Invalid)
					}
					continue
				}
				attrs[a.Name] = a.Value
			}
			var history map[string]bool
			if len(stack) > 0 {
				history = stack[len(stack)-1].seen
			}
			metadata := false
			if len(attrs) != 0 {
				switch {
				case name == "document" && len(attrs) == 1 && attrs[xml.Name{Space: wordMLMC, Local: "Ignorable"}] == "w14 wp14 w15":
					// Do not implement markup compatibility; unsupported nodes still fail.
					clear(attrs)
				case name == "t" && len(attrs) == 1:
					space := attrs[xml.Name{Space: "http://www.w3.org/XML/1998/namespace", Local: "space"}]
					if space == "preserve" || space == "default" {
						clear(attrs)
					}
				}
			}
			switch {
			case parent == "" && name == "document" && !root:
				root = true
			case parent == "document" && name == "body" && !body:
				body = true
			case parent == "body" && name == "p" && !finalSection || tables != nil && parent == "tc" && name == "p":
				if paragraphCount >= 2048 {
					return nil, al.Reject(al.Limit)
				}
				paragraphCount++
				paragraph.Reset()
			case parent == "p" && name == "r":
			case parent == "r" && name == "t":
			case parent == "r" && name == "tab":
				paragraph.WriteByte('\t')
			case parent == "r" && (name == "br" || name == "cr"):
				paragraph.WriteByte('\n')
			default:
				if tables != nil {
					handled, meta, err := tables.start(name, parent, attrs, history, finalSection)
					if err != nil {
						return nil, err
					}
					if handled {
						metadata = meta
						break
					}
				}
				if !wordMLMetadata(name, parent, attrs) || history[name] ||
					name == "pPr" && history["r"] || name == "rPr" && parent == "r" && len(history) != 0 {
					return nil, al.Reject(al.Invalid)
				}
				metadata = true
				if name == "sectPr" {
					finalSection = true
				}
			}
			if !metadata && len(attrs) != 0 {
				return nil, al.Reject(al.Invalid)
			}
			if history != nil {
				history[name] = true
			}
			stack = append(stack, wordMLFrame{name: name, seen: map[string]bool{}, metadata: metadata})
		case xml.EndElement:
			if len(stack) == 0 || v.Name.Local != parent || v.Name.Space != wordMLNS {
				return nil, al.Reject(al.Invalid)
			}
			if parent == "p" {
				if paragraph.Len() > 16<<10 {
					return nil, al.Reject(al.Limit)
				}
				if tables == nil {
					rows = append(rows, al.Inputs{"index": int64(len(rows)), "text": paragraph.String()})
				} else if len(stack) >= 2 && stack[len(stack)-2].name == "tc" {
					if err := tables.addParagraph(paragraph.String()); err != nil {
						return nil, err
					}
				}
			}
			if tables != nil {
				if err := tables.end(parent); err != nil {
					return nil, err
				}
			}
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if len(stack) > 0 && stack[len(stack)-1].metadata && len(v) > 0 {
				return nil, al.Reject(al.Invalid)
			}
			if parent == "t" {
				paragraph.Write(v)
				if paragraph.Len() > 16<<10 {
					return nil, al.Reject(al.Limit)
				}
			} else if strings.Trim(string(v), " \t\r\n") != "" || (parent == "tab" || parent == "br" || parent == "cr") && len(v) > 0 {
				return nil, al.Reject(al.Invalid)
			}
		case xml.Comment:
		case xml.ProcInst:
			if tokens != 1 || v.Target != "xml" {
				return nil, al.Reject(al.Invalid)
			}
		default:
			return nil, al.Reject(al.Invalid)
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if !root || !body || len(stack) != 0 {
		return nil, al.Reject(al.Invalid)
	}
	if tables != nil {
		return tables.cells, nil
	}
	return rows, nil
}
