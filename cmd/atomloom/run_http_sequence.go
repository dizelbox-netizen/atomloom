package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

// Use the strict decoder for duplicate keys and case-sensitive field names.
// Each row must have both fields. An omitted body is not an empty replay.
func httpSequenceRows(path, key, field string, limit int64) ([]al.Inputs, error) {
	data, err := readHubFile(path, limit)
	if err != nil {
		return nil, err
	}
	value, err := al.Decode(data)
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	doc, _ := value.(al.Inputs)
	rows, _ := doc[key].([]any)
	if len(doc) != 2 || doc["schema"] != int64(1) || len(rows) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > webdata.MaxHTTPGets {
		return nil, al.Reject(al.Limit)
	}
	result := make([]al.Inputs, len(rows))
	for i, raw := range rows {
		m, _ := raw.(al.Inputs)
		_, nameOK := m["step"].(string)
		_, valueOK := m[field].(string)
		if len(m) != 2 || !nameOK || !valueOK {
			return nil, al.Reject(al.Invalid)
		}
		result[i] = m
	}
	return result, nil
}

func runHTTPSequenceCommand(ctx context.Context, registry *al.Registry, formula []byte, in al.Inputs, manifest, token, replay string) (any, error) {
	rows, err := httpSequenceRows(manifest, "gets", "url", 128<<10)
	if err != nil {
		return nil, err
	}
	opts := webdata.HTTPSequenceOptions{Bearer: token}
	for _, row := range rows {
		opts.Gets = append(opts.Gets, webdata.HTTPGet{Step: row["step"].(string), URL: row["url"].(string)})
	}
	if replay != "" {
		rows, err := httpSequenceRows(replay, "replies", "body", al.MaxBytes)
		if err != nil {
			return nil, err
		}
		opts.Replay = make([]webdata.HTTPReply, len(rows))
		for i, row := range rows {
			opts.Replay[i] = webdata.HTTPReply{Step: row["step"].(string), Body: row["body"].(string)}
		}
	}
	result, err := webdata.RunHTTPSequence(ctx, registry, formula, in, opts)
	if err != nil {
		return nil, err
	}
	return result.Outputs, nil
}
