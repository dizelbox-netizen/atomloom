package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
)

func queueResultPinnedCommand(ctx context.Context, args []string) (workerqueue.PinnedJobResult, error) {
	var zero workerqueue.PinnedJobResult
	if len(args) != 9 || args[0] != "queue-result-pinned" || args[1] != "--dir" || !queueCLIPath(args[2]) ||
		args[3] != "--job" || !queueResultID(args[4]) || args[5] != "--expect-plan" || !formulaPin(args[6]) ||
		args[7] != "--expect-task" || !formulaPin(args[8]) {
		return zero, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return zero, al.Reject(al.Canceled)
	}
	state, e := readQueueStatusStore(args[2])
	if e != nil {
		return zero, safeQueueRunError(e)
	}
	if ctx.Err() != nil {
		return zero, al.Reject(al.Canceled)
	}
	result, e := workerqueue.InspectPinnedResult(state, args[4], args[6], args[8])
	if ctx.Err() != nil {
		return zero, al.Reject(al.Canceled)
	}
	if e != nil {
		return zero, safeQueueRunError(e)
	}
	return result, nil
}
