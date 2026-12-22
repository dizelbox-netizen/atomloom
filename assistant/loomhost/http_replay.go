package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

// This route has no live mode. It cannot borrow credentials, private atoms,
// cached connectors or a saved run from the assistant.
func replayHTTP(ctx context.Context, q request) (any, error) {
	if q.Protocol != protocolV2 {
		return nil, al.Reject(al.Version)
	}
	fields, err := decodeInputs(q.Input)
	if err != nil {
		return nil, err
	}
	input, inputOK := fields["input"].(al.Inputs)
	url, urlOK := fields["url"].(string)
	body, bodyOK := fields["body"].(string)
	if len(fields) != 3 || !inputOK || !urlOK || !bodyOK {
		return nil, al.Reject(al.Invalid)
	}
	if len(body) > 512<<10 || len(url) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	registry := publicBase().Fork()
	// A non-nil slice selects replay even if the simulated body is empty.
	replay := make([]byte, len(body))
	copy(replay, body)
	result, err := webdata.RunHTTP(ctx, registry, q.Document, input, webdata.HTTPOptions{
		AllowGET: url, Replay: replay,
	})
	if err != nil {
		return nil, err
	}
	return al.Inputs{"hash": result.PlanHash, "outputs": result.Outputs,
		"steps": result.Steps, "url": url, "mode": "replay"}, nil
}

// Build both the manifest and a mandatory, nonempty replay from the same
// bounded rows. Never decode the caller's input into trusted host options.
func replayHTTPSequence(ctx context.Context, q request) (any, error) {
	if q.Protocol != protocolV2 {
		return nil, al.Reject(al.Version)
	}
	fields, err := decodeInputs(q.Input)
	if err != nil {
		return nil, err
	}
	input, inputOK := fields["input"].(al.Inputs)
	rows, rowsOK := fields["reads"].([]any)
	action := q.Action == "http_action_replay"
	count := 2
	if action {
		count++
	}
	if len(fields) != count || !inputOK || !rowsOK || len(rows) == 0 || len(rows) > webdata.MaxHTTPGets {
		return nil, al.Reject(al.Invalid)
	}
	options := webdata.HTTPSequenceOptions{Replay: make([]webdata.HTTPReply, 0, len(rows))}
	gets := make([]al.Inputs, 0, len(rows))
	total := 0
	for _, raw := range rows {
		row, _ := raw.(al.Inputs)
		step, stepOK := row["step"].(string)
		url, urlOK := row["url"].(string)
		body, bodyOK := row["body"].(string)
		if len(row) != 3 || !stepOK || !urlOK || !bodyOK {
			return nil, al.Reject(al.Invalid)
		}
		total += len(body)
		if total > 512<<10 || len(url) > 4096 {
			return nil, al.Reject(al.Limit)
		}
		options.Gets = append(options.Gets, webdata.HTTPGet{Step: step, URL: url})
		options.Replay = append(options.Replay, webdata.HTTPReply{Step: step, Body: body})
		gets = append(gets, al.Inputs{"step": step, "url": url})
	}
	registry := publicBase().Fork()
	if action {
		post, err := decodeHTTPPost(fields["post"])
		if err != nil {
			return nil, err
		}
		if len(options.Replay) < 2 {
			return nil, al.Reject(al.Invalid)
		}
		// A user cannot select a live execution, operation ID, ledger or credential.
		result, err := webdata.RunHTTPAction(ctx, registry, q.Document, input, webdata.HTTPActionOptions{
			Gets: options.Gets, Replay: options.Replay,
			Post: post,
		})
		if err != nil {
			return nil, err
		}
		if result.Delivery != "skipped" && result.Delivery != "simulated" {
			return nil, al.Reject(al.Denied)
		}
		return al.Inputs{"hash": result.PlanHash, "outputs": result.Outputs,
			"steps": result.Steps, "gets": gets, "post": post, "delivery": result.Delivery, "mode": "replay"}, nil
	}
	result, err := webdata.RunHTTPSequence(ctx, registry, q.Document, input, options)
	if err != nil {
		return nil, err
	}
	return al.Inputs{"hash": result.PlanHash, "outputs": result.Outputs,
		"steps": result.Steps, "gets": gets, "mode": "replay"}, nil
}
