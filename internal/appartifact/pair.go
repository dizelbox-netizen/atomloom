package appartifact

import (
	"context"
	"encoding/json"
	"maps"
	"reflect"
	"regexp"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
)

var pairName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

func ValidPairName(name string) bool { return pairName.MatchString(name) }

// PairMethod binds one explicitly selected output of a flat plan to a local method name.
type PairMethod struct {
	Name         string
	Plan         *al.Plan
	ExpectedPlan string
	Output       string
}

// BuildPair emits, recompiles and back-checks one closed stock two-method
// manifest. It does not invoke either method or write/serve anything.
func BuildPair(ctx context.Context, atoms al.Snapshot, name string, methods [2]PairMethod) (json.RawMessage, error) {
	refuse := func(code al.Code) (json.RawMessage, error) { return nil, al.Reject(code) }
	if ctx == nil || !ValidPairName(name) {
		return refuse(al.Invalid)
	}
	if ctx.Err() != nil {
		return refuse(al.Canceled)
	}
	if methods[0].Name == methods[1].Name {
		return refuse(al.Conflict)
	}
	if strings.Compare(methods[0].Name, methods[1].Name) > 0 {
		methods[0], methods[1] = methods[1], methods[0]
	}
	operations := map[string]json.RawMessage{}
	pins := map[string]string{}
	routes := make([]al.Inputs, 0, 2)
	for _, m := range methods {
		if !ValidPairName(m.Name) || m.Plan == nil {
			return refuse(al.Invalid)
		}
		if e := m.Plan.RequirePure(); e != nil {
			return refuse(al.CodeOf(e))
		}
		if m.Plan.Hash() != m.ExpectedPlan {
			return refuse(al.Conflict)
		}
		if _, ok := m.Plan.Outputs()[m.Output]; !ok {
			return refuse(al.Invalid)
		}
		// A canonical flat plan is the sole supported portable shape. Do not
		// inline bundle dependencies, even if a caller passes a compiled bundle.
		document := m.Plan.Canonical()
		portable, e := m.Plan.PortableJSON()
		if e != nil {
			return refuse(al.CodeOf(e))
		}
		if string(document) != string(portable) {
			return refuse(al.Denied)
		}
		key := "local.workspace_" + m.Name + "@1.0.0"
		operations[key] = document
		pins[key] = m.ExpectedPlan
		routes = append(routes, al.Inputs{"method": "POST", "path": "/api/v1/" + m.Name, "use": key, "format": "json", "output": m.Output})
	}
	raw, e := json.Marshal(al.Inputs{"schema": 1, "name": name, "operations": operations, "routes": routes})
	if e != nil {
		return refuse(al.Failed)
	}
	app, e := apphost.Compile(raw, atoms)
	if e != nil {
		return refuse(al.CodeOf(e))
	}
	report, contract := app.Report(), app.Contract()
	if report.Name != name || contract.Name != name || len(report.Routes) != 2 || len(contract.Routes) != 2 || !maps.Equal(report.Operations, pins) {
		return refuse(al.Conflict)
	}
	for i, m := range methods {
		route, c := report.Routes[i], contract.Routes[i]
		want := m.Plan.Contract()
		output, ok := want.Outputs["properties"].(al.Inputs)[m.Output].(al.Inputs)
		if !ok || route.Plan != m.ExpectedPlan || route.Method != "POST" || route.Path != "/api/v1/"+m.Name ||
			route.Format != "json" || route.Output != m.Output || !maps.Equal(route.Inputs, m.Plan.Inputs()) ||
			c.PlanHash != route.Plan || c.Method != route.Method || c.Path != route.Path || c.Request != "json_body" || c.ResponseType != "application/json" ||
			!reflect.DeepEqual(c.InputSchema, want.Inputs) || !reflect.DeepEqual(c.OutputSchema, output) {
			return refuse(al.Conflict)
		}
	}
	if ctx.Err() != nil {
		return refuse(al.Canceled)
	}
	return json.RawMessage(raw), nil
}
