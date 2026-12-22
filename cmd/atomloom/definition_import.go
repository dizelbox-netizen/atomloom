package main

import (
	"context"
	"encoding/json"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

const definitionImportReceiptLimit = 2 << 20

func definitionImportPath(s string) bool {
	return formulaOptionPath(s) && s != "-" && len(s) <= 4096 && strings.IndexByte(s, 0) < 0
}

func definitionImportCommand(ctx context.Context, atoms al.Snapshot, args []string) (any, error) {
	if len(args) != 15 || args[0] != "definition-import" || args[1] != "--profile" || (args[2] != "v1" && args[2] != "v2") ||
		args[3] != "--bundle" || args[6] != "--entry-plan" || args[8] != "--definition" ||
		args[11] != "--definition-plan" || args[13] != "--operation" ||
		!definitionImportPath(args[4]) || !definitionImportPath(args[9]) || !formulaPin(args[5]) ||
		!formulaPin(args[7]) || !formulaPin(args[10]) || !formulaPin(args[12]) || !al.ValidOperationKey(args[14]) {
		return nil, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	target, err := readHubFile(args[4], textdsl.MaxDefinitionImportBytes)
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	source, err := readHubFile(args[9], textdsl.MaxDefinitionImportBytes)
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	importDraft := textdsl.ImportDefinitionDraft
	if args[2] == "v2" {
		importDraft = textdsl.ImportDefinitionBundle
	}
	draft, err := importDraft(ctx, atoms, target, source, textdsl.DefinitionImportRequest{
		ExpectedBundle: args[5], ExpectedEntry: args[7], ExpectedSource: args[10],
		ExpectedDefinition: args[12], Operation: args[14],
	})
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	wire, err := json.Marshal(struct {
		Schema int    `json:"schema"`
		Status string `json:"status"`
		textdsl.DefinitionImport
	}{1, "draft", draft})
	if err != nil {
		return nil, al.Reject(al.Failed)
	}
	if len(wire)+1 > definitionImportReceiptLimit {
		return nil, al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return json.RawMessage(wire), nil
}
