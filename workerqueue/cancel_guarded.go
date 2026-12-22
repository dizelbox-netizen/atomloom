package workerqueue

import (
	"context"
	"encoding/hex"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

// CancelBeforeClaim cancels only a committed queued or retrying record while
// comparing its complete task identity and consumed attempt counter in one
// transaction. It never advances a lease or stops a running worker. Normal
// terminal cleanup is not a secure erase and preserves settled receipts.
func (q *Queue) CancelBeforeClaim(ctx context.Context, id, plan, task string, attempt int) (Receipt, error) {
	validPin := func(pin string) bool {
		if len(pin) != 64 {
			return false
		}
		raw, err := hex.DecodeString(pin)
		return err == nil && hex.EncodeToString(raw) == pin
	}
	if !validID(id) || !validPin(plan) || !validPin(task) || attempt < 0 || attempt >= maxAttempts {
		return Receipt{}, al.Reject(al.Invalid)
	}
	if err := queueCanceled(ctx); err != nil {
		return Receipt{}, err
	}
	var out Receipt
	err := q.db.Update(func(s *al.State) error {
		if err := queueCanceled(ctx); err != nil {
			return err
		}
		if _, err := q.readManifest(*s); err != nil {
			return err
		}
		view, err := InspectJobStatus(*s, id, time.Time{})
		if err != nil {
			return err
		}
		if (view.Status != Queued && view.Status != Retrying) || view.Attempt != attempt {
			return al.Reject(al.Conflict)
		}
		r, err := readJob(*s, id)
		if err != nil {
			return err
		}
		if r.PlanHash != plan || r.TaskHash != task || r.Node != "" || r.Token != "" ||
			len(r.Formula) == 0 || len(r.Formula) > maxProposal || len(r.Inputs) == 0 ||
			len(r.Inputs) > maxInput || len(r.Result) != 0 {
			return al.Reject(al.Conflict)
		}
		if task != fingerprint("atomloom/workerqueue/task/v1", id, plan, r.Formula, r.Inputs, r.MaxAttempts) {
			return al.Reject(al.Conflict)
		}
		if r.Status == Queued && len(r.History) != 0 {
			return al.Reject(al.Conflict)
		}
		if r.Status == Retrying {
			if len(r.History) == 0 || (r.Error != al.Temporary && r.Error != al.Unavailable) {
				return al.Reject(al.Conflict)
			}
			last := r.History[len(r.History)-1].Receipt
			if last.Job != id || last.Attempt != attempt || last.Status != Retrying ||
				last.Error != r.Error || !last.Due.Equal(r.Due) {
				return al.Reject(al.Conflict)
			}
		}
		r.terminal(Canceled, al.Canceled, q.clock.Now())
		if err := queueCanceled(ctx); err != nil {
			return err
		}
		out = Receipt{Job: id, Attempt: r.Attempt, Status: r.Status, Error: r.Error}
		return writeRecord(s, jobPrefix+id, r)
	})
	if err != nil {
		return Receipt{}, err
	}
	return out, nil
}
