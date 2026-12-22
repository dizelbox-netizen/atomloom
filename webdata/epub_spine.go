package webdata

import (
	"context"
	"encoding/xml"
	"mime"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	epubContainerNS = "urn:oasis:names:tc:opendocument:xmlns:container"
	epubPackageNS   = "http://www.idpf.org/2007/opf"
	epubPackageType = "application/oebps-package+xml"
	epubXHTMLType   = "application/xhtml+xml"
	epubXMLBytes    = 128 << 10
	epubMaxItems    = 512
	epubMaxPath     = 512
)

func registerEPUBSpine(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{
			Name: "epub.spine_members", Version: "1.0.0",
			Inputs: al.Ports{"container": al.String, "package": al.String},
			Output: al.Records, Effect: al.Pure,
		},
		Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			rows, err := epubSpineMembers(ctx, in["container"].(string), in["package"].(string))
			if err != nil {
				return nil, err
			}
			return rows, nil
		},
	})
}

func epubParse(ctx context.Context, source string) (*xn, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(source) > epubXMLBytes {
		return nil, al.Reject(al.Limit)
	}
	return parseXML10UTF8(source)
}

func epubName(n *xn, namespace, local string) bool {
	return n.name == (xml.Name{Space: namespace, Local: local})
}

func epubAttr(n *xn, namespace, local string) (string, bool) {
	for _, a := range n.a {
		if a.Name == (xml.Name{Space: namespace, Local: local}) {
			return a.Value, true
		}
	}
	return "", false
}

func epubPlain(n *xn, local string) string {
	v, _ := epubAttr(n, "", local)
	return v
}

func epubShape(n *xn, namespace, local string) bool {
	_, base := epubAttr(n, xmlPrefixURI, "base")
	return !base && epubName(n, namespace, local) && strings.Trim(n.text.String(), " \t\n\r") == ""
}

