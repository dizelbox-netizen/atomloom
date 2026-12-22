package textdsl

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

// OutputDraftRequest authorizes extraction from one exact authored text file
// and one independently reviewed compiled plan. The draft needs a different
// explicitly supplied formula name; Output keeps its existing public name.
type OutputDraftRequest struct {
	ExpectedSource string
	ExpectedPlan   string
	Output         string
	Name           string
}

// OutputDraft is a compile-only editable draft, not an execution or proof that
// discarded steps had no validations. Formula is canonical editable Loom text.
type OutputDraft struct {
	Formula        string `json:"formula"`
	SourceSHA256   string `json:"source_sha256"`
	SourcePlan     string `json:"source_plan_sha256"`
	DraftPlan      string `json:"draft_plan_sha256"`
	Output         string `json:"output"`
	RetainedSteps  int    `json:"retained_steps"`
	RemovedSteps   int    `json:"removed_steps"`
	RetainedInputs int    `json:"retained_inputs"`
	RemovedInputs  int    `json:"removed_inputs"`
}

func validOutputDraftPin(pin string) bool {
	if len(pin) != sha256.Size*2 || pin != strings.ToLower(pin) {
		return false
	}
	_, e := hex.DecodeString(pin)
	return e == nil
}

func outputDraftRef(expr al.Expr) (string, error) {
	raw, e := json.Marshal(expr)
	if e != nil {
		return "", e
	}
	var wire struct{ Ref string }
	if e := json.Unmarshal(raw, &wire); e != nil {
		return "", e
	}
	return wire.Ref, nil
}

// DeriveOutputDraft keeps the compiled dependency closure of one step-bound
// output, including explicit after dependencies, and its typed inputs. It
// requires an entirely pure flat document, even when a discarded step has an
// effect. Nothing executes. Kept literals are retained; comments and private
// sample values are not part of this canonical source format. An unrelated
// dropped step's validation/failure no longer affects a subsequent draft run.
func DeriveOutputDraft(ctx context.Context, atoms al.Snapshot, raw []byte, req OutputDraftRequest) (OutputDraft, error) {
	refuse := func(code al.Code) (OutputDraft, error) { return OutputDraft{}, al.Reject(code) }
	if ctx == nil || !validOutputDraftPin(req.ExpectedSource) || !validOutputDraftPin(req.ExpectedPlan) ||
		!validRenameName(req.Output) || !validRenameName(req.Name) {
		return refuse(al.Invalid)
	}
	if ctx.Err() != nil {
		return refuse(al.Canceled)
	}
	if len(raw) > MaxBytes {
		return refuse(al.Limit)
	}
	sum := sha256.Sum256(raw)
	sourcePin := hex.EncodeToString(sum[:])
	if sourcePin != req.ExpectedSource {
		return refuse(al.Conflict)
	}
	// Parse (not CompileWorkflowDocument) limits this profile to authored
	// flat text; the snapshot alone has no ambient local formula definitions.
	if IsBundle(raw) {
		return refuse(al.Invalid)
	}
	doc, e := Parse(raw)
	if e != nil {
		return refuse(al.CodeOf(e))
	}
	if req.Name == doc.Name {
		return refuse(al.Conflict)
	}
	compiler := al.Compiler{Atoms: atoms}
	p, e := compiler.Compile(doc)
	if e != nil {
		return refuse(al.CodeOf(e))
	}
	if e := p.RequirePure(); e != nil {
		return refuse(al.CodeOf(e))
	}
	if p.Hash() != req.ExpectedPlan {
		return refuse(al.Conflict)
	}
	if ctx.Err() != nil {
		return refuse(al.Canceled)
	}
	selected, ok := doc.Outputs[req.Output]
	if !ok {
		return refuse(al.Invalid)
	}
	ref, e := outputDraftRef(selected)
	root, ok := strings.CutPrefix(ref, "steps.")
	if e != nil || !ok {
		return refuse(al.Invalid)
	}
	byID := make(map[string]al.Node, len(doc.Steps))
	for _, node := range p.Explain().Nodes {
		byID[node.ID] = node
	}
	keep := make(map[string]bool, len(byID))
	stack := []string{root}
	for len(stack) != 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if keep[id] {
			continue
		}
		node, ok := byID[id]
		if !ok {
			return refuse(al.Failed)
		}
		keep[id] = true
		stack = append(stack, node.Dependencies...)
	}
	draft := al.New(req.Name, al.Ports{})
	for _, step := range doc.Steps {
		if ctx.Err() != nil {
			return refuse(al.Canceled)
		}
		if !keep[step.ID] {
			continue
		}
		for _, expr := range step.With {
			ref, e := outputDraftRef(expr)
			if e != nil {
				return refuse(al.CodeOf(e))
			}
			if name, input := strings.CutPrefix(ref, "inputs."); input {
				draft.Inputs[name] = doc.Inputs[name]
			}
		}
		draft.Steps = append(draft.Steps, step)
	}
	draft.Outputs[req.Output] = selected
	candidate, e := compiler.Compile(draft)
	if e != nil {
		return refuse(al.CodeOf(e))
	}
	if e := candidate.RequirePure(); e != nil || candidate.Outputs()[req.Output] != p.Outputs()[req.Output] {
		return refuse(al.Failed)
	}
	rendered, e := renderFormula(draft)
	if e != nil {
		return refuse(al.CodeOf(e))
	}
	reparsed, e := Parse(rendered)
	if e != nil {
		return refuse(al.CodeOf(e))
	}
	renderedPlan, e := compiler.Compile(reparsed)
	if e != nil || renderedPlan.Hash() != candidate.Hash() {
		return refuse(al.Failed)
	}
	if ctx.Err() != nil {
		return refuse(al.Canceled)
	}
	return OutputDraft{
		Formula: string(rendered), SourceSHA256: sourcePin, SourcePlan: p.Hash(), DraftPlan: candidate.Hash(),
		Output: req.Output, RetainedSteps: len(draft.Steps), RemovedSteps: len(doc.Steps) - len(draft.Steps),
		RetainedInputs: len(draft.Inputs), RemovedInputs: len(doc.Inputs) - len(draft.Inputs),
	}, nil
}
