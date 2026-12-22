package webdata

import (
	"encoding/json"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

// htmlJSONLDBlocks extracts inert inline source; it does not expand a JSON-LD
// context, resolve URLs, normalize numbers or interpret JSON field values.
func htmlJSONLDBlocks(root *html.Node, _ al.Inputs) (any, error) {
	const maxBlocks, maxBlockBytes, maxTotalBytes = 24, 64 << 10, 256 << 10
	out := []any{}
	bytes := 0
	err := htmlDocVisit(root, func(n *html.Node) (bool, error) {
		if htmlDocIs(n, "script") {
			if !strings.EqualFold(strings.TrimSpace(htmlDocAttr(n, "type")), "application/ld+json") || htmlDocAttr(n, "src") != "" {
				return false, nil
			}
			var b strings.Builder
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				if c.Type != html.TextNode {
					return false, al.Reject(al.Invalid)
				}
				if b.Len()+len(c.Data) > maxBlockBytes {
					return false, al.Reject(al.Limit)
				}
				b.WriteString(c.Data)
			}
			raw := strings.TrimSpace(b.String())
			if len(raw) == 0 || raw[0] != '{' && raw[0] != '[' || !json.Valid([]byte(raw)) {
				return false, al.Reject(al.Invalid)
			}
			if len(out) >= maxBlocks || bytes+len(raw) > maxTotalBytes {
				return false, al.Reject(al.Limit)
			}
			bytes += len(raw)
			out = append(out, al.Inputs{"index": int64(len(out)), "json": raw})
			return false, nil
		}
		return !htmlDocSkip(n), nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
