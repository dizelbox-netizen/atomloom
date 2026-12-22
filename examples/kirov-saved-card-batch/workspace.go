package kirovsavedcardbatch

import (
	_ "embed"

	al "github.com/dizelbox-netizen/atomloom"
)

//go:embed kirov-saved-card-batch.workspace.json
var sampleWorkspace string

// Fixture supplies the detached authored source and the exact embedded
// synthetic inputs. A stale workspace may not replace its maintained source.
func Fixture() (string, string, error) {
	value, err := al.Decode([]byte(sampleWorkspace))
	if err != nil {
		return "", "", err
	}
	doc, ok := value.(al.Inputs)
	if !ok || len(doc) != 4 || doc["format"] != "atomloom.studio.workspace" || doc["version"] != int64(1) {
		return "", "", al.Reject(al.Invalid)
	}
	source, sourceOK := doc["formula"].(string)
	inputs, inputsOK := doc["inputs"].(string)
	if !sourceOK || !inputsOK || source == "" || inputs == "" {
		return "", "", al.Reject(al.Invalid)
	}
	emitted, err := Bundle()
	if err != nil {
		return "", "", err
	}
	if source != emitted {
		return "", "", al.Reject(al.Conflict)
	}
	return source, inputs, nil
}
