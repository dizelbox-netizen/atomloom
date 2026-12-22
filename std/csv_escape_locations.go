package std

import al "github.com/dizelbox-netizen/atomloom"

const (
	csvEscapeMaxRows          = 4096
	csvEscapeMaxCols          = 256
	csvEscapeMaxCells         = 131072
	csvEscapeMaxSelectedBytes = 1 << 20
	csvEscapeMaxLocations     = 4096
)

func registerCSVEscapeLocations(r *al.Registry) error {
	return add(r, "csv.export_escape_locations", al.Ports{"rows": al.Records, "columns": al.Array}, al.Records, csvExportEscapeLocations)
}

// csvExportEscapeLocations previews the existing CSV exporter transform, not
// any spreadsheet application's interpretation. It never returns cell values
// or column names. Row 0 is the header; columns are zero-based.
func csvExportEscapeLocations(in al.Inputs) (any, error) {
	rs, cs := rows(in), in["columns"].([]any)
	if len(cs) == 0 {
		return bad()
	}
	if len(cs) > csvEscapeMaxCols || len(rs) > csvEscapeMaxRows || (len(rs)+1)*len(cs) > csvEscapeMaxCells {
		return nil, al.Reject(al.Limit)
	}
	columns := make([]string, len(cs))
	seen := make(map[string]bool, len(cs))
	selectedBytes := 0
	locations := []any{}
	check := func(s string, row, col int) error {
		selectedBytes += len(s)
		if selectedBytes > csvEscapeMaxSelectedBytes {
			return al.Reject(al.Limit)
		}
		if safeCell(s) != s {
			if len(locations) == csvEscapeMaxLocations {
				return al.Reject(al.Limit)
			}
			locations = append(locations, al.Inputs{"row": int64(row), "column": int64(col)})
		}
		return nil
	}
	for j, c := range cs {
		k, ok := c.(string)
		if !ok || k == "" || len(k) > 128 || seen[k] {
			return bad()
		}
		seen[k], columns[j] = true, k
		if err := check(k, 0, j); err != nil {
			return nil, err
		}
	}
	for i, raw := range rs {
		row := raw.(al.Inputs)
		for j, k := range columns {
			s, ok := row[k].(string)
			if !ok || len(s) > 65536 {
				return bad()
			}
			if err := check(s, i+1, j); err != nil {
				return nil, err
			}
		}
	}
	return locations, nil
}
