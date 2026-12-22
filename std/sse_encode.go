package std

import (
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

// encodeSSE emits one canonical saved UTF-8 transcript for the semantic
// records produced by decodeSSE. It uses the same bounds as the decoder.
func encodeSSE(rows []any) (string, error) {
	if len(rows) > sseMaxEvents {
		return "", al.Reject(al.Limit)
	}
	var out strings.Builder
	recordBytes := 2 // brackets in compact JSON
	priorID := ""

	field := func(name, value string) error {
		// The reader removes one ASCII space if present. Insert padding
		// only to preserve a value's actual leading ASCII space.
		pad := strings.HasPrefix(value, " ")
		lineBytes := len(name) + 1 + len(value)
		if pad {
			lineBytes++
		}
		if lineBytes > sseMaxLineBytes || lineBytes+1 > sseMaxInputBytes-out.Len() {
			return al.Reject(al.Limit)
		}
		out.WriteString(name)
		out.WriteByte(':')
		if pad {
			out.WriteByte(' ')
		}
		out.WriteString(value)
		out.WriteByte('\n')
		return nil
	}

	for i, item := range rows {
		row, ok := item.(al.Inputs)
		event, eventOK := row["event"].(string)
		data, dataOK := row["data"].(string)
		id, idOK := row["last_event_id"].(string)
		if !ok || len(row) != 3 || !eventOK || !dataOK || !idOK || event == "" {
			return "", al.Reject(al.Invalid)
		}
		// Bound strings before scanning or encoding an arbitrarily large row.
		if len(event) > sseMaxLineBytes || len(id) > sseMaxLineBytes || len(data) > sseMaxDataBytes {
			return "", al.Reject(al.Limit)
		}
		if !utf8.ValidString(event) || !utf8.ValidString(data) || !utf8.ValidString(id) ||
			strings.ContainsAny(event, "\r\n") || strings.ContainsAny(id, "\r\n\x00") ||
			strings.ContainsRune(data, '\r') {
			return "", al.Reject(al.Invalid)
		}
		if err := sseChargeRecord(&recordBytes, row, i == 0); err != nil {
			return "", err
		}

		if id != priorID {
			if err := field("id", id); err != nil {
				return "", err
			}
			priorID = id
		}
		if event != "message" {
			if err := field("event", event); err != nil {
				return "", err
			}
		}
		// Cut keeps the final empty line as another data field. An empty
		// payload itself still needs one data field to cause dispatch.
		for {
			line, rest, found := strings.Cut(data, "\n")
			if err := field("data", line); err != nil {
				return "", err
			}
			if !found {
				break
			}
			data = rest
		}
		if out.Len() == sseMaxInputBytes {
			return "", al.Reject(al.Limit)
		}
		out.WriteByte('\n') // all events are complete, including the last
	}
	return out.String(), nil
}
