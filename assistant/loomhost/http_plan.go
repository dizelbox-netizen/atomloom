package main

import (
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

// Compile the document against an isolated public registry. Even a valid
// manifest is only a candidate for the host, never permission to execute.
func planHTTP(q request) (any, error) {
	if q.Protocol != protocolV2 {
		return nil, al.Reject(al.Version)
	}
	fields, err := decodeInputs(q.Input)
	if err != nil {
		return nil, err
	}
	input, ok := fields["input"].(al.Inputs)
	rows, listed := fields["gets"].([]any)
	_, action := fields["post"]
	if !ok || !listed || len(rows) == 0 || len(rows) > webdata.MaxHTTPGets ||
		len(fields) != 2 && !action || len(fields) != 3 && action {
		return nil, al.Reject(al.Invalid)
	}
	gets, err := decodeHTTPGets(rows)
	if err != nil {
		return nil, err
	}
	opts := webdata.HTTPSequenceOptions{Gets: gets}
	registry := publicBase().Fork()
	if !action {
		return webdata.PlanHTTPSequence(registry, q.Document, input, opts)
	}
	post, err := decodeHTTPPost(fields["post"])
	if err != nil {
		return nil, err
	}
	return webdata.PlanHTTPAction(registry, q.Document, input, webdata.HTTPActionOptions{Gets: opts.Gets, Post: post})
}

func decodeHTTPGets(rows []any) ([]webdata.HTTPGet, error) {
	if len(rows) < 1 || len(rows) > webdata.MaxHTTPGets {
		return nil, al.Reject(al.Invalid)
	}
	gets := make([]webdata.HTTPGet, 0, len(rows))
	for _, raw := range rows {
		row, _ := raw.(al.Inputs)
		step, sok := row["step"].(string)
		url, uok := row["url"].(string)
		if len(row) != 2 || !sok || !uok || len(url) > 4096 {
			return nil, al.Reject(al.Invalid)
		}
		gets = append(gets, webdata.HTTPGet{Step: step, URL: url})
	}
	return gets, nil
}

func decodeHTTPPost(value any) (webdata.HTTPPost, error) {
	data, _ := value.(al.Inputs)
	step, stepOK := data["step"].(string)
	url, urlOK := data["url"].(string)
	body, bodyOK := data["body"].(al.Inputs)
	if len(data) != 3 || !stepOK || !urlOK || !bodyOK {
		return webdata.HTTPPost{}, al.Reject(al.Invalid)
	}
	if raw, err := json.Marshal(body); err != nil || len(raw) > 64<<10 || len(url) > 4096 {
		return webdata.HTTPPost{}, al.Reject(al.Limit)
	}
	return webdata.HTTPPost{Step: step, URL: url, Body: body}, nil
}
