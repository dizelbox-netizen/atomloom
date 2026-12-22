package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func draftJSON(path string, limit int64) (any, error) {
	b, e := readHubFile(path, limit)
	if e != nil {
		return nil, e
	}
	return al.Decode(b)
}

func draftCommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	if len(args) != 4 {
		return nil, al.Reject(al.Invalid)
	}
	cv, e := draftJSON(args[1], 64<<10)
	if e != nil {
		return nil, e
	}
	c, e := lab.DecodeDraftContract(cv)
	if e != nil {
		return nil, e
	}
	tv, e := draftJSON(args[3], 1<<20)
	if e != nil {
		return nil, e
	}
	cases, e := lab.DecodeDraftCases(tv)
	if e != nil {
		return nil, e
	}
	proposal, e := readHubFile(args[2], 256<<10)
	if e != nil {
		return nil, e
	}
	return lab.CheckDraft(ctx, s, c, proposal, cases)
}
