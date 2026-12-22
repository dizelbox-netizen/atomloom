package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

// Offline only. Access revisions and live grants belong to a trusted host.
func actionSequenceCommand(ctx context.Context, r *al.Registry, args []string) (any, error) {
	plan := len(args) == 2 && args[0] == "action-sequence-plan"
	replay := len(args) == 4 && args[0] == "replay-action-sequence" && args[2] == "--replay" && checkpointPath(args[3])
	if !(plan || replay) || !checkpointPath(args[1]) {
		return nil, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	spec, err := readHubFile(args[1], al.MaxBytes)
	if err != nil {
		return nil, err
	}
	if plan {
		return webdata.PlanActionSequence(r, spec)
	}
	replies, err := readHubFile(args[3], al.MaxBytes)
	if err != nil {
		return nil, err
	}
	return webdata.ReplayActionSequence(ctx, r, spec, replies)
}
