package std

import (
	"context"
	"encoding/json"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerAPIWireWave126(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"api.encode_declared_structured_query", al.Ports{"rules": al.Records, "values": al.Object}, w126EncodeQuery},
		{"api.bind_declared_structured_query", al.Ports{"rules": al.Records, "wire": al.String}, w126BindQuery},
		{"api.encode_declared_structured_path_segment", al.Ports{"rule": al.Object, "input": al.Object}, w126EncodePath},
		{"api.bind_declared_structured_path_segment", al.Ports{"rule": al.Object, "wire": al.String}, w126BindPath},
		{"api.encode_declared_simple_header_collection", al.Ports{"rule": al.Object, "input": al.Object}, w126EncodeHeader},
		{"api.bind_declared_simple_header_collection", al.Ports{"rule": al.Object, "wire": al.String}, w126BindHeader},
		{"api.audit_declared_query_name_collisions", al.Ports{"rules": al.Records}, w126Collision},
		{"api.evaluate_saved_link_runtime_expression", al.Ports{"exchange": al.Object, "expression": al.String}, w126Expression},
		{"api.compare_declared_structured_parameter_wire_contracts", al.Ports{"before": al.Records, "after": al.Records, "witnesses": al.Array}, w126Compare},
		{"api.coerce_declared_graphql_input_values", al.Ports{"schema": al.Object, "values": al.Object}, w126GraphInput},
		{"api.audit_declared_graphql_null_propagation", al.Ports{"declarations": al.Records, "error_paths": al.Array, "envelope": al.Object}, w126GraphNull},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.Object, Effect: al.Pure}, Apply: a.fn}); e != nil {
			return e
		}
	}
	return nil
}
func w126err(c al.Code) (any, error) { return nil, al.Reject(c) }
func w126start(ctx context.Context, i al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(i) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}
func w126obj(v any) (al.Inputs, error) {
	o, ok := v.(al.Inputs)
	if !ok || o == nil {
		return nil, al.Reject(al.Invalid)
	}
	return o, nil
}
func w126arr(v any, limit int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || a == nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > limit {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func w126str(v any, limit int) (string, error) {
	s, ok := v.(string)
	if !ok || !utf8.ValidString(s) || strings.ContainsRune(s, '\uFFFD') {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > limit {
		return "", al.Reject(al.Limit)
	}
	for _, c := range s {
		if c < 32 || c == 127 {
			return "", al.Reject(al.Invalid)
		}
	}
	return s, nil
}

var w126nameRE = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,63}$`)

func w126name(v any) (string, error) {
	s, e := w126str(v, 64)
	if e != nil {
		return "", e
	}
	if !w126nameRE.MatchString(s) {
		return "", al.Reject(al.Invalid)
	}
	return s, nil
}
func w126keys(o al.Inputs) []string {
	a := make([]string, 0, len(o))
	for k := range o {
		a = append(a, k)
	}
	sort.Strings(a)
	return a
}
func w126kind(s string) bool { return s == "string" || s == "int64" || s == "bool" }

type w126rule struct {
	name, style, kind, item string
	explode, required       bool
	fields                  map[string]string
	keys                    []string
}

func w126ruleRead(raw any, loc string) (w126rule, error) {
	var r w126rule
	v, e := w126obj(raw)
	if e != nil || len(v) != 7 {
		return r, al.Reject(al.Invalid)
	}
	r.name, e = w126name(v["name"])
	if e != nil {
		return r, e
	}
	var ok bool
	r.style, ok = v["style"].(string)
	if !ok {
		return r, al.Reject(al.Invalid)
	}
	r.kind, ok = v["kind"].(string)
	if !ok {
		return r, al.Reject(al.Invalid)
	}
	r.item, ok = v["item"].(string)
	if !ok {
		return r, al.Reject(al.Invalid)
	}
	r.explode, ok = v["explode"].(bool)
	if !ok {
		return r, al.Reject(al.Invalid)
	}
	r.required, ok = v["required"].(bool)
	if !ok {
		return r, al.Reject(al.Invalid)
	}
	fields, e := w126obj(v["fields"])
	if e != nil {
		return r, e
	}
	if len(fields) > 32 {
		return r, al.Reject(al.Limit)
	}
	r.fields = map[string]string{}
	r.keys = w126keys(fields)
	for _, k := range r.keys {
		if _, e = w126name(k); e != nil {
			return r, e
		}
		s, ok := fields[k].(string)
		if !ok || !w126kind(s) {
			return r, al.Reject(al.Invalid)
		}
		r.fields[k] = s
	}
	switch r.kind {
	case "scalar", "array":
		if !w126kind(r.item) || len(r.keys) != 0 {
			return r, al.Reject(al.Invalid)
		}
	case "object":
		if r.item != "" || len(r.keys) == 0 {
			return r, al.Reject(al.Invalid)
		}
	default:
		return r, al.Reject(al.Invalid)
	}
	if r.kind == "scalar" && r.explode {
		return r, al.Reject(al.Invalid)
	}
	switch loc {
	case "query":
		switch r.style {
		case "form":
		case "deepObject":
			if r.kind != "object" || !r.explode {
				return r, al.Reject(al.Invalid)
			}
		case "spaceDelimited", "pipeDelimited":
			if r.kind != "array" || r.explode {
				return r, al.Reject(al.Invalid)
			}
		default:
			return r, al.Reject(al.Invalid)
		}
	case "path":
		if !r.required || (r.style != "simple" && r.style != "label" && r.style != "matrix") {
			return r, al.Reject(al.Invalid)
		}
	case "header":
		if !r.required || r.style != "simple" {
			return r, al.Reject(al.Invalid)
		}
	default:
		return r, al.Reject(al.Invalid)
	}
	return r, nil
}
func w126rules(ctx context.Context, v any) ([]w126rule, error) {
	a, e := w126arr(v, 32)
	if e != nil {
		return nil, e
	}
	out := make([]w126rule, 0, len(a))
	seen := map[string]bool{}
	for _, x := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, e := w126ruleRead(x, "query")
		if e != nil {
			return nil, e
		}
		if seen[r.name] {
			return nil, al.Reject(al.Conflict)
		}
		seen[r.name] = true
		out = append(out, r)
	}
	return out, nil
}
func w126scalar(v any, k string) (string, error) {
	switch k {
	case "string":
		return w126str(v, 256)
	case "int64":
		if n, ok := v.(int64); ok {
			return strconv.FormatInt(n, 10), nil
		}
	case "bool":
		if b, ok := v.(bool); ok {
			return strconv.FormatBool(b), nil
		}
	}
	return "", al.Reject(al.Invalid)
}
func w126parse(s, k string) (any, error) {
	switch k {
	case "string":
		return w126str(s, 256)
	case "int64":
		n, e := strconv.ParseInt(s, 10, 64)
		if e == nil && strconv.FormatInt(n, 10) == s {
			return n, nil
		}
	case "bool":
		if s == "true" {
			return true, nil
		}
		if s == "false" {
			return false, nil
		}
	}
	return nil, al.Reject(al.Invalid)
}
func w126pct(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for _, c := range []byte(s) {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("-._~", rune(c)) {
			b.WriteByte(c)
		} else {
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&15])
		}
	}
	return b.String()
}
func w126unpct(s string) (string, error) {
	if len(s) > 768 {
		return "", al.Reject(al.Limit)
	}
	b := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '%' {
			if i+2 >= len(s) {
				return "", al.Reject(al.Invalid)
			}
			h, e := strconv.ParseUint(s[i+1:i+3], 16, 8)
			if e != nil {
				return "", al.Reject(al.Invalid)
			}
			b = append(b, byte(h))
			i += 2
		} else {
			b = append(b, c)
		}
	}
	v, e := w126str(string(b), 256)
	if e != nil {
		return "", e
	}
	if w126pct(v) != s {
		return "", al.Reject(al.Invalid)
	}
	return v, nil
}

var w126tokenRE = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_~|\x60-]+$")

func w126atomToken(s, loc, forbid string) (string, error) {
	if loc != "query" && s == "" || forbid != "" && strings.Contains(s, forbid) || loc == "path" && (s == "." || s == ".." || strings.ContainsAny(s, "/\\")) {
		return "", al.Reject(al.Invalid)
	}
	if loc == "header" {
		if !w126tokenRE.MatchString(s) {
			return "", al.Reject(al.Invalid)
		}
		return s, nil
	}
	return w126pct(s), nil
}
func w126untoken(s, loc, forbid, k string) (any, error) {
	raw := s
	var e error
	if loc != "header" {
		raw, e = w126unpct(s)
		if e != nil {
			return nil, e
		}
	}
	enc, e := w126atomToken(raw, loc, forbid)
	if e != nil || enc != s {
		return nil, al.Reject(al.Invalid)
	}
	return w126parse(raw, k)
}
func w126forbid(r w126rule, loc string) string {
	if loc == "query" {
		if r.style == "spaceDelimited" {
			return " "
		}
		if r.style == "pipeDelimited" {
			return "|"
		}
	}
	if loc == "path" && r.style == "label" && r.explode {
		return "."
	}
	return ""
}
func w126tokens(r w126rule, v any, loc string) ([]string, error) {
	out := []string{}
	forbid := w126forbid(r, loc)
	one := func(v any, k string) (string, error) {
		s, e := w126scalar(v, k)
		if e != nil {
			return "", e
		}
		return w126atomToken(s, loc, forbid)
	}
	switch r.kind {
	case "scalar":
		x, e := one(v, r.item)
		if e != nil {
			return nil, e
		}
		out = append(out, x)
	case "array":
		a, e := w126arr(v, 64)
		if e != nil {
			return nil, e
		}
		if len(a) == 0 {
			return nil, al.Reject(al.Invalid)
		}
		for _, x := range a {
			s, e := one(x, r.item)
			if e != nil {
				return nil, e
			}
			out = append(out, s)
		}
	case "object":
		o, e := w126obj(v)
		if e != nil || len(o) != len(r.keys) {
			return nil, al.Reject(al.Invalid)
		}
		for _, k := range r.keys {
			x, ok := o[k]
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			s, e := one(x, r.fields[k])
			if e != nil {
				return nil, e
			}
			key, e := w126atomToken(k, loc, forbid)
			if e != nil {
				return nil, e
			}
			out = append(out, key, s)
		}
	}
	return out, nil
}
func w126unTokens(r w126rule, t []string, loc string) (any, error) {
	forbid := w126forbid(r, loc)
	switch r.kind {
	case "scalar":
		if len(t) != 1 {
			return nil, al.Reject(al.Invalid)
		}
		return w126untoken(t[0], loc, forbid, r.item)
	case "array":
		if len(t) == 0 {
			return nil, al.Reject(al.Invalid)
		}
		if len(t) > 64 {
			return nil, al.Reject(al.Limit)
		}
		out := make([]any, 0, len(t))
		for _, s := range t {
			v, e := w126untoken(s, loc, forbid, r.item)
			if e != nil {
				return nil, e
			}
			out = append(out, v)
		}
		return out, nil
	case "object":
		if len(t) != len(r.keys)*2 {
			return nil, al.Reject(al.Invalid)
		}
		o := al.Inputs{}
		for i := 0; i < len(t); i += 2 {
			k, e := w126untoken(t[i], loc, forbid, "string")
			if e != nil {
				return nil, e
			}
			s := k.(string)
			kind, ok := r.fields[s]
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			if _, dup := o[s]; dup {
				return nil, al.Reject(al.Conflict)
			}
			v, e := w126untoken(t[i+1], loc, forbid, kind)
			if e != nil {
				return nil, e
			}
			o[s] = v
		}
		return o, nil
	}
	return nil, al.Reject(al.Invalid)
}
func w126foot(r w126rule) []string {
	if r.kind == "object" && r.style == "form" && r.explode {
		return append([]string(nil), r.keys...)
	}
	if r.style == "deepObject" {
		a := []string{}
		for _, k := range r.keys {
			a = append(a, r.name+"["+k+"]")
		}
		return a
	}
	return []string{r.name}
}
func w126collisions(rs []w126rule) []any {
	owners := map[string][]string{}
	for _, r := range rs {
		for _, k := range w126foot(r) {
			owners[k] = append(owners[k], r.name)
		}
	}
	ks := make([]string, 0, len(owners))
	for k := range owners {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	out := []any{}
	for _, k := range ks {
		a := owners[k]
		if len(a) > 1 {
			sort.Strings(a)
			v := make([]any, len(a))
			for i, s := range a {
				v[i] = s
			}
			out = append(out, al.Inputs{"wire_name": k, "owners": v})
		}
	}
	return out
}
func w126queryWire(ctx context.Context, rs []w126rule, values al.Inputs) (string, error) {
	if len(values) > 32 {
		return "", al.Reject(al.Limit)
	}
	if len(w126collisions(rs)) > 0 {
		return "", al.Reject(al.Conflict)
	}
	allowed := map[string]bool{}
	parts := []string{}
	size := 0
	add := func(k string, s string) error {
		p := w126pct(k) + "=" + s
		size += len(p)
		if len(parts) > 0 {
			size++ // separator between pairs, not after the final pair
		}
		if size > 65536 {
			return al.Reject(al.Limit)
		}
		parts = append(parts, p)
		return nil
	}
	for _, r := range rs {
		if ctx.Err() != nil {
			return "", al.Reject(al.Canceled)
		}
		allowed[r.name] = true
		v, ok := values[r.name]
		if !ok {
			if r.required {
				return "", al.Reject(al.Invalid)
			}
			continue
		}
		t, e := w126tokens(r, v, "query")
		if e != nil {
			return "", e
		}
		switch {
		case r.style == "deepObject":
			for i := 0; i < len(t); i += 2 {
				if e = add(r.name+"["+r.keys[i/2]+"]", t[i+1]); e != nil {
					return "", e
				}
			}
		case r.kind == "object" && r.explode:
			for i := 0; i < len(t); i += 2 {
				if e = add(r.keys[i/2], t[i+1]); e != nil {
					return "", e
				}
			}
		case r.kind == "array" && r.explode:
			for _, s := range t {
				if e = add(r.name, s); e != nil {
					return "", e
				}
			}
		default:
			sep := ","
			if r.style == "spaceDelimited" {
				sep = "%20"
			}
			if r.style == "pipeDelimited" {
				sep = "%7C"
			}
			if e = add(r.name, strings.Join(t, sep)); e != nil {
				return "", e
			}
		}
	}
	for k := range values {
		if !allowed[k] {
			return "", al.Reject(al.Invalid)
		}
	}
	return strings.Join(parts, "&"), nil
}
func w126queryBind(ctx context.Context, rs []w126rule, wire string) (al.Inputs, error) {
	if len(wire) > 65536 {
		return nil, al.Reject(al.Limit)
	}
	if len(w126collisions(rs)) > 0 {
		return nil, al.Reject(al.Conflict)
	}
	groups := map[string][]string{}
	allowed := map[string]bool{}
	for _, r := range rs {
		for _, k := range w126foot(r) {
			allowed[w126pct(k)] = true
		}
	}
	if wire != "" {
		parts := strings.SplitN(wire, "&", 2049)
		if len(parts) > 2048 {
			return nil, al.Reject(al.Limit)
		}
		for _, p := range parts {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			k, v, ok := strings.Cut(p, "=")
			if !ok || !allowed[k] || strings.Contains(v, "=") {
				return nil, al.Reject(al.Invalid)
			}
			groups[k] = append(groups[k], v)
		}
	}
	out := al.Inputs{}
	for _, r := range rs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		foot := w126foot(r)
		t := []string{}
		present := false
		if r.kind == "object" && (r.explode || r.style == "deepObject") {
			for _, k := range foot {
				if len(groups[w126pct(k)]) > 0 {
					present = true
				}
			}
			if present {
				for i, k := range foot {
					g := groups[w126pct(k)]
					if len(g) != 1 {
						return nil, al.Reject(al.Invalid)
					}
					t = append(t, w126pct(r.keys[i]), g[0])
				}
			}
		} else {
			g := groups[w126pct(r.name)]
			present = len(g) > 0
			if present {
				if r.kind == "array" && r.explode {
					t = append(t, g...)
				} else {
					if len(g) != 1 {
						return nil, al.Reject(al.Invalid)
					}
					sep := ","
					if r.style == "spaceDelimited" {
						sep = "%20"
					}
					if r.style == "pipeDelimited" {
						sep = "%7C"
					}
					t = strings.SplitN(g[0], sep, 65)
				}
			}
		}
		if !present {
			if r.required {
				return nil, al.Reject(al.Invalid)
			}
			continue
		}
		v, e := w126unTokens(r, t, "query")
		if e != nil {
			return nil, e
		}
		out[r.name] = v
	}
	canonical, e := w126queryWire(ctx, rs, out)
	if e != nil {
		return nil, e
	}
	if canonical != wire {
		return nil, al.Reject(al.Invalid)
	}
	return out, nil
}
func w126EncodeQuery(ctx context.Context, i al.Inputs) (any, error) {
	if e := w126start(ctx, i, 2); e != nil {
		return nil, e
	}
	rs, e := w126rules(ctx, i["rules"])
	if e != nil {
		return nil, e
	}
	v, e := w126obj(i["values"])
	if e != nil {
		return nil, e
	}
	s, e := w126queryWire(ctx, rs, v)
	if e != nil {
		return nil, e
	}
	return wave12Finish(ctx, al.Inputs{"wire": s})
}
func w126BindQuery(ctx context.Context, i al.Inputs) (any, error) {
	if e := w126start(ctx, i, 2); e != nil {
		return nil, e
	}
	rs, e := w126rules(ctx, i["rules"])
	if e != nil {
		return nil, e
	}
	wire, e := w126str(i["wire"], 65536)
	if e != nil {
		return nil, e
	}
	v, e := w126queryBind(ctx, rs, wire)
	if e != nil {
		return nil, e
	}
	return wave12Finish(ctx, al.Inputs{"values": v})
}
func w126Collision(ctx context.Context, i al.Inputs) (any, error) {
	if e := w126start(ctx, i, 1); e != nil {
		return nil, e
	}
	rs, e := w126rules(ctx, i["rules"])
	if e != nil {
		return nil, e
	}
	v := w126collisions(rs)
	return wave12Finish(ctx, al.Inputs{"unambiguous": len(v) == 0, "collisions": v})
}
func w126pairJoin(t []string, sep string) string {
	p := []string{}
	for i := 0; i < len(t); i += 2 {
		p = append(p, t[i]+"="+t[i+1])
	}
	return strings.Join(p, sep)
}
func w126pairSplit(s, sep string) ([]string, error) {
	p := strings.SplitN(s, sep, 33)
	if len(p) > 32 {
		return nil, al.Reject(al.Limit)
	}
	t := []string{}
	for _, v := range p {
		k, x, ok := strings.Cut(v, "=")
		if !ok || strings.Contains(x, "=") {
			return nil, al.Reject(al.Invalid)
		}
		t = append(t, k, x)
	}
	return t, nil
}
func w126singleWire(r w126rule, v any, loc string) (string, error) {
	t, e := w126tokens(r, v, loc)
	if e != nil {
		return "", e
	}
	s := ""
	if r.style == "matrix" {
		switch {
		case r.kind == "array" && r.explode:
			p := []string{}
			for _, v := range t {
				p = append(p, w126pct(r.name)+"="+v)
			}
			s = ";" + strings.Join(p, ";")
		case r.kind == "object" && r.explode:
			s = ";" + w126pairJoin(t, ";")
		default:
			s = ";" + w126pct(r.name) + "=" + strings.Join(t, ",")
		}
	} else {
		sep := ","
		prefix := ""
		if r.style == "label" {
			prefix = "."
			if r.explode {
				sep = "."
			}
		}
		if r.kind == "object" && r.explode {
			s = prefix + w126pairJoin(t, sep)
		} else {
			s = prefix + strings.Join(t, sep)
		}
	}
	if len(s) > 65536 {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}
func w126singleBind(r w126rule, s, loc string) (any, error) {
	if len(s) > 65536 {
		return nil, al.Reject(al.Limit)
	}
	t := []string{}
	var e error
	if r.style == "matrix" {
		if !strings.HasPrefix(s, ";") {
			return nil, al.Reject(al.Invalid)
		}
		body := s[1:]
		switch {
		case r.kind == "object" && r.explode:
			t, e = w126pairSplit(body, ";")
		case r.kind == "array" && r.explode:
			for _, v := range strings.SplitN(body, ";", 65) {
				k, x, ok := strings.Cut(v, "=")
				if !ok || k != w126pct(r.name) || strings.Contains(x, "=") {
					return nil, al.Reject(al.Invalid)
				}
				t = append(t, x)
			}
		default:
			k, x, ok := strings.Cut(body, "=")
			if !ok || k != w126pct(r.name) || strings.Contains(x, "=") || strings.Contains(x, ";") {
				return nil, al.Reject(al.Invalid)
			}
			t = strings.SplitN(x, ",", 65)
		}
	} else {
		body := s
		sep := ","
		if r.style == "label" {
			if !strings.HasPrefix(s, ".") {
				return nil, al.Reject(al.Invalid)
			}
			body = s[1:]
			if r.explode {
				sep = "."
			}
		}
		if r.kind == "object" && r.explode {
			t, e = w126pairSplit(body, sep)
		} else {
			t = strings.SplitN(body, sep, 65)
		}
	}
	if e != nil {
		return nil, e
	}
	v, e := w126unTokens(r, t, loc)
	if e != nil {
		return nil, e
	}
	canonical, e := w126singleWire(r, v, loc)
	if e != nil {
		return nil, e
	}
	if canonical != s {
		return nil, al.Reject(al.Invalid)
	}
	return v, nil
}
func w126singleEncodeOp(ctx context.Context, i al.Inputs, loc string) (any, error) {
	if e := w126start(ctx, i, 2); e != nil {
		return nil, e
	}
	r, e := w126ruleRead(i["rule"], loc)
	if e != nil {
		return nil, e
	}
	v, e := w126obj(i["input"])
	if e != nil || len(v) != 1 {
		return w126err(al.Invalid)
	}
	x, ok := v["value"]
	if !ok {
		return w126err(al.Invalid)
	}
	s, e := w126singleWire(r, x, loc)
	if e != nil {
		return nil, e
	}
	return wave12Finish(ctx, al.Inputs{"wire": s})
}
func w126singleBindOp(ctx context.Context, i al.Inputs, loc string) (any, error) {
	if e := w126start(ctx, i, 2); e != nil {
		return nil, e
	}
	r, e := w126ruleRead(i["rule"], loc)
	if e != nil {
		return nil, e
	}
	s, e := w126str(i["wire"], 65536)
	if e != nil {
		return nil, e
	}
	v, e := w126singleBind(r, s, loc)
	if e != nil {
		return nil, e
	}
	return wave12Finish(ctx, al.Inputs{"value": v})
}
func w126EncodePath(c context.Context, i al.Inputs) (any, error) {
	return w126singleEncodeOp(c, i, "path")
}
func w126BindPath(c context.Context, i al.Inputs) (any, error) { return w126singleBindOp(c, i, "path") }
func w126EncodeHeader(c context.Context, i al.Inputs) (any, error) {
	return w126singleEncodeOp(c, i, "header")
}
func w126BindHeader(c context.Context, i al.Inputs) (any, error) {
	return w126singleBindOp(c, i, "header")
}

func w126Compare(ctx context.Context, i al.Inputs) (any, error) {
	if e := w126start(ctx, i, 3); e != nil {
		return nil, e
	}
	b, e := w126rules(ctx, i["before"])
	if e != nil {
		return nil, e
	}
	a, e := w126rules(ctx, i["after"])
	if e != nil {
		return nil, e
	}
	if len(w126collisions(a))+len(w126collisions(b)) > 0 {
		return w126err(al.Conflict)
	}
	witnesses, e := w126arr(i["witnesses"], 64)
	if e != nil {
		return nil, e
	}
	out := []any{}
	var bN, aN, bOK, aOK int64
	totalBytes := 2
	for n, raw := range witnesses {
		if ctx.Err() != nil {
			return w126err(al.Canceled)
		}
		v, e := w126obj(raw)
		if e != nil {
			return nil, e
		}
		bw, be := w126queryWire(ctx, b, v)
		aw, ae := w126queryWire(ctx, a, v)
		for _, e := range []error{be, ae} {
			if e != nil && al.CodeOf(e) != al.Invalid {
				return nil, e
			}
		}
		row := al.Inputs{"ordinal": int64(n), "before_wire": nil, "after_wire": nil, "before_to_after": nil, "after_to_before": nil, "same_wire": nil}
		if be == nil {
			bN++
			row["before_wire"] = bw
			got, err := w126queryBind(ctx, a, bw)
			if err != nil && al.CodeOf(err) != al.Invalid && al.CodeOf(err) != al.Conflict {
				return nil, err
			}
			ok := err == nil && reflect.DeepEqual(got, v)
			row["before_to_after"] = ok
			if ok {
				bOK++
			}
		}
		if ae == nil {
			aN++
			row["after_wire"] = aw
			got, err := w126queryBind(ctx, b, aw)
			if err != nil && al.CodeOf(err) != al.Invalid && al.CodeOf(err) != al.Conflict {
				return nil, err
			}
			ok := err == nil && reflect.DeepEqual(got, v)
			row["after_to_before"] = ok
			if ok {
				aOK++
			}
		}
		if be == nil && ae == nil {
			row["same_wire"] = bw == aw
		}
		rawRow, e := json.Marshal(row)
		if e != nil {
			return w126err(al.Invalid)
		}
		totalBytes += len(rawRow) + 1
		if totalBytes > 1<<20 {
			return w126err(al.Limit)
		}
		out = append(out, row)
	}
	var bAll, aAll any
	if bN > 0 {
		bAll = bN == bOK
	}
	if aN > 0 {
		aAll = aN == aOK
	}
	return wave12Finish(ctx, al.Inputs{"witnesses": out, "before_admitted": bN, "after_admitted": aN, "before_to_after_count": bOK, "after_to_before_count": aOK, "all_before_to_after": bAll, "all_after_to_before": aAll})
}

// Saved link runtime expression profile. Components are inert typed values;
// no interpolation, URL creation, execution or network access.
func w126ptr(s string) ([]any, error) {
	if s == "" {
		return []any{}, nil
	}
	if !strings.HasPrefix(s, "/") {
		return nil, al.Reject(al.Invalid)
	}
	toks := strings.Split(s[1:], "/")
	if len(toks) > 16 {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	for _, t := range toks {
		var b strings.Builder
		for j := 0; j < len(t); j++ {
			if t[j] == '~' {
				if j+1 >= len(t) {
					return nil, al.Reject(al.Invalid)
				}
				j++
				if t[j] == '0' {
					b.WriteByte('~')
				} else if t[j] == '1' {
					b.WriteByte('/')
				} else {
					return nil, al.Reject(al.Invalid)
				}
			} else {
				b.WriteByte(t[j])
			}
		}
		v, e := w126str(b.String(), 256)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, nil
}
func w126lookup(v any, p []any) (any, bool) {
	for _, k := range p {
		switch x := v.(type) {
		case al.Inputs:
			s, ok := k.(string)
			if !ok {
				return nil, false
			}
			v, ok = x[s]
			if !ok {
				return nil, false
			}
		case []any:
			var n int64
			switch a := k.(type) {
			case int64:
				n = a
			case string:
				q, e := strconv.ParseInt(a, 10, 64)
				if e != nil || strconv.FormatInt(q, 10) != a {
					return nil, false
				}
				n = q
			default:
				return nil, false
			}
			if n < 0 || n >= int64(len(x)) {
				return nil, false
			}
			v = x[n]
		default:
			return nil, false
		}
	}
	return v, true
}
func w126tree(ctx context.Context, v any, depth int, n *int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if depth > 16 || *n >= 6144 {
		return al.Reject(al.Limit)
	}
	*n++
	switch q := v.(type) {
	case nil, bool, int64:
		return nil
	case string:
		_, e := w126str(q, 4096)
		return e
	case []any:
		if q == nil {
			return al.Reject(al.Invalid)
		}
		if len(q) > 256 {
			return al.Reject(al.Limit)
		}
		for _, x := range q {
			if e := w126tree(ctx, x, depth+1, n); e != nil {
				return e
			}
		}
	case al.Inputs:
		if q == nil {
			return al.Reject(al.Invalid)
		}
		if len(q) > 256 {
			return al.Reject(al.Limit)
		}
		for _, k := range w126keys(q) {
			if _, e := w126str(k, 256); e != nil {
				return e
			}
			if e := w126tree(ctx, q[k], depth+1, n); e != nil {
				return e
			}
		}
	default:
		return al.Reject(al.Invalid)
	}
	return nil
}
func w126Expression(ctx context.Context, i al.Inputs) (any, error) {
	if e := w126start(ctx, i, 2); e != nil {
		return nil, e
	}
	if e := wave12Cap(i); e != nil {
		return nil, e
	}
	treeNodes := 0
	if e := w126tree(ctx, i["exchange"], 0, &treeNodes); e != nil {
		return nil, e
	}
	ex, e := w126obj(i["exchange"])
	if e != nil || len(ex) != 2 {
		return w126err(al.Invalid)
	}
	req, e := w126obj(ex["request"])
	if e != nil {
		return nil, e
	}
	res, e := w126obj(ex["response"])
	if e != nil {
		return nil, e
	}
	allowed := func(o al.Inputs, a ...string) bool {
		m := map[string]bool{}
		for _, k := range a {
			m[k] = true
		}
		for k := range o {
			if !m[k] {
				return false
			}
		}
		return true
	}
	if !allowed(req, "path", "query", "header", "body", "method") || !allowed(res, "header", "body", "status") {
		return w126err(al.Invalid)
	}
	for _, p := range []struct {
		o al.Inputs
		k string
	}{{req, "path"}, {req, "query"}, {req, "header"}, {res, "header"}} {
		if v, ok := p.o[p.k]; ok {
			m, e := w126obj(v)
			if e != nil {
				return nil, e
			}
			if len(m) > 128 {
				return w126err(al.Limit)
			}
			if p.k == "header" {
				for k := range m {
					if k != strings.ToLower(k) || !w126tokenRE.MatchString(k) {
						return w126err(al.Invalid)
					}
				}
			}
		}
	}
	if v, ok := req["method"]; ok {
		m, e := w126str(v, 16)
		if e != nil || !regexp.MustCompile(`^[A-Z]+$`).MatchString(m) {
			return w126err(al.Invalid)
		}
	}
	if v, ok := res["status"]; ok {
		n, ok := v.(int64)
		if !ok || n < 100 || n > 599 {
			return w126err(al.Invalid)
		}
	}
	expr, e := w126str(i["expression"], 1024)
	if e != nil {
		return nil, e
	}
	var val any
	found := false
	switch expr {
	case "$method":
		val, found = req["method"]
	case "$statusCode":
		val, found = res["status"]
	default:
		done := false
		for _, p := range []struct {
			prefix string
			o      al.Inputs
			key    string
		}{{"$request.body#", req, "body"}, {"$response.body#", res, "body"}} {
			if strings.HasPrefix(expr, p.prefix) {
				ptr, e := w126ptr(strings.TrimPrefix(expr, p.prefix))
				if e != nil {
					return nil, e
				}
				v, ok := p.o[p.key]
				if ok {
					val, found = w126lookup(v, ptr)
				}
				done = true
				break
			}
		}
		if !done {
			for _, p := range []struct {
				prefix string
				o      al.Inputs
				key    string
			}{{"$request.path.", req, "path"}, {"$request.query.", req, "query"}, {"$request.header.", req, "header"}, {"$response.header.", res, "header"}} {
				if strings.HasPrefix(expr, p.prefix) {
					name := strings.TrimPrefix(expr, p.prefix)
					if p.key == "header" {
						if _, e := w126str(name, 256); e != nil {
							return nil, e
						}
						if name != strings.ToLower(name) || !w126tokenRE.MatchString(name) {
							return w126err(al.Invalid)
						}
					} else if _, e := w126name(name); e != nil {
						return nil, e
					}
					if o, ok := p.o[p.key].(al.Inputs); ok {
						val, found = o[name]
					}
					done = true
					break
				}
			}
		}
		if !done {
			return w126err(al.Invalid)
		}
	}
	return wave12Finish(ctx, al.Inputs{"found": found, "value": val})
}

// Explicit finite GraphQL-like input subset: no schema references, execution,
// resolver behavior, custom scalar, coercion beyond the listed contracts.
type w126gType struct {
	kind, scalar string
	nullable     bool
	enums        map[string]bool
	element      *w126gType
	fields       map[string]w126gField
	keys         []string
}
type w126gField struct {
	typ        *w126gType
	hasDefault bool
	def        any
}

func w126gTypeRead(ctx context.Context, raw any, depth int, nodes *int) (*w126gType, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if depth > 8 || *nodes >= 128 {
		return nil, al.Reject(al.Limit)
	}
	*nodes++
	o, e := w126obj(raw)
	if e != nil {
		return nil, e
	}
	kind, ok := o["kind"].(string)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	nullable, ok := o["nullable"].(bool)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	t := &w126gType{kind: kind, nullable: nullable}
	switch kind {
	case "scalar":
		if len(o) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		s, ok := o["scalar"].(string)
		if !ok || s != "Int" && s != "Boolean" && s != "String" && s != "ID" {
			return nil, al.Reject(al.Invalid)
		}
		t.scalar = s
	case "enum":
		if len(o) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		a, e := w126arr(o["values"], 64)
		if e != nil {
			return nil, e
		}
		if len(a) == 0 {
			return nil, al.Reject(al.Invalid)
		}
		t.enums = map[string]bool{}
		for _, v := range a {
			s, e := w126name(v)
			if e != nil {
				return nil, e
			}
			if s == "true" || s == "false" || s == "null" {
				return nil, al.Reject(al.Invalid)
			}
			if t.enums[s] {
				return nil, al.Reject(al.Conflict)
			}
			t.enums[s] = true
		}
	case "list":
		if len(o) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		q, e := w126gTypeRead(ctx, o["element"], depth+1, nodes)
		if e != nil {
			return nil, e
		}
		t.element = q
	case "object":
		if len(o) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		m, e := w126obj(o["fields"])
		if e != nil {
			return nil, e
		}
		if len(m) > 32 {
			return nil, al.Reject(al.Limit)
		}
		t.fields = map[string]w126gField{}
		t.keys = w126keys(m)
		for _, k := range t.keys {
			if _, e = w126name(k); e != nil {
				return nil, e
			}
			f, e := w126obj(m[k])
			if e != nil || len(f) < 1 || len(f) > 2 {
				return nil, al.Reject(al.Invalid)
			}
			raw, ok := f["type"]
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			q, e := w126gTypeRead(ctx, raw, depth+1, nodes)
			if e != nil {
				return nil, e
			}
			d, has := f["default"]
			if len(f) == 2 && !has {
				return nil, al.Reject(al.Invalid)
			}
			t.fields[k] = w126gField{q, has, d}
		}
	default:
		return nil, al.Reject(al.Invalid)
	}
	return t, nil
}

type w126gTrace struct {
	defaulted, singletons []any
	nodes                 int
}

func w126joinPtr(p, k string) string {
	return p + "/" + strings.ReplaceAll(strings.ReplaceAll(k, "~", "~0"), "/", "~1")
}
func w126gCoerce(ctx context.Context, t *w126gType, v any, path string, trace *w126gTrace) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if trace.nodes >= 4096 {
		return nil, al.Reject(al.Limit)
	}
	trace.nodes++
	if v == nil {
		if t.nullable {
			return nil, nil
		}
		return nil, al.Reject(al.Invalid)
	}
	switch t.kind {
	case "scalar":
		switch t.scalar {
		case "Int":
			if n, ok := v.(int64); ok && n >= -2147483648 && n <= 2147483647 {
				return n, nil
			}
		case "Boolean":
			if x, ok := v.(bool); ok {
				return x, nil
			}
		case "String":
			return w126str(v, 256)
		case "ID":
			if n, ok := v.(int64); ok {
				return strconv.FormatInt(n, 10), nil
			}
			return w126str(v, 256)
		}
	case "enum":
		if s, ok := v.(string); ok && t.enums[s] {
			return s, nil
		}
	case "list":
		a, ok := v.([]any)
		if !ok {
			a = []any{v}
			trace.singletons = append(trace.singletons, path)
		}
		if a == nil {
			return nil, al.Reject(al.Invalid)
		}
		if len(a) > 64 {
			return nil, al.Reject(al.Limit)
		}
		out := make([]any, 0, len(a))
		for i, x := range a {
			q, e := w126gCoerce(ctx, t.element, x, w126joinPtr(path, strconv.Itoa(i)), trace)
			if e != nil {
				return nil, e
			}
			out = append(out, q)
		}
		return out, nil
	case "object":
		o, e := w126obj(v)
		if e != nil {
			return nil, e
		}
		if len(o) > 32 {
			return nil, al.Reject(al.Limit)
		}
		for k := range o {
			if _, ok := t.fields[k]; !ok {
				return nil, al.Reject(al.Invalid)
			}
		}
		out := al.Inputs{}
		for _, k := range t.keys {
			f := t.fields[k]
			v, ok := o[k]
			p := w126joinPtr(path, k)
			if !ok {
				if f.hasDefault {
					v = f.def
					trace.defaulted = append(trace.defaulted, p)
				} else if f.typ.nullable {
					continue
				} else {
					return nil, al.Reject(al.Invalid)
				}
			}
			x, e := w126gCoerce(ctx, f.typ, v, p, trace)
			if e != nil {
				return nil, e
			}
			out[k] = x
		}
		return out, nil
	}
	return nil, al.Reject(al.Invalid)
}
func w126gDefaults(ctx context.Context, t *w126gType, trace *w126gTrace) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if t.kind == "list" {
		return w126gDefaults(ctx, t.element, trace)
	}
	if t.kind == "object" {
		for _, k := range t.keys {
			f := t.fields[k]
			if e := w126gDefaults(ctx, f.typ, trace); e != nil {
				return e
			}
			if f.hasDefault {
				if _, e := w126gCoerce(ctx, f.typ, f.def, "", trace); e != nil {
					return e
				}
			}
		}
	}
	return nil
}
func w126GraphInput(ctx context.Context, i al.Inputs) (any, error) {
	if e := w126start(ctx, i, 2); e != nil {
		return nil, e
	}
	if e := wave12Cap(i); e != nil {
		return nil, e
	}
	n := 0
	t, e := w126gTypeRead(ctx, i["schema"], 0, &n)
	if e != nil {
		return nil, e
	}
	if t.kind != "object" || t.nullable {
		return w126err(al.Invalid)
	}
	if e = w126gDefaults(ctx, t, &w126gTrace{}); e != nil {
		return nil, e
	}
	trace := &w126gTrace{defaulted: []any{}, singletons: []any{}}
	v, e := w126gCoerce(ctx, t, i["values"], "", trace)
	if e != nil {
		return nil, e
	}
	return wave12Finish(ctx, al.Inputs{"values": v, "defaulted_paths": trace.defaulted, "singleton_paths": trace.singletons})
}

// Concrete declared response paths. Root [] is explicitly nullable. A missing
// ancestor is not assumed null, and an observed null ancestor is evidence
// consistent with bubbling, not proof of which resolver/error caused it.
func w126gPath(v any) ([]any, error) {
	a, e := w126arr(v, 16)
	if e != nil {
		return nil, e
	}
	for _, k := range a {
		switch q := k.(type) {
		case string:
			if _, e := w126name(q); e != nil {
				return nil, e
			}
		case int64:
			if q < 0 {
				return nil, al.Reject(al.Invalid)
			}
			if q > 4095 {
				return nil, al.Reject(al.Limit)
			}
		default:
			return nil, al.Reject(al.Invalid)
		}
	}
	return a, nil
}
func w126gPathKey(p []any) string { b, _ := json.Marshal(p); return string(b) }
func w126GraphNull(ctx context.Context, i al.Inputs) (any, error) {
	if e := w126start(ctx, i, 3); e != nil {
		return nil, e
	}
	if e := wave12Cap(i); e != nil {
		return nil, e
	}
	ds, e := w126arr(i["declarations"], 256)
	if e != nil {
		return nil, e
	}
	errs, e := w126arr(i["error_paths"], 128)
	if e != nil {
		return nil, e
	}
	env, e := w126obj(i["envelope"])
	if e != nil || len(env) != 1 {
		return w126err(al.Invalid)
	}
	data, ok := env["data"]
	treeNodes := 0
	if e := w126tree(ctx, data, 0, &treeNodes); e != nil {
		return nil, e
	}
	if !ok {
		return w126err(al.Invalid)
	}
	if data != nil {
		if _, ok := data.(al.Inputs); !ok {
			return w126err(al.Invalid)
		}
	}
	nulls := map[string]bool{}
	paths := [][]any{}
	for _, raw := range ds {
		if ctx.Err() != nil {
			return w126err(al.Canceled)
		}
		o, e := w126obj(raw)
		if e != nil || len(o) != 2 {
			return w126err(al.Invalid)
		}
		p, e := w126gPath(o["path"])
		if e != nil {
			return nil, e
		}
		v, ok := o["nullable"].(bool)
		if !ok {
			return w126err(al.Invalid)
		}
		key := w126gPathKey(p)
		if _, dup := nulls[key]; dup {
			return w126err(al.Conflict)
		}
		nulls[key] = v
		paths = append(paths, p)
	}
	if !nulls["[]"] {
		return w126err(al.Invalid)
	}
	for _, p := range paths {
		if len(p) > 0 {
			if _, ok := nulls[w126gPathKey(p[:len(p)-1])]; !ok {
				return w126err(al.Invalid)
			}
		}
	}
	out := []any{}
	all := true
	for n, raw := range errs {
		if ctx.Err() != nil {
			return w126err(al.Canceled)
		}
		p, e := w126gPath(raw)
		if e != nil {
			return nil, e
		}
		if len(p) == 0 {
			return w126err(al.Invalid)
		}
		if _, ok := nulls[w126gPathKey(p)]; !ok {
			return w126err(al.Invalid)
		}
		at := len(p)
		for !nulls[w126gPathKey(p[:at])] {
			at--
		}
		target := p[:at]
		status := "missing"
		var observedAt any
		// Look for a null at the target or any ancestor; missing/shape mismatch
		// is not equivalent to null. Prefix evidence need not be attributable.
		for j := 0; j <= at; j++ {
			v, ok := w126lookup(data, p[:j])
			if !ok {
				break
			}
			if v == nil {
				status = "covered_by_null_ancestor"
				if j == at {
					status = "null_at_target"
				}
				observedAt = append([]any{}, p[:j]...)
				break
			}
			if j == at {
				status = "not_null"
			}
		}
		good := status == "null_at_target" || status == "covered_by_null_ancestor"
		all = all && good
		out = append(out, al.Inputs{"ordinal": int64(n), "error_path": p, "bubble_target": append([]any{}, target...), "observed_null_path": observedAt, "status": status, "consistent": good})
	}
	return wave12Finish(ctx, al.Inputs{"consistent": all, "errors": out})
}
