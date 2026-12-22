package std

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	jsonlEncodeMaxLine   = 65536 // Matches jsonl.decode, excluding the LF.
	jsonlEncodeMaxRows   = 50000
	jsonlEncodeMaxFields = 256
	jsonlEncodeMaxDepth  = 48 // Matches atomloom.Decode.
)

func registerJSONLinesEncode(r *al.Registry) error {
	return add(r, "jsonl.encode", al.Ports{"rows": al.Records}, al.String, encodeJSONLines)
}

func encodeJSONLines(i al.Inputs) (any, error) {
	records, ok := i["rows"].([]any)
	if !ok {
		return bad()
	}
	if len(records) > jsonlEncodeMaxRows {
		return nil, al.Reject(al.Limit)
	}
	var result strings.Builder
	for _, record := range records {
		row, ok := record.(al.Inputs)
		if !ok || row == nil || len(row) > jsonlEncodeMaxFields {
			return bad()
		}
		// Bound intermediate Marshal work before escape expansion, and accept
		// only native values so decoding cannot silently change their meaning.
		budget := jsonlEncodeMaxLine
		if err := checkJSONLineValue(row, 0, &budget); err != nil {
			return nil, err
		}
		line, err := json.Marshal(row)
		if err != nil {
			return bad()
		}
		if len(line) > jsonlEncodeMaxLine || len(line)+1 > al.MaxBytes-result.Len() {
			return nil, al.Reject(al.Limit)
		}
		result.Write(line)
		result.WriteByte('\n')
	}
	return result.String(), nil
}

// Each value and each raw string byte costs at least the amount charged here
// in the encoded row, so preflight never rejects a row that fits the line cap.
func checkJSONLineValue(v any, depth int, budget *int) error {
	if depth > jsonlEncodeMaxDepth || *budget <= 0 {
		return al.Reject(al.Limit)
	}
	*budget -= 1
	checkString := func(s string) error {
		if len(s) > *budget {
			return al.Reject(al.Limit)
		}
		*budget -= len(s)
		if !utf8.ValidString(s) {
			return al.Reject(al.Invalid)
		}
		return nil
	}
	switch x := v.(type) {
	case nil, bool, int64:
	case string:
		return checkString(x)
	case al.Inputs:
		if x == nil {
			return al.Reject(al.Invalid)
		}
		if len(x) > *budget {
			return al.Reject(al.Limit)
		}
		for _, k := range slices.Sorted(maps.Keys(x)) {
			if err := checkString(k); err != nil {
				return err
			}
			if err := checkJSONLineValue(x[k], depth+1, budget); err != nil {
				return err
			}
		}
	case []any:
		if x == nil {
			return al.Reject(al.Invalid)
		}
		for _, child := range x {
			if err := checkJSONLineValue(child, depth+1, budget); err != nil {
				return err
			}
		}
	default:
		return al.Reject(al.Invalid)
	}
	return nil
}
