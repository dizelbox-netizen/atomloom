package main

import (
	"context"
	"path/filepath"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	kirov "github.com/dizelbox-netizen/atomloom/examples/kirov-houses"
)

func kirovHousesCommand(ctx context.Context, args []string) (any, error) {
	if len(args) == 2 && args[1] == "describe" {
		return kirov.Describe()
	}
	if len(args) != 2 && len(args) != 4 {
		return nil, al.Reject(al.Invalid)
	}
	if args[1] != "saved" && args[1] != "refresh" {
		return nil, al.Reject(al.Invalid)
	}
	var path string
	if len(args) == 4 {
		if args[2] != "--state" || !filepath.IsAbs(args[3]) {
			return nil, al.Reject(al.Invalid)
		}
		path = args[3]
	} else {
		var err error
		path, err = kirov.StatePath()
		if err != nil {
			return nil, err
		}
	}
	if args[1] == "saved" {
		value, err := kirov.Saved(path)
		if err != nil {
			return nil, err
		}
		return al.Inputs{"saved": value}, nil
	}
	ctx, stop := context.WithTimeout(ctx, 34*time.Second)
	defer stop()
	return kirov.Refresh(ctx, path, nil)
}
