package webdata

import (
	"context"
	"math"
	"strconv"
	"strings"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	retryAfterMaxBytes = 128
	retryAfterIMF      = "Mon, 02 Jan 2006 15:04:05 GMT"
)

func registerRetryAfter(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "http.decode_retry_after", Version: "1.0.0",
			Inputs: al.Ports{"values": al.Array, "reference_unix": al.Int}, Output: al.Object, Effect: al.Pure},
		Apply: func(_ context.Context, in al.Inputs) (any, error) {
			return decodeSavedRetryAfter(in["values"].([]any), in["reference_unix"].(int64))
		},
	})
}

func decodeSavedRetryAfter(values []any, reference int64) (any, error) {
	if len(values) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	raw, ok := values[0].(string)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > retryAfterMaxBytes {
		return nil, al.Reject(al.Limit)
	}
	value := strings.Trim(raw, " \t")
	if value == "" {
		return nil, al.Reject(al.Invalid)
	}
	decimal := true
	for i := 0; i < len(value); i++ {
		if value[i] < '0' || value[i] > '9' {
			decimal = false
			break
		}
	}
	if decimal {
		delay, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return nil, al.Reject(al.Limit)
		}
		return al.Inputs{"kind": "delay_seconds", "delay_seconds": delay, "target_unix": nil}, nil
	}
	if len(value) != len(retryAfterIMF) {
		return nil, al.Reject(al.Invalid)
	}
	targetDate, err := time.Parse(retryAfterIMF, value)
	// Formatting round-trip verifies weekday, exact case and internal SP.
	// Parse checks the Gregorian calendar and rejects leap seconds.
	if err != nil || targetDate.Year() < 1900 || targetDate.Format(retryAfterIMF) != value {
		return nil, al.Reject(al.Invalid)
	}
	target := targetDate.Unix()
	var delay int64
	if target > reference {
		// A positive difference from a negative reference is the only
		// branch that can overflow; MaxInt64+reference is always safe.
		if reference < 0 && target > math.MaxInt64+reference {
			return nil, al.Reject(al.Limit)
		}
		delay = target - reference
	}
	return al.Inputs{"kind": "imf_fixdate", "delay_seconds": delay, "target_unix": target}, nil
}
