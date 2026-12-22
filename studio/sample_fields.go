package studio

import (
	"strconv"

	al "github.com/dizelbox-netizen/atomloom"
)

// editableSampleFields projects already validated inputs to browser edit
// fields. Decimal values cross as strings, never JavaScript numbers.
func editableSampleFields(ports al.Ports, in al.Inputs) (map[string]map[string]string, bool) {
	out := make(map[string]map[string]string, len(ports))
	for name, kind := range ports {
		row := make(map[string]string, 2)
		switch kind {
		case al.String:
			row["value"] = in[name].(string)
		case al.Bool:
			row["value"] = strconv.FormatBool(in[name].(bool))
		case al.Int:
			row["value"] = strconv.FormatInt(in[name].(int64), 10)
		case al.Money:
			money := in[name].(al.Inputs)
			row["currency"] = money["currency"].(string)
			row["value"] = strconv.FormatInt(money["minor"].(int64), 10)
		default:
			return nil, false
		}
		out[name] = row
	}
	return out, true
}
