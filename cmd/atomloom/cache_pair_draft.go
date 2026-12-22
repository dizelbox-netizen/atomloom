package main

import (
	"context"
	"encoding/json"
	"io"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func cachePairDraftCommand(ctx context.Context, args []string, stdin io.Reader) (any, error) {
	refuse := func(code al.Code) (any, error) { return nil, al.Reject(code) }
	if len(args) < 4 || args[0] != "draft-cache-pair" || args[1] != "--profile" || args[2] != "v1" {
		return refuse(al.Invalid)
	}
	var sourcePath string
	var pins []string
	switch args[3] {
	case "--source":
		if len(args) != 12 || !packWrapPath(args[4]) || args[4] == "-" || len(args[4]) > 4096 {
			return refuse(al.Invalid)
		}
		sourcePath, pins = args[4], args[5:]
	case "--source-stdin":
		if len(args) != 11 || stdin == nil {
			return refuse(al.Invalid)
		}
		pins = args[4:]
	default:
		return refuse(al.Invalid)
	}
	if !formulaPin(pins[0]) || pins[1] != "--plan" || !formulaPin(pins[2]) ||
		pins[3] != "--first" || !appLockPort(pins[4]) || pins[5] != "--second" ||
		!appLockPort(pins[6]) || pins[4] == pins[6] {
		return refuse(al.Invalid)
	}
	if ctx.Err() != nil {
		return refuse(al.Canceled)
	}
	var raw []byte
	var err error
	if sourcePath != "" {
		raw, err = readHubFile(sourcePath, lab.MaxDraftBytes)
		if err != nil {
			return refuse(al.CodeOf(err))
		}
	} else {
		raw, err = io.ReadAll(io.LimitReader(stdin, lab.MaxDraftBytes+1))
		if ctx.Err() != nil {
			return refuse(al.Canceled)
		}
		if err != nil {
			return refuse(al.Unavailable)
		}
		if len(raw) > lab.MaxDraftBytes {
			return refuse(al.Limit)
		}
	}
	draft, err := lab.DraftCachePair(ctx, raw, lab.CachePairDraftRequest{
		ExpectedSource: pins[0], ExpectedPlan: pins[2], First: pins[4], Second: pins[6],
	})
	if err != nil {
		return refuse(al.CodeOf(err))
	}
	encoded, err := json.Marshal(draft)
	if err != nil {
		return refuse(al.Failed)
	}
	if len(encoded)+1 > outputDraftReceiptLimit {
		return refuse(al.Limit)
	}
	if ctx.Err() != nil {
		return refuse(al.Canceled)
	}
	return json.RawMessage(encoded), nil
}
