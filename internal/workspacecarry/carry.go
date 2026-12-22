// Package workspacecarry checks a single typed carry without dispatch.
package workspacecarry

import (
	"encoding/json"
	"maps"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

const MaxInputs = 512 << 10

type Prepared struct {
	p       *al.Plan
	inputs  al.Inputs
	outputs al.Ports
	from    string
	to      string
}

// Prepare validates the prior approval-free pure plan and complete sample
// before a caller reads the result. It retains no path or provenance claims.
func Prepare(p *al.Plan, rawInputs, from, to string) (*Prepared, error) {
	if err := p.RequirePure(); err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	inputs, outputs := p.Inputs(), p.Outputs()
	kind, outputOK := outputs[from]
	target, inputOK := inputs[to]
	if !outputOK || !inputOK || kind != target ||
		(kind != al.Records && kind != al.Object && kind != al.Array) {
		return nil, al.Reject(al.Invalid)
	}
	if len(rawInputs) > MaxInputs {
		return nil, al.Reject(al.Limit)
	}
	bindings, err := decodeInputs(rawInputs)
	if err != nil {
		return nil, err
	}
	if err := p.ValidateInputs(bindings); err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	return &Prepared{p: p, inputs: bindings, outputs: outputs, from: from, to: to}, nil
}

// Carry validates the complete result and returns only the new compact sample.
func (p *Prepared) Carry(rawResult []byte) (string, error) {
	if p == nil || p.p == nil {
		return "", al.Reject(al.Invalid)
	}
	value, err := al.Decode(rawResult)
	if err != nil {
		return "", al.Reject(al.CodeOf(err))
	}
	result, ok := value.(al.Inputs)
	if !ok || len(result) != len(p.outputs) {
		return "", al.Reject(al.Invalid)
	}
	for name, kind := range p.outputs {
		got, found := result[name]
		if !found || !al.Matches(kind, got) {
			return "", al.Reject(al.Invalid)
		}
	}
	bindings := maps.Clone(p.inputs)
	bindings[p.to] = result[p.from]
	encoded, err := json.Marshal(bindings)
	if err != nil {
		return "", al.Reject(al.Invalid)
	}
	if len(encoded) > MaxInputs {
		return "", al.Reject(al.Limit)
	}
	decoded, err := decodeInputs(string(encoded))
	if err != nil {
		return "", err
	}
	if err := p.p.ValidateInputs(decoded); err != nil {
		return "", al.Reject(al.CodeOf(err))
	}
	return string(encoded), nil
}

func decodeInputs(raw string) (al.Inputs, error) {
	if strings.TrimSpace(raw) == "" {
		return al.Inputs{}, nil
	}
	value, err := al.Decode([]byte(raw))
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	inputs, ok := value.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	return inputs, nil
}
