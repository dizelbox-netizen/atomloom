package main

import (
	"strconv"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
)

func intervalDecimal(raw string) (int64, error) {
	v, e := strconv.ParseInt(raw, 10, 64)
	if e != nil || strconv.FormatInt(v, 10) != raw {
		return 0, al.Reject(al.Invalid)
	}
	return v, nil
}

func inspectIntervalCommand(args []string) (any, error) {
	if len(args) != 8 {
		return nil, al.Reject(al.Invalid)
	}
	var values [3]int64
	for i := range values {
		n, e := intervalDecimal(args[i+1])
		if e != nil {
			return nil, e
		}
		values[i] = n
	}
	policy, limit := "", int64(0)
	for i := 4; i < len(args); i += 2 {
		switch {
		case args[i] == "--policy" && policy == "":
			policy = args[i+1]
			if policy != "skip" && policy != "catch_up" {
				return nil, al.Reject(al.Invalid)
			}
		case args[i] == "--limit" && limit == 0:
			n, e := intervalDecimal(args[i+1])
			if e != nil || n < 1 {
				return nil, al.Reject(al.Invalid)
			}
			if n > process.MaxIntervalPreviewSlots {
				return nil, al.Reject(al.Limit)
			}
			limit = n
		default:
			return nil, al.Reject(al.Invalid)
		}
	}
	plan, e := process.PlanIntervalSlots(values[0], values[1], values[2], policy, int(limit))
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	return plan, nil
}
