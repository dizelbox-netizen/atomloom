package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

// Offline native tuning reads only a pinned incumbent and explicit calibration.
func tuneIntLiteralCommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	fail := func(code al.Code) (any, error) { return nil, al.Reject(code) }
	receiptMode := len(args) == 8 && args[7] == "--receipt"
	if (len(args) != 7 && !receiptMode) || !queueCLIPath(args[1]) || !queueCLIPath(args[2]) ||
		args[3] != "--expect-file" || !formulaPin(args[4]) ||
		args[5] != "--expect-incumbent" || !formulaPin(args[6]) {
		return fail(al.Invalid)
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	incumbent, err := readHubFile(args[2], lab.MaxDraftBytes)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	sum := sha256.Sum256(incumbent)
	if hex.EncodeToString(sum[:]) != args[4] {
		return fail(al.Conflict)
	}
	raw, err := draftJSON(args[1], 512<<10)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	m, ok := raw.(al.Inputs)
	if !ok || len(m) != 4 {
		return fail(al.Invalid)
	}
	contract, err := lab.DecodeDraftContract(m["contract"])
	if err != nil {
		return fail(al.CodeOf(err))
	}
	loc, ok := m["location"].(al.Inputs)
	if !ok || len(loc) != 2 {
		return fail(al.Invalid)
	}
	step, sOK := loc["step"].(string)
	port, pOK := loc["port"].(string)
	if !sOK || !pOK || step == "" || port == "" {
		return fail(al.Invalid)
	}
	values, ok := m["values"].([]any)
	if !ok || len(values) == 0 {
		return fail(al.Invalid)
	}
	if len(values) > lab.MaxIntLiteralTrials {
		return fail(al.Limit)
	}
	iv := make([]int64, len(values))
	for i, v := range values {
		n, ok := v.(int64)
		if !ok {
			return fail(al.Invalid)
		}
		iv[i] = n
	}
	calibration, err := lab.DecodeDraftCases(m["calibration"])
	if err != nil {
		return fail(al.CodeOf(err))
	}
	location := lab.IntLiteralLocation{Step: step, Port: port}
	if receiptMode {
		report, raw, pin, err := lab.TuneIntLiteralWithReceipt(ctx, s, contract, incumbent, args[6], location, iv, calibration)
		if err != nil {
			return fail(al.CodeOf(err))
		}
		envelope := literalTuningEnvelope{Candidate: string(report.Document), Receipt: string(raw), ReceiptSHA256: pin}
		report.Document = nil
		envelope.Report = report
		return envelope, nil
	}
	out, err := lab.TuneIntLiteral(ctx, s, contract, incumbent, args[6], location, iv, calibration)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	return out, nil
}
