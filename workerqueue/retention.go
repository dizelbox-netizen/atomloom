package workerqueue

import (
	"context"
	"encoding/json"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

// PruneTerminal removes at most limit terminal jobs at or before cutoff,
// oldest submission first. The coordinator clock must have reached cutoff.
// A pruned result and completion receipt are no longer available, but its ID
// remains reserved for the lifetime of this Store. A pruned completion cannot
// affect a later task. Retired identity tracking has a fixed ceiling; pruning
// beyond it fails closed, leaving the selected rows unchanged.
//
// There is no automatic retention or implicit action on the clock alone.
// Records from older stores that have no terminal timestamp are not eligible.
func (q *Queue) PruneTerminal(ctx context.Context, cutoff time.Time, limit int) ([]string, error) {
	if cutoff.IsZero() || limit < 1 || limit > maxJobs {
		return nil, al.Reject(al.Invalid)
	}
	if e := queueCanceled(ctx); e != nil {
		return nil, e
	}
	pruned := make([]string, 0, limit)
	e := q.db.Update(func(s *al.State) error {
		if e := queueCanceled(ctx); e != nil {
			return e
		}
		if cutoff.After(q.clock.Now()) {
			return al.Reject(al.Invalid)
		}
		m, e := q.readManifest(*s)
		if e != nil {
			return e
		}
		kept := make([]string, 0, len(m.IDs))
		for _, id := range m.IDs {
			if e := queueCanceled(ctx); e != nil {
				return e
			}
			if len(pruned) == limit {
				kept = append(kept, id)
				continue
			}
			r, e := readJob(*s, id)
			if e != nil {
				return e
			}
			switch r.Status {
			case Succeeded, Rejected, Canceled:
				if !r.TerminalAt.IsZero() && !r.TerminalAt.After(cutoff) {
					if _, exists := s.Data[retiredPrefix+id]; exists {
						return al.Reject(al.Conflict)
					}
					pruned = append(pruned, id)
					continue
				}
			}
			kept = append(kept, id)
		}
		if len(pruned) == 0 {
			return unchanged
		}
		if len(pruned) > maxRetired-m.Retired {
			return al.Reject(al.Limit)
		}
		for _, id := range pruned {
			delete(s.Data, jobPrefix+id)
			s.Data[retiredPrefix+id] = json.RawMessage("true")
		}
		m.IDs, m.Retired = kept, m.Retired+len(pruned)
		if e := queueCanceled(ctx); e != nil {
			return e
		}
		return writeRecord(s, stateKey, m)
	})
	if e != nil && e != unchanged {
		return nil, e
	}
	return pruned, nil
}
