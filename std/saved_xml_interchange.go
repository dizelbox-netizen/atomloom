package std

import (
	"context"
	"encoding/json"
	"encoding/xml"
	al "github.com/dizelbox-netizen/atomloom"
	"io"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

const savedXMLInterCap = 256 << 10
const savedXSPFNS = "http://xspf.org/ns/0/"
const savedKMLNS = "http://www.opengis.net/kml/2.2"

func registerSavedXMLInterchange(r *al.Registry) error {
	for _, x := range []struct {
		name, port string
		kind, out  al.Kind
		fn         func(context.Context, al.Inputs) (any, error)
	}{
		{"file.decode_opml_outline_tree", "text", al.String, al.Object, savedOPMLTreeRead},
		{"file.encode_opml_outline_tree", "document", al.Object, al.String, savedOPMLTreeWrite},
		{"file.decode_xspf_playlist", "text", al.String, al.Object, savedXSPFRead},
		{"file.encode_xspf_playlist", "document", al.Object, al.String, savedXSPFWrite},
		{"file.decode_kml_point_document", "text", al.String, al.Object, savedKMLRead},
		{"file.encode_kml_point_document", "document", al.Object, al.String, savedKMLWrite},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: al.Ports{x.port: x.kind}, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}

type savedXMLInterNode struct {
	name     xml.Name
	attr     []xml.Attr
	text     strings.Builder
	children []*savedXMLInterNode
}

func savedXMLInterValue(s string, attr bool) bool {
	if len(s) > 8192 || !utf8.ValidString(s) || strings.ContainsRune(s, utf8.RuneError) {
		return false
	}
	for _, c := range s {
		if c == '\r' || c < 32 && (attr || c != '\n' && c != '\t') || c == 127 {
			return false
		}
	}
	return true
}
func savedXMLInterParse(ctx context.Context, in al.Inputs) (*savedXMLInterNode, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	s, ok := in["text"].(string)
	if len(in) != 1 || !ok || !utf8.ValidString(s) || strings.ContainsRune(s, utf8.RuneError) {
		return nil, bad
	}
	if len(s) > savedXMLInterCap {
		return nil, al.Reject(al.Limit)
	}
	d := xml.NewDecoder(strings.NewReader(s))
	d.Strict = true
	var root *savedXMLInterNode
	stack := []*savedXMLInterNode{}
	nodes := 0
	seenPI := false
	for {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		t, e := d.Token()
		if e == io.EOF {
			break
		}
		if e != nil {
			return nil, bad
		}
		switch v := t.(type) {
		case xml.StartElement:
			nodes++
			if nodes > 8192 || len(stack) >= 32 || len(v.Attr) > 32 {
				return nil, al.Reject(al.Limit)
			}
			n := &savedXMLInterNode{name: v.Name, attr: append([]xml.Attr{}, v.Attr...)}
			seen := map[xml.Name]bool{}
			for _, a := range n.attr {
				if seen[a.Name] || !savedXMLInterValue(a.Value, true) {
					return nil, bad
				}
				seen[a.Name] = true
			}
			if len(stack) == 0 {
				if root != nil {
					return nil, bad
				}
				root = n
			} else {
				p := stack[len(stack)-1]
				p.children = append(p.children, n)
			}
			stack = append(stack, n)
		case xml.EndElement:
			if len(stack) == 0 || stack[len(stack)-1].name != v.Name {
				return nil, bad
			}
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if len(stack) == 0 {
				if strings.TrimSpace(string(v)) != "" {
					return nil, bad
				}
			} else {
				p := stack[len(stack)-1]
				p.text.Write(v)
				if p.text.Len() > savedXMLInterCap {
					return nil, al.Reject(al.Limit)
				}
			}
		case xml.Comment: // literal XML comments ignored
		case xml.ProcInst:
			if root != nil || seenPI || v.Target != "xml" {
				return nil, bad
			}
			seenPI = true
		default:
			return nil, bad
		}
	}
	if root == nil || len(stack) != 0 {
		return nil, bad
	}
	return root, nil
}
func savedXMLInterNamed(n *savedXMLInterNode, ns, name string) bool {
	return n != nil && n.name.Space == ns && n.name.Local == name
}
func savedXMLInterContainer(n *savedXMLInterNode) bool {
	return strings.TrimSpace(n.text.String()) == ""
}
func savedXMLInterField(n *savedXMLInterNode) (string, bool) {
	s := n.text.String()
	return s, len(n.attr) == 0 && len(n.children) == 0 && savedXMLInterValue(s, false)
}
func savedXMLInterRoot(n *savedXMLInterNode, ns, name string, attributes map[string]string) bool {
	if !savedXMLInterNamed(n, ns, name) || !savedXMLInterContainer(n) {
		return false
	}
	if ns != "" {
		attributes["xmlns"] = ns
	}
	if len(n.attr) != len(attributes) {
		return false
	}
	for _, a := range n.attr {
		v, ok := attributes[a.Name.Local]
		if a.Name.Space != "" || !ok || v != a.Value {
			return false
		}
	}
	return true
}
func savedXMLInterOut(ctx context.Context, v any) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	b, e := json.Marshal(v)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > 1<<20 {
		return nil, al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return v, nil
}
func savedXMLInterEncoded(ctx context.Context, s string) (any, error) {
	if len(s) > savedXMLInterCap {
		return nil, al.Reject(al.Limit)
	}
	return savedXMLInterOut(ctx, s)
}
func savedXMLInterEsc(s string) string {
	var out strings.Builder
	_ = xml.EscapeText(&out, []byte(s))
	return out.String()
}
func savedXMLInterTag(out *strings.Builder, name, value string) {
	out.WriteString("<" + name + ">" + savedXMLInterEsc(value) + "</" + name + ">")
}

var savedXMLInterAttr = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]{0,127}$`)

func savedOPMLTreeRead(ctx context.Context, in al.Inputs) (any, error) {
	root, e := savedXMLInterParse(ctx, in)
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	version := ""
	for _, a := range root.attr {
		if a.Name.Space == "" && a.Name.Local == "version" {
			version = a.Value
		}
	}
	if (version != "1.0" && version != "2.0") || !savedXMLInterRoot(root, "", "opml", map[string]string{"version": version}) || len(root.children) != 2 {
		return nil, bad
	}
	head, body := root.children[0], root.children[1]
	if !savedXMLInterNamed(head, "", "head") || !savedXMLInterNamed(body, "", "body") || len(head.attr) != 0 || len(body.attr) != 0 || !savedXMLInterContainer(head) || !savedXMLInterContainer(body) || len(head.children) > 1 {
		return nil, bad
	}
	var title any
	if len(head.children) == 1 {
		n := head.children[0]
		if !savedXMLInterNamed(n, "", "title") {
			return nil, bad
		}
		s, ok := savedXMLInterField(n)
		if !ok {
			return nil, bad
		}
		title = s
	}
	total := 0
	var walk func(*savedXMLInterNode, int) (any, error)
	walk = func(n *savedXMLInterNode, depth int) (any, error) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		total++
		if total > 4096 || depth > 16 {
			return nil, al.Reject(al.Limit)
		}
		if !savedXMLInterNamed(n, "", "outline") || !savedXMLInterContainer(n) {
			return nil, bad
		}
		attrs := []any{}
		hasText := false
		for _, a := range n.attr {
			if a.Name.Space != "" || !savedXMLInterAttr.MatchString(a.Name.Local) || a.Name.Local == "xmlns" {
				return nil, bad
			}
			if a.Name.Local == "text" {
				hasText = true
			}
			attrs = append(attrs, al.Inputs{"name": a.Name.Local, "value": a.Value})
		}
		if !hasText {
			return nil, bad
		}
		children := []any{}
		for _, n := range n.children {
			v, e := walk(n, depth+1)
			if e != nil {
				return nil, e
			}
			children = append(children, v)
		}
		return al.Inputs{"attributes": attrs, "children": children}, nil
	}
	outlines := []any{}
	for _, n := range body.children {
		v, e := walk(n, 1)
		if e != nil {
			return nil, e
		}
		outlines = append(outlines, v)
	}
	return savedXMLInterOut(ctx, al.Inputs{"version": version, "head_title": title, "outlines": outlines})
}
func savedOPMLTreeWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	d, ok := in["document"].(al.Inputs)
	if !ok || len(in) != 1 || len(d) != 3 {
		return nil, bad
	}
	version, vok := d["version"].(string)
	title, p := d["head_title"]
	outlines, ook := d["outlines"].([]any)
	if !vok || !p || !ook || (version != "1.0" && version != "2.0") {
		return nil, bad
	}
	var out strings.Builder
	out.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<opml version=\"" + version + "\"><head>")
	if title != nil {
		s, ok := title.(string)
		if !ok || !savedXMLInterValue(s, false) {
			return nil, bad
		}
		savedXMLInterTag(&out, "title", s)
	}
	out.WriteString("</head><body>")
	total := 0
	var walk func(any, int) error
	walk = func(raw any, depth int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		total++
		if total > 4096 || depth > 16 {
			return al.Reject(al.Limit)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 2 {
			return bad
		}
		attrs, aok := r["attributes"].([]any)
		children, cok := r["children"].([]any)
		if !aok || !cok || len(attrs) > 32 {
			return bad
		}
		seen := map[string]bool{}
		out.WriteString("<outline")
		for _, raw := range attrs {
			a, ok := raw.(al.Inputs)
			if !ok || len(a) != 2 {
				return bad
			}
			k, kok := a["name"].(string)
			v, vok := a["value"].(string)
			if !kok || !vok || !savedXMLInterAttr.MatchString(k) || k == "xmlns" || seen[k] || !savedXMLInterValue(v, true) {
				return bad
			}
			seen[k] = true
			out.WriteString(" " + k + "=\"" + savedXMLInterEsc(v) + "\"")
		}
		if !seen["text"] {
			return bad
		}
		if len(children) == 0 {
			out.WriteString("/>")
		} else {
			out.WriteByte('>')
			for _, n := range children {
				if e := walk(n, depth+1); e != nil {
					return e
				}
			}
			out.WriteString("</outline>")
		}
		if out.Len() > savedXMLInterCap {
			return al.Reject(al.Limit)
		}
		return nil
	}
	for _, raw := range outlines {
		if e := walk(raw, 1); e != nil {
			return nil, e
		}
	}
	out.WriteString("</body></opml>\n")
	return savedXMLInterEncoded(ctx, out.String())
}

var savedXSPFTextFields = []string{"title", "creator", "album", "annotation", "image"}

func savedXSPFRead(ctx context.Context, in al.Inputs) (any, error) {
	root, e := savedXMLInterParse(ctx, in)
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	if !savedXMLInterRoot(root, savedXSPFNS, "playlist", map[string]string{"version": "1"}) {
		return nil, bad
	}
	var title any
	var trackList *savedXMLInterNode
	for _, n := range root.children {
		if n.name.Space != savedXSPFNS {
			return nil, bad
		}
		switch n.name.Local {
		case "title":
			if title != nil {
				return nil, bad
			}
			s, ok := savedXMLInterField(n)
			if !ok {
				return nil, bad
			}
			title = s
		case "trackList":
			if trackList != nil || len(n.attr) != 0 || !savedXMLInterContainer(n) {
				return nil, bad
			}
			trackList = n
		default:
			return nil, bad
		}
	}
	if trackList == nil {
		return nil, bad
	}
	if len(trackList.children) > 2048 {
		return nil, al.Reject(al.Limit)
	}
	tracks := []any{}
	for _, n := range trackList.children {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if !savedXMLInterNamed(n, savedXSPFNS, "track") || len(n.attr) != 0 || !savedXMLInterContainer(n) {
			return nil, bad
		}
		r := al.Inputs{"locations": []any{}, "identifiers": []any{}}
		for _, f := range n.children {
			if f.name.Space != savedXSPFNS {
				return nil, bad
			}
			s, ok := savedXMLInterField(f)
			if !ok {
				return nil, bad
			}
			key := f.name.Local
			switch key {
			case "location", "identifier":
				if s == "" {
					return nil, bad
				}
				key += "s"
				a := r[key].([]any)
				if len(a) >= 32 {
					return nil, al.Reject(al.Limit)
				}
				r[key] = append(a, s)
			case "duration", "trackNum":
				v, e := strconv.ParseInt(s, 10, 64)
				if e != nil || strconv.FormatInt(v, 10) != s || v < 0 || key == "trackNum" && v == 0 {
					return nil, bad
				}
				if key == "duration" {
					key = "duration_ms"
				} else {
					key = "track_num"
				}
				if _, p := r[key]; p {
					return nil, bad
				}
				r[key] = v
			case "title", "creator", "album", "annotation", "image":
				if _, p := r[key]; p {
					return nil, bad
				}
				r[key] = s
			default:
				return nil, bad
			}
		}
		if len(r["locations"].([]any)) == 0 {
			return nil, bad
		}
		tracks = append(tracks, r)
	}
	return savedXMLInterOut(ctx, al.Inputs{"title": title, "tracks": tracks})
}
func savedXSPFWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	d, ok := in["document"].(al.Inputs)
	if !ok || len(in) != 1 || len(d) != 2 {
		return nil, bad
	}
	title, p := d["title"]
	tracks, tok := d["tracks"].([]any)
	if !p || !tok {
		return nil, bad
	}
	if len(tracks) > 2048 {
		return nil, al.Reject(al.Limit)
	}
	var out strings.Builder
	out.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<playlist version=\"1\" xmlns=\"" + savedXSPFNS + "\">")
	if title != nil {
		s, ok := title.(string)
		if !ok || !savedXMLInterValue(s, false) {
			return nil, bad
		}
		savedXMLInterTag(&out, "title", s)
	}
	out.WriteString("<trackList>")
	for _, raw := range tracks {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok {
			return nil, bad
		}
		loc, lok := r["locations"].([]any)
		ids, iok := r["identifiers"].([]any)
		if !lok || !iok || len(loc) == 0 {
			return nil, bad
		}
		if len(loc) > 32 || len(ids) > 32 {
			return nil, al.Reject(al.Limit)
		}
		out.WriteString("<track>")
		fields := 2
		for _, x := range []struct {
			name   string
			values []any
		}{{"location", loc}, {"identifier", ids}} {
			for _, raw := range x.values {
				s, ok := raw.(string)
				if !ok || s == "" || !savedXMLInterValue(s, false) {
					return nil, bad
				}
				savedXMLInterTag(&out, x.name, s)
			}
		}
		for _, k := range savedXSPFTextFields {
			if raw, p := r[k]; p {
				s, ok := raw.(string)
				if !ok || !savedXMLInterValue(s, false) {
					return nil, bad
				}
				savedXMLInterTag(&out, k, s)
				fields++
			}
		}
		for _, x := range []struct{ k, tag string }{{"track_num", "trackNum"}, {"duration_ms", "duration"}} {
			if raw, p := r[x.k]; p {
				n, ok := raw.(int64)
				if !ok || n < 0 || x.k == "track_num" && n == 0 {
					return nil, bad
				}
				savedXMLInterTag(&out, x.tag, strconv.FormatInt(n, 10))
				fields++
			}
		}
		if len(r) != fields {
			return nil, bad
		}
		out.WriteString("</track>")
		if out.Len() > savedXMLInterCap {
			return nil, al.Reject(al.Limit)
		}
	}
	out.WriteString("</trackList></playlist>\n")
	return savedXMLInterEncoded(ctx, out.String())
}

var savedKMLDecimal = regexp.MustCompile(`^-?(?:[0-9]+(?:\.[0-9]+)?|\.[0-9]+)$`)

func savedKMLCoordinate(s string, bound int64) bool {
	if len(s) > 128 || !savedKMLDecimal.MatchString(s) {
		return false
	}
	v, ok := new(big.Rat).SetString(s)
	if !ok {
		return false
	}
	if bound == 0 {
		return true
	}
	return v.Cmp(big.NewRat(-bound, 1)) >= 0 && v.Cmp(big.NewRat(bound, 1)) <= 0
}
func savedKMLRead(ctx context.Context, in al.Inputs) (any, error) {
	root, e := savedXMLInterParse(ctx, in)
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	if !savedXMLInterRoot(root, savedKMLNS, "kml", map[string]string{}) || len(root.children) != 1 {
		return nil, bad
	}
	doc := root.children[0]
	if !savedXMLInterNamed(doc, savedKMLNS, "Document") || len(doc.attr) != 0 || !savedXMLInterContainer(doc) {
		return nil, bad
	}
	var name any
	points := []any{}
	for _, n := range doc.children {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if savedXMLInterNamed(n, savedKMLNS, "name") {
			if name != nil {
				return nil, bad
			}
			s, ok := savedXMLInterField(n)
			if !ok {
				return nil, bad
			}
			name = s
			continue
		}
		if !savedXMLInterNamed(n, savedKMLNS, "Placemark") || len(n.attr) != 0 || !savedXMLInterContainer(n) {
			return nil, bad
		}
		if len(points) >= 4096 {
			return nil, al.Reject(al.Limit)
		}
		p := al.Inputs{}
		foundPoint := false
		for _, f := range n.children {
			if f.name.Space != savedKMLNS {
				return nil, bad
			}
			switch f.name.Local {
			case "name", "description":
				if _, ok := p[f.name.Local]; ok {
					return nil, bad
				}
				s, ok := savedXMLInterField(f)
				if !ok {
					return nil, bad
				}
				p[f.name.Local] = s
			case "Point":
				if foundPoint || len(f.attr) != 0 || !savedXMLInterContainer(f) || len(f.children) != 1 || !savedXMLInterNamed(f.children[0], savedKMLNS, "coordinates") {
					return nil, bad
				}
				foundPoint = true
				s, ok := savedXMLInterField(f.children[0])
				if !ok {
					return nil, bad
				}
				v := strings.Split(strings.TrimSpace(s), ",")
				if (len(v) != 2 && len(v) != 3) || !savedKMLCoordinate(v[0], 180) || !savedKMLCoordinate(v[1], 90) {
					return nil, bad
				}
				p["longitude"] = v[0]
				p["latitude"] = v[1]
				if len(v) == 3 {
					if !savedKMLCoordinate(v[2], 0) {
						return nil, bad
					}
					p["altitude"] = v[2]
				}
			default:
				return nil, bad
			}
		}
		if !foundPoint {
			return nil, bad
		}
		points = append(points, p)
	}
	return savedXMLInterOut(ctx, al.Inputs{"name": name, "points": points})
}
func savedKMLWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	d, ok := in["document"].(al.Inputs)
	if !ok || len(in) != 1 || len(d) != 2 {
		return nil, bad
	}
	name, p := d["name"]
	points, pok := d["points"].([]any)
	if !p || !pok {
		return nil, bad
	}
	if len(points) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	var out strings.Builder
	out.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<kml xmlns=\"" + savedKMLNS + "\"><Document>")
	if name != nil {
		s, ok := name.(string)
		if !ok || !savedXMLInterValue(s, false) {
			return nil, bad
		}
		savedXMLInterTag(&out, "name", s)
	}
	for _, raw := range points {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok {
			return nil, bad
		}
		lon, lok := r["longitude"].(string)
		lat, aok := r["latitude"].(string)
		if !lok || !aok || !savedKMLCoordinate(lon, 180) || !savedKMLCoordinate(lat, 90) {
			return nil, bad
		}
		coords := lon + "," + lat
		fields := 2
		if raw, p := r["altitude"]; p {
			s, ok := raw.(string)
			if !ok || !savedKMLCoordinate(s, 0) {
				return nil, bad
			}
			coords += "," + s
			fields++
		}
		out.WriteString("<Placemark>")
		for _, k := range []string{"name", "description"} {
			if raw, p := r[k]; p {
				s, ok := raw.(string)
				if !ok || !savedXMLInterValue(s, false) {
					return nil, bad
				}
				savedXMLInterTag(&out, k, s)
				fields++
			}
		}
		if len(r) != fields {
			return nil, bad
		}
		out.WriteString("<Point>")
		savedXMLInterTag(&out, "coordinates", coords)
		out.WriteString("</Point></Placemark>")
		if out.Len() > savedXMLInterCap {
			return nil, al.Reject(al.Limit)
		}
	}
	out.WriteString("</Document></kml>\n")
	return savedXMLInterEncoded(ctx, out.String())
}
