package apphost

import (
	"context"
	"encoding/json"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

func (r compiledRoute) requestInput(ctx context.Context, input al.Inputs) (al.Inputs, error) {
	if len(r.requestRecords) == 0 && r.requestObject == nil {
		return input, nil
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	admitted, err := applyRequestRecords(input, r.requestRecords)
	if err != nil {
		return nil, err
	}
	if r.requestObject != nil {
		if e := r.requestObject.rule.check(admitted[r.requestObject.port]); e != nil {
			return nil, e
		}
	}
	return admitted, nil
}

func (r compiledRoute) execute(ctx context.Context, input al.Inputs) (al.Inputs, error) {
	admitted, err := r.requestInput(ctx, input)
	if err != nil {
		return nil, err
	}
	out, err := r.plan.Execute(ctx, admitted, al.Limits{Steps: 10000, Bytes: 4 << 20, Timeout: 3 * time.Second})
	if err != nil || r.responseRecords == nil && r.responseObject == nil {
		return out, err
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	value := out[r.cfg.Output]
	if r.responseRecords != nil && r.responseRecords.check(value) != nil ||
		r.responseObject != nil && r.responseObject.check(value) != nil {
		return nil, al.Reject(al.Failed)
	}
	return out, nil
}

func (a *Application) pinnedJSONRoute(ctx context.Context, method, path, expectedPlan string) (compiledRoute, error) {
	if a == nil || ctx == nil {
		return compiledRoute{}, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return compiledRoute{}, al.Reject(al.Canceled)
	}
	route, ok := a.routes[path][method]
	if !ok || route.cfg.Format != "json" {
		return compiledRoute{}, al.Reject(al.Denied)
	}
	if expectedPlan == "" || route.plan.Hash() != expectedPlan {
		return compiledRoute{}, al.Reject(al.Conflict)
	}
	return route, nil
}

// CheckPureJSONRoute checks the exact declared JSON route and entire reachable
// plan for purity without execution, transport, or applying request values.
func (a *Application) CheckPureJSONRoute(ctx context.Context, method, path, expectedPlan string) error {
	route, err := a.pinnedJSONRoute(ctx, method, path, expectedPlan)
	if err != nil {
		return err
	}
	return route.plan.RequirePure()
}

// CheckPOSTRequest validates typed JSON request values with the selected pure
// route's declared request guards and plan inputs. It does not invoke a handler,
// open a listener, authorize execution, or verify workload/runtime budgets.
func (a *Application) CheckPOSTRequest(ctx context.Context, path, expectedPlan string, input al.Inputs) error {
	route, err := a.pinnedJSONRoute(ctx, "POST", path, expectedPlan)
	if err != nil {
		return err
	}
	admitted, err := route.requestInput(ctx, input)
	if err == nil {
		err = route.plan.ValidateInputs(admitted)
	}
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if err != nil {
		return al.Reject(al.CodeOf(err))
	}
	return nil
}

// InvokeRoute calls a declared JSON route with typed inputs without starting a
// listener. expectedPlan must be the independently reviewed exact route plan
// hash; the returned map contains only the published output under its name.
// HTTP transport encodings and request limits do not apply to typed values.
func (a *Application) InvokeRoute(ctx context.Context, method, path, expectedPlan string, input al.Inputs) (al.Inputs, error) {
	route, err := a.pinnedJSONRoute(ctx, method, path, expectedPlan)
	if err != nil {
		return nil, err
	}
	select {
	case a.slots <- struct{}{}:
		defer func() { <-a.slots }()
	default:
		return nil, al.Reject(al.Unavailable)
	}
	out, err := route.execute(ctx, input)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if err != nil {
		return nil, err
	}
	v := out[route.cfg.Output]
	payload, err := json.Marshal(v)
	if err != nil {
		return nil, al.Reject(al.Failed)
	}
	if len(payload) > maxResponse {
		return nil, al.Reject(al.Limit)
	}
	return al.Inputs{route.cfg.Output: v}, nil
}
