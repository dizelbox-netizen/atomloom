package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func referenceFreezeArgs(args []string) (lab.DraftContract, []lab.ReferenceTrace, []lab.Scenario, error) {
	var zero lab.DraftContract
	cRaw, e := draftJSON(args[0], 64<<10)
	if e != nil {
		return zero, nil, nil, al.Reject(al.CodeOf(e))
	}
	contract, e := lab.DecodeDraftContract(cRaw)
	if e != nil {
		return zero, nil, nil, e
	}
	tRaw, e := draftJSON(args[1], referenceTraceBytes)
	if e != nil {
		return zero, nil, nil, al.Reject(al.CodeOf(e))
	}
	traces, e := referenceTraces(tRaw)
	if e != nil {
		return zero, nil, nil, e
	}
	checks, e := referenceCasesFile(args[2])
	if e != nil {
		return zero, nil, nil, e
	}
	return contract, traces, checks, nil
}

func referenceCasesFile(path string) ([]lab.Scenario, error) {
	raw, e := draftJSON(path, 1<<20)
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	return referenceHoldout(raw)
}

func referenceFreezeCommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	if len(args) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	switch args[0] {
	case "freeze-reference-draft":
		if (len(args) != 6 && len(args) != 8) || args[4] != "--out" || args[5] == "" ||
			(len(args) == 8 && (args[6] != "--source-cases" || !formulaOptionPath(args[7]))) {
			return nil, al.Reject(al.Invalid)
		}
		c, traces, checks, e := referenceFreezeArgs(args[1:4])
		if e != nil {
			return nil, e
		}
		var raw []byte
		var pin string
		if len(args) == 8 {
			sources, err := referenceCasesFile(args[7])
			if err != nil {
				return nil, err
			}
			raw, pin, e = lab.FreezeReferenceDraftWithSourceCases(ctx, s, c, traces, sources, checks)
		} else {
			raw, pin, e = lab.FreezeReferenceDraft(ctx, s, c, traces, checks)
		}
		if e != nil {
			return nil, al.Reject(al.CodeOf(e))
		}
		if e = publishChain(args[5], raw); e != nil {
			return nil, e
		}
		return al.Inputs{"status": "frozen_draft", "sha256": pin, "checks": len(checks)}, nil
	case "verify-reference-draft":
		if len(args) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		raw, e := readHubFile(args[1], lab.MaxReferenceArtifactBytes)
		if e != nil {
			return nil, e
		}
		frozen, e := lab.OpenReferenceDraft(s, raw, args[2])
		if e != nil {
			return nil, al.Reject(al.CodeOf(e))
		}
		fresh, e := referenceCasesFile(args[3])
		if e != nil {
			return nil, e
		}
		report, e := frozen.Verify(ctx, fresh)
		if e != nil {
			return nil, al.Reject(al.CodeOf(e))
		}
		return al.Inputs{"status": report.Status, "sha256": args[2], "plan_hash": report.PlanHash, "cases": report.Cases}, nil
	default:
		return nil, al.Reject(al.Invalid)
	}
}
