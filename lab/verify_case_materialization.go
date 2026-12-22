package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

const MaxMaterializationInputsBytes = 1 << 20

// MaterializationPins identifies reviewed content, not its origin, accuracy,
// independence or authorization. PlanSHA256 identifies compiled semantics.
type MaterializationPins struct {
	PlanSHA256   string
	InputsSHA256 string
	CasesSHA256  string
}

// MaterializationReport contains no inputs, outputs, case identities or labels.
type MaterializationReport struct {
	Schema    int    `json:"schema"`
	Status    string `json:"status"`
	CaseCount int    `json:"case_count"`
}

// VerifyCaseMaterialization executes one pure local formula exactly once to
// reproduce a separate reviewed DraftCases suite in supplied row order. The
// materializer must expose only the cases:records terminal. The caller must not
// mutate its arguments concurrently. No byte source, holdout, or state is read
// other than the caller-provided snapshots.
func VerifyCaseMaterialization(ctx context.Context, stock al.Snapshot, document, inputsRaw, casesRaw []byte, pins MaterializationPins) (MaterializationReport, error) {
	refuse := func(code al.Code) (MaterializationReport, error) { return MaterializationReport{}, al.Reject(code) }
	if ctx == nil {
		return refuse(al.Invalid)
	}
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	if ctx.Err() != nil {
		return refuse(al.Canceled)
	}
	if len(document) > MaxDraftBytes || len(inputsRaw) > MaxMaterializationInputsBytes || len(casesRaw) > MaxFormulaReplayCasesBytes {
		return refuse(al.Limit)
	}
	if !validDigest(pins.PlanSHA256) || !validDigest(pins.InputsSHA256) || !validDigest(pins.CasesSHA256) {
		return refuse(al.Invalid)
	}
	document, inputsRaw, casesRaw = bytes.Clone(document), bytes.Clone(inputsRaw), bytes.Clone(casesRaw)
	if chainDigest(inputsRaw) != pins.InputsSHA256 || chainDigest(casesRaw) != pins.CasesSHA256 {
		return refuse(al.Conflict)
	}
	want, e := strictMaterializationCases(casesRaw)
	if e != nil {
		return refuse(al.CodeOf(e))
	}
	value, e := al.Decode(inputsRaw)
	if e != nil {
		return refuse(al.CodeOf(e))
	}
	in, ok := value.(al.Inputs)
	if !ok {
		return refuse(al.Invalid)
	}
	p, e := compileCaseMaterializer(ctx, stock, document)
	if e != nil {
		return refuse(al.CodeOf(e))
	}
	if p.Hash() != pins.PlanSHA256 {
		return refuse(al.Conflict)
	}
	if e = p.ValidateInputs(in); e != nil {
		return refuse(al.CodeOf(e))
	}
	if ctx.Err() != nil {
		return refuse(al.Canceled)
	}
	out, e := p.Execute(ctx, in, al.Limits{Steps: 1024, Bytes: 2 << 20, Timeout: time.Second})
	if ctx.Err() != nil {
		return refuse(al.Canceled)
	}
	if e != nil {
		return refuse(al.CodeOf(e))
	}
	raw, e := json.Marshal(out["cases"])
	if e != nil {
		return refuse(al.Failed)
	}
	got, e := strictMaterializationCases(raw)
	if e != nil {
		return refuse(al.CodeOf(e))
	}
	if ctx.Err() != nil {
		return refuse(al.Canceled)
	}
	if !reflect.DeepEqual(want, got) {
		return refuse(al.Conflict)
	}
	return MaterializationReport{Schema: 1, Status: "reproduced", CaseCount: len(want)}, nil
}

func strictMaterializationCases(raw []byte) ([]Scenario, error) {
	if len(raw) > MaxFormulaReplayCasesBytes {
		return nil, al.Reject(al.Limit)
	}
	v, e := al.Decode(raw)
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	cases, e := DecodeDraftCases(v)
	if e != nil {
		return nil, e
	}
	seen := make(map[string]bool, len(cases))
	for _, c := range cases {
		if len(c.ID) > 256 {
			return nil, al.Reject(al.Limit)
		}
		if strings.TrimSpace(c.ID) == "" || seen[c.ID] {
			return nil, al.Reject(al.Invalid)
		}
		seen[c.ID] = true
	}
	return cases, nil
}

func compileCaseMaterializer(ctx context.Context, stock al.Snapshot, document []byte) (*al.Plan, error) {
	var b textdsl.Bundle
	var bundled bool
	var e error
	switch {
	case textdsl.IsBundle(document):
		b, e = textdsl.ParseBundle(document)
		bundled = true
	case !textdsl.IsTextDocument(document):
		b, bundled, e = textdsl.ParseBundleDocumentJSON(document)
	}
	if e != nil {
		return nil, e
	}
	if !bundled {
		if textdsl.IsTextDocument(document) {
			b.Entry, e = textdsl.Parse(document)
		} else {
			b.Entry, e = al.Parse(document)
		}
		if e != nil {
			return nil, e
		}
	}
	budget := 0
	permit := func(key string) error {
		if _, local := b.Definitions[key]; local {
			return nil
		}
		desc, ok := stock.Lookup(key)
		if !ok {
			return al.Reject(al.Version)
		}
		if desc.Effect != al.Pure || len(desc.Capabilities) != 0 {
			return al.Reject(al.Denied)
		}
		return nil
	}
	admit := func(form al.Formula) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		budget += len(form.Steps) + 1
		if budget > draftSteps {
			return al.Reject(al.Limit)
		}
		for _, step := range form.Steps {
			if e := permit(step.Use); e != nil {
				return e
			}
			if step.Control != nil {
				for _, role := range slices.Sorted(maps.Keys(step.Control.Cases)) {
					if e := permit(step.Control.Cases[role]); e != nil {
						return e
					}
				}
			}
		}
		return nil
	}
	if e = admit(b.Entry); e != nil {
		return nil, e
	}
	// Definitions include unreachable source. Keep admission deterministic even
	// when more than one definition is malformed or outside the pure profile.
	for _, key := range slices.Sorted(maps.Keys(b.Definitions)) {
		if e = admit(b.Definitions[key]); e != nil {
			return nil, e
		}
	}
	var p *al.Plan
	if bundled {
		p, e = b.Compile(al.Compiler{Atoms: stock})
	} else {
		p, e = al.Compile(stock, b.Entry)
	}
	if e != nil {
		return nil, e
	}
	if e = p.RequirePure(); e != nil {
		return nil, e
	}
	if ports := p.Outputs(); len(ports) != 1 || ports["cases"] != al.Records {
		return nil, al.Reject(al.Invalid)
	}
	return p, nil
}
