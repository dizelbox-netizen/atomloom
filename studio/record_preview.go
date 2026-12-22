package studio

import (
	"encoding/json"
	"maps"
	"slices"
	"strconv"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	previewTableMaxTables     = 4
	previewTableMaxRows       = 20
	previewTableMaxCols       = 12
	previewTableMaxFieldBytes = 256
	previewTableMaxBytes      = 64 << 10
)

type recordPreviewTable struct {
	Output   string     `json:"output"`
	Columns  []string   `json:"columns"`
	Rows     [][]string `json:"rows"`
	Timeline bool       `json:"timeline,omitempty"`
}

func recordPreviewTables(kind al.Ports, output al.Inputs) []recordPreviewTable {
	tables := []recordPreviewTable{}
	remaining := previewTableMaxBytes - 2
	for _, name := range slices.Sorted(maps.Keys(output)) {
		if len(tables) == previewTableMaxTables {
			break
		}
		if kind[name] != al.Records && kind[name] != al.Array {
			continue
		}
		rows, ok := output[name].([]any)
		if !ok || len(rows) == 0 || len(rows) > previewTableMaxRows {
			continue
		}
		table, ok := recordPreviewRows(name, rows)
		if !ok {
			continue
		}
		encoded, e := json.Marshal(table)
		if e != nil || len(encoded)+1 > remaining {
			continue
		}
		remaining -= len(encoded) + 1
		tables = append(tables, table)
	}
	return tables
}

func recordPreviewRows(name string, rows []any) (recordPreviewTable, bool) {
	first, ok := rows[0].(al.Inputs)
	if !ok || len(first) == 0 || len(first) > previewTableMaxCols {
		return recordPreviewTable{}, false
	}
	cols := slices.Sorted(maps.Keys(first))
	for _, key := range cols {
		if len(key) > previewTableMaxFieldBytes {
			return recordPreviewTable{}, false
		}
	}
	_, hasStart := first["start"]
	_, hasEnd := first["end"]
	result := recordPreviewTable{Output: name, Columns: cols, Rows: make([][]string, len(rows)), Timeline: hasStart && hasEnd}
	for i, raw := range rows {
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != len(cols) {
			return recordPreviewTable{}, false
		}
		if result.Timeline {
			start, startOK := row["start"].(int64)
			end, endOK := row["end"].(int64)
			result.Timeline = startOK && endOK && start < end
		}
		cells := make([]string, len(cols))
		for j, key := range cols {
			value, present := row[key]
			if !present {
				return recordPreviewTable{}, false
			}
			switch v := value.(type) {
			case string:
				if len(v) > previewTableMaxFieldBytes {
					return recordPreviewTable{}, false
				}
				cells[j] = v
			case int64:
				cells[j] = strconv.FormatInt(v, 10)
			case bool:
				cells[j] = strconv.FormatBool(v)
			case nil:
				cells[j] = "null"
			default:
				return recordPreviewTable{}, false
			}
		}
		result.Rows[i] = cells
	}
	return result, true
}

func attachRecordPreview(reply al.Inputs, kinds al.Ports, output al.Inputs) {
	tables := recordPreviewTables(kinds, output)
	if len(tables) == 0 {
		return
	}
	// The optional presentation must never turn a previously valid raw JSON
	// response into a limit error.
	existing, e := json.Marshal(reply)
	if e != nil {
		return
	}
	extra, e := json.Marshal(tables)
	if e == nil && len(existing)+len(extra)+len(`,"record_tables":`) <= maxResponse {
		reply["record_tables"] = tables
	}
}
