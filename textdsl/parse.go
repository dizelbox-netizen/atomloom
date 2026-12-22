// Package textdsl parses a textual representation of the existing formula AST.
package textdsl

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

// MaxBytes bounds both source and its JSON representation.
const MaxBytes = 1 << 20

type parser struct {
	b      []byte
	i      int
	rename *renameSpans
}

func (p *parser) fail(code al.Code, msg string) error {
	prefix := p.b[:p.i]
	return &al.Error{Code: code, Stage: "parse", Node: fmt.Sprintf("line %d, column %d", 1+bytes.Count(prefix, []byte{'\n'}), len(prefix)-bytes.LastIndexByte(prefix, '\n')), Message: msg}
}
func (p *parser) skip() {
	for p.i < len(p.b) {
		switch p.b[p.i] {
		case ' ', '\t', '\n', '\r':
			p.i++
		case '#':
			for p.i < len(p.b) && p.b[p.i] != '\n' {
				p.i++
			}
		default:
			return
		}
	}
}
func letter(c byte) bool    { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
func digit(c byte) bool     { return c >= '0' && c <= '9' }
func identByte(c byte) bool { return letter(c) || digit(c) || c == '_' || c == '-' }
func (p *parser) need(c byte) error {
	p.skip()
	if p.i == len(p.b) || p.b[p.i] != c {
		return p.fail(al.Invalid, fmt.Sprintf("expected %q", c))
	}
	p.i++
	return nil
}
func (p *parser) name() (string, error) {
	p.skip()
	a := p.i
	if a == len(p.b) || !letter(p.b[a]) {
		return "", p.fail(al.Invalid, "expected identifier")
	}
	for p.i < len(p.b) && identByte(p.b[p.i]) {
		p.i++
	}
	if p.i-a > 64 {
		return "", p.fail(al.Invalid, "identifier too long")
	}
	return string(p.b[a:p.i]), nil
}
func (p *parser) word(w string) error {
	n, e := p.name()
	if e != nil {
		return e
	}
	if n != w {
		return p.fail(al.Invalid, "expected "+w)
	}
	return nil
}
func (p *parser) operation() (string, error) {
	p.skip()
	a := p.i
	for p.i < len(p.b) {
		c := p.b[p.i]
		if !identByte(c) && c != '.' && c != '@' {
			break
		}
		p.i++
	}
	k := string(p.b[a:p.i])
	if !al.ValidOperationKey(k) {
		return "", p.fail(al.Version, "expected versioned operation")
	}
	return k, nil
}
func (p *parser) expr() (al.Expr, error) {
	p.skip()
	if p.i < len(p.b) && p.b[p.i] == '$' {
		p.i++
		start := p.i
		for p.i < len(p.b) && (identByte(p.b[p.i]) || p.b[p.i] == '.') {
			p.i++
		}
		scope, name, ok := strings.Cut(string(p.b[start:p.i]), ".")
		if !ok || (scope != "inputs" && scope != "steps") || len(name) == 0 || len(name) > 64 || !letter(name[0]) {
			return al.Expr{}, p.fail(al.Invalid, "invalid reference")
		}
		for i := range len(name) {
			if !identByte(name[i]) {
				return al.Expr{}, p.fail(al.Invalid, "invalid reference")
			}
		}
		p.rename.collect(scope, name, start+len(scope)+1, p.i)
		return al.Ref(scope + "." + name), nil
	}
	var raw json.RawMessage
	d := json.NewDecoder(bytes.NewReader(p.b[p.i:]))
	if d.Decode(&raw) != nil {
		return al.Expr{}, p.fail(al.Invalid, "expected JSON value or reference")
	}
	v, e := al.Decode(raw)
	if e != nil {
		return al.Expr{}, p.fail(al.CodeOf(e), "invalid JSON literal")
	}
	p.i += int(d.InputOffset())
	return al.Value(v), nil
}

// Parse translates textual DSL v1 into the exact same typed formula AST used by
// the JSON frontend. Compile the returned formula to validate the program.
func Parse(raw []byte) (al.Formula, error) {
	return parse(raw, nil, nil)
}

// Declaration identifies a top-level statement by its UTF-8 byte range,
// including the final semicolon but not surrounding whitespace or comments.
type Declaration struct {
	Keyword string
	Name    string
	Start   int
	End     int
}

// Declarations validates a document with the same parser as Parse.
func Declarations(raw []byte) ([]Declaration, error) {
	var declarations []Declaration
	_, err := parse(raw, &declarations, nil)
	if err != nil {
		return nil, err
	}
	return declarations, nil
}

func parse(raw []byte, declarations *[]Declaration, rename *renameSpans) (al.Formula, error) {
	p := parser{b: raw, rename: rename}
	var zero al.Formula
	if len(raw) > MaxBytes {
		return zero, p.fail(al.Limit, "document exceeds size limit")
	}
	if !utf8.Valid(raw) {
		for p.i < len(raw) {
			r, n := utf8.DecodeRune(raw[p.i:])
			if r == utf8.RuneError && n == 1 {
				break
			}
			p.i += n
		}
		return zero, p.fail(al.Invalid, "invalid UTF-8")
	}
	if e := p.word("loom"); e != nil {
		return zero, e
	}
	p.skip()
	if p.i == len(raw) || raw[p.i] != '1' || p.i+1 < len(raw) && identByte(raw[p.i+1]) {
		return zero, p.fail(al.Version, "expected version 1")
	}
	p.i++
	if e := p.need(';'); e != nil {
		return zero, e
	}
	if e := p.word("formula"); e != nil {
		return zero, e
	}
	name, e := p.name()
	if e != nil {
		return zero, e
	}
	if e = p.need(';'); e != nil {
		return zero, e
	}
	f := al.New(name, al.Ports{})
	seen := map[string]bool{}
	for {
		p.skip()
		if p.i == len(raw) {
			break
		}
		start := p.i
		keyword, e := p.name()
		if e != nil {
			return zero, e
		}
		p.skip()
		fieldStart := p.i
		field, e := p.name()
		if e != nil {
			return zero, e
		}
		switch keyword {
		case "input":
			rename.collect("inputs", field, fieldStart, p.i)
			if len(f.Inputs) >= 128 {
				return zero, p.fail(al.Limit, "too many inputs")
			}
			if _, ok := f.Inputs[field]; ok {
				return zero, p.fail(al.Invalid, "duplicate input")
			}
			if e = p.need(':'); e != nil {
				return zero, e
			}
			value, e := p.name()
			if e != nil {
				return zero, e
			}
			kind := al.Kind(value)
			switch kind {
			case al.Bool, al.String, al.Int, al.Object, al.Array, al.Records, al.Money, al.Null:
			default:
				return zero, p.fail(al.Invalid, "unknown input kind")
			}
			f.Inputs[field] = kind
		case "let", "if", "assert", "switch", "map", "parallel", "timeout", "retry", "fallback", "cache", "iterate", "attempt", "filter", "fold", "scan", "find", "transform":
			rename.collect("steps", field, fieldStart, p.i)
			if len(f.Steps) >= 1024 {
				return zero, p.fail(al.Limit, "too many steps")
			}
			if seen[field] {
				return zero, p.fail(al.Invalid, "duplicate step")
			}
			seen[field] = true
			rename.bindingStep(field)
			if e := p.step(&f, keyword, field); e != nil {
				return zero, e
			}
			if p.optionalWord("after") {
				var deps []string
				for {
					if len(deps) >= 1024 {
						return zero, p.fail(al.Limit, "too many dependencies")
					}
					p.skip()
					depStart := p.i
					dep, e := p.name()
					if e != nil {
						return zero, e
					}
					rename.collect("steps", dep, depStart, p.i)
					deps = append(deps, dep)
					if !p.at(',') {
						break
					}
					p.i++
				}
				f.Steps[len(f.Steps)-1].Depends = deps
			}
		case "output":
			if len(f.Outputs) >= 128 {
				return zero, p.fail(al.Limit, "too many outputs")
			}
			if _, ok := f.Outputs[field]; ok {
				return zero, p.fail(al.Invalid, "duplicate output")
			}
			if e = p.need('='); e != nil {
				return zero, e
			}
			value, e := p.expr()
			if e != nil {
				return zero, e
			}
			f.Outputs[field] = value
		default:
			return zero, p.fail(al.Invalid, "expected input, let, if, assert, switch, map, parallel, timeout, retry, fallback, cache, iterate, attempt, filter, fold, scan, find, transform or output declaration")
		}
		if e = p.need(';'); e != nil {
			return zero, e
		}
		if declarations != nil {
			*declarations = append(*declarations, Declaration{keyword, field, start, p.i})
		}
	}
	if len(f.Outputs) == 0 {
		return zero, p.fail(al.Invalid, "at least one output required")
	}
	encoded, e := json.Marshal(f)
	if e != nil {
		return zero, p.fail(al.Invalid, "cannot encode translated formula")
	}
	if len(encoded) > MaxBytes {
		return zero, p.fail(al.Limit, "translated JSON exceeds size limit")
	}
	if _, e = al.Parse(encoded); e != nil {
		return zero, p.fail(al.CodeOf(e), "translated formula invalid")
	}
	return f, nil
}
