package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func auditIntLiteralGridCommand(ctx context.Context, atoms al.Snapshot, args []string) (any, error) {
	fail := func(code al.Code) (any, error) { return nil, al.Reject(code) }
	if len(args) != 9 || args[0] != "audit-int-literal-grid" ||
		!queueCLIPath(args[1]) || args[1] == "-" || !queueCLIPath(args[2]) || args[2] == "-" ||
		args[3] != "--expect-request" || args[5] != "--expect-file" || args[7] != "--expect-incumbent" ||
		!formulaPin(args[4]) || !formulaPin(args[6]) || !formulaPin(args[8]) {
		return fail(al.Invalid)
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	raw, err := readHubFile(args[1], 512<<10)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != args[4] {
		return fail(al.Conflict)
	}
	incumbent, err := readHubFile(args[2], lab.MaxDraftBytes)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	sum = sha256.Sum256(incumbent)
	if hex.EncodeToString(sum[:]) != args[6] {
		return fail(al.Conflict)
	}
	req, err := decodeIntGrid(raw)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	return lab.AuditIntLiteralGrid(ctx, atoms, req.contract, incumbent, args[8], req.axes, req.cases, req.budget)
}

type decodedIntGrid struct {
	contract lab.DraftContract
	cases    []lab.Scenario
	axes     [2]lab.IntLiteralGridAxis
	budget   lab.IntLiteralGridBudget
}

func decodeIntGrid(raw []byte) (decodedIntGrid, error) {
	v, err := al.Decode(raw)
	if err != nil {
		return decodedIntGrid{}, al.Reject(al.CodeOf(err))
	}
	req, ok := v.(al.Inputs)
	runCap, runOK := req["max_runs"].(int64)
	stepCap, stepOK := req["max_steps_per_run"].(int64)
	rawAxes, axesOK := req["axes"].([]any)
	if !ok || len(req) != 6 || req["schema"] != int64(1) || !runOK || !stepOK ||
		runCap < 1 || stepCap < 1 || !axesOK || len(rawAxes) != 2 {
		return decodedIntGrid{}, al.Reject(al.Invalid)
	}
	if runCap > lab.MaxIntGridRuns || stepCap > lab.MaxIntGridRunSteps {
		return decodedIntGrid{}, al.Reject(al.Limit)
	}
	contract, err := lab.DecodeDraftContract(req["contract"])
	if err != nil {
		return decodedIntGrid{}, al.Reject(al.CodeOf(err))
	}
	cases, err := lab.DecodeDraftCases(req["calibration"])
	if err != nil {
		return decodedIntGrid{}, al.Reject(al.CodeOf(err))
	}
	var axes [2]lab.IntLiteralGridAxis
	for i, value := range rawAxes {
		row, ok := value.(al.Inputs)
		step, stepOK := row["step"].(string)
		port, portOK := row["port"].(string)
		values, valuesOK := row["values"].([]any)
		if !ok || len(row) != 3 || !stepOK || !portOK || !valuesOK {
			return decodedIntGrid{}, al.Reject(al.Invalid)
		}
		if len(values) > lab.MaxIntGridAxisValues {
			return decodedIntGrid{}, al.Reject(al.Limit)
		}
		axes[i] = lab.IntLiteralGridAxis{Step: step, Port: port, Values: make([]int64, len(values))}
		for j, item := range values {
			v, ok := item.(int64)
			if !ok {
				return decodedIntGrid{}, al.Reject(al.Invalid)
			}
			axes[i].Values[j] = v
		}
	}
	return decodedIntGrid{contract, cases, axes,
		lab.IntLiteralGridBudget{MaxRuns: int(runCap), MaxStepsPerRun: int(stepCap)}}, nil
}
