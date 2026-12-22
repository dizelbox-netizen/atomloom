package std

import (
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerColumnTextProfile(r *al.Registry) error {
	return add(r, "quality.column_text_profile", al.Ports{"rows": al.Records, "columns": al.Array}, al.Records, columnTextProfile)
}

func columnTextProfile(in al.Inputs) (any, error) {
	rows, cols := in["rows"].([]any), in["columns"].([]any)
	if len(cols) == 0 {
		return bad()
	}
	if len(cols) > 64 || len(rows) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	seen := make(map[string]bool, len(cols))
	out := make([]any, 0, len(cols))
	for _, raw := range cols {
		name, ok := raw.(string)
		if !ok || name == "" || seen[name] {
			return bad()
		}
		if len(name) > 256 {
			return nil, al.Reject(al.Limit)
		}
		seen[name] = true
		var missing, null, empty, blank, text, other, padded int64
		for _, rawRow := range rows {
			v, found := rawRow.(al.Inputs)[name]
			switch x := v.(type) {
			case nil:
				if found {
					null++
				} else {
					missing++
				}
			case string:
				trimmed := strings.TrimSpace(x)
				switch {
				case x == "":
					empty++
				case trimmed == "":
					blank++
				default:
					text++
					if x != trimmed {
						padded++
					}
				}
			default:
				other++
			}
		}
		out = append(out, al.Inputs{"column": name, "missing": missing, "null": null, "empty": empty, "blank": blank, "text": text, "non_text": other, "padded": padded})
	}
	return out, nil
}
