package workerqueue

import (
	"encoding/hex"
	"encoding/json"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

// StatusCounts reports the last committed queue state. In particular, a
// running record remains running after expiry until a coordinator advances it.
type StatusCounts struct {
	Queued    int `json:"queued"`
	Running   int `json:"running"`
	Retrying  int `json:"retrying"`
	Succeeded int `json:"succeeded"`
	Rejected  int `json:"rejected"`
	Canceled  int `json:"canceled"`
}

// LeaseOverview classifies the current snapshot at the supplied instant.
// It is not an historical snapshot or a liveness check.
type LeaseOverview struct {
	At             time.Time `json:"at"`
	RunningActive  int       `json:"running_active"`
	RunningExpired int       `json:"running_expired"`
	RetryDue       int       `json:"retry_due"`
	RetryWaiting   int       `json:"retry_waiting"`
}

type Diagnostics struct {
	Status        string         `json:"status"`
	Counts        StatusCounts   `json:"counts"`
	Retained      int            `json:"retained"`
	Retired       int            `json:"retired"`
	RetainedLimit int            `json:"retained_limit"`
	RetiredLimit  int            `json:"retired_limit"`
	Leases        *LeaseOverview `json:"leases,omitempty"`
}

// Inspect reads existing queue metadata from a trusted owner's Store. Unlike
// New, it does not create, configure, or update any state.
func Inspect(store al.Store) (Diagnostics, error) {
	if store == nil {
		return Diagnostics{}, al.Reject(al.Invalid)
	}
	var out Diagnostics
	e := store.View(func(state al.State) error {
		var e error
		out, e = InspectState(state)
		return e
	})
	if e != nil {
		return Diagnostics{}, e
	}
	return out, nil
}

// InspectState summarizes an already-authenticated private store snapshot.
// The report has no task IDs, node IDs, tokens, paths, or task data.
func InspectState(state al.State) (Diagnostics, error) {
	return inspectState(state, nil)
}

// InspectStateAt adds read-only lease/retry counts for the supplied instant.
func InspectStateAt(state al.State, at time.Time) (Diagnostics, error) {
	at = at.UTC()
	if at.IsZero() || at.Year() < 1 || at.Year() > 9999 {
		return Diagnostics{}, al.Reject(al.Invalid)
	}
	return inspectState(state, &LeaseOverview{At: at})
}

func inspectState(state al.State, leases *LeaseOverview) (Diagnostics, error) {
	raw, ok := state.Data[stateKey]
	if !ok {
		return Diagnostics{}, al.Reject(al.Unavailable)
	}
	var manifest manifest
	if len(raw) > 8<<10 || json.Unmarshal(raw, &manifest) != nil || len(manifest.IDs) > maxJobs ||
		manifest.Retired < 0 || manifest.Retired > maxRetired {
		return Diagnostics{}, al.Reject(al.Conflict)
	}
	configHash, e := hex.DecodeString(manifest.ConfigHash)
	if e != nil || len(configHash) != 32 || hex.EncodeToString(configHash) != manifest.ConfigHash {
		return Diagnostics{}, al.Reject(al.Conflict)
	}
	out := Diagnostics{Status: "ok", Retained: len(manifest.IDs), Retired: manifest.Retired, RetainedLimit: maxJobs, RetiredLimit: maxRetired, Leases: leases}
	seen := make(map[string]bool, len(manifest.IDs))
	for _, id := range manifest.IDs {
		if !validID(id) || seen[id] {
			return Diagnostics{}, al.Reject(al.Conflict)
		}
		seen[id] = true
		var header struct {
			Job        string
			Status     Status
			LeaseUntil json.RawMessage
			Due        json.RawMessage
		}
		if json.Unmarshal(state.Data[jobPrefix+id], &header) != nil || header.Job != id {
			return Diagnostics{}, al.Reject(al.Conflict)
		}
		switch header.Status {
		case Queued:
			out.Counts.Queued++
		case Running:
			out.Counts.Running++
			if leases != nil {
				var deadline time.Time
				if json.Unmarshal(header.LeaseUntil, &deadline) != nil || deadline.IsZero() {
					return Diagnostics{}, al.Reject(al.Conflict)
				}
				if leases.At.Before(deadline) {
					leases.RunningActive++
				} else {
					leases.RunningExpired++
				}
			}
		case Retrying:
			out.Counts.Retrying++
			if leases != nil {
				var due time.Time
				if json.Unmarshal(header.Due, &due) != nil || due.IsZero() {
					return Diagnostics{}, al.Reject(al.Conflict)
				}
				if leases.At.Before(due) {
					leases.RetryWaiting++
				} else {
					leases.RetryDue++
				}
			}
		case Succeeded:
			out.Counts.Succeeded++
		case Rejected:
			out.Counts.Rejected++
		case Canceled:
			out.Counts.Canceled++
		default:
			return Diagnostics{}, al.Reject(al.Conflict)
		}
	}
	return out, nil
}
