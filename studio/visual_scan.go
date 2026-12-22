package studio

import (
	"encoding/json"
	"strconv"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

type visualScanBindings struct {
	Target       string `json:"target"`
	Items        string `json:"items"`
	StateInput   string `json:"state_input,omitempty"`
	StateLiteral string `json:"state_literal,omitempty"`
}

// describeVisualScan exposes only the restricted, lossless-value editing
// profile. The raw expression editor remains available for other SCAN steps.
func describeVisualScan(st al.Step, n al.Node, inputs al.Ports, syntax string) *visualScanBindings {
	if n.Control == nil || n.Control.Op != "scan" || len(n.Targets) != 1 || len(st.With) != 2 ||
		n.Atom.Output != al.Array || n.Atom.Inputs["state"] != al.Int || n.Atom.Inputs["items"] != al.Records || strings.Contains(syntax, "#") {
		return nil
	}
	t, ok := n.Targets["main"]
	if !ok || !authorPure(t) || t.Key() != st.Use {
		return nil
	}
	decode := func(expr al.Expr) al.Inputs {
		raw, e := json.Marshal(expr)
		if e != nil {
			return nil
		}
		value, e := al.Decode(raw)
		if e != nil {
			return nil
		}
		m, _ := value.(al.Inputs)
		return m
	}
	inputRef := func(m al.Inputs, kind al.Kind) string {
		ref, _ := m["ref"].(string)
		name, ok := strings.CutPrefix(ref, "inputs.")
		if !ok || len(m) != 1 || inputs[name] != kind {
			return ""
		}
		return name
	}
	items := inputRef(decode(st.With["items"]), al.Records)
	if items == "" {
		return nil
	}
	state := decode(st.With["state"])
	out := &visualScanBindings{Target: st.Use, Items: items, StateInput: inputRef(state, al.Int)}
	if out.StateInput != "" {
		return out
	}
	if value, ok := state["value"].(int64); ok && len(state) == 1 {
		out.StateLiteral = strconv.FormatInt(value, 10)
		return out
	}
	return nil
}
