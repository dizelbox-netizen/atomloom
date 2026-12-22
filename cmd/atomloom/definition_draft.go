package main

import (
	"context"
	"encoding/json"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

const definitionDraftReceiptLimit = 2 << 20

func definitionDraftCommand(ctx context.Context, atoms al.Snapshot, args []string) (any, error) {
	if len(args) != 12 || args[0] != "definition-draft" || args[1] != "--profile" || args[2] != "v1" ||
		args[3] != "--source" || args[6] != "--entry-plan" || args[8] != "--operation" || args[10] != "--definition-plan" ||
		!formulaOptionPath(args[4]) || args[4] == "-" || len(args[4]) > 4096 || strings.IndexByte(args[4], 0) >= 0 ||
		!formulaPin(args[5]) || !formulaPin(args[7]) || !al.ValidOperationKey(args[9]) || !formulaPin(args[11]) {
		return nil, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw, err := readHubFile(args[4], textdsl.MaxBytes)
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	draft, err := textdsl.DeriveDefinitionDraft(ctx, atoms, raw, textdsl.DefinitionDraftRequest{
		ExpectedSource: args[5], ExpectedEntry: args[7], Operation: args[9], ExpectedDefinition: args[11],
	})
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	reply, err := json.Marshal(struct {
		Schema int    `json:"schema"`
		Status string `json:"status"`
		textdsl.DefinitionDraft
	}{1, "draft", draft})
	if err != nil {
		return nil, al.Reject(al.Failed)
	}
	if len(reply)+1 > definitionDraftReceiptLimit {
		return nil, al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return json.RawMessage(reply), nil
}
