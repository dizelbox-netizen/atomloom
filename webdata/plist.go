package webdata

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"unicode"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	plistMaxBytes  = 128 << 10
	plistMaxOutput = 256 << 10
	plistDepth     = 24
	plistNodes     = 4096
	plistItems     = 256
	plistKeyBytes  = 256
	plistXML       = `<?xml version="1.0" encoding="UTF-8"?>`
	plistDOCTYPE   = `<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">`
)

func registerSavedPlist(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "plist.decode_xml_dict", Version: "1.0.0", Inputs: al.Ports{"text": al.String}, Output: al.Object, Effect: al.Pure},
		Apply: func(_ context.Context, in al.Inputs) (any, error) {
			return decodeSavedPlist(in["text"].(string))
		},
	})
}

func decodeSavedPlist(text string) (any, error) {
	if len(text) > plistMaxBytes {
		return nil, xmlLimit()
	}
	text = strings.TrimPrefix(text, "\ufeff")
	// Reject a second BOM instead of letting the shared parser strip it again.
	if strings.HasPrefix(text, "\ufeff") {
		return nil, xmlBad()
	}
	if strings.HasPrefix(text, plistXML) {
		text = strings.TrimLeft(strings.TrimPrefix(text, plistXML), " \t\r\n")
		if strings.HasPrefix(text, plistDOCTYPE) {
			text = strings.TrimLeft(strings.TrimPrefix(text, plistDOCTYPE), " \t\r\n")
		}
	}
	if strings.HasPrefix(text, "\ufeff") {
		return nil, xmlBad()
	}
	root, err := parseBoundedXMLProfile(text, true, true)
	if err != nil {
		return nil, err
	}
	if root.name.Space != "" || root.name.Local != "plist" || !worksheetWhitespace(root) ||
		len(root.a) != 1 || root.a[0].Name.Space != "" || root.a[0].Name.Local != "version" || root.a[0].Value != "1.0" ||
		len(root.kids) != 1 || root.kids[0].name.Local != "dict" {
		return nil, xmlBad()
	}
	nodes := 0
	value, err := plistValue(root.kids[0], 1, &nodes)
	if err != nil {
		return nil, err
	}
	wire, err := json.Marshal(value)
	if err != nil {
		return nil, xmlBad()
	}
	if len(wire) > plistMaxOutput {
		return nil, xmlLimit()
	}
	return value, nil
}

func plistValue(n *xn, depth int, nodes *int) (any, error) {
	*nodes++
	if depth > plistDepth || *nodes > plistNodes {
		return nil, xmlLimit()
	}
	if n.name.Space != "" || len(n.a) != 0 {
		return nil, xmlBad()
	}
	switch n.name.Local {
	case "dict":
		if !worksheetWhitespace(n) || len(n.kids)%2 != 0 {
			return nil, xmlBad()
		}
		if len(n.kids)/2 > plistItems {
			return nil, xmlLimit()
		}
		out := make(al.Inputs, len(n.kids)/2)
		for i := 0; i < len(n.kids); i += 2 {
			key := n.kids[i]
			k := key.text.String()
			if key.name.Space != "" || key.name.Local != "key" || len(key.a) != 0 || len(key.kids) != 0 || k == "" || strings.IndexFunc(k, unicode.IsControl) >= 0 {
				return nil, xmlBad()
			}
			if len(k) > plistKeyBytes {
				return nil, xmlLimit()
			}
			if _, exists := out[k]; exists {
				return nil, xmlBad()
			}
			v, err := plistValue(n.kids[i+1], depth+1, nodes)
			if err != nil {
				return nil, err
			}
			out[k] = v
		}
		return out, nil
	case "array":
		if !worksheetWhitespace(n) {
			return nil, xmlBad()
		}
		if len(n.kids) > plistItems {
			return nil, xmlLimit()
		}
		out := make([]any, 0, len(n.kids))
		for _, child := range n.kids {
			v, err := plistValue(child, depth+1, nodes)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, nil
	case "string", "integer", "true", "false":
		if len(n.kids) != 0 {
			return nil, xmlBad()
		}
	default:
		return nil, xmlBad()
	}
	s := n.text.String()
	switch n.name.Local {
	case "string":
		return s, nil
	case "true", "false":
		if s != "" {
			return nil, xmlBad()
		}
		return n.name.Local == "true", nil
	default:
		digits := strings.TrimPrefix(s, "-")
		if digits == "" || s == "-0" || len(digits) > 1 && digits[0] == '0' {
			return nil, xmlBad()
		}
		for i := range len(digits) {
			if digits[i] < '0' || digits[i] > '9' {
				return nil, xmlBad()
			}
		}
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return nil, xmlLimit()
		}
		return v, nil
	}
}
