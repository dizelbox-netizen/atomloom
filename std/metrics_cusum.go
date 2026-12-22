package std

import (
	"math/big"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerMetricsCUSUM(r *al.Registry) error {
	return add(r, "metrics.cusum_first_signal_int", al.Ports{
		"samples": al.Records, "target": al.Int, "allowance": al.Int, "threshold": al.Int,
	}, al.Object, metricCUSUMFirstSignal)
}

func metricCUSUMFirstSignal(in al.Inputs) (any, error) {
	rows := in["samples"].([]any)
	if len(rows) > metricMaxSamples {
		return nil, al.Reject(al.Limit)
	}
	allowance, threshold := in["allowance"].(int64), in["threshold"].(int64)
	if allowance < 0 || threshold <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	var prior int64
	// Validate the whole sequence before returning even the earliest signal.
	for j, sample := range rows {
		row := sample.(al.Inputs)
		at, a := row["at"].(int64)
		_, v := row["value"].(int64)
		if len(row) != 2 || !a || !v || j > 0 && at <= prior {
			return nil, al.Reject(al.Invalid)
		}
		prior = at
	}
	var target, slack, cutoff, up, down, delta big.Int
	target.SetInt64(in["target"].(int64))
	slack.SetInt64(allowance)
	cutoff.SetInt64(threshold)
	update := func(score *big.Int) {
		score.Sub(score, &slack)
		if score.Sign() < 0 {
			score.SetInt64(0)
		}
	}
	for j, sample := range rows {
		row := sample.(al.Inputs)
		delta.SetInt64(row["value"].(int64))
		delta.Sub(&delta, &target)
		up.Add(&up, &delta)
		update(&up)
		down.Sub(&down, &delta)
		update(&down)
		// Previous scores are below threshold. At most one can increase,
		// since the two contributions sum to -2*allowance.
		direction := ""
		if up.Cmp(&cutoff) >= 0 {
			direction = "up"
		} else if down.Cmp(&cutoff) >= 0 {
			direction = "down"
		}
		if direction != "" {
			return al.Inputs{"signal": al.Inputs{"direction": direction, "at": row["at"], "index": int64(j)}}, nil
		}
	}
	return al.Inputs{"signal": nil}, nil
}
