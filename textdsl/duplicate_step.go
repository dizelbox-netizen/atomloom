package textdsl

import al "github.com/dizelbox-netizen/atomloom"

// DuplicatePlainStep appends a separate copy of a selected let in a flat
// document of only input, output and let statements. The original source
// remains a byte-identical prefix, even when it ends with a line comment.
// This is a syntax edit, not compilation, execution or equivalence checking.
func DuplicatePlainStep(raw []byte, old, new string) ([]byte, error) {
	if !validRenameName(old) || !validRenameName(new) || old == new {
		return nil, al.Reject(al.Invalid)
	}
	decl, e := Declarations(raw)
	if e != nil {
		return nil, e
	}
	var selected *Declaration
	for i, d := range decl {
		switch d.Keyword {
		case "let":
			if d.Name == new {
				return nil, al.Reject(al.Conflict)
			}
			if d.Name == old {
				selected = &decl[i]
			}
		case "input", "output":
		default:
			return nil, al.Reject(al.Denied)
		}
	}
	if selected == nil {
		return nil, al.Reject(al.Invalid)
	}
	if selected.Start < 0 || selected.End <= selected.Start || selected.End > len(raw) {
		return nil, al.Reject(al.Failed)
	}
	statement := raw[selected.Start:selected.End]
	p := parser{b: statement}
	if e := p.word("let"); e != nil {
		return nil, al.Reject(al.Failed)
	}
	p.skip()
	start := p.i
	name, e := p.name()
	if e != nil || name != old {
		return nil, al.Reject(al.Failed)
	}
	size := len(raw) + len(statement) - len(old) + len(new) + 2
	if size > MaxBytes {
		return nil, al.Reject(al.Limit)
	}
	out := make([]byte, 0, size)
	out = append(out, raw...)
	out = append(out, '\n')
	out = append(out, statement[:start]...)
	out = append(out, new...)
	out = append(out, statement[p.i:]...)
	out = append(out, '\n')
	if _, e = Parse(out); e != nil {
		return nil, e
	}
	return out, nil
}
