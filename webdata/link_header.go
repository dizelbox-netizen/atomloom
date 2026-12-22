package webdata

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	linkHeaderMaxInput  = 32 << 10
	linkHeaderMaxLinks  = 128
	linkHeaderMaxHref   = 2048
	linkHeaderMaxRels   = 8
	linkHeaderMaxTitle  = 512
	linkHeaderMaxMedia  = 255
	linkHeaderMaxOutput = 64 << 10
)

var linkHeaderMedia = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9!#$&^_.+-]{0,126}/[A-Za-z0-9][A-Za-z0-9!#$&^_.+-]{0,126}$`)

func registerLinkHeader(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "http.decode_link_header", Version: "1.0.0",
			Inputs: al.Ports{"value": al.String}, Output: al.Records, Effect: al.Pure},
		Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			return decodeLinkHeader(ctx, in["value"].(string))
		},
	})
}

type linkHeaderCursor struct {
	text string
	off  int
}

func (p *linkHeaderCursor) take(b byte) bool {
	if p.off < len(p.text) && p.text[p.off] == b {
		p.off++
		return true
	}
	return false
}

func (p *linkHeaderCursor) ows() {
	for p.off < len(p.text) && (p.text[p.off] == ' ' || p.text[p.off] == '\t') {
		p.off++
	}
}

func linkHeaderTchar(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || strings.ContainsRune("!#$%&'*+-.^_`|~", rune(b))
}

func (p *linkHeaderCursor) token() string {
	start := p.off
	for p.off < len(p.text) && linkHeaderTchar(p.text[p.off]) {
		p.off++
	}
	return p.text[start:p.off]
}

func (p *linkHeaderCursor) attrValue() (string, error) {
	if !p.take('"') {
		token := p.token()
		if token == "" {
			return "", al.Reject(al.Invalid)
		}
		return token, nil
	}
	var out strings.Builder
	// The complete header already contains only ASCII VCHAR, SP and HTAB.
	for p.off < len(p.text) {
		if p.take('"') {
			return out.String(), nil
		}
		if p.take('\\') && p.off == len(p.text) {
			break
		}
		out.WriteByte(p.text[p.off])
		p.off++
	}
	return "", al.Reject(al.Invalid)
}

func linkHeaderCheckHref(href string) error {
	if len(href) > linkHeaderMaxHref {
		return al.Reject(al.Limit)
	}
	if href == "" || strings.HasPrefix(href, "//") || strings.Count(href, "#") > 1 {
		return al.Reject(al.Invalid)
	}
	u, err := urlDataURL(href)
	if err != nil {
		return err
	}
	from := 0
	if u.IsAbs() {
		if err := urlDataHTTP(u); err != nil {
			return err
		}
		authority := strings.Index(href, "://")
		if authority < 0 {
			return al.Reject(al.Invalid)
		}
		from = authority + 3
		if rest := strings.IndexAny(href[from:], "/?#"); rest >= 0 {
			from += rest
		} else {
			from = len(href)
		}
	} else if u.Host != "" || u.User != nil || u.Opaque != "" {
		return al.Reject(al.Invalid)
	}
	for i := from; i < len(href); i++ {
		b := href[i]
		if !(b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || strings.ContainsRune("-._~!$&'()*+,;=:@/?#%", rune(b))) {
			return al.Reject(al.Invalid)
		}
	}
	query, _ := url.QueryUnescape(u.RawQuery) // urlDataURL validated all escapes.
	for _, decoded := range []string{u.Path, query, u.Fragment} {
		if strings.IndexFunc(decoded, func(r rune) bool {
			return r == '\\' || unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)
		}) >= 0 {
			return al.Reject(al.Invalid)
		}
	}
	return nil
}

func linkHeaderRelations(value string) ([]any, error) {
	if value == "" || value[0] == ' ' || value[len(value)-1] == ' ' {
		return nil, al.Reject(al.Invalid)
	}
	rows := []any{}
	seen := map[string]bool{}
	for _, token := range strings.FieldsFunc(value, func(r rune) bool { return r == ' ' }) {
		if len(rows) == linkHeaderMaxRels {
			return nil, al.Reject(al.Limit)
		}
		token = strings.ToLower(token)
		switch token {
		case "alternate", "canonical", "collection", "first", "last", "next", "prev", "previous", "self", "up":
		default:
			return nil, al.Reject(al.Invalid)
		}
		if seen[token] {
			return nil, al.Reject(al.Invalid)
		}
		seen[token] = true
		rows = append(rows, token)
	}
	return rows, nil
}

func (p *linkHeaderCursor) row() (al.Inputs, error) {
	if !p.take('<') {
		return nil, al.Reject(al.Invalid)
	}
	n := strings.IndexByte(p.text[p.off:], '>')
	if n < 0 {
		return nil, al.Reject(al.Invalid)
	}
	href := p.text[p.off : p.off+n]
	p.off += n + 1
	if err := linkHeaderCheckHref(href); err != nil {
		return nil, err
	}
	row := al.Inputs{"href": href, "title": "", "media_type": ""}
	seen := map[string]bool{}
	p.ows()
	for p.take(';') {
		p.ows()
		name := strings.ToLower(p.token())
		if seen[name] || (name != "rel" && name != "title" && name != "type") {
			return nil, al.Reject(al.Invalid)
		}
		seen[name] = true
		p.ows()
		if !p.take('=') {
			return nil, al.Reject(al.Invalid)
		}
		p.ows()
		value, err := p.attrValue()
		if err != nil {
			return nil, err
		}
		switch name {
		case "rel":
			rels, e := linkHeaderRelations(value)
			if e != nil {
				return nil, e
			}
			row["relations"] = rels
		case "title":
			if len(value) > linkHeaderMaxTitle {
				return nil, al.Reject(al.Limit)
			}
			if value == "" {
				return nil, al.Reject(al.Invalid)
			}
			row["title"] = value
		case "type":
			if len(value) > linkHeaderMaxMedia {
				return nil, al.Reject(al.Limit)
			}
			if !linkHeaderMedia.MatchString(value) {
				return nil, al.Reject(al.Invalid)
			}
			row["media_type"] = value
		}
		p.ows()
	}
	if !seen["rel"] {
		return nil, al.Reject(al.Invalid)
	}
	return row, nil
}

// decodeLinkHeader is a strictly local subset of RFC 8288; rejecting a
// field is deliberate when ignoring metadata would change its semantics.
func decodeLinkHeader(ctx context.Context, value string) (any, error) {
	if len(value) > linkHeaderMaxInput {
		return nil, al.Reject(al.Limit)
	}
	for i := 0; i < len(value); i++ {
		if b := value[i]; b != '\t' && (b < ' ' || b > '~') {
			return nil, al.Reject(al.Invalid)
		}
	}
	p := linkHeaderCursor{text: value}
	p.ows()
	rows := []any{}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if p.off == len(value) {
		return rows, nil
	}
	for {
		if len(rows) == linkHeaderMaxLinks {
			return nil, al.Reject(al.Limit)
		}
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, e := p.row()
		if e != nil {
			return nil, e
		}
		rows = append(rows, row)
		if p.off == len(value) {
			break
		}
		if !p.take(',') {
			return nil, al.Reject(al.Invalid)
		}
		p.ows()
		if p.off == len(value) {
			return nil, al.Reject(al.Invalid)
		}
	}
	raw, e := json.Marshal(rows)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > linkHeaderMaxOutput {
		return nil, al.Reject(al.Limit)
	}
	return rows, nil
}
