package std

import (
	"math/big"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerUnitConversion(r *al.Registry) error {
	return add(r, "units.convert_exact", al.Ports{"value": al.Int, "from": al.String, "to": al.String}, al.Int, convertExactUnit)
}

// Fixed scales in nanoseconds or bytes; units are literal and case-sensitive.
func exactUnitScale(unit string) (base string, scale int64) {
	switch unit {
	case "ns":
		return "ns", 1
	case "us":
		return "ns", 1000
	case "ms":
		return "ns", 1000000
	case "s":
		return "ns", 1000000000
	case "min":
		return "ns", 60 * 1000000000
	case "h":
		return "ns", 3600 * 1000000000
	case "B":
		return "B", 1
	case "kB":
		return "B", 1000
	case "MB":
		return "B", 1000000
	case "GB":
		return "B", 1000000000
	case "KiB":
		return "B", 1 << 10
	case "MiB":
		return "B", 1 << 20
	case "GiB":
		return "B", 1 << 30
	default:
		return "", 0
	}
}

func convertExactUnit(in al.Inputs) (any, error) {
	from, a := exactUnitScale(in["from"].(string))
	to, b := exactUnitScale(in["to"].(string))
	if from == "" || from != to {
		return nil, al.Reject(al.Invalid)
	}
	// Operands are at most signed int64 and one fixed scale; no caller-defined ratios.
	var value, factor, divisor, remainder big.Int
	value.SetInt64(in["value"].(int64))
	factor.SetInt64(a)
	divisor.SetInt64(b)
	value.Mul(&value, &factor)
	value.QuoRem(&value, &divisor, &remainder)
	if remainder.Sign() != 0 || !value.IsInt64() {
		return nil, al.Reject(al.Invalid)
	}
	return value.Int64(), nil
}
