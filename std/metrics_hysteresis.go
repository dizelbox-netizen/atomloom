package std

import al "github.com/dizelbox-netizen/atomloom"

const metricHysteresisMaxEvents = 4096

func registerMetricsHysteresis(r *al.Registry) error {
	return add(r, "metrics.hysteresis_events_int", al.Ports{
		"samples": al.Records, "enter_threshold": al.Int, "exit_threshold": al.Int,
		"enter_count": al.Int, "exit_count": al.Int, "max_interval": al.Int,
	}, al.Records, metricHysteresisEvents)
}

func metricHysteresisEvents(in al.Inputs) (any, error) {
	rows := in["samples"].([]any)
	enter, exit := in["enter_threshold"].(int64), in["exit_threshold"].(int64)
	enterCount, exitCount, interval := in["enter_count"].(int64), in["exit_count"].(int64), in["max_interval"].(int64)
	if len(rows) > metricMaxSamples || enterCount > metricMaxSamples || exitCount > metricMaxSamples {
		return nil, al.Reject(al.Limit)
	}
	if enter <= exit || enterCount <= 0 || exitCount <= 0 || interval <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	var prior int64
	for j, sample := range rows {
		row := sample.(al.Inputs)
		at, a := row["at"].(int64)
		_, v := row["value"].(int64)
		if len(row) != 2 || !a || !v || j > 0 && at <= prior {
			return nil, al.Reject(al.Invalid)
		}
		prior = at
	}
	active := false
	out := []any{}
	var streak, since int64
	for j, sample := range rows {
		row := sample.(al.Inputs)
		at, value := row["at"].(int64), row["value"].(int64)
		// Validated strict signed order makes the unsigned difference exact,
		// including gaps greater than the maximum int64.
		if j > 0 && uint64(at)-uint64(prior) > uint64(interval) {
			streak = 0
		}
		prior = at
		if !active && value < enter || active && value > exit {
			streak = 0
			continue
		}
		if streak == 0 {
			since = at
		}
		streak++
		required := enterCount
		if active {
			required = exitCount
		}
		if streak == required {
			if len(out) == metricHysteresisMaxEvents {
				return nil, al.Reject(al.Limit)
			}
			active = !active
			out = append(out, al.Inputs{"at": at, "since": since, "active": active})
			streak = 0
		}
	}
	return out, nil
}
