package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

// run-stats runs an explicitly selected local pure plan, but returns only
// its measured resource counters. No pack, provider or run hooks are accepted.
func runStatsCommand(ctx context.Context, atoms al.Snapshot, args []string) (any, error) {
	if (len(args) != 2 && len(args) != 4) || !formulaOptionPath(args[1]) {
		return nil, al.Reject(al.Invalid)
	}
	if len(args) == 4 && (args[2] != "--input" || !formulaOptionPath(args[3])) {
		return nil, al.Reject(al.Invalid)
	}
	commandError := func(e error) (any, error) { return nil, al.Reject(al.CodeOf(e)) }
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw, e := readHubFile(args[1], al.MaxBytes)
	if e != nil {
		return commandError(e)
	}
	p, e := textdsl.CompileWorkflowDocument(raw, al.Compiler{Atoms: atoms})
	if e != nil {
		return commandError(e)
	}
	in := al.Inputs{}
	if len(args) == 4 {
		raw, e = readHubFile(args[3], al.MaxBytes)
		if e != nil {
			return commandError(e)
		}
		v, e := al.Decode(raw)
		if e != nil {
			return commandError(e)
		}
		var ok bool
		in, ok = v.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	stats, e := p.Measure(ctx, in, al.Limits{})
	if e != nil {
		return commandError(e)
	}
	return struct {
		Schema int `json:"schema"`
		al.RunStats
	}{1, stats}, nil
}
