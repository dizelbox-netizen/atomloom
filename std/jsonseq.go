package std

import (
	"encoding/json"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	jsonSeqRS        = '\x1e'
	jsonSeqMaxInput  = 256 << 10
	jsonSeqMaxRecord = 64 << 10
	jsonSeqMaxItems  = 1024
	jsonSeqMaxOutput = 512 << 10
	// Reserve a level relative to standalone JSON intake: the formula
	// returns the sequence array inside its output object.
	jsonSeqFrameStartDepth = 2
)

func registerJSONSeq(r *al.Registry) error {
	if err := add(r, "jsonseq.decode", al.Ports{"text": al.String}, al.Array, decodeJSONSeq); err != nil {
		return err
	}
	return add(r, "jsonseq.encode", al.Ports{"values": al.Array}, al.String, encodeJSONSeq)
}

// decodeJSONSeq accepts strict encoder framing (RFC 7464 §2.2), not
// parser recovery (§2.1/§2.3). No earlier value is published on failure.
func decodeJSONSeq(in al.Inputs) (any, error) {
	text := in["text"].(string)
	if len(text) > jsonSeqMaxInput {
		return nil, al.Reject(al.Limit)
	}
	values := []any{}
	var shape jsonIntakeShape
	for len(text) != 0 {
		if len(values) >= jsonSeqMaxItems {
			return nil, al.Reject(al.Limit)
		}
		if text[0] != jsonSeqRS {
			return nil, al.Reject(al.Invalid)
		}
		text = text[1:]
		n := strings.IndexByte(text, jsonSeqRS)
		if n < 0 {
			n = len(text)
		}
		if n == 0 || text[n-1] != '\n' {
			return nil, al.Reject(al.Invalid)
		}
		if n-1 > jsonSeqMaxRecord {
			return nil, al.Reject(al.Limit)
		}
		// Keep LF in the slice passed to Decode, as a literal trailing
		// JSON whitespace canary for a top-level number/bool/null.
		v, err := al.Decode([]byte(text[:n]))
		if err != nil {
			return nil, err
		}
		if err := shape.count(v, jsonSeqFrameStartDepth); err != nil {
			return nil, err
		}
		values = append(values, v)
		text = text[n:]
	}
	b, err := json.Marshal(values)
	if err != nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > jsonSeqMaxOutput {
		return nil, al.Reject(al.Limit)
	}
	return values, nil
}
