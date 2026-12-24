package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

const savedTextProfileCap = 256 << 10

func registerSavedTextProfiles(r *al.Registry) error {
	for _, x := range []struct {
		name, port string
		kind, out  al.Kind
		fn         func(context.Context, al.Inputs) (any, error)
	}{
		{"file.decode_toml_scalar_sections", "text", al.String, al.Records, savedTOMLRead},
		{"file.encode_toml_scalar_sections", "sections", al.Records, al.String, savedTOMLWrite},
		{"file.decode_markdown_pipe_table", "text", al.String, al.Object, savedMDTableRead},
		{"file.encode_markdown_pipe_table", "table", al.Object, al.String, savedMDTableWrite},
		{"file.decode_dot_directed_graph", "text", al.String, al.Object, savedDOTRead},
		{"file.encode_dot_directed_graph", "graph", al.Object, al.String, savedDOTWrite},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: al.Ports{x.port: x.kind}, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedTextProfileValue(s string, line bool) bool {
	if len(s) > savedTextProfileCap || !utf8.ValidString(s) || strings.ContainsRune(s, utf8.RuneError) {
		return false
	}
	for _, c := range s {
		if c == 0 || c == 127 || line && c < 32 && c != '\t' {
			return false
		}
	}
	return true
}
func savedTextProfileInput(ctx context.Context, in al.Inputs) (string, error) {
	if ctx.Err() != nil {
		return "", al.Reject(al.Canceled)
	}
	s, ok := in["text"].(string)
	if !ok || len(in) != 1 || !savedTextProfileValue(s, false) {
		return "", al.Reject(al.Invalid)
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	for _, c := range s {
		if c < 32 && c != '\n' && c != '\t' {
			return "", al.Reject(al.Invalid)
		}
	}
	return s, nil
}
func savedTextProfileOut(ctx context.Context, v any) (any, error) {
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
func savedTextProfileEncoded(ctx context.Context, s string) (any, error) {
	if len(s) > savedTextProfileCap {
		return nil, al.Reject(al.Limit)
	}
	return savedTextProfileOut(ctx, s)
}

var savedTOMLName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

func savedTOMLLine(s string) (string, bool) {
	quoted := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quoted && c == '\\' {
			i++
			if i >= len(s) {
				return "", false
			}
			switch s[i] {
			case 'b', 't', 'n', 'f', 'r', '"', '\\':
			case 'u':
				if i+4 >= len(s) {
					return "", false
				}
				n, e := strconv.ParseUint(s[i+1:i+5], 16, 16)
				if e != nil || n >= 0xd800 && n <= 0xdfff {
					return "", false
				}
				i += 4
			default:
				return "", false
			}
			continue
		}
		if c == '"' {
			quoted = !quoted
		} else if c == '#' && !quoted {
			return s[:i], true
		}
	}
	return s, !quoted
}
func savedTOMLScalar(v any) bool {
	switch x := v.(type) {
	case string:
		return savedTextProfileValue(x, false)
	case bool, int64:
		return true
	}
	return false
}
func savedTOMLValue(v any) bool {
	if savedTOMLScalar(v) {
		return true
	}
	a, ok := v.([]any)
	if !ok || len(a) > 256 {
		return false
	}
	for _, x := range a {
		if !savedTOMLScalar(x) {
			return false
		}
	}
	return true
}
func savedTOMLRead(ctx context.Context, in al.Inputs) (any, error) {
	s, e := savedTextProfileInput(ctx, in)
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	lines := strings.Split(s, "\n")
	if len(lines) > 32768 {
		return nil, al.Reject(al.Limit)
	}
	out := []any{al.Inputs{"name": "", "entries": []any{}}}
	current := out[0].(al.Inputs)
	sections := map[string]bool{"": true}
	keys := map[string]bool{}
	total := 0
	for _, raw := range lines {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		l, ok := savedTOMLLine(raw)
		if !ok {
			return nil, bad
		}
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if strings.HasPrefix(l, "[") {
			if !strings.HasSuffix(l, "]") {
				return nil, bad
			}
			n := l[1 : len(l)-1]
			if !savedTOMLName.MatchString(n) || sections[n] {
				return nil, bad
			}
			sections[n] = true
			current = al.Inputs{"name": n, "entries": []any{}}
			out = append(out, current)
			keys = map[string]bool{}
			if len(out) > 1024 {
				return nil, al.Reject(al.Limit)
			}
			continue
		}
		k, value, ok := strings.Cut(l, "=")
		if !ok {
			return nil, bad
		}
		k = strings.TrimSpace(k)
		value = strings.TrimSpace(value)
		if !savedTOMLName.MatchString(k) || keys[k] {
			return nil, bad
		}
		v, e := al.Decode([]byte(value))
		if e != nil || !savedTOMLValue(v) {
			return nil, bad
		}
		keys[k] = true
		current["entries"] = append(current["entries"].([]any), al.Inputs{"key": k, "value": v})
		total++
		if a, ok := v.([]any); ok {
			total += len(a)
		}
		if total > 16384 {
			return nil, al.Reject(al.Limit)
		}
	}
	return savedTextProfileOut(ctx, out)
}
func savedTOMLWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	sections, ok := in["sections"].([]any)
	if !ok || len(in) != 1 || len(sections) == 0 {
		return nil, bad
	}
	if len(sections) > 1024 {
		return nil, al.Reject(al.Limit)
	}
	seen := map[string]bool{}
	var out strings.Builder
	total := 0
	for i, raw := range sections {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, bad
		}
		name, nok := r["name"].(string)
		entries, eok := r["entries"].([]any)
		if !nok || !eok || seen[name] || i == 0 && name != "" || i > 0 && !savedTOMLName.MatchString(name) {
			return nil, bad
		}
		seen[name] = true
		if i > 0 {
			if out.Len() > 0 {
				out.WriteByte('\n')
			}
			out.WriteString("[" + name + "]\n")
		}
		keys := map[string]bool{}
		for _, raw := range entries {
			v, ok := raw.(al.Inputs)
			if !ok || len(v) != 2 {
				return nil, bad
			}
			key, kok := v["key"].(string)
			value, p := v["value"]
			if !kok || !p || !savedTOMLName.MatchString(key) || keys[key] || !savedTOMLValue(value) {
				return nil, bad
			}
			keys[key] = true
			b, e := json.Marshal(value)
			if e != nil {
				return nil, bad
			}
			out.WriteString(key + " = " + string(b) + "\n")
			total++
			if a, ok := value.([]any); ok {
				total += len(a)
			}
			if total > 16384 || out.Len() > savedTextProfileCap {
				return nil, al.Reject(al.Limit)
			}
		}
	}
	return savedTextProfileEncoded(ctx, out.String())
}
func savedMDCells(s string) ([]any, bool) {
	s = strings.TrimSpace(s)
	if len(s) < 2 || s[0] != '|' || s[len(s)-1] != '|' {
		return nil, false
	}
	s = s[1 : len(s)-1]
	cells := []any{}
	var cell strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '\\' {
			i++
			if i >= len(s) || (s[i] != '\\' && s[i] != '|') {
				return nil, false
			}
			cell.WriteByte(s[i])
			continue
		}
		if c == '|' {
			cells = append(cells, strings.Trim(cell.String(), " \t"))
			cell.Reset()
			continue
		}
		cell.WriteByte(c)
	}
	cells = append(cells, strings.Trim(cell.String(), " \t"))
	return cells, true
}

