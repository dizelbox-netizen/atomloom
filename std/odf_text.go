package std

import (
	"encoding/xml"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	odfOffice         = "urn:oasis:names:tc:opendocument:xmlns:office:1.0"
	odfText           = "urn:oasis:names:tc:opendocument:xmlns:text:1.0"
	odfStyle          = "urn:oasis:names:tc:opendocument:xmlns:style:1.0"
	odfSVG            = "urn:oasis:names:tc:opendocument:xmlns:svg-compatible:1.0"
	odfParagraphBytes = 16 << 10
)

func odfX(ns, name string) xml.Name { return xml.Name{Space: ns, Local: name} }
func registerODFText(r *al.Registry) error {
	return add(r, "odf.direct_text_paragraphs", al.Ports{"text": al.String}, al.Records, odfDirectParagraphs)
}

type odfFrame struct {
	name   xml.Name
	child  map[xml.Name]int
	inline bool
}

func odfLiteralName(s string) bool {
	return s != "" && len(s) <= 256 && strings.IndexFunc(s, unicode.IsControl) < 0
}
func odfAllowedAttrs(attrs map[xml.Name]string, allowed ...xml.Name) bool {
	for k, v := range attrs {
		if !slices.Contains(allowed, k) || !odfLiteralName(v) {
			return false
		}
	}
	return true
}
func odfMetadata(parent, n xml.Name, a map[xml.Name]string) bool {
	switch parent {
	case odfX(odfOffice, "font-face-decls"):
		return n == odfX(odfStyle, "font-face") && a[odfX(odfStyle, "name")] != "" && odfAllowedAttrs(a, odfX(odfStyle, "name"), odfX(odfSVG, "font-family"), odfX(odfStyle, "font-family-generic"), odfX(odfStyle, "font-pitch"))
	case odfX(odfOffice, "automatic-styles"):
		return n == odfX(odfStyle, "style") && a[odfX(odfStyle, "name")] != "" && a[odfX(odfStyle, "family")] == "paragraph" && odfAllowedAttrs(a, odfX(odfStyle, "name"), odfX(odfStyle, "family"), odfX(odfStyle, "parent-style-name"))
	case odfX(odfStyle, "style"):
		return n == odfX(odfStyle, "paragraph-properties") && len(a) == 1 && a[odfX(odfStyle, "writing-mode")] == "lr-tb"
	case odfX(odfText, "sequence-decls"):
		return n == odfX(odfText, "sequence-decl") && len(a) == 2 && a[odfX(odfText, "display-outline-level")] == "0" && odfLiteralName(a[odfX(odfText, "name")])
	}
	return false
}
func odfDirectParagraphs(in al.Inputs) (any, error) {
	raw := in["text"].(string)
	if len(raw) > 256<<10 {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(raw) {
		return nil, al.Reject(al.Invalid)
	}
	dec := xml.NewDecoder(strings.NewReader(raw))
	rows := []any{}
	stack := []odfFrame{}
	tokens := 0
	root, body, text := false, false, false
	var paragraph strings.Builder
	pending := false
	appendText := func(s string) error {
		if len(s) > odfParagraphBytes-paragraph.Len() {
			return al.Reject(al.Limit)
		}
		paragraph.WriteString(s)
		return nil
	}
	flush := func() error {
		if !pending {
			return nil
		}
		pending = false
		return appendText(" ")
	}
	for {
		token, e := dec.Token()
		if e == io.EOF {
			break
		}
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		tokens++
		if tokens > 32768 || len(stack) > 24 {
			return nil, al.Reject(al.Limit)
		}
		parent := odfFrame{}
		if len(stack) > 0 {
			parent = stack[len(stack)-1]
		}
		switch v := token.(type) {
		case xml.StartElement:
			n := v.Name
			attrs := map[xml.Name]string{}
			seen := map[xml.Name]bool{}
			for _, a := range v.Attr {
				if seen[a.Name] {
					return nil, al.Reject(al.Invalid)
				}
				seen[a.Name] = true
				if a.Name.Space == "xmlns" || a.Name.Space == "" && a.Name.Local == "xmlns" {
					continue
				}
				attrs[a.Name] = a.Value
			}
			inline := false
			switch {
			case n == odfX(odfOffice, "document-content") && len(stack) == 0 && !root:
				version := attrs[odfX(odfOffice, "version")]
				if len(attrs) != 1 || version != "1.3" && version != "1.4" {
					return nil, al.Reject(al.Invalid)
				}
				root = true
			case parent.name == odfX(odfOffice, "document-content") && n == odfX(odfOffice, "body") && !body:
				if len(attrs) != 0 {
					return nil, al.Reject(al.Invalid)
				}
				body = true
			case parent.name == odfX(odfOffice, "document-content") && !body && n.Space == odfOffice && slices.Contains([]string{"scripts", "font-face-decls", "automatic-styles"}, n.Local):
				if len(attrs) != 0 || parent.child[n] != 0 {
					return nil, al.Reject(al.Invalid)
				}
			case parent.name == odfX(odfOffice, "body") && n == odfX(odfOffice, "text") && !text:
				if len(attrs) != 0 {
					return nil, al.Reject(al.Invalid)
				}
				text = true
			case parent.name == odfX(odfOffice, "text") && n == odfX(odfText, "sequence-decls") && parent.child[n] == 0 && parent.child[odfX(odfText, "p")] == 0:
				if len(attrs) != 0 {
					return nil, al.Reject(al.Invalid)
				}
			case parent.name == odfX(odfOffice, "text") && n == odfX(odfText, "p"):
				if len(rows) >= 2048 {
					return nil, al.Reject(al.Limit)
				}
				if !odfAllowedAttrs(attrs, odfX(odfText, "style-name")) {
					return nil, al.Reject(al.Invalid)
				}
				inline = true
				paragraph.Reset()
				pending = false
			case parent.inline && n == odfX(odfText, "span"):
				if !odfAllowedAttrs(attrs, odfX(odfText, "style-name")) {
					return nil, al.Reject(al.Invalid)
				}
				inline = true
			case parent.inline && n.Space == odfText && slices.Contains([]string{"s", "tab", "line-break"}, n.Local):
				spelling := ""
				switch n.Local {
				case "s":
					count := uint64(1)
					if len(attrs) != 0 {
						raw, ok := attrs[odfX(odfText, "c")]
						var e error
						count, e = strconv.ParseUint(raw, 10, 32)
						if !ok || len(attrs) != 1 || e != nil || count == 0 || strconv.FormatUint(count, 10) != raw {
							return nil, al.Reject(al.Invalid)
						}
					}
					if count > odfParagraphBytes {
						return nil, al.Reject(al.Limit)
					}
					spelling = strings.Repeat(" ", int(count))
				case "tab":
					spelling = "\t"
				case "line-break":
					spelling = "\n"
				}
				if n.Local != "s" && len(attrs) != 0 {
					return nil, al.Reject(al.Invalid)
				}
				if e := flush(); e != nil {
					return nil, e
				}
				if e := appendText(spelling); e != nil {
					return nil, e
				}
			default:
				if !odfMetadata(parent.name, n, attrs) || n == odfX(odfStyle, "paragraph-properties") && parent.child[n] != 0 {
					return nil, al.Reject(al.Invalid)
				}
			}
			if parent.child != nil {
				parent.child[n]++
			}
			stack = append(stack, odfFrame{name: n, child: map[xml.Name]int{}, inline: inline})
		case xml.EndElement:
			if len(stack) == 0 || parent.name != v.Name {
				return nil, al.Reject(al.Invalid)
			}
			if v.Name == odfX(odfText, "p") {
				rows = append(rows, al.Inputs{"index": int64(len(rows)), "text": paragraph.String()})
			}
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if parent.inline {
				for _, r := range string(v) {
					if r == ' ' || r == '\n' || r == '\r' || r == '\t' {
						pending = paragraph.Len() != 0
						continue
					}
					if e := flush(); e != nil {
						return nil, e
					}
					if e := appendText(string(r)); e != nil {
						return nil, e
					}
				}
			} else if strings.Trim(string(v), " \t\r\n") != "" ||
				(parent.name == odfX(odfText, "s") || parent.name == odfX(odfText, "tab") || parent.name == odfX(odfText, "line-break") ||
					parent.name == odfX(odfOffice, "scripts")) && len(v) != 0 {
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
	if !root || !body || !text || len(stack) != 0 {
		return nil, al.Reject(al.Invalid)
	}
	return rows, nil
}
