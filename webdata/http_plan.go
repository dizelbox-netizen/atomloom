package webdata

import (
	"context"
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

// HTTPRequestStep describes a potential request. Conditional means that
// enabled controls a POST or an assertion guards a GET.
type HTTPRequestStep struct {
	Step        string `json:"step"`
	Method      string `json:"method"`
	Conditional bool   `json:"conditional"`
}

// HTTPPlan is a static view in execution order. A successful plan does not
// authorize dispatch or predict the values of computed arguments.
type HTTPPlan struct {
	PlanHash      string            `json:"plan_sha256"`
	Plan          al.Preview        `json:"plan"`
	Steps         []string          `json:"steps"`
	Requests      []HTTPRequestStep `json:"requests"`
	Inputs        al.Ports          `json:"inputs"`
	Outputs       al.Ports          `json:"outputs"`
	InputsChecked bool              `json:"inputs_checked"`
}

// PlanHTTPSequence checks a GET manifest and formula without executing any
// atom. Supply a fresh trusted registry without http.get and omit Bearer
// and Replay. A nil input skips value checks. An empty map is checked.
func PlanHTTPSequence(registry *al.Registry, formula []byte, input al.Inputs, opts HTTPSequenceOptions) (HTTPPlan, error) {
	if opts.Bearer != "" || opts.Replay != nil {
		return HTTPPlan{}, al.Reject(al.Invalid)
	}
	program, err := prepareHTTPSequence(registry, formula, &opts, false)
	if err != nil {
		return HTTPPlan{}, err
	}
	if input != nil {
		if err := program.plan.ValidateInputs(input); err != nil {
			return HTTPPlan{}, al.Reject(al.CodeOf(err))
		}
	}
	return program.preview(input != nil), nil
}

// PlanHTTPAction checks the ordered GET and POST permissions, dependency
// graph and verification path. Supply a fresh trusted registry without
// HTTP handlers. Omit Bearer, Replay and Store. An optional PlanHash must
// match. A nil input skips value checks. An empty map is checked.
func PlanHTTPAction(registry *al.Registry, formula []byte, input al.Inputs, opts HTTPActionOptions) (HTTPPlan, error) {
	prepared, err := prepareHTTPAction(registry, formula, input, &opts, true)
	if err != nil {
		return HTTPPlan{}, err
	}
	return prepared.preview(input != nil), nil
}

type httpProgram struct {
	plan   *al.Plan
	view   al.Preview
	reader *Reader
}

// Execution and inspection use the same effect ceiling and descriptors.
// Binding a provider and a private GET context is exclusive to execution.
func compileHTTP(registry *al.Registry, formula []byte, action bool) (httpProgram, error) {
	reader := &Reader{scoped: true}
	if err := registry.Register(reader.Atom()); err != nil {
		return httpProgram{}, al.Reject(al.CodeOf(err))
	}
	allow := map[al.Effect]bool{al.Read: true}
	if action {
		allow[al.External] = true
		post := al.Func{Descriptor: PostJSONIfSpec(), Apply: func(context.Context, al.Inputs) (any, error) {
			return nil, al.Reject(al.Denied)
		}}
		if err := registry.Register(post); err != nil {
			return httpProgram{}, al.Reject(al.CodeOf(err))
		}
	}
	plan, err := textdsl.CompileWorkflowDocument(formula, al.Compiler{Atoms: registry.Snapshot(), Allow: allow})
	if err != nil {
		return httpProgram{}, al.Reject(al.CodeOf(err))
	}
	return httpProgram{plan: plan, view: plan.Explain(), reader: reader}, nil
}

func (p httpProgram) preview(checked bool) HTTPPlan {
	out := HTTPPlan{
		PlanHash: p.plan.Hash(), Plan: p.view, Inputs: p.plan.Inputs(), Outputs: p.plan.Outputs(),
		InputsChecked: checked, Steps: make([]string, 0, len(p.view.Nodes)),
	}
	for _, node := range p.view.Nodes {
		out.Steps = append(out.Steps, node.ID)
		switch node.Atom.Key() {
		case getKey:
			out.Requests = append(out.Requests, HTTPRequestStep{Step: node.ID, Method: http.MethodGet, Conditional: node.Control != nil})
		case postKey:
			out.Requests = append(out.Requests, HTTPRequestStep{Step: node.ID, Method: http.MethodPost, Conditional: true})
		}
	}
	return out
}
