package main

import (
	"context"
	"strings"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func browserCommand(ctx context.Context, r *al.Registry, args []string) (any, error) {
	invalid := al.Reject(al.Invalid)
	if len(args) == 1 && args[0] == "browser-atoms" {
		return al.Inputs{"atoms": webdata.BrowserSpecs(), "operations": webdata.BrowserOperations()}, nil
	}
	if len(args) < 4 || len(args) > 14 || len(args)%2 != 0 || args[0] == "browser-atoms" || !checkpointPath(args[1]) {
		return nil, invalid
	}
	flags := map[string]string{}
	for i := 2; i < len(args); i += 2 {
		k, v := args[i], args[i+1]
		switch k {
		case "--input", "--replay", "--allow-scope", "--operation", "--store", "--python", "--driver":
			if !checkpointPath(v) || flags[k] != "" {
				return nil, invalid
			}
			flags[k] = v
		default:
			return nil, invalid
		}
	}
	if flags["--input"] == "" {
		return nil, invalid
	}
	src, err := readHubFile(args[1], textdsl.MaxBytes)
	if err != nil {
		return nil, err
	}
	in, err := readHTTPActionObject(flags["--input"], al.MaxBytes)
	if err != nil {
		return nil, err
	}
	if args[0] == "browser-plan" {
		if len(flags) != 1 {
			return nil, invalid
		}
		return webdata.PlanBrowser(r, src, in)
	}
	if replay := flags["--replay"]; replay != "" {
		if len(flags) != 2 {
			return nil, invalid
		}
		values, err := readHTTPActionObject(replay, al.MaxBytes)
		if err != nil {
			return nil, err
		}
		opts, err := webdata.BrowserReplay(values)
		if err != nil {
			return nil, err
		}
		return webdata.RunBrowser(ctx, r, src, in, opts)
	}
	python, script := flags["--python"], flags["--driver"]
	if len(flags) != 6 || !formulaPin(flags["--allow-scope"]) || flags["--operation"] == "" || flags["--store"] == "" {
		return nil, invalid
	}
	program, err := webdata.LoadBrowserProgram(python, script)
	if err != nil {
		return nil, err
	}
	driver := program.NewSession()
	store := &httpActionStore{dir: flags["--store"]}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	defer func() {
		if store.close != nil {
			store.close()
		}
	}()
	defer driver.Close()
	return webdata.RunBrowser(ctx, r, src, in, webdata.BrowserOptions{
		Driver: driver, Scope: flags["--allow-scope"], Operation: flags["--operation"], Store: store, AllowGET: true,
		// The bundled driver and this CLI are deliberately limited to loopback.
		// A native host must install its own origin policy and isolated provider.
		Authorize: func(_ context.Context, a webdata.BrowserAction) error {
			if !strings.HasPrefix(a.URL, "http://127.0.0.1:") {
				return al.Reject(al.Denied)
			}
			return nil
		},
	})
}
