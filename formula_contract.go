package atomloom

import (
	"maps"
	"math"
	"slices"
)

// FormulaContract describes the structural JSON boundary of a compiled plan.
// The runtime remains authoritative for JSON decoding, semantic and policy checks.
type FormulaContract struct {
	Version int    `json:"contract_version"`
	Name    string `json:"formula"`
	Hash    string `json:"plan_hash"`
	Inputs  Inputs `json:"input_schema"`
	Outputs Inputs `json:"output_schema"`
}

const jsonSchemaDialect202012 = "https://json-schema.org/draft/2020-12/schema"

func contractInteger() Inputs {
	return Inputs{"type": "integer", "minimum": int64(math.MinInt64), "maximum": int64(math.MaxInt64)}
}

func contractKind(k Kind) Inputs {
	switch k {
	case Int:
		return contractInteger()
	case Bool:
		return Inputs{"type": "boolean"}
	case String, Null, Array, Object:
		return Inputs{"type": string(k)}
	case Records:
		return Inputs{"type": "array", "items": Inputs{"type": "object"}}
	case Money:
		return Inputs{"type": "object", "required": []string{"currency", "minor"}, "additionalProperties": false,
			"properties": Inputs{"minor": contractInteger(), "currency": Inputs{"type": "string", "minLength": 3, "maxLength": 3, "pattern": "^[A-Z]{3}$"}}}
	default:
		// The compiler does not accept unknown kinds.
		return Inputs{"not": Inputs{}}
	}
}

func contractPorts(ports Ports) Inputs {
	names := append([]string{}, slices.Sorted(maps.Keys(ports))...)
	properties := Inputs{}
	for _, name := range names {
		properties[name] = contractKind(ports[name])
	}
	return Inputs{"$schema": jsonSchemaDialect202012, "type": "object", "required": names,
		"additionalProperties": false, "properties": properties}
}

// Contract inspects a compiled plan without calling any atom. Its schemas are
// independent copies and contain no formula literals, bound data or receipts.
func (p *Plan) Contract() FormulaContract {
	return FormulaContract{Version: 1, Name: p.Name(), Hash: p.Hash(), Inputs: contractPorts(p.doc.Inputs), Outputs: contractPorts(p.view.Outputs)}
}
