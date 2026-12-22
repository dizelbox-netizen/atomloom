package textdsl

import al "github.com/dizelbox-netizen/atomloom"

// BundleDefinitionRange returns the exact half-open byte span from the def
// token through the closing brace, excluding surrounding comments/whitespace.
func BundleDefinitionRange(raw []byte, key string) (int, int, error) {
	b, err := ParseBundle(raw)
	if err != nil {
		return 0, 0, err
	}
	if !al.ValidOperationKey(key) {
		return 0, 0, al.Reject(al.Invalid)
	}
	p := parser{b: raw}
	if p.word("loom") != nil || p.word("bundle") != nil || p.need('1') != nil || p.need(';') != nil {
		return 0, 0, al.Reject(al.Invalid)
	}
	for _, decl := range b.Declarations {
		if decl.Key != key {
			p.i = decl.End + 1
			continue
		}
		p.skip()
		start := p.i
		if p.word("def") != nil {
			break
		}
		name, err := p.operation()
		if err != nil || name != key || p.need('{') != nil || p.i != decl.Start {
			break
		}
		return start, decl.End + 1, nil
	}
	return 0, 0, al.Reject(al.Invalid)
}
