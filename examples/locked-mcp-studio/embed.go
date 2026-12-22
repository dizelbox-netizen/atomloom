package lockedmcpstudio

import (
	_ "embed"
	"encoding/json"
)

//go:embed capacity.workspace.json
var workspace []byte

// Fixture returns the exact editable strings in the reviewed workspace. It
// does not install, start or configure an MCP tool.
func Fixture() (string, string) {
	var data struct {
		Format  string
		Version int
		Formula string
		Inputs  string
	}
	if err := json.Unmarshal(workspace, &data); err != nil || data.Format != "atomloom.studio.workspace" || data.Version != 1 {
		return "", ""
	}
	return data.Formula, data.Inputs
}
