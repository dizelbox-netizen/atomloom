package textdsl

import al "github.com/dizelbox-netizen/atomloom"

// RewireLetOperation replaces one exact operation token in an ordinary let.
// The caller must compile both plans to verify policy and contract.
func RewireLetOperation(raw []byte, step, previous, next string) ([]byte, error) {
	if !validRenameName(step) || !al.ValidOperationKey(previous) || !al.ValidOperationKey(next) || previous == next {
		return nil, al.Reject(al.Invalid)
	}
	declarations, err := Declarations(raw)
	if err != nil {
		return nil, err
	}
	for _, d := range declarations {
		if d.Keyword != "let" || d.Name != step {
			continue
		}
		p := parser{b: raw[d.Start:d.End]}
		if err := p.word("let"); err != nil {
			return nil, err
		}
		key, err := p.name()
		if err != nil || key != step {
			return nil, al.Reject(al.Invalid)
		}
		if err := p.need('='); err != nil {
			return nil, err
		}
		p.skip()
		left := d.Start + p.i
		got, err := p.operation()
		if err != nil || got != previous {
			return nil, al.Reject(al.Conflict)
		}
		right := d.Start + p.i
		out := make([]byte, 0, len(raw)-right+left+len(next))
		out = append(out, raw[:left]...)
		out = append(out, next...)
		out = append(out, raw[right:]...)
		if _, err := Parse(out); err != nil {
			return nil, err
		}
		return out, nil
	}
	return nil, al.Reject(al.Invalid)
}
