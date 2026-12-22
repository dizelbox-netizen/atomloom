package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

// These actions cannot attach a driver, supply a credential, choose an
// executable, or access a live operation ledger. The CLI has a separate entry.
func inspectBrowser(ctx context.Context, q request) (any, error) {
	if q.Protocol != protocolV2 {
		return nil, al.Reject(al.Version)
	}
	if q.Action == "browser_profiles" {
		return al.Inputs{"atoms": webdata.BrowserSpecs(), "operations": webdata.BrowserOperations()}, nil
	}
	fields, err := decodeInputs(q.Input)
	if err != nil {
		return nil, err
	}
	input, ok := fields["input"].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	r := publicBase()
	if q.Action == "browser_plan" && len(fields) == 1 {
		plan, err := webdata.PlanBrowser(r, q.Document, input)
		if err != nil {
			return nil, err
		}
		// Supply the same process's profile without an extra IPC round trip.
		// A client never supplies an operation or registers an implementation.
		return struct {
			webdata.BrowserPlan
			Operations map[string]string `json:"operations"`
		}{plan, webdata.BrowserOperations()}, nil
	}
	rows, ok := fields["replay"].(al.Inputs)
	if q.Action != "browser_replay" || !ok || len(fields) != 2 || len(rows) == 0 || len(rows) > 12 {
		return nil, al.Reject(al.Invalid)
	}
	opts, err := webdata.BrowserReplay(rows)
	if err != nil {
		return nil, err
	}
	return webdata.RunBrowser(ctx, r, q.Document, input, opts)
}
