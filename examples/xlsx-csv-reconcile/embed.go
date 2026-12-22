package xlsxcsvreconcile

import (
	_ "embed"
	"encoding/json"

	workbook "github.com/dizelbox-netizen/atomloom/examples/libreoffice-worksheet"
)

//go:embed flow.loom
var formula string

//go:embed ledger.csv
var ledger string

//go:embed worksheet-columns.json
var columnMapping []byte

// Fixture reuses the same pinned synthetic workbook as the standalone
// reader. The exact XLSX bytes are not embedded twice.
func Fixture() (string, string) {
	_, raw := workbook.Fixture()
	var sample map[string]any
	if err := json.Unmarshal([]byte(raw), &sample); err != nil {
		return "", ""
	}
	sample["first_data_row"], sample["last_data_row"] = 2, 2
	sample["ledger_csv"] = ledger
	sample["worksheet_columns"] = json.RawMessage(columnMapping)
	data, err := json.MarshalIndent(sample, "", "  ")
	if err != nil {
		return "", ""
	}
	return formula, string(data)
}
