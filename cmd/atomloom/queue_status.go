package main

import (
	"context"
	"strings"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
)

func queueStatusCommand(ctx context.Context, args []string) (workerqueue.Diagnostics, error) {
	if (len(args) != 3 && len(args) != 5) || args[0] != "queue-status" || args[1] != "--dir" || !formulaOptionPath(args[2]) || strings.IndexByte(args[2], 0) >= 0 {
		return workerqueue.Diagnostics{}, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return workerqueue.Diagnostics{}, al.Reject(al.Canceled)
	}
	var at time.Time
	if len(args) == 5 {
		if args[3] != "--at" {
			return workerqueue.Diagnostics{}, al.Reject(al.Invalid)
		}
		var err error
		at, err = parseEventStatusAt(args[4])
		if err != nil || at.IsZero() {
			return workerqueue.Diagnostics{}, al.Reject(al.Invalid)
		}
	}
	state, e := readQueueStatusStore(args[2])
	if e != nil {
		return workerqueue.Diagnostics{}, e
	}
	if ctx.Err() != nil {
		return workerqueue.Diagnostics{}, al.Reject(al.Canceled)
	}
	if len(args) == 5 {
		return workerqueue.InspectStateAt(state, at)
	}
	return workerqueue.InspectState(state)
}
