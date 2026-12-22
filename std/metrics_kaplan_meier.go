package std

import (
	"cmp"
	"context"
	"encoding/json"
	"math/big"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	kaplanMeierMaxRows   = 256
	kaplanMeierMaxOutput = 512 << 10
)

func registerKaplanMeier(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "metrics.kaplan_meier_int", Version: "1.0.0",
			Inputs: al.Ports{"observations": al.Records}, Output: al.Records, Effect: al.Pure},
		Apply: kaplanMeier,
	})
}

type kaplanMeierObservation struct {
	tick  int64
	event bool
}

func kaplanMeierID(id string) bool {
	if len(id) == 0 || len(id) > 64 {
		return false
	}
	for i := range len(id) {
		b := id[i]
		if !(b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || (i > 0 && (b == '_' || b == '.' || b == '-'))) {
			return false
		}
	}
	return true
}

func kaplanMeier(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw := in["observations"].([]any)
	if len(raw) > kaplanMeierMaxRows {
		return nil, al.Reject(al.Limit)
	}
	obs := make([]kaplanMeierObservation, 0, len(raw))
	seen := make(map[string]bool, len(raw))
	for _, item := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := item.(al.Inputs)
		id, idOK := row["id"].(string)
		tick, tickOK := row["tick"].(int64)
		event, eventOK := row["event"].(bool)
		if len(row) != 3 || !idOK || !kaplanMeierID(id) || seen[id] || !tickOK || tick < 0 || !eventOK {
			return nil, al.Reject(al.Invalid)
		}
		seen[id] = true
		obs = append(obs, kaplanMeierObservation{tick, event})
	}
	slices.SortFunc(obs, func(a, b kaplanMeierObservation) int { return cmp.Compare(a.tick, b.tick) })
	atRisk := int64(len(obs))
	estimate := big.NewRat(1, 1)
	step := new(big.Rat)
	out := make([]any, 0, len(obs))
	size := 2
	for i := 0; i < len(obs); {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		tick := obs[i].tick
		var events, censored int64
		for i < len(obs) && obs[i].tick == tick {
			if obs[i].event {
				events++
			} else {
				censored++
			}
			i++
		}
		// An event and censor tied at the same duration share the pre-tick
		// risk set. Remove all terminal observations only after this product.
		if events > 0 {
			estimate.Mul(estimate, step.SetFrac64(atRisk-events, atRisk))
		}
		result := al.Inputs{"tick": tick, "at_risk": atRisk, "events": events, "censored": censored,
			"survival_num": estimate.Num().String(), "survival_den": estimate.Denom().String()}
		b, err := json.Marshal(result)
		if err != nil {
			return nil, al.Reject(al.Failed)
		}
		size += len(b)
		if len(out) > 0 {
			size++
		}
		if size > kaplanMeierMaxOutput {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, result)
		atRisk -= events + censored
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}
