package apphost

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
)

// PortableRouteFormula is the exact executable closure of a reviewed route,
// not an AppHost transport policy or authority.
type PortableRouteFormula struct {
	Document []byte
	Inputs   al.Ports
	Outputs  al.Ports
}

// PortablePOSTRoute exports the pure formula reachable from one pinned JSON
// POST route. Refuse enforced request/response guards or extra output ports
// so moving the formula out of AppHost cannot loosen contracts or disclose a
// terminal result that HTTP intentionally did not expose. Literals used by
// the selected formula remain in the artifact.
func (a *Application) PortablePOSTRoute(ctx context.Context, path, expectedPlan string) (PortableRouteFormula, error) {
	var zero PortableRouteFormula
	route, e := a.pinnedJSONRoute(ctx, "POST", path, expectedPlan)
	if e != nil {
		return zero, e
	}
	if route.requestObject != nil || len(route.requestRecords) != 0 || route.responseRecords != nil || route.responseObject != nil {
		return zero, al.Reject(al.Denied)
	}
	outputs := route.plan.Outputs()
	if _, ok := outputs[route.cfg.Output]; !ok || len(outputs) != 1 {
		return zero, al.Reject(al.Denied)
	}
	if e = route.plan.RequirePure(); e != nil {
		return zero, al.Reject(al.CodeOf(e))
	}
	raw, e := route.plan.PortableJSON()
	if e != nil {
		return zero, al.Reject(al.CodeOf(e))
	}
	if ctx.Err() != nil {
		return zero, al.Reject(al.Canceled)
	}
	return PortableRouteFormula{Document: raw, Inputs: route.plan.Inputs(), Outputs: outputs}, nil
}
