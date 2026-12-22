package main

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

// A manifest is review evidence, never the source of executable commands.
// Compare the complete action objects, including absence of extra fields,
// with the compiler's reconstruction from the actual skill inputs.
func (g *httpGrant) planBrowser(document []byte, doc, input, inbox al.Inputs, resource int64) (webdata.HTTPPlan, al.Inputs, bool, error) {
	var plan webdata.HTTPPlan
	deny := al.Reject(al.Denied)
	bp, err := webdata.PlanBrowser(publicBase(), document, input)
	if err != nil || bp.Scope != g.browserScope || len(bp.Actions) != len(g.actions) {
		return plan, nil, false, deny
	}
	encoded, err := json.Marshal(bp.Actions)
	if err != nil {
		return plan, nil, false, deny
	}
	actions, err := al.Decode(encoded)
	if err != nil || !reflect.DeepEqual(actions, g.actions) {
		return plan, nil, false, deny
	}
	if inbox != nil {
		// Keep the enrolled scope untouched: every authorization during
		// execution rereads that exact grant, including the example input.
		bp, input, err = inboxBrowserPlan(document, doc, input, inbox, resource, bp)
		if err != nil {
			return plan, nil, false, deny
		}
		g.browserScope = bp.Scope
		if g.operation != "" {
			g.operation = inboxOperation(g.operation, bp.Actions[0].URL)
		}
	}
	var write, reads bool
	for _, a := range bp.Actions {
		write = write || a.Op == "click"
		reads = reads || a.Op == "get"
	}
	if write != (g.operation != "") || g.bearer != "" && (!reads || !strings.HasPrefix(bp.Actions[0].URL, "https://")) {
		return plan, nil, false, deny
	}
	plan.PlanHash, plan.InputsChecked = bp.Plan.Hash, true
	for _, node := range bp.Plan.Nodes {
		plan.Steps = append(plan.Steps, node.ID)
	}
	return plan, input, reads, nil
}

func (h *httpHost) runBrowser(ctx context.Context, q request, input al.Inputs, g httpGrant, allowGET bool,
	ledger string, steps []string, authorize func(context.Context, string) error, result al.Inputs) (any, error) {
	deny := al.Reject(al.Denied)
	if authorize(ctx, "") != nil {
		return nil, deny
	}
	driver := h.browser.NewSession()
	opts := webdata.BrowserOptions{Driver: driver, Scope: g.browserScope, Operation: q.Run, Store: &al.Memory{}, AllowGET: allowGET, Bearer: g.bearer,
		Authorize: func(ctx context.Context, a webdata.BrowserAction) error { return authorize(ctx, a.Step) }}
	if g.operation != "" {
		db, err := al.OpenExistingFileStore(ledger)
		if err != nil {
			return nil, deny
		}
		defer db.Close()
		opts.Operation, opts.Store = g.operation, db
	}
	out, err := func() (webdata.BrowserResult, error) {
		defer driver.Close()
		return h.pool.RunBrowser(ctx, publicBase(), q.Document, input, opts)
	}()
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	if out.Mode != "live" || out.Scope != g.browserScope || out.PlanHash != q.ExpectPlan || !slices.Equal(out.Steps, steps) || authorize(ctx, "") != nil {
		return nil, deny
	}
	result["mode"], result["run"], result["outputs"], result["recheck"] = "browser_execute", q.Run, out.Outputs, out.Recheck
	if g.operation != "" {
		result["delivery"] = out.Delivery
	}
	return result, nil
}
