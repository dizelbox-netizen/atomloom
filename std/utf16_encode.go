package std

import (
	"encoding/base64"
	"encoding/binary"
	"unicode/utf16"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerUTF16Encode(r *al.Registry) error {
	return add(r, "encoding.utf16_encode", al.Ports{"text": al.String, "endian": al.String, "bom": al.String}, al.String, encodeUTF16Text)
}

func encodeUTF16Text(in al.Inputs) (any, error) {
	var order binary.AppendByteOrder
	switch in["endian"].(string) {
	case "little":
		order = binary.LittleEndian
	case "big":
		order = binary.BigEndian
	default:
		return bad()
	}
	text := in["text"].(string)
	if len(text) > utf16DecodeBytes/2*3 {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(text) {
		return bad()
	}
	size := 0
	switch in["bom"].(string) {
	case "emit":
		size = 2
	case "omit":
		first, _ := utf8.DecodeRuneInString(text)
		if first == 0xfeff || first == 0xfffe {
			return bad()
		}
	default:
		return bad()
	}
	signature := size != 0
	for _, u := range text {
		size += 2
		if u > 0xffff {
			size += 2
		}
		if size > utf16DecodeBytes {
			return nil, al.Reject(al.Limit)
		}
	}
	wire := make([]byte, 0, size)
	if signature {
		wire = order.AppendUint16(wire, 0xfeff)
	}
	for _, u := range text {
		if u <= 0xffff {
			wire = order.AppendUint16(wire, uint16(u))
		} else {
			a, b := utf16.EncodeRune(u)
			wire = order.AppendUint16(wire, uint16(a))
			wire = order.AppendUint16(wire, uint16(b))
		}
	}
	return base64.StdEncoding.EncodeToString(wire), nil
}
