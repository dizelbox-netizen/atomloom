package lab

import al "github.com/dizelbox-netizen/atomloom"

// DecodeDraftContract reads a strict contract from an AtomLoom-decoded JSON value.
func DecodeDraftContract(v any) (DraftContract, error) {
	var c DraftContract
	m, ok := v.(al.Inputs)
	if !ok || len(m) != 4 {
		return c, al.Reject(al.Invalid)
	}
	description, ok := m["description"].(string)
	if !ok {
		return c, al.Reject(al.Invalid)
	}
	ports := func(raw any) (al.Ports, bool) {
		o, ok := raw.(al.Inputs)
		if !ok {
			return nil, false
		}
		out := make(al.Ports, len(o))
		for key, val := range o {
			k, ok := val.(string)
			if !ok {
				return nil, false
			}
			out[key] = al.Kind(k)
		}
		return out, true
	}
	inputs, inOK := ports(m["inputs"])
	outputs, outOK := ports(m["outputs"])
	allow, allowOK := m["allow"].([]any)
	if !inOK || !outOK || !allowOK {
		return c, al.Reject(al.Invalid)
	}
	keys := make([]string, len(allow))
	for i, v := range allow {
		k, ok := v.(string)
		if !ok {
			return c, al.Reject(al.Invalid)
		}
		keys[i] = k
	}
	return DraftContract{Description: description, Inputs: inputs, Outputs: outputs, Allow: keys}, nil
}

// DecodeDraftCases reads strict oracle cases while preserving exact AtomLoom values.
func DecodeDraftCases(v any) ([]Scenario, error) {
	rows, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > MaxDraftCases {
		return nil, al.Reject(al.Limit)
	}
	if len(rows) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	out := make([]Scenario, 0, len(rows))
	for _, raw := range rows {
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		id, idOK := row["case_id"].(string)
		in, inOK := row["input"].(al.Inputs)
		expected, outOK := row["expected"].(al.Inputs)
		if !idOK || !inOK || !outOK {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, Scenario{Schema: 1, ID: id, Input: in, Expected: expected})
	}
	return out, nil
}
