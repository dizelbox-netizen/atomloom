package protocol

import al "github.com/dizelbox-netizen/atomloom"

// DecodeAtomSearchPayload uses the same compile-free pure filter for all
// protocol callers. No caller-provided flag can expose effectful atoms.
func DecodeAtomSearchPayload(payload al.Inputs) (al.AtomQuery, error) {
	q := al.AtomQuery{PureOnly: true, Inputs: al.Ports{}}
	for key, v := range payload {
		switch key {
		case "text", "output", "after":
			text, ok := v.(string)
			if !ok {
				return al.AtomQuery{}, al.Reject(al.Invalid)
			}
			switch key {
			case "text":
				q.Text = text
			case "output":
				q.Output = al.Kind(text)
			case "after":
				q.After = text
			}
		case "inputs":
			fields, ok := v.(al.Inputs)
			if !ok || len(fields) > 16 {
				return al.AtomQuery{}, al.Reject(al.Invalid)
			}
			for name, value := range fields {
				kind, ok := value.(string)
				if !ok || kind == "" {
					return al.AtomQuery{}, al.Reject(al.Invalid)
				}
				q.Inputs[name] = al.Kind(kind)
			}
		case "limit":
			n, ok := v.(int64)
			if !ok || n < 1 || n > 128 {
				return al.AtomQuery{}, al.Reject(al.Invalid)
			}
			q.Limit = int(n)
		default:
			return al.AtomQuery{}, al.Reject(al.Invalid)
		}
	}
	return q, nil
}
