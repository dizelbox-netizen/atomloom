package main

import (
	"context"
	"encoding/json"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

const outputDraftReceiptLimit = 2 << 20

func outputDraftCommand(ctx context.Context, atoms al.Snapshot, args []string) (any, error) {
	if len(args) != 12 || args[0] != "output-draft" || args[1] != "--profile" || args[2] != "v1" ||
		args[3] != "--source" || args[6] != "--plan" || args[8] != "--output" || args[10] != "--name" ||
		!formulaOptionPath(args[4]) || args[4] == "-" || len(args[4]) > 4096 || strings.IndexByte(args[4], 0) >= 0 ||
		!formulaPin(args[5]) || !formulaPin(args[7]) || !appLockPort(args[9]) || !appLockPort(args[11]) {
		return nil, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw, e := readHubFile(args[4], textdsl.MaxBytes)
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	draft, e := textdsl.DeriveOutputDraft(ctx, atoms, raw, textdsl.OutputDraftRequest{
		ExpectedSource: args[5], ExpectedPlan: args[7], Output: args[9], Name: args[11],
	})
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	reply, e := json.Marshal(struct {
		Schema int    `json:"schema"`
		Status string `json:"status"`
		textdsl.OutputDraft
	}{1, "draft", draft})
	if e != nil {
		return nil, al.Reject(al.Failed)
	}
	if len(reply)+1 > outputDraftReceiptLimit {
		return nil, al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return json.RawMessage(reply), nil
}
