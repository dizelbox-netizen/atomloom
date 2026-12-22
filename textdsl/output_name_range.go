package textdsl

import al "github.com/dizelbox-netizen/atomloom"

// OutputNameRanges returns name-token byte ranges, not the surrounding
// expression, comment or an equal identifier elsewhere in the source.
func OutputNameRanges(raw []byte) (map[string][2]int, error) {
	decl, err := Declarations(raw)
	if err != nil {
		return nil, err
	}
	out := make(map[string][2]int)
	for _, row := range decl {
		if row.Keyword != "output" {
			continue
		}
		p := parser{b: raw[row.Start:row.End]}
		if err := p.word("output"); err != nil {
			return nil, err
		}
		p.skip()
		start := p.i
		found, err := p.name()
		if err != nil || found != row.Name {
			return nil, al.Reject(al.Invalid)
		}
		out[found] = [2]int{row.Start + start, row.Start + p.i}
	}
	return out, nil
}
