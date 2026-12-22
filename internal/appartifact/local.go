// Package appartifact builds a pure, non-deployed application manifest from
// an explicitly reviewed compiled plan. It never runs or stores the plan.
package appartifact

import (
	"context"
	"encoding/json"
	"github.com/dizelbox-netizen/atomloom/textdsl"
	"maps"
	"reflect"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
)

const workspaceAppPath = "/api/run"
const workspaceAppOperation = "local.workspace_entry@1.0.0"

// Build constructs the canonical single-route manifest and compiles it again
// with only the provided atoms to verify plan and route contract parity.
// The manifest contains the entire reviewed formula, not just the response port.
func Build(ctx context.Context, atoms al.Snapshot, p *al.Plan, planPin, output string) (json.RawMessage, error) {
	return build(ctx, atoms, p, planPin, output, nil)
}

// BuildBundle accepts only authored .loom bundles. Every declared helper must
// participate in the statically resolved closure, including unselected branches.
func BuildBundle(ctx context.Context, atoms al.Snapshot, source []byte, planPin, output string) (json.RawMessage, error) {
	if ctx == nil {
		return nil, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if !textdsl.IsBundle(source) {
		return nil, al.Reject(al.Denied)
	}
	b, e := textdsl.ParseBundle(source)
	if e != nil {
		return nil, e
	}
	if _, reserved := b.Definitions[workspaceAppOperation]; reserved {
		return nil, al.Reject(al.Conflict)
	}
	const maxBundleSectionSteps = 128
	if len(b.Entry.Steps) > maxBundleSectionSteps {
		return nil, al.Reject(al.Limit)
	}
	for _, f := range b.Definitions {
		if len(f.Steps) > maxBundleSectionSteps {
			return nil, al.Reject(al.Limit)
		}
	}
	p, e := b.Compile(al.Compiler{Atoms: atoms})
	if e != nil {
		return nil, e
	}
	if e = p.RequirePure(); e != nil {
		return nil, e
	}
	if p.Hash() != planPin {
		return nil, al.Reject(al.Conflict)
	}
	portable, e := p.PortableJSON()
	if e != nil {
		return nil, e
	}
	resolved, isBundle, e := textdsl.ParseBundleDocumentJSON(portable)
	if e != nil {
		return nil, e
	}
	if !isBundle || len(resolved.Definitions) != len(b.Definitions) || len(b.Definitions) == 0 {
		return nil, al.Reject(al.Denied)
	}
	for key := range b.Definitions {
		if _, found := resolved.Definitions[key]; !found {
			return nil, al.Reject(al.Denied)
		}
	}
	return build(ctx, atoms, p, planPin, output, portable)
}

func build(ctx context.Context, atoms al.Snapshot, p *al.Plan, planPin, output string, document json.RawMessage) (json.RawMessage, error) {
	reject := func(code al.Code) (json.RawMessage, error) { return nil, al.Reject(code) }
	if ctx == nil || p == nil {
		return reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return reject(al.Canceled)
	}
	if e := p.RequirePure(); e != nil {
		return reject(al.CodeOf(e))
	}
	if p.Hash() != planPin {
		return reject(al.Conflict)
	}
	if _, exists := p.Outputs()[output]; !exists {
		return reject(al.Invalid)
	}
	bundle := document != nil
	if !bundle {
		document = p.Canonical()
	}
	canonical, e := json.Marshal(al.Inputs{
		"schema": 1, "name": "workspace-app",
		"operations": map[string]json.RawMessage{workspaceAppOperation: document},
		"routes":     []al.Inputs{{"method": "POST", "path": workspaceAppPath, "use": workspaceAppOperation, "format": "json", "output": output}},
	})
	if e != nil {
		return reject(al.Failed)
	}
	app, e := apphost.Compile(canonical, atoms)
	if e != nil {
		return reject(al.CodeOf(e))
	}
	report := app.Report()
	if len(report.Routes) != 1 || !maps.Equal(report.Operations, map[string]string{workspaceAppOperation: planPin}) {
		return reject(al.Conflict)
	}
	route := report.Routes[0]
	if route.Plan != planPin || route.Method != "POST" || route.Path != workspaceAppPath || route.Format != "json" ||
		route.Output != output || !maps.Equal(route.Inputs, p.Inputs()) {
		return reject(al.Conflict)
	}
	if ctx.Err() != nil {
		return reject(al.Canceled)
	}
	if bundle {
		contract := app.Contract()
		schema, ok := p.Contract().Outputs["properties"].(al.Inputs)[output].(al.Inputs)
		if !ok || len(contract.Routes) != 1 || !reflect.DeepEqual(schema, contract.Routes[0].OutputSchema) {
			return reject(al.Conflict)
		}
	}
	return json.RawMessage(canonical), nil
}
