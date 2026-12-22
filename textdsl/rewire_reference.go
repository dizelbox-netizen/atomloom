package textdsl

import al "github.com/dizelbox-netizen/atomloom"

// RewireLetReference replaces one existing direct reference of an ordinary
// flat let, preserving all other source bytes. old and next are complete
// textual references ($inputs.NAME or $steps.NAME). The caller must compile
// both versions to validate types, dependency cycles and execution policy.
func RewireLetReference(raw []byte, step, port, old, next string) ([]byte, error) {
	return rewireStepReference(raw, "let", step, port, old, next)
}

// RewireTransformItemsReference changes only a TRANSFORM's existing direct
// items reference inside one textual formula. Callers must validate both plans.
func RewireTransformItemsReference(raw []byte, step, old, next string) ([]byte, error) {
	return rewireStepReference(raw, "transform", step, "items", old, next)
}

func rewireStepReference(raw []byte, keyword, step, port, old, next string) ([]byte, error) {
	if !validRenameName(step) || !validRenameName(port) || !validWireReference(old) || !validWireReference(next) || old == next {
		return nil, al.Reject(al.Invalid)
	}
	declarations, err := Declarations(raw)
	if err != nil {
		return nil, err
	}
	for _, d := range declarations {
		if d.Keyword != keyword || d.Name != step {
			continue
		}
		p := parser{b: raw[d.Start:d.End]}
		if err = p.word(keyword); err != nil {
			return nil, err
		}
		if name, e := p.name(); e != nil || name != step {
			return nil, al.Reject(al.Invalid)
		}
		if keyword == "let" {
			err = p.need('=')
		} else {
			err = p.word("then")
		}
		if err != nil {
			return nil, err
		}
		if _, err = p.operation(); err != nil {
			return nil, err
		}
		left, right := -1, -1
		_, err = p.namedArgsWithSpan(false, func(name string, start, end int) {
			if name == port && string(p.b[start:end]) == old {
				left, right = d.Start+start, d.Start+end
			}
		})
		if err != nil {
			return nil, err
		}
		if left < 0 {
			return nil, al.Reject(al.Invalid)
		}
		out := make([]byte, 0, len(raw)-right+left+len(next))
		out = append(out, raw[:left]...)
		out = append(out, next...)
		out = append(out, raw[right:]...)
		if _, err = Parse(out); err != nil {
			return nil, err
		}
		return out, nil
	}
	return nil, al.Reject(al.Invalid)
}

func validWireReference(raw string) bool {
	if len(raw) < 2 || len(raw) > 72 || raw[0] != '$' {
		return false
	}
	p := parser{b: []byte(raw)}
	_, err := p.expr()
	return err == nil && p.i == len(raw)
}
