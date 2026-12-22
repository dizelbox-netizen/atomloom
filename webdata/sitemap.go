package webdata

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	sitemapNS      = "http://www.sitemaps.org/schemas/sitemap/0.9"
	sitemapXSINS   = "http://www.w3.org/2001/XMLSchema-instance"
	sitemapMaxXML  = 256 << 10
	sitemapMaxRows = 1024
	sitemapMaxLoc  = 2047
	sitemapMaxJSON = 256 << 10
)

var (
	sitemapDate     = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)
	sitemapTime     = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T(?:[01][0-9]|2[0-3]):[0-5][0-9](:[0-5][0-9](\.[0-9]{1,9})?)?(Z|[+-](?:[01][0-9]|2[0-3]):[0-5][0-9])$`)
	sitemapPriority = regexp.MustCompile(`^(0(\.[0-9]{1,6})?|1(\.0{1,6})?)$`)
)

func registerSitemap(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "sitemap.decode", Version: "1.0.0",
			Inputs: al.Ports{"text": al.String, "origin": al.String}, Output: al.Object, Effect: al.Pure},
		Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			return decodeSitemap(ctx, in["text"].(string), in["origin"].(string))
		},
	})
}

func sitemapAllowedURL(raw string) (*url.URL, error) {
	u, err := urlDataURL(raw)
	if err != nil {
		return nil, err
	}
	if err := urlDataHTTP(u); err != nil {
		return nil, err
	}
	return u, nil
}

func sitemapCheckLoc(loc, origin string) error {
	if len(loc) > sitemapMaxLoc {
		return xmlLimit()
	}
	u, err := sitemapAllowedURL(loc)
	if err != nil {
		return err
	}
	if u.Scheme+"://"+u.Host != origin || !strings.HasPrefix(loc, origin) || strings.ContainsRune(loc, '#') {
		return xmlBad()
	}
	// URI path/query spelling only; non-ASCII characters must be escaped.
	// Existing URL guard validates the escapes and decoded UTF-8.
	for i := len(origin); i < len(loc); i++ {
		c := loc[i]
		if (c < '0' || c > '9') && (c < 'A' || c > 'Z') && (c < 'a' || c > 'z') && !strings.ContainsRune("-._~!$&'()*+,;=:@/?%", rune(c)) {
			return xmlBad()
		}
	}
	query, _ := url.QueryUnescape(u.RawQuery)
	for _, value := range []string{u.Path, query} {
		if strings.IndexFunc(value, func(r rune) bool {
			return r == '\\' || unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)
		}) >= 0 {
			return xmlBad()
		}
	}
	return nil
}

func sitemapCheckLastmod(s string) bool {
	var layout string
	switch {
	case sitemapDate.MatchString(s):
		layout = "2006-01-02"
	case sitemapTime.MatchString(s) && !strings.HasSuffix(s, "-00:00"):
		layout = time.RFC3339Nano
		if s[16] != ':' {
			layout = "2006-01-02T15:04Z07:00"
		}
	default:
		return false
	}
	t, err := time.Parse(layout, s)
	return err == nil && t.Year() > 0
}

func sitemapCheckHint(field, text string) bool {
	switch field {
	case "changefreq":
		switch text {
		case "always", "hourly", "daily", "weekly", "monthly", "yearly", "never":
			return true
		}
	case "priority":
		return sitemapPriority.MatchString(text)
	}
	return false
}

func sitemapRootAttributes(root *xn, schema string) bool {
	if len(root.a) == 0 {
		return true
	}
	if len(root.a) != 1 || root.a[0].Name != (xml.Name{Space: sitemapXSINS, Local: "schemaLocation"}) {
		return false
	}
	fields := strings.FieldsFunc(root.a[0].Value, func(r rune) bool {
		return r == ' ' || r == '\t' || r == '\r' || r == '\n'
	})
	return len(fields) == 2 && fields[0] == sitemapNS &&
		(fields[1] == sitemapNS+"/"+schema || fields[1] == "https"+sitemapNS[4:]+"/"+schema)
}

func decodeSitemap(ctx context.Context, text, origin string) (any, error) {
	if len(text) > sitemapMaxXML {
		return nil, xmlLimit()
	}
	u, e := sitemapAllowedURL(origin)
	if e != nil {
		return nil, e
	}
	if u.Scheme+"://"+u.Host != origin {
		return nil, xmlBad()
	}
	root, e := parseXML10UTF8(text)
	if e != nil {
		return nil, e
	}
	var child, schema string
	fields := []string{"loc", "lastmod"}
	switch {
	case root.is(sitemapNS, "urlset"):
		child, schema = "url", "sitemap.xsd"
		fields = append(fields, "changefreq", "priority")
	case root.is(sitemapNS, "sitemapindex"):
		child, schema = "sitemap", "siteindex.xsd"
	default:
		return nil, xmlBad()
	}
	if !sitemapRootAttributes(root, schema) || !gpxSpace(root) || len(root.kids) == 0 {
		return nil, xmlBad()
	}
	if len(root.kids) > sitemapMaxRows {
		return nil, xmlLimit()
	}
	seen := make(map[string]bool, len(root.kids))
	rows := make([]any, 0, len(root.kids))
	for _, n := range root.kids {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if !n.is(sitemapNS, child) || len(n.a) != 0 || !gpxSpace(n) || len(n.kids) == 0 {
			return nil, xmlBad()
		}
		row := al.Inputs{"loc": "", "lastmod": ""}
		previous := -1
		for _, leaf := range n.kids {
			if leaf.name.Space != sitemapNS || len(leaf.a) != 0 || len(leaf.kids) != 0 {
				return nil, xmlBad()
			}
			slot := -1
			for i, field := range fields {
				if leaf.name.Local == field {
					slot = i
					break
				}
			}
			if slot <= previous || previous < 0 && slot != 0 {
				return nil, xmlBad()
			}
			previous = slot
			value := leaf.text.String()
			switch leaf.name.Local {
			case "loc":
				if err := sitemapCheckLoc(value, origin); err != nil {
					return nil, err
				}
				if seen[value] {
					return nil, xmlBad()
				}
				seen[value] = true
				row["loc"] = value
			case "lastmod":
				if !sitemapCheckLastmod(value) {
					return nil, xmlBad()
				}
				row["lastmod"] = value
			default:
				if !sitemapCheckHint(leaf.name.Local, value) {
					return nil, xmlBad()
				}
			}
		}
		rows = append(rows, row)
	}
	out := al.Inputs{"kind": root.name.Local, "entries": rows}
	b, err := json.Marshal(out)
	if err != nil {
		return nil, xmlBad()
	}
	if len(b) > sitemapMaxJSON {
		return nil, xmlLimit()
	}
	return out, nil
}
