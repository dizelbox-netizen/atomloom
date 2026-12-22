package workerhttp

import (
	"context"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
)

// Compute runs one received assignment using a trusted, caller-owned atom
// snapshot. It does not renew or complete the lease. The coordinator remains
// the final authority on whether the result arrived before expiration.
func Compute(ctx context.Context, atoms al.Snapshot, a workerqueue.Assignment) (al.Inputs, error) {
	if !wireDigest.MatchString(a.PlanHash) || len(a.Formula) == 0 || len(a.Inputs) == 0 || a.LeaseUntil.IsZero() {
		return nil, al.Reject(al.Invalid)
	}
	if len(a.Formula) > 256<<10 || len(a.Inputs) > 256<<10 {
		return nil, al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if !time.Now().Before(a.LeaseUntil) {
		return nil, al.Reject(al.Conflict)
	}
	ctx, cancel := context.WithDeadline(ctx, a.LeaseUntil)
	defer cancel()
	plan, e := textdsl.CompileDocumentJSON(a.Formula, al.Compiler{Atoms: atoms})
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	if e = plan.RequirePure(); e != nil {
		return nil, e
	}
	if plan.Hash() != a.PlanHash {
		return nil, al.Reject(al.Version)
	}
	raw, e := al.Decode(a.Inputs)
	in, ok := raw.(al.Inputs)
	if e != nil || !ok {
		return nil, al.Reject(al.Invalid)
	}
	return plan.Execute(ctx, in, al.Limits{Timeout: 10 * time.Second, Steps: 10000, Bytes: 512 << 10, Workers: 2})
}
