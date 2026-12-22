package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
)

func queueResultCommand(ctx context.Context, args []string) (workerqueue.JobResult, error) {
	var empty workerqueue.JobResult
	if len(args) != 5 || args[0] != "queue-result" || args[1] != "--dir" || !queueCLIPath(args[2]) ||
		args[3] != "--job" || !queueResultID(args[4]) {
		return empty, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return empty, al.Reject(al.Canceled)
	}
	state, e := readQueueStatusStore(args[2])
	if e != nil {
		return empty, safeQueueRunError(e)
	}
	if ctx.Err() != nil {
		return empty, al.Reject(al.Canceled)
	}
	result, e := workerqueue.InspectResult(state, args[4])
	if e != nil {
		return empty, safeQueueRunError(e)
	}
	return result, nil
}

func queueResultID(s string) bool {
	if len(s) < 1 || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
			continue
		}
		if i > 0 && ((c >= '0' && c <= '9') || c == '_' || c == '-') {
			continue
		}
		return false
	}
	return true
}
