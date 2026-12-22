package main

import (
	"context"
	"strconv"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
)

func queueCancelCommand(ctx context.Context, atoms al.Snapshot, args []string) (any, error) {
	if len(args) != 11 || args[1] != "--dir" || !queueCLIPath(args[2]) ||
		args[3] != "--job" || !queueCLIPath(args[4]) || len(args[4]) > 64 ||
		strings.Contains(args[4], ".") || !al.ValidOperationKey(args[4]+"@1.0.0") ||
		args[5] != "--expect-plan" || !formulaPin(args[6]) ||
		args[7] != "--expect-task" || !formulaPin(args[8]) || args[9] != "--attempt" {
		return nil, al.Reject(al.Invalid)
	}
	attempt, err := strconv.Atoi(args[10])
	if err != nil || attempt < 0 || attempt > 15 || strconv.Itoa(attempt) != args[10] {
		return nil, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	store, closeStore, err := openQueueCLIRunStore(args[2])
	if err != nil {
		return nil, safeQueueRunError(err)
	}
	defer closeStore()
	q, err := workerqueue.OpenExisting(store, atoms, nil, queueCLIConfig())
	if err != nil {
		return nil, safeQueueRunError(err)
	}
	out, err := q.CancelBeforeClaim(ctx, args[4], args[6], args[8], attempt)
	if err != nil {
		return nil, safeQueueRunError(err)
	}
	return queueCLIReceipt{out.Job, out.Attempt, out.Status, out.Error}, nil
}
