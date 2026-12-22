package main

import (
	"context"
	"path/filepath"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func verifyCaseMaterializationCommand(ctx context.Context, atoms al.Snapshot, args []string) (any, error) {
	refuse := func(code al.Code) (any, error) { return nil, al.Reject(code) }
	if len(args) != 12 || args[0] != "verify-case-materialization" || args[1] != "--profile" || args[2] != "v1" ||
		args[3] != "--materializer" || args[6] != "--inputs" || args[9] != "--cases" {
		return refuse(al.Invalid)
	}
	seen := map[string]bool{}
	for _, i := range []int{4, 7, 10} {
		if !queueCLIPath(args[i]) || !formulaPin(args[i+1]) {
			return refuse(al.Invalid)
		}
		clean, e := filepath.Abs(args[i])
		if e != nil || seen[clean] {
			return refuse(al.Invalid)
		}
		seen[clean] = true
	}
	var data [3][]byte
	limits := [3]int64{lab.MaxDraftBytes, lab.MaxMaterializationInputsBytes, lab.MaxFormulaReplayCasesBytes}
	for j, i := range []int{4, 7, 10} {
		if ctx.Err() != nil {
			return refuse(al.Canceled)
		}
		raw, e := readHubFile(args[i], limits[j])
		if e != nil {
			return refuse(al.CodeOf(e))
		}
		if j != 0 && appShadowSHA(raw) != args[i+1] {
			return refuse(al.Conflict)
		}
		data[j] = raw
	}
	report, e := lab.VerifyCaseMaterialization(ctx, atoms, data[0], data[1], data[2], lab.MaterializationPins{
		PlanSHA256: args[5], InputsSHA256: args[8], CasesSHA256: args[11],
	})
	if e != nil {
		return refuse(al.CodeOf(e))
	}
	return report, nil
}
