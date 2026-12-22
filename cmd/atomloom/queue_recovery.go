package main

import (
	"context"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
)

type queueCheckReceipt struct {
	PlanSHA256 string `json:"plan_sha256"`
	TaskSHA256 string `json:"task_sha256"`
}

func prepareQueueCLISubmission(ctx context.Context, atoms al.Snapshot, path string) (queueCLISubmission, workerqueue.Snapshot, error) {
	var job queueCLISubmission
	var zero workerqueue.Snapshot
	raw, e := readHubFile(path, queueCLIJobBytes)
	if e != nil {
		return job, zero, safeQueueRunError(e)
	}
	job, e = parseQueueCLIJobMode(raw, true)
	if e != nil {
		return job, zero, safeQueueRunError(e)
	}
	mem, e := workerqueue.New(new(al.Memory), atoms, nil, queueCLIConfig())
	if e != nil {
		return job, zero, safeQueueRunError(e)
	}
	r, e := job.submit(ctx, mem)
	if e != nil {
		return job, zero, safeQueueRunError(e)
	}
	if ctx.Err() != nil {
		return job, zero, al.Reject(al.Canceled)
	}
	return job, r, nil
}
func queueCheckJobCommand(ctx context.Context, atoms al.Snapshot, args []string) (any, error) {
	if len(args) != 3 || args[1] != "--job" || !queueCLIPath(args[2]) {
		return nil, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	_, r, e := prepareQueueCLISubmission(ctx, atoms, args[2])
	if e != nil {
		return nil, e
	}
	return queueCheckReceipt{r.PlanHash, r.TaskHash}, nil
}
func queueMatchJobCommand(ctx context.Context, args []string) (any, error) {
	if len(args) != 9 || args[1] != "--dir" || !queueCLIPath(args[2]) || args[3] != "--job" || !queueCLIPath(args[4]) || len(args[4]) > 64 || strings.Contains(args[4], ".") || !al.ValidOperationKey(args[4]+"@1.0.0") || args[5] != "--expect-plan" || !formulaPin(args[6]) || args[7] != "--expect-task" || !formulaPin(args[8]) {
		return nil, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	state, e := readQueueStatusStore(args[2])
	if e != nil {
		return nil, safeQueueRunError(e)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	out, e := workerqueue.MatchJobIdentity(state, args[4], args[6], args[8])
	if e != nil {
		return nil, safeQueueRunError(e)
	}
	return out, nil
}
