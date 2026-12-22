package std

import (
	"cmp"
	"context"
	"math/big"
	"slices"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	observationRevisionRows     = 2048
	observationRevisionKeyBytes = 128
)

func registerObservationRevisions(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "records.observation_revision_history_int", Version: "1.0.0",
			Inputs: al.Ports{"rows": al.Records, "cutoff": al.Int}, Output: al.Records, Effect: al.Pure},
		Apply: observationRevisionHistory,
	})
}

func observationRevisionHistory(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw, cutoff := in["rows"].([]any), in["cutoff"].(int64)
	if len(raw) > observationRevisionRows {
		return nil, al.Reject(al.Limit)
	}
	type subject struct {
		key      string
		observed int64
	}
	type identity struct {
		subject
		available int64
	}
	type release struct {
		identity
		value int64
	}
	known := make([]release, 0, len(raw))
	seen := make(map[identity]bool, len(raw))
	for _, r := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := r.(al.Inputs)
		key, kOK := row["key"].(string)
		observed, oOK := row["observed"].(int64)
		available, aOK := row["available"].(int64)
		value, vOK := row["value"].(int64)
		if len(row) != 4 || !kOK || !oOK || !aOK || !vOK || available < observed || key == "" || !utf8.ValidString(key) {
			return nil, al.Reject(al.Invalid)
		}
		if len(key) > observationRevisionKeyBytes {
			return nil, al.Reject(al.Limit)
		}
		id := identity{subject{key, observed}, available}
		if seen[id] {
			return nil, al.Reject(al.Conflict)
		}
		seen[id] = true
		if available <= cutoff {
			known = append(known, release{id, value})
		}
	}
	slices.SortFunc(known, func(a, b release) int {
		if c := cmp.Compare(a.key, b.key); c != 0 {
			return c
		}
		if c := cmp.Compare(a.observed, b.observed); c != 0 {
			return c
		}
		return cmp.Compare(a.available, b.available)
	})
	out := make([]any, 0, len(known))
	var diff, priorI big.Int
	for i, row := range known {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		status := "initial"
		var priorAt, priorValue, delta any
		if i > 0 && known[i-1].subject == row.subject {
			prior := known[i-1]
			priorAt, priorValue = prior.available, prior.value
			status = "revised"
			if prior.value == row.value {
				status = "repeated"
			}
			diff.SetInt64(row.value)
			delta = diff.Sub(&diff, priorI.SetInt64(prior.value)).String()
		}
		out = append(out, al.Inputs{"key": row.key, "observed": row.observed, "available": row.available, "value": row.value,
			"prior_available": priorAt, "prior_value": priorValue, "delta": delta, "status": status})
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}
