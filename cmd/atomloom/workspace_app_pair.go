package main

import (
	"context"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/internal/appartifact"
)

func workspaceAppPairCommand(ctx context.Context, atoms al.Snapshot, args []string) (any, error) {
	refuse := func(code al.Code) (any, error) { return nil, al.Reject(code) }
	if len(args) != 14 || args[0] != "workspace-app-pair" || !appartifact.ValidPairName(args[1]) {
		return refuse(al.Invalid)
	}
	var routes [2]appartifact.PairMethod
	var files, pins [2]string
	for n, i := range []int{2, 8} {
		if args[i] != "--method" || !appartifact.ValidPairName(args[i+1]) || !formulaOptionPath(args[i+2]) ||
			strings.IndexByte(args[i+2], 0) >= 0 || !formulaPin(args[i+3]) || !formulaPin(args[i+4]) || !appLockPort(args[i+5]) {
			return refuse(al.Invalid)
		}
		routes[n] = appartifact.PairMethod{Name: args[i+1], ExpectedPlan: args[i+4], Output: args[i+5]}
		files[n], pins[n] = args[i+2], args[i+3]
	}
	if routes[0].Name == routes[1].Name {
		return refuse(al.Conflict)
	}
	for n := range routes {
		if ctx.Err() != nil {
			return refuse(al.Canceled)
		}
		raw, e := readHubFile(files[n], al.MaxBytes)
		if e != nil {
			return refuse(al.CodeOf(e))
		}
		source, e := reviewedWorkspaceSource(ctx, raw, pins[n])
		if e != nil {
			return refuse(al.CodeOf(e))
		}
		p, e := compileFlatWorkspaceApp(atoms, source)
		if e != nil {
			return refuse(al.CodeOf(e))
		}
		routes[n].Plan = p
	}
	raw, e := appartifact.BuildPair(ctx, atoms, args[1], routes)
	if e != nil {
		return refuse(al.CodeOf(e))
	}
	return raw, nil
}
