// Package kirovlocalreplay builds one editable local formula from the existing
// detached card parsers and the existing polygon reconciliation.
package kirovlocalreplay

import (
	_ "embed"
	"encoding/json"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	reconcile "github.com/dizelbox-netizen/atomloom/examples/kirov-observation-reconcile"
	replay "github.com/dizelbox-netizen/atomloom/examples/kirov-two-card-replay"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

const MaxSource = 32 << 10
const MaxInputs = 16 << 10

//go:embed entry.loom
var entry string

// Fixture assembles the reviewed declaration spans without changing any body,
// and combines the two synthetic presets without sending them through floats.
// Its caller compiles the resulting detached plan using the stock registry.
func Fixture() (string, string, error) {
	up, rawUp := replay.Fixture()
	down, rawDown := reconcile.Fixture()
	var source strings.Builder
	source.WriteString("loom bundle 1;\n")
	taken := map[string]bool{}
	for _, part := range []struct {
		source   string
		entryKey string
	}{
		{up, "local.kirov_parse_pair@1.0.0"},
		{down, "local.kirov_reconcile_pair@1.0.0"},
	} {
		bundle, err := textdsl.ParseBundle([]byte(part.source))
		if err != nil {
			return "", "", err
		}
		for _, declaration := range bundle.Declarations {
			key := declaration.Key
			if key == "" {
				key = part.entryKey
			}
			if taken[key] {
				return "", "", al.Reject(al.Conflict)
			}
			taken[key] = true
			source.WriteString("def " + key + " {")
			source.WriteString(part.source[declaration.Start:declaration.End])
			source.WriteString("}\n")
		}
	}
	source.WriteString("entry {")
	source.WriteString(entry)
	source.WriteString("}\n")
	if source.Len() > MaxSource {
		return "", "", al.Reject(al.Limit)
	}
	first, err := decodePreset(rawUp)
	if err != nil {
		return "", "", err
	}
	second, err := decodePreset(rawDown)
	if err != nil {
		return "", "", err
	}
	values := al.Inputs{}
	for _, key := range []string{"m2_url", "m2_html", "mir_url", "mir_html"} {
		values[key] = first[key]
	}
	for _, key := range []string{"previous", "polygon"} {
		values[key] = second[key]
	}
	inputs, err := json.MarshalIndent(values, "", "  ")
	if err != nil {
		return "", "", err
	}
	if len(inputs) > MaxInputs {
		return "", "", al.Reject(al.Limit)
	}
	return source.String(), string(inputs), nil
}

func decodePreset(raw string) (al.Inputs, error) {
	value, err := al.Decode([]byte(raw))
	if err != nil {
		return nil, err
	}
	inputs, ok := value.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	return inputs, nil
}
