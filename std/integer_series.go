package std

import (
	"math"
	"strconv"

	al "github.com/dizelbox-netizen/atomloom"
)

const integerSeriesMaxCount = 4096

func registerIntegerSeries(r *al.Registry) error {
	return add(r, "integer.series_records", al.Ports{"start": al.Int, "step": al.Int, "count": al.Int}, al.Records, integerSeriesRecords)
}

func integerSeriesRecords(in al.Inputs) (any, error) {
	value, step, count := in["start"].(int64), in["step"].(int64), in["count"].(int64)
	if count < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if count > integerSeriesMaxCount {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, int(count))
	for i := int64(0); i < count; i++ {
		out = append(out, al.Inputs{"id": strconv.FormatInt(i, 10), "index": i, "value": value})
		if i+1 == count {
			break
		}
		if (step > 0 && value > math.MaxInt64-step) || (step < 0 && value < math.MinInt64-step) {
			return nil, al.Reject(al.Invalid)
		}
		value += step
	}
	return out, nil
}
