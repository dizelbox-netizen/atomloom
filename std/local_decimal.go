package std

import (
	"strconv"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerLocalDecimal(r *al.Registry) error {
	return add(r, "integer.parse_scaled_decimal", al.Ports{
		"text": al.String, "point": al.String, "group": al.String, "scale": al.Int,
	}, al.Int, parseScaledDecimal)
}

func parseScaledDecimal(in al.Inputs) (any, error) {
	s, point, group := in["text"].(string), in["point"].(string), in["group"].(string)
	scale := in["scale"].(int64)
	if len(s) > 128 {
		return nil, al.Reject(al.Limit)
	}
	if (point != "." && point != ",") || scale < 0 || scale > 9 {
		return bad()
	}
	switch group {
	case "", " ", "\u00a0", "\u202f":
	default:
		return bad()
	}
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
	}
	whole, frac, hasFrac := strings.Cut(s, point)
	if !asciiScaledDigitsOrEmpty(frac) || hasFrac && (len(frac) == 0 || int64(len(frac)) > scale) {
		return bad()
	}
	if group != "" {
		chunks := strings.Split(whole, group)
		if len(chunks) > 1 {
			if len(chunks[0]) < 1 || len(chunks[0]) > 3 {
				return bad()
			}
			for _, chunk := range chunks[1:] {
				if len(chunk) != 3 {
					return bad()
				}
			}
		}
		whole = strings.Join(chunks, "")
	}
	if whole == "" || !asciiScaledDigitsOrEmpty(whole) || len(whole) > 1 && whole[0] == '0' {
		return bad()
	}
	raw := whole + frac + strings.Repeat("0", int(scale)-len(frac))
	if neg {
		raw = "-" + raw
	}
	n, e := strconv.ParseInt(raw, 10, 64)
	if e != nil || neg && n == 0 {
		return bad()
	}
	return n, nil
}

func asciiScaledDigitsOrEmpty(s string) bool {
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