func epubAlpha(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func epubDigit(c byte) bool { return c >= '0' && c <= '9' }

func epubID(i string) bool {
	if len(i) == 0 || len(i) > 64 || !(epubAlpha(i[0]) || i[0] == '_') {
		return false
	}
	for j := 1; j < len(i); j++ {
		c := i[j]
		if !(epubAlpha(c) || epubDigit(c) || c == '_' || c == '-' || c == '.') {
			return false
		}
	}
	return true
}

// Portable literal OCF member names only, deliberately not a URL resolver.
func epubSafeMember(p string) error {
	if len(p) > epubMaxPath {
		return al.Reject(al.Limit)
	}
	for _, part := range strings.Split(p, "/") {
		if len(part) == 0 || len(part) > 127 || part[0] == '.' || part[len(part)-1] == '.' {
			return al.Reject(al.Invalid)
		}
		for i := 0; i < len(part); i++ {
			c := part[i]
			if !(epubAlpha(c) || epubDigit(c) || c == '_' || c == '-' || c == '.') {
				return al.Reject(al.Invalid)
			}
		}
		stem, _, _ := strings.Cut(strings.ToLower(part), ".")
		switch stem {
		case "con", "prn", "aux", "nul":
			return al.Reject(al.Invalid)
		}
		if len(stem) == 4 && (strings.HasPrefix(stem, "com") || strings.HasPrefix(stem, "lpt")) && stem[3] >= '1' && stem[3] <= '9' {
			return al.Reject(al.Invalid)
		}
	}
	return nil
}

func epubPackagePath(root *xn) (string, error) {
	if !epubShape(root, epubContainerNS, "container") || epubPlain(root, "version") != "1.0" || len(root.kids) != 1 {
		return "", al.Reject(al.Invalid)
	}
	group := root.kids[0]
	if !epubShape(group, epubContainerNS, "rootfiles") || len(group.kids) != 1 {
		return "", al.Reject(al.Invalid)
	}
	f := group.kids[0]
	if !epubShape(f, epubContainerNS, "rootfile") || len(f.kids) != 0 || epubPlain(f, "media-type") != epubPackageType {
		return "", al.Reject(al.Invalid)
	}
	p := epubPlain(f, "full-path")
	if err := epubSafeMember(p); err != nil {
		return "", err
	}
	if !strings.HasSuffix(p, ".opf") || strings.EqualFold(p, "mimetype") || strings.HasPrefix(strings.ToLower(p), "meta-inf/") {
		return "", al.Reject(al.Invalid)
	}
	return p, nil
}

func epubSpineMembers(ctx context.Context, container, pkg string) ([]any, error) {
	c, err := epubParse(ctx, container)
	if err != nil {
		return nil, err
	}
	packagePath, err := epubPackagePath(c)
	if err != nil {
		return nil, err
	}
	p, err := epubParse(ctx, pkg)
	if err != nil {
		return nil, err
	}
	if !epubShape(p, epubPackageNS, "package") || epubPlain(p, "version") != "3.0" || len(p.kids) != 3 ||
		!epubName(p.kids[0], epubPackageNS, "metadata") || !epubShape(p.kids[1], epubPackageNS, "manifest") ||
		!epubShape(p.kids[2], epubPackageNS, "spine") {
		return nil, al.Reject(al.Invalid)
	}
	manifest, spine := p.kids[1], p.kids[2]
	if len(manifest.kids) > epubMaxItems || len(spine.kids) > epubMaxItems {
		return nil, al.Reject(al.Limit)
	}
	if len(manifest.kids) == 0 || len(spine.kids) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	base := packagePath[:strings.LastIndexByte(packagePath, '/')+1]
	type resource struct {
		path, mime string
		fallback   bool
	}
	byID := make(map[string]resource, len(manifest.kids))
	byPath := map[string]bool{strings.ToLower(packagePath): true}
	for _, item := range manifest.kids {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		i, h, typ := epubPlain(item, "id"), epubPlain(item, "href"), epubPlain(item, "media-type")
		mt, _, mtErr := mime.ParseMediaType(typ)
		if !epubShape(item, epubPackageNS, "item") || len(item.kids) != 0 || !epubID(i) || mtErr != nil ||
			typ != mt || strings.Count(mt, "/") != 1 {
			return nil, al.Reject(al.Invalid)
		}
		if err := epubSafeMember(h); err != nil {
			return nil, err
		}
		path := base + h
		if err := epubSafeMember(path); err != nil {
			return nil, err
		}
		key := strings.ToLower(path)
		if key == "mimetype" || strings.HasPrefix(key, "meta-inf/") {
			return nil, al.Reject(al.Invalid)
		}
		if _, exists := byID[i]; exists || byPath[key] {
			return nil, al.Reject(al.Conflict)
		}
		_, fallback := epubAttr(item, "", "fallback")
		byID[i] = resource{path: path, mime: mt, fallback: fallback}
		byPath[key] = true
	}
	seen := make(map[string]bool, len(spine.kids))
	rows := make([]any, 0, len(spine.kids))
	anyLinear := false
	for _, item := range spine.kids {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		i := epubPlain(item, "idref")
		mode, hasMode := epubAttr(item, "", "linear")
		resource, ok := byID[i]
		if !epubShape(item, epubPackageNS, "itemref") || len(item.kids) != 0 || !ok || resource.mime != epubXHTMLType ||
			resource.fallback || hasMode && mode != "yes" && mode != "no" {
			return nil, al.Reject(al.Invalid)
		}
		if seen[i] {
			return nil, al.Reject(al.Conflict)
		}
		seen[i] = true
		linear := mode != "no"
		anyLinear = anyLinear || linear
		rows = append(rows, al.Inputs{"id": i, "member_path": resource.path, "linear": linear})
	}
	if !anyLinear {
		return nil, al.Reject(al.Invalid)
	}
	return rows, nil
}
