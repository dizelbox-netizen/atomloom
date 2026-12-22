package main

import (
	"context"
	"strconv"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/internal/workspacejob"
)

type workspaceJob = workspacejob.Job

func workspaceJobCommand(ctx context.Context, atoms al.Snapshot, args []string) (any, error) {
	if len(args) != 10 || !queueCLIPath(args[1]) || args[2] != "--expect-workspace" || !formulaPin(args[3]) ||
		args[4] != "--expect-plan" || !formulaPin(args[5]) || args[6] != "--id" || args[8] != "--max-attempts" {
		return nil, al.Reject(al.Invalid)
	}
	attempts, err := strconv.Atoi(args[9])
	if err != nil || attempts < 1 || attempts > 16 || strconv.Itoa(attempts) != args[9] {
		return nil, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	formula, rawInputs, err := loadStudioWorkspace(args[1], args[3])
	if err != nil {
		return nil, err
	}
	job, _, err := workspacejob.Build(ctx, atoms, formula, rawInputs, args[5], args[7], attempts)
	if err != nil {
		return nil, err
	}
	return job, nil
}
