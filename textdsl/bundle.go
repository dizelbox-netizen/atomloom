package textdsl

import (
	"fmt"
	"maps"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

// BundleDeclaration is a byte range of a complete formula inside one document.
// A caller can edit or inspect a block without altering the others.
type BundleDeclaration struct {
	Key        string
	Start, End int
}

// Bundle contains an entry plan and versioned local formulas. They use the
// same resolution and effect policy as explicitly supplied compiler formulas.
type Bundle struct {
	Entry        al.Formula
	Definitions  map[string]al.Formula
	Declarations []BundleDeclaration
}

func IsBundle(raw []byte) bool {
	if len(raw) > MaxBytes {
		return false
	}
	p := parser{b: raw}
	return p.word("loom") == nil && p.word("bundle") == nil
}

// ParseBundle accepts:
//
//	loom bundle 1;
//	def local.step@1.0.0 { loom 1; formula step; ... }
//	entry { loom 1; formula main; ... }
//
// Braces, quotes and comments inside existing formulas observe their normal
// rules. No file imports or implicit namespace resolution are performed.
func ParseBundle(raw []byte) (Bundle, error) {
	var zero Bundle
	p := parser{b: raw}
	if len(raw) > MaxBytes {
		return zero, p.fail(al.Limit, "bundle exceeds size limit")
	}
	if e := p.word("loom"); e != nil {
		return zero, e
	}
	if e := p.word("bundle"); e != nil {
		return zero, e
	}
	if e := p.need('1'); e != nil {
		return zero, e
	}
	if e := p.need(';'); e != nil {
		return zero, e
	}
	result := Bundle{Definitions: map[string]al.Formula{}}
	entry := false
	steps := 0
	for {
		p.skip()
		if p.i == len(raw) {
			break
		}
		keyword, e := p.name()
		if e != nil {
			return zero, e
		}
		key := ""
		switch keyword {
		case "entry":
			if entry {
				return zero, p.fail(al.Conflict, "duplicate entry")
			}
			entry = true
		case "def":
			key, e = p.operation()
			if e != nil {
				return zero, e
			}
			if _, ok := result.Definitions[key]; ok {
				return zero, p.fail(al.Conflict, "duplicate local formula")
			}
			if len(result.Definitions) >= 24 {
				return zero, p.fail(al.Limit, "too many local formulas")
			}
		default:
			return zero, p.fail(al.Invalid, "expected entry or def")
		}
		if e = p.need('{'); e != nil {
			return zero, e
		}
		start := p.i
		end, e := p.bundleBody()
		if e != nil {
			return zero, e
		}
		f, e := Parse(raw[start:end])
		if e != nil {
			return zero, fmt.Errorf("bundle formula %q: %w", key, e)
		}
		steps += len(f.Steps) + 1
		if steps > 1024 {
			return zero, p.fail(al.Limit, "too many bundle steps")
		}
		if key == "" {
			result.Entry = f
		} else {
			result.Definitions[key] = f
		}
		result.Declarations = append(result.Declarations, BundleDeclaration{key, start, end})
	}
	if !entry {
		return zero, p.fail(al.Invalid, "entry formula required")
	}
	return result, nil
}

func (p *parser) bundleBody() (int, error) {
	depth := 1
	for p.i < len(p.b) {
		switch p.b[p.i] {
		case '"':
			p.i++
			for p.i < len(p.b) && p.b[p.i] != '"' {
				if p.b[p.i] == '\\' {
					p.i++
				}
				p.i++
			}
			if p.i >= len(p.b) {
				p.i = len(p.b)
				return 0, p.fail(al.Invalid, "unterminated string")
			}
		case '#':
			for p.i < len(p.b) && p.b[p.i] != '\n' {
				p.i++
			}
			continue
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				end := p.i
				p.i++
				return end, nil
			}
		}
		p.i++
	}
	return 0, p.fail(al.Invalid, "unterminated formula definition")
}

// Compiler returns a separate compiler namespace and rejects any shadowing of
// established atoms or local recipes. It does not change effect permissions.
func (b Bundle) Compiler(c al.Compiler) (al.Compiler, error) {
	copyFormulas := make(map[string]al.Formula, len(c.Formulas)+len(b.Definitions))
	maps.Copy(copyFormulas, c.Formulas)
	for _, key := range slices.Sorted(maps.Keys(b.Definitions)) {
		if _, present := copyFormulas[key]; present {
			return al.Compiler{}, al.Reject(al.Conflict)
		}
		if _, present := c.Atoms.Lookup(key); present {
			return al.Compiler{}, al.Reject(al.Conflict)
		}
		copyFormulas[key] = b.Definitions[key]
	}
	c.Formulas = copyFormulas
	return c, nil
}

func (b Bundle) Compile(c al.Compiler) (*al.Plan, error) {
	c, e := b.Compiler(c)
	if e != nil {
		return nil, e
	}
	// Validate unused definitions as well: no unresolved edges or denied
	// effects wait until an editor happens to connect the block.
	for _, key := range slices.Sorted(maps.Keys(b.Definitions)) {
		if _, e = c.Compile(b.Definitions[key]); e != nil {
			return nil, fmt.Errorf("definition %s: %w", key, e)
		}
	}
	return c.Compile(b.Entry)
}
