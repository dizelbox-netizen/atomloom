package main

import (
	"context"
	"io"

	al "github.com/dizelbox-netizen/atomloom"
)

const appInvokeInputBytes = 256 << 10

type appRequestReceipt struct {
	Status     string `json:"status"`
	Method     string `json:"method"`
	Path       string `json:"path"`
	PlanSHA256 string `json:"plan_sha256"`
}

func appInvokeCommand(ctx context.Context, s al.Snapshot, args []string, in io.Reader) (any, error) {
	fail := func(e error) (any, error) { return nil, al.Reject(al.CodeOf(e)) }
	if len(args) < 10 || in == nil || !queueCLIPath(args[1]) || !appLockPath(args[3]) ||
		args[4] != "--lock" || !queueCLIPath(args[5]) || args[6] != "--lock-sha256" || !formulaPin(args[7]) ||
		args[8] != "--expect-plan" || !formulaPin(args[9]) {
		return fail(al.Reject(al.Invalid))
	}
	checkOnly := args[0] == "app-check-request"
	workspaceOnly := args[0] == "app-route-workspace"
	if (checkOnly || workspaceOnly) && args[2] != "POST" {
		return fail(al.Reject(al.Invalid))
	}
	opts, e := parseAppCLIOptions("check-app", args[10:])
	if e != nil {
		return fail(e)
	}
	if len(opts.legacy) != 0 {
		return fail(al.Reject(al.Invalid))
	}
	if ctx.Err() != nil {
		return fail(al.Reject(al.Canceled))
	}
	raw, e := readHubFile(args[5], appLockMaxBytes)
	if e != nil {
		return fail(e)
	}
	if appShadowSHA(raw) != args[7] {
		return fail(al.Reject(al.Conflict))
	}
	lock, e := decodeAppLock(raw)
	if e != nil {
		return fail(e)
	}
	found := false
	for _, route := range lock.Routes {
		if route.Method == args[2] && route.Path == args[3] && route.Format == "json" {
			if route.PlanSHA256 != args[9] {
				return fail(al.Reject(al.Conflict))
			}
			found = true
			break
		}
	}
	if !found {
		return fail(al.Reject(al.Denied))
	}
	app, current, e := rebuildAppLock(ctx, s, args[1], opts)
	if e != nil {
		return fail(e)
	}
	if diffAppLocks(lock, current).Status != "unchanged" {
		return fail(al.Reject(al.Conflict))
	}
	if ctx.Err() != nil {
		return fail(al.Reject(al.Canceled))
	}
	var workspacePlan *routeWorkspacePlan
	if workspaceOnly {
		workspacePlan, e = compileRouteWorkspace(ctx, s, app, args[3], args[9])
		if e != nil {
			return fail(e)
		}
	}
	payload, e := io.ReadAll(io.LimitReader(in, appInvokeInputBytes+1))
	if ctx.Err() != nil {
		return fail(al.Reject(al.Canceled))
	}
	if e != nil {
		return fail(al.Reject(al.Unavailable))
	}
	if len(payload) > appInvokeInputBytes {
		return fail(al.Reject(al.Limit))
	}
	v, e := al.Decode(payload)
	if e != nil {
		return fail(e)
	}
	input, ok := v.(al.Inputs)
	if !ok {
		return fail(al.Reject(al.Invalid))
	}
	if workspaceOnly {
		return workspacePlan.workspace(ctx, input, payload)
	}
	if checkOnly {
		if e := app.CheckPOSTRequest(ctx, args[3], args[9], input); e != nil {
			return fail(e)
		}
		return appRequestReceipt{Status: "admitted", Method: "POST", Path: args[3], PlanSHA256: args[9]}, nil
	}
	out, e := app.InvokeRoute(ctx, args[2], args[3], args[9], input)
	if e != nil {
		return fail(e)
	}
	return out, nil
}