var savedMDAlign = regexp.MustCompile(`^:?-{3,}:?$`)

func savedMDTableRead(ctx context.Context, in al.Inputs) (any, error) {
	s, e := savedTextProfileInput(ctx, in)
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	if len(lines) < 2 {
		return nil, bad
	}
	if len(lines) > 4098 {
		return nil, al.Reject(al.Limit)
	}
	headers, ok := savedMDCells(lines[0])
	align, aok := savedMDCells(lines[1])
	if !ok || !aok || len(headers) != len(align) || len(headers) == 0 {
		return nil, bad
	}
	if len(headers) > 256 {
		return nil, al.Reject(al.Limit)
	}
	alignments := []any{}
	for _, raw := range align {
		s := raw.(string)
		if !savedMDAlign.MatchString(s) {
			return nil, bad
		}
		kind := "none"
		l, r := strings.HasPrefix(s, ":"), strings.HasSuffix(s, ":")
		if l && r {
			kind = "center"
		} else if l {
			kind = "left"
		} else if r {
			kind = "right"
		}
		alignments = append(alignments, kind)
	}
	rows := []any{}
	total := len(headers)
	for _, line := range lines[2:] {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := savedMDCells(line)
		if !ok || len(row) != len(headers) {
			return nil, bad
		}
		rows = append(rows, row)
		total += len(row)
		if total > 16384 {
			return nil, al.Reject(al.Limit)
		}
	}
	return savedTextProfileOut(ctx, al.Inputs{"headers": headers, "alignments": alignments, "rows": rows})
}
func savedMDFormat(row []any) (string, bool) {
	parts := []string{}
	for _, raw := range row {
		s, ok := raw.(string)
		if !ok || !savedTextProfileValue(s, true) || strings.Trim(s, " \t") != s {
			return "", false
		}
		s = strings.ReplaceAll(s, "\\", "\\\\")
		s = strings.ReplaceAll(s, "|", "\\|")
		parts = append(parts, s)
	}
	return "| " + strings.Join(parts, " | ") + " |\n", true
}
func savedMDTableWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	d, ok := in["table"].(al.Inputs)
	if !ok || len(in) != 1 || len(d) != 3 {
		return nil, bad
	}
	headers, hok := d["headers"].([]any)
	align, aok := d["alignments"].([]any)
	rows, rok := d["rows"].([]any)
	if !hok || !aok || !rok || len(headers) == 0 || len(align) != len(headers) {
		return nil, bad
	}
	if len(headers) > 256 || len(rows) > 4096 || len(headers)*(len(rows)+1) > 16384 {
		return nil, al.Reject(al.Limit)
	}
	var out strings.Builder
	head, ok := savedMDFormat(headers)
	if !ok {
		return nil, bad
	}
	out.WriteString(head)
	marker := map[string]string{"none": "---", "left": ":---", "right": "---:", "center": ":---:"}
	separators := []any{}
	for _, raw := range align {
		s, ok := raw.(string)
		if !ok || marker[s] == "" {
			return nil, bad
		}
		separators = append(separators, marker[s])
	}
	line, _ := savedMDFormat(separators)
	out.WriteString(line)
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.([]any)
		if !ok || len(row) != len(headers) {
			return nil, bad
		}
		l, ok := savedMDFormat(row)
		if !ok {
			return nil, bad
		}
		out.WriteString(l)
		if out.Len() > savedTextProfileCap {
			return nil, al.Reject(al.Limit)
		}
	}
	return savedTextProfileEncoded(ctx, out.String())
}

var savedDOTIdentifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)

func savedDOTID(s string) bool {
	if !savedDOTIdentifier.MatchString(s) {
		return false
	}
	switch strings.ToLower(s) {
	case "strict", "graph", "digraph", "node", "edge", "subgraph":
		return false
	}
	return true
}

type savedDOTToken struct {
	value  string
	quoted bool
}
type savedDOTLexer struct {
	s   string
	at  int
	bad bool
}

func (l *savedDOTLexer) next() savedDOTToken {
	for l.at < len(l.s) && (l.s[l.at] == ' ' || l.s[l.at] == '\n' || l.s[l.at] == '\t') {
		l.at++
	}
	if l.at >= len(l.s) {
		return savedDOTToken{}
	}
	start := l.at
	c := l.s[l.at]
	l.at++
	if strings.ContainsRune("{}[]=;", rune(c)) {
		return savedDOTToken{value: string(c)}
	}
	if c == '-' && l.at < len(l.s) && l.s[l.at] == '>' {
		l.at++
		return savedDOTToken{value: "->"}
	}
	if c == '"' {
		var s strings.Builder
		for l.at < len(l.s) {
			v := l.s[l.at]
			l.at++
			if v == '"' {
				return savedDOTToken{value: s.String(), quoted: true}
			}
			if v == '\\' {
				if l.at >= len(l.s) {
					break
				}
				v = l.s[l.at]
				l.at++
				if v != '"' && v != '\\' {
					break
				}
			}
			if v < 32 || v == 127 {
				break
			}
			s.WriteByte(v)
		}
		l.bad = true
		return savedDOTToken{}
	}
	for l.at < len(l.s) {
		c := l.s[l.at]
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_') {
			break
		}
		l.at++
	}
	s := l.s[start:l.at]
	if !savedDOTIdentifier.MatchString(s) {
		l.bad = true
		return savedDOTToken{}
	}
	return savedDOTToken{value: s}
}
func savedDOTRead(ctx context.Context, in al.Inputs) (any, error) {
	s, e := savedTextProfileInput(ctx, in)
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	l := savedDOTLexer{s: s}
	match := func(t savedDOTToken, s string) bool { return !t.quoted && t.value == s }
	idOK := func(t savedDOTToken) bool { return !t.quoted && savedDOTID(t.value) }
	if !match(l.next(), "digraph") {
		return nil, bad
	}
	name := l.next()
	if !idOK(name) || !match(l.next(), "{") {
		return nil, bad
	}
	nodes, edges := []any{}, []any{}
	seen := map[string]bool{}
	for {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		first := l.next()
		if match(first, "}") {
			break
		}
		if !idOK(first) {
			return nil, bad
		}
		t := l.next()
		var r al.Inputs
		edge := match(t, "->")
		if edge {
			to := l.next()
			if !idOK(to) {
				return nil, bad
			}
			r = al.Inputs{"from": first.value, "to": to.value}
			t = l.next()
		} else {
			if seen[first.value] {
				return nil, bad
			}
			seen[first.value] = true
			r = al.Inputs{"id": first.value}
		}
		if match(t, "[") {
			if !match(l.next(), "label") || !match(l.next(), "=") {
				return nil, bad
			}
			v := l.next()
			if !v.quoted || !savedTextProfileValue(v.value, true) || len(v.value) > 4096 || !match(l.next(), "]") {
				return nil, bad
			}
			r["label"] = v.value
			t = l.next()
		}
		if !match(t, ";") {
			return nil, bad
		}
		if edge {
			edges = append(edges, r)
			if len(edges) > 8192 {
				return nil, al.Reject(al.Limit)
			}
		} else {
			nodes = append(nodes, r)
			if len(nodes) > 4096 {
				return nil, al.Reject(al.Limit)
			}
		}
	}
	if t := l.next(); l.bad || t.quoted || t.value != "" {
		return nil, bad
	}
	for _, raw := range edges {
		r := raw.(al.Inputs)
		if !seen[r["from"].(string)] || !seen[r["to"].(string)] {
			return nil, bad
		}
	}
	return savedTextProfileOut(ctx, al.Inputs{"name": name.value, "nodes": nodes, "edges": edges})
}
func savedDOTLabel(r al.Inputs, base int) (string, bool) {
	raw, p := r["label"]
	if !p {
		return "", len(r) == base
	}
	s, ok := raw.(string)
	if !ok || len(r) != base+1 || len(s) > 4096 || !savedTextProfileValue(s, true) || strings.ContainsRune(s, '\t') {
		return "", false
	}
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "\"", "\\\"")
	return " [label=\"" + s + "\"]", true
}
func savedDOTWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	g, ok := in["graph"].(al.Inputs)
	if len(in) != 1 || !ok || len(g) != 3 {
		return nil, bad
	}
	name, nok := g["name"].(string)
	nodes, vok := g["nodes"].([]any)
	edges, eok := g["edges"].([]any)
	if !nok || !vok || !eok || !savedDOTID(name) {
		return nil, bad
	}
	if len(nodes) > 4096 || len(edges) > 8192 {
		return nil, al.Reject(al.Limit)
	}
	var out strings.Builder
	out.WriteString("digraph " + name + " {\n")
	seen := map[string]bool{}
	for _, raw := range nodes {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok {
			return nil, bad
		}
		id, iok := r["id"].(string)
		label, lok := savedDOTLabel(r, 1)
		if !iok || !lok || !savedDOTID(id) || seen[id] {
			return nil, bad
		}
		seen[id] = true
		out.WriteString("  " + id + label + ";\n")
		if out.Len() > savedTextProfileCap {
			return nil, al.Reject(al.Limit)
		}
	}
	for _, raw := range edges {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok {
			return nil, bad
		}
		from, fok := r["from"].(string)
		to, tok := r["to"].(string)
		label, lok := savedDOTLabel(r, 2)
		if !fok || !tok || !lok || !seen[from] || !seen[to] {
			return nil, bad
		}
		out.WriteString("  " + from + " -> " + to + label + ";\n")
		if out.Len() > savedTextProfileCap {
			return nil, al.Reject(al.Limit)
		}
	}
	out.WriteString("}\n")
	return savedTextProfileEncoded(ctx, out.String())
}
