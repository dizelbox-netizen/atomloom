package main

import (
	"context"
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func definitionContractCommand(ctx context.Context, atoms al.Snapshot, args []string) (any, error) {
	if len(args) != 10 || args[0] != "definition-contract" || args[1] != "--profile" || args[2] != "v1" ||
		args[3] != "--bundle" || args[6] != "--entry-plan" || args[8] != "--operation" ||
		!definitionImportPath(args[4]) || !formulaPin(args[5]) || !formulaPin(args[7]) || !al.ValidOperationKey(args[9]) {
		return nil, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw, err := readHubFile(args[4], textdsl.MaxDefinitionContractBytes)
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	report, err := textdsl.InspectDefinitionContract(ctx, atoms, raw, args[5], args[7], args[9])
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	wire, err := json.Marshal(report)
	if err != nil {
		return nil, al.Reject(al.Failed)
	}
	if len(wire)+1 > 256<<10 {
		return nil, al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return json.RawMessage(wire), nil
}
