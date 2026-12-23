package textdsl

import al "github.com/dizelbox-netizen/atomloom"

// LetArgumentRanges returns exact right-hand expression byte ranges for
// ordinary lets only. It reuses the formula and named-argument grammars;
// callers must qualify the expression and compile any edited result.
func LetArgumentRanges(raw []byte) (map[string]map[string][2]int, error) {
	declarations, err := Declarations(raw)
	if err != nil {
		return nil, err
	}
	out := map[string]map[string][2]int{}
	for _, d := range declarations {
		if d.Keyword != "let" {
			continue
		}
		p := parser{b: raw[d.Start:d.End]}
		if err := p.word("let"); err != nil {
			return nil, err
		}
		if name, err := p.name(); err != nil || name != d.Name {
			return nil, al.Reject(al.Invalid)
		}
		if err := p.need('='); err != nil {
			return nil, err
		}
		if _, err := p.operation(); err != nil {
			return nil, err
		}
		ports := map[string][2]int{}
		if _, err := p.namedArgsWithSpan(false, func(port string, start, end int) {
			ports[port] = [2]int{d.Start + start, d.Start + end}
		}); err != nil {
			return nil, err
		}
		out[d.Name] = ports
	}
	return out, nil
}
