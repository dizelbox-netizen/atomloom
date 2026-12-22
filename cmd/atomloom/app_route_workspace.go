package main

import (
	"context"
	"encoding/json"
	"maps"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

type routeWorkspacePlan struct {
	source string
	plan   *al.Plan
}

func compileRouteWorkspace(ctx context.Context, snapshot al.Snapshot, app *apphost.Application, path, pin string) (*routeWorkspacePlan, error) {
	p, e := app.PortablePOSTRoute(ctx, path, pin)
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	if len(p.Document) > hubWorkspaceFormulaBytes {
		return nil, al.Reject(al.Limit)
	}
	// Verify the closure without the original app or its pack library.
	compiler := al.Compiler{Atoms: snapshot}
	definition, bundle, e := textdsl.ParseBundleDocumentJSON(p.Document)
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	var plan *al.Plan
	if bundle {
		if len(definition.Entry.Steps) > hubWorkspaceSteps {
			return nil, al.Reject(al.Limit)
		}
		for _, f := range definition.Definitions {
			if len(f.Steps) > hubWorkspaceSteps {
				return nil, al.Reject(al.Limit)
			}
		}
		plan, e = definition.Compile(compiler)
	} else {
		plan, e = compiler.CompileJSON(p.Document)
	}
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	if len(plan.Explain().Nodes) > hubWorkspaceSteps {
		return nil, al.Reject(al.Limit)
	}
	if e = plan.RequirePure(); e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	if plan.Hash() != pin || !maps.Equal(plan.Inputs(), p.Inputs) || !maps.Equal(plan.Outputs(), p.Outputs) {
		return nil, al.Reject(al.Conflict)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return &routeWorkspacePlan{source: string(p.Document), plan: plan}, nil
}

func (p *routeWorkspacePlan) workspace(ctx context.Context, in al.Inputs, raw []byte) (any, error) {
	if e := p.plan.ValidateInputs(in); e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	sample := string(raw)
	// Match stock Studio editor and Preview admission, including outer JSON
	// escaping rather than relying solely on decoded source/sample sizes.
	req, e := json.Marshal(al.Inputs{"formula": p.source, "inputs": sample, "execute": true})
	if e != nil || len(req) > hubWorkspacePreviewBytes {
		return nil, al.Reject(al.Limit)
	}
	return al.Inputs{"format": "atomloom.studio.workspace", "version": int64(1), "formula": p.source, "inputs": sample}, nil
}
