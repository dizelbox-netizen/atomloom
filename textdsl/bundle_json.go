package textdsl

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

// JSONDocument is the transport form for a full compiled bundle. Its
// entry is a regular schema-1 formula; definitions travel with it.
type JSONDocument struct {
	Schema      int                   `json:"schema"`
	Entry       json.RawMessage       `json:"entry"`
	Definitions map[string]al.Formula `json:"definitions"`
}

func (b Bundle) JSONDocument(entry *al.Plan) JSONDocument {
	defs := maps.Clone(b.Definitions)
	if defs == nil {
		defs = map[string]al.Formula{}
	}
	return JSONDocument{Schema: 1, Entry: json.RawMessage(entry.Canonical()), Definitions: defs}
}

// ParseBundleDocumentJSON recognizes the full bundle envelope. For ordinary
// formula JSON it returns recognized=false without changing the old parser.
func ParseBundleDocumentJSON(raw []byte) (bundle Bundle, recognized bool, err error) {
	if len(raw) > MaxBytes {
		return bundle, true, al.Reject(al.Limit)
	}
	val, e := al.Decode(raw)
	if e != nil {
		return bundle, false, nil
	}
	obj, ok := val.(al.Inputs)
	if !ok {
		return bundle, false, nil
	}
	_, entryPresent := obj["entry"]
	_, definitionsPresent := obj["definitions"]
	if !entryPresent && !definitionsPresent {
		return bundle, false, nil
	}
	defs, defsOK := obj["definitions"].(al.Inputs)
	entry, entryOK := obj["entry"].(al.Inputs)
	if len(obj) != 3 || obj["schema"] != int64(1) || !entryOK || !defsOK {
		return bundle, true, al.Reject(al.Invalid)
	}
	if len(defs) > 24 {
		return bundle, true, al.Reject(al.Limit)
	}
	decode := func(value any) (al.Formula, error) {
		data, e := json.Marshal(value)
		if e != nil {
			return al.Formula{}, al.Reject(al.Invalid)
		}
		return al.Parse(data)
	}
	main, e := decode(entry)
	if e != nil {
		return bundle, true, e
	}
	docs := map[string]al.Formula{}
	steps := len(main.Steps) + 1
	for _, key := range slices.Sorted(maps.Keys(defs)) {
		if !al.ValidOperationKey(key) {
			return bundle, true, al.Reject(al.Invalid)
		}
		f, e := decode(defs[key])
		if e != nil {
			return bundle, true, fmt.Errorf("definition %s: %w", key, e)
		}
		steps += len(f.Steps) + 1
		if steps > 1024 {
			return bundle, true, al.Reject(al.Limit)
		}
		docs[key] = f
	}
	return Bundle{Entry: main, Definitions: docs}, true, nil
}

// CompileDocumentJSON preserves the old formula format and also accepts
// the bundle envelope. The compiler remains the only source of authority.
func CompileDocumentJSON(raw []byte, c al.Compiler) (*al.Plan, error) {
	b, bundle, e := ParseBundleDocumentJSON(raw)
	if e != nil {
		return nil, e
	}
	if !bundle {
		return c.CompileJSON(raw)
	}
	return b.Compile(c)
}

// IsTextDocument reports whether a document begins with the text DSL
// marker. It does not validate the document.
func IsTextDocument(raw []byte) bool {
	p := parser{b: raw}
	return p.word("loom") == nil
}

// CompileWorkflowDocument accepts the stock textual and JSON formula formats.
// The caller's compiler remains responsible for atom versions and effects.
func CompileWorkflowDocument(raw []byte, c al.Compiler) (*al.Plan, error) {
	if len(raw) > MaxBytes {
		return nil, al.Reject(al.Limit)
	}
	if !IsTextDocument(raw) {
		return CompileDocumentJSON(raw, c)
	}
	if IsBundle(raw) {
		b, err := ParseBundle(raw)
		if err != nil {
			return nil, err
		}
		return b.Compile(c)
	}
	f, err := Parse(raw)
	if err != nil {
		return nil, err
	}
	return c.Compile(f)
}
