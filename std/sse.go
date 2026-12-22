package std

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	sseMaxInputBytes  = 256 << 10
	sseMaxLineBytes   = 64 << 10
	sseMaxDataBytes   = 64 << 10
	sseMaxEvents      = 1024
	sseMaxOutputBytes = 512 << 10
)

func registerSSE(r *al.Registry) error {
	if err := add(r, "sse.decode", al.Ports{"text": al.String}, al.Records, func(in al.Inputs) (any, error) {
		return decodeSSE(in["text"].(string))
	}); err != nil {
		return err
	}
	return add(r, "sse.encode", al.Ports{"rows": al.Records}, al.String, func(in al.Inputs) (any, error) {
		return encodeSSE(in["rows"].([]any))
	})
}

// decodeSSE projects the dispatched message fields from one saved UTF-8
// event stream. It has no connection state and does not interpret retry.
func decodeSSE(text string) ([]any, error) {
	if len(text) > sseMaxInputBytes {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(text) {
		return nil, al.Reject(al.Invalid)
	}
	text = strings.TrimPrefix(text, "\ufeff")
	records := []any{}
	bytes := 2 // brackets in compact JSON
	var data strings.Builder
	var seenData bool
	var event, lastID string

	for len(text) > 0 {
		end := strings.IndexAny(text, "\r\n")
		if end < 0 {
			// The final unterminated line, and any still pending frame, cannot
			// dispatch; the line-size limit also applies to this suffix.
			if len(text) > sseMaxLineBytes {
				return nil, al.Reject(al.Limit)
			}
			break
		}
		if end > sseMaxLineBytes {
			return nil, al.Reject(al.Limit)
		}
		line := text[:end]
		next := end + 1
		if text[end] == '\r' && next < len(text) && text[next] == '\n' {
			next++
		}
		text = text[next:]
		if line == "" {
			if seenData {
				if len(records) == sseMaxEvents {
					return nil, al.Reject(al.Limit)
				}
				name := event
				if name == "" {
					name = "message"
				}
				row := al.Inputs{"event": name, "data": data.String(), "last_event_id": lastID}
				if err := sseChargeRecord(&bytes, row, len(records) == 0); err != nil {
					return nil, err
				}
				records = append(records, row)
			}
			data.Reset()
			seenData = false
			event = ""
			continue
		}
		if line[0] == ':' {
			continue
		}
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "event":
			event = value
		case "data":
			n := data.Len() + len(value)
			if seenData {
				n++
			}
			if n > sseMaxDataBytes {
				return nil, al.Reject(al.Limit)
			}
			if seenData {
				data.WriteByte('\n')
			}
			data.WriteString(value)
			seenData = true
		case "id":
			if !strings.ContainsRune(value, 0) {
				lastID = value
			}
		}
	}
	return records, nil
}

// sseChargeRecord accounts for the decoder's exact compact records output.
func sseChargeRecord(total *int, row al.Inputs, first bool) error {
	raw, err := json.Marshal(row)
	if err != nil {
		return al.Reject(al.Invalid)
	}
	*total += len(raw)
	if !first {
		*total += 1 // a comma between records
	}
	if *total > sseMaxOutputBytes {
		return al.Reject(al.Limit)
	}
	return nil
}
