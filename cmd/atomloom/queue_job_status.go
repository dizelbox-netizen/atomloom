package main

import (
	"context"
	"strings"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
)

func queueJobStatusCommand(ctx context.Context, args []string) (any, error) {
	if (len(args) != 5 && len(args) != 7) || args[1] != "--dir" || !queueCLIPath(args[2]) ||
		args[3] != "--job" || !queueCLIPath(args[4]) || len(args[4]) > 64 || strings.Contains(args[4], ".") || !al.ValidOperationKey(args[4]+"@1.0.0") {
		return nil, al.Reject(al.Invalid)
	}
	var at time.Time
	if len(args) == 7 {
		if args[5] != "--at" {
			return nil, al.Reject(al.Invalid)
		}
		var e error
		at, e = parseEventStatusAt(args[6])
		if e != nil || at.IsZero() {
			return nil, al.Reject(al.Invalid)
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	state, e := readQueueStatusStore(args[2])
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	view, e := workerqueue.InspectJobStatus(state, args[4], at)
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	return view, nil
}
