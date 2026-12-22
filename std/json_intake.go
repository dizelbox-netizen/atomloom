package std

import (
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	jsonIntakeMaxInput  = 512 << 10
	jsonIntakeMaxOutput = 1 << 20
	jsonIntakeMaxDepth  = 48
	jsonIntakeMaxNodes  = 32768
)

type jsonIntakeShape struct {
	depth, objects, arrays, scalars int64
}

func registerJSONIntake(r *al.Registry) error {
	ports := al.Ports{"text": al.String}
	for _, op := range []struct {
		name string
		out  al.Kind
		run  handler
	}{
		{"json.decode_array", al.Array, jsonIntakeArray(al.Array)},
		{"json.decode_records", al.Records, jsonIntakeArray(al.Records)},
		{"json.inspect_document", al.Object, jsonIntakeInspect},
	} {
		if e := add(r, op.name, ports, op.out, op.run); e != nil {
			return e
		}
	}
	return nil
}

func (m *jsonIntakeShape) count(v any, depth int64) error {
	if depth > jsonIntakeMaxDepth || m.objects+m.arrays+m.scalars >= jsonIntakeMaxNodes {
		return al.Reject(al.Limit)
	}
	m.depth = max(m.depth, depth)
	switch x := v.(type) {
	case al.Inputs:
		m.objects++
		for _, child := range x {
			if e := m.count(child, depth+1); e != nil {
				return e
			}
		}
	case []any:
		m.arrays++
		for _, child := range x {
			if e := m.count(child, depth+1); e != nil {
				return e
			}
		}
	default:
		m.scalars++
	}
	return nil
}

func jsonIntakeRead(in al.Inputs) (any, jsonIntakeShape, error) {
	var shape jsonIntakeShape
	text := in["text"].(string)
	if len(text) > jsonIntakeMaxInput {
		return nil, shape, al.Reject(al.Limit)
	}
	v, e := al.Decode([]byte(text))
	if e != nil {
		return nil, shape, e
	}
	if e = shape.count(v, 1); e != nil {
		return nil, jsonIntakeShape{}, e
	}
	return v, shape, nil
}

func jsonIntakeInspect(in al.Inputs) (any, error) {
	v, m, e := jsonIntakeRead(in)
	if e != nil {
		return nil, e
	}
	return al.Inputs{"kind": string(al.KindOf(v)), "depth": m.depth, "objects": m.objects, "arrays": m.arrays, "scalars": m.scalars}, nil
}

func jsonIntakeArray(kind al.Kind) handler {
	return func(in al.Inputs) (any, error) {
		v, _, e := jsonIntakeRead(in)
		if e != nil {
			return nil, e
		}
		if !al.Matches(kind, v) {
			return nil, al.Reject(al.Invalid)
		}
		raw, e := json.Marshal(v)
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		if len(raw) > jsonIntakeMaxOutput {
			return nil, al.Reject(al.Limit)
		}
		return v, nil
	}
}
