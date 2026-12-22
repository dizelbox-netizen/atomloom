package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

type literalTuningEnvelope struct {
	Report        lab.IntLiteralTuning `json:"report"`
	Candidate     string               `json:"candidate,omitempty"`
	Receipt       string               `json:"receipt,omitempty"`
	ReceiptSHA256 string               `json:"receipt_sha256,omitempty"`
}

func verifyIntLiteralTuningCommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	fail := func(e error) (any, error) { return nil, al.Reject(al.CodeOf(e)) }
	if len(args) != 8 || args[6] != "--expect-receipt" || !formulaPin(args[7]) {
		return fail(al.Reject(al.Invalid))
	}
	for _, path := range args[1:6] {
		if !queueCLIPath(path) {
			return fail(al.Reject(al.Invalid))
		}
	}
	if ctx.Err() != nil {
		return fail(al.Reject(al.Canceled))
	}
	raw, err := readHubFile(args[1], lab.MaxIntLiteralReceiptBytes)
	if err != nil {
		return fail(err)
	}
	pinned, err := lab.OpenIntLiteralTuning(raw, args[7])
	if err != nil {
		return fail(err)
	}
	old, err := readHubFile(args[2], lab.MaxDraftBytes)
	if err != nil {
		return fail(err)
	}
	candidate, err := readHubFile(args[3], lab.MaxDraftBytes)
	if err != nil {
		return fail(err)
	}
	known, err := referenceCasesFile(args[4])
	if err != nil {
		return fail(err)
	}
	fresh, err := referenceCasesFile(args[5])
	if err != nil {
		return fail(err)
	}
	result, err := pinned.Verify(ctx, s, old, candidate, known, fresh)
	if err != nil {
		return fail(err)
	}
	return result, nil
}
