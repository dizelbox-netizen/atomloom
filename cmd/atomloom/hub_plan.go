package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/packs"
)

func hubPlanCommand(ctx context.Context, base al.Snapshot, args []string) (packs.InstallPlan, error) {
	var empty packs.InstallPlan
	if len(args) < 4 || (len(args)-1)%3 != 0 {
		return empty, al.Reject(al.Invalid)
	}
	count := (len(args) - 1) / 3
	if count > maxHubPacks {
		return empty, al.Reject(al.Limit)
	}
	sources := make([]packs.PinnedSource, 0, count)
	remaining := int64(8 << 20)
	for i := 1; i < len(args); i += 3 {
		if ctx.Err() != nil {
			return empty, al.Reject(al.Canceled)
		}
		if args[i] != "--pack" || !formulaOptionPath(args[i+1]) || len(args[i+2]) != 64 {
			return empty, al.Reject(al.Invalid)
		}
		raw, err := readHubFile(args[i+1], min(int64(1<<20), remaining))
		if err != nil {
			return empty, al.Reject(al.CodeOf(err))
		}
		remaining -= int64(len(raw))
		sources = append(sources, packs.PinnedSource{Bytes: raw, SHA256: args[i+2]})
	}
	result, err := packs.PlanPinnedInstall(base, sources)
	if ctx.Err() != nil {
		return empty, al.Reject(al.Canceled)
	}
	return result, err
}
