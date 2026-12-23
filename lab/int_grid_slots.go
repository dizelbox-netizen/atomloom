package lab

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

type IntGridSlot struct {
	Step      string `json:"step"`
	Port      string `json:"port"`
	Operation string `json:"operation"`
	Value     string `json:"value"`
}
type IntGridSlotReport struct {
	Schema         int           `json:"schema"`
	BaseSHA256     string        `json:"base_sha256"`
	ContractSHA256 string        `json:"contract_sha256"`
	IncumbentPlan  string        `json:"incumbent_plan"`
	Slots          []IntGridSlot `json:"slots"`
}

// InspectIntGridSlots compiles only the pinned pure flat JSON plan. The
// returned decimal strings avoid loss of int64 precision in browser code.
func InspectIntGridSlots(ctx context.Context, s al.Snapshot, base []byte, bpin, plan string, contract []byte, cpin string) (IntGridSlotReport, error) {
	fail := func(c al.Code) (IntGridSlotReport, error) { return IntGridSlotReport{}, al.Reject(c) }
	if ctx == nil || !validDigest(bpin) || !validDigest(plan) || !validDigest(cpin) {
		return fail(al.Invalid)
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	if len(base) > MaxDraftBytes || len(contract) > MaxIntGridCandidateRequestBytes {
		return fail(al.Limit)
	}
	if chainDigest(base) != bpin || chainDigest(contract) != cpin {
		return fail(al.Conflict)
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if e := literalChainScalarJSON(string(base)); e != nil {
		return fail(al.CodeOf(e))
	}
	if e := literalChainScalarJSON(string(contract)); e != nil {
		return fail(al.CodeOf(e))
	}
	v, e := al.Decode(contract)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	if !experimentKeys(v, "description", "inputs", "outputs", "allow") {
		return fail(al.Invalid)
	}
	c, e := DecodeDraftContract(v)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	f, e := al.Parse(base)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	for _, st := range f.Steps {
		if st.Control != nil {
			return fail(al.Denied)
		}
	}
	g, e := newDraftContractGate(ctx, s, c)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	p, e := g.compileParsed(s, f)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	if e = p.RequirePure(); e != nil {
		return fail(al.CodeOf(e))
	}
	if p.Hash() != plan {
		return fail(al.Conflict)
	}
	canonical, e := al.Parse(p.Canonical())
	if e != nil {
		return fail(al.CodeOf(e))
	}
	report := IntGridSlotReport{1, bpin, cpin, plan, []IntGridSlot{}}
	for _, st := range canonical.Steps {
		for _, port := range slices.Sorted(maps.Keys(st.With)) {
			if ctx.Err() != nil {
				return fail(al.Canceled)
			}
			if _, e = gridLiteralSlot(s, canonical, IntLiteralGridAxis{Step: st.ID, Port: port}); e != nil {
				continue
			}
			raw, e := json.Marshal(st.With[port])
			if e != nil {
				return fail(al.Invalid)
			}
			x, e := al.Decode(raw)
			if e != nil {
				return fail(al.CodeOf(e))
			}
			n, ok := x.(al.Inputs)["value"].(int64)
			if !ok {
				return fail(al.Conflict)
			}
			report.Slots = append(report.Slots, IntGridSlot{st.ID, port, st.Use, strconv.FormatInt(n, 10)})
			if len(report.Slots) > 128 {
				return fail(al.Limit)
			}
		}
	}
	b, e := json.Marshal(report)
	if e != nil || len(b) > 64<<10 {
		return fail(al.Limit)
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	return report, nil
}
