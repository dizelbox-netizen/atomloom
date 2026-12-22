package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

type draftComparisonInput struct {
	contract             lab.DraftContract
	incumbent, candidate []byte
	cases                []lab.Scenario
}

func readDraftComparisonInput(args []string) (draftComparisonInput, error) {
	return readDraftComparisonWithCases(args, lab.DecodeDraftCases)
}

func readDraftComparisonWithCases(args []string, decode func(any) ([]lab.Scenario, error)) (draftComparisonInput, error) {
	var in draftComparisonInput
	if len(args) != 4 {
		return in, al.Reject(al.Invalid)
	}
	for _, arg := range args {
		if arg == "--details" || arg == "--measure" {
			return in, al.Reject(al.Invalid)
		}
	}
	cv, err := draftJSON(args[0], 64<<10)
	if err != nil {
		return in, al.Reject(al.CodeOf(err))
	}
	in.contract, err = lab.DecodeDraftContract(cv)
	if err != nil {
		return in, err
	}
	in.incumbent, err = readHubFile(args[1], lab.MaxDraftBytes)
	if err != nil {
		return in, al.Reject(al.CodeOf(err))
	}
	in.candidate, err = readHubFile(args[2], lab.MaxDraftBytes)
	if err != nil {
		return in, al.Reject(al.CodeOf(err))
	}
	tv, err := draftJSON(args[3], 1<<20)
	if err != nil {
		return in, al.Reject(al.CodeOf(err))
	}
	in.cases, err = decode(tv)
	return in, err
}

func compareDraftsCommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	if len(args) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	rest := args[1:]
	mode := ""
	if len(rest) > 0 && (rest[0] == "--measure" || rest[0] == "--details") {
		mode, rest = rest[0], rest[1:]
	}
	in, err := readDraftComparisonInput(rest)
	if err != nil {
		return nil, err
	}
	if mode == "--details" {
		return lab.CompareDraftsDetailed(ctx, s, in.contract, in.incumbent, in.candidate, in.cases)
	}
	if mode == "--measure" {
		return lab.CompareDraftsMeasured(ctx, s, in.contract, in.incumbent, in.candidate, in.cases)
	}
	return lab.CompareDrafts(ctx, s, in.contract, in.incumbent, in.candidate, in.cases)
}
