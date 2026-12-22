package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func benchmarkDraftsCommand(ctx context.Context, atoms al.Snapshot, args []string) (any, error) {
	if len(args) < 4 {
		return nil, al.Reject(al.Invalid)
	}
	if len(args) > 2+lab.MaxBenchmarkDrafts {
		return nil, al.Reject(al.Limit)
	}
	v, e := draftJSON(args[0], 64<<10)
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	c, e := lab.DecodeDraftContract(v)
	if e != nil {
		return nil, e
	}
	v, e = draftJSON(args[1], 1<<20)
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	cases, e := lab.DecodeDraftCases(v)
	if e != nil {
		return nil, e
	}
	docs := make([][]byte, 0, len(args)-2)
	for _, path := range args[2:] {
		src, e := readHubFile(path, lab.MaxDraftBytes)
		if e != nil {
			return nil, al.Reject(al.CodeOf(e))
		}
		docs = append(docs, src)
	}
	return lab.BenchmarkDrafts(ctx, atoms, c, docs, cases)
}
