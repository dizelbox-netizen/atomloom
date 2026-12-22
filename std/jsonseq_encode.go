package std

import (
	"encoding/json"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

// encodeJSONSeq operates on normalized AtomLoom JSON values. Measured
// budgets match decodeJSONSeq, so every returned sequence can be replayed.
func encodeJSONSeq(in al.Inputs) (any, error) {
	values, ok := in["values"].([]any)
	if !ok || values == nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(values) > jsonSeqMaxItems {
		return nil, al.Reject(al.Limit)
	}
	var result strings.Builder
	var shape jsonIntakeShape
	arrayBytes := 2 // opening and closing bracket
	for i, value := range values {
		// Reject unsupported values and measure lower-bound bytes before
		// Marshal, which could allocate more due to escaping.
		budget := jsonSeqMaxRecord
		if err := checkJSONLineValue(value, 0, &budget); err != nil {
			return nil, err
		}
		if err := shape.count(value, jsonSeqFrameStartDepth); err != nil {
			return nil, err
		}
		body, err := json.Marshal(value)
		if err != nil {
			return nil, al.Reject(al.Invalid)
		}
		if len(body) > jsonSeqMaxRecord || len(body)+2 > jsonSeqMaxInput-result.Len() {
			return nil, al.Reject(al.Limit)
		}
		if i > 0 {
			arrayBytes++ // comma
		}
		arrayBytes += len(body)
		if arrayBytes > jsonSeqMaxOutput {
			return nil, al.Reject(al.Limit)
		}
		result.WriteByte(jsonSeqRS)
		result.Write(body)
		result.WriteByte('\n')
	}
	return result.String(), nil
}
