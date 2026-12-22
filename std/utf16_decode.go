package std

import (
	"encoding/base64"
	"encoding/binary"
	"unicode/utf16"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const utf16DecodeBytes = 256 << 10

func registerUTF16Decode(r *al.Registry) error {
	return add(r, "encoding.utf16_decode", al.Ports{"data": al.String, "endian": al.String, "bom": al.String}, al.String, decodeUTF16Text)
}

func decodeUTF16Text(in al.Inputs) (any, error) {
	var order binary.ByteOrder
	switch in["endian"].(string) {
	case "little":
		order = binary.LittleEndian
	case "big":
		order = binary.BigEndian
	default:
		return bad()
	}
	policy := in["bom"].(string)
	if policy != "require" && policy != "forbid" {
		return bad()
	}
	encoded := in["data"].(string)
	if len(encoded) > base64.StdEncoding.EncodedLen(utf16DecodeBytes) {
		return nil, al.Reject(al.Limit)
	}
	bytes, e := base64.StdEncoding.Strict().DecodeString(encoded)
	if e != nil || base64.StdEncoding.EncodeToString(bytes) != encoded {
		return bad()
	}
	if len(bytes) > utf16DecodeBytes {
		return nil, al.Reject(al.Limit)
	}
	if len(bytes)%2 != 0 {
		return bad()
	}
	if policy == "require" {
		if len(bytes) < 2 || order.Uint16(bytes) != 0xfeff {
			return bad()
		}
		bytes = bytes[2:]
	} else if len(bytes) >= 2 {
		if u := order.Uint16(bytes); u == 0xfeff || u == 0xfffe {
			return bad()
		}
	}
	out := make([]byte, 0, len(bytes)/2*3)
	for len(bytes) > 0 {
		u := rune(order.Uint16(bytes))
		bytes = bytes[2:]
		switch {
		case 0xd800 <= u && u <= 0xdbff:
			if len(bytes) < 2 {
				return bad()
			}
			v := rune(order.Uint16(bytes))
			if v < 0xdc00 || v > 0xdfff {
				return bad()
			}
			u = utf16.DecodeRune(u, v)
			bytes = bytes[2:]
		case 0xdc00 <= u && u <= 0xdfff:
			return bad()
		}
		out = utf8.AppendRune(out, u)
	}
	return string(out), nil
}
