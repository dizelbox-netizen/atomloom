package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/studio"
)

const studioAssetReportBytes = 4096

func studioAssetsCommand(ctx context.Context, args []string) (any, error) {
	if len(args) != 1 && (len(args) != 3 || args[1] != "--compare" || !queueCLIPath(args[2]) || args[2] == "-") {
		return nil, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	report, err := studio.EmbeddedAssetReport()
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	if len(args) == 1 {
		return report, nil
	}
	raw, err := readHubFile(args[2], studioAssetReportBytes)
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	v, err := al.Decode(raw)
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	got, ok := v.(al.Inputs)
	if !ok || len(got) != 4 || got["schema"] != int64(1) {
		return nil, al.Reject(al.Invalid)
	}
	match := true
	for _, name := range [...]string{"html_sha256", "js_sha256", "css_sha256"} {
		pin, ok := got[name].(string)
		if !ok || !formulaPin(pin) {
			return nil, al.Reject(al.Invalid)
		}
		match = match && pin == report[name]
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	status := "mismatch"
	if match {
		status = "match"
	}
	return al.Inputs{"status": status}, nil
}
