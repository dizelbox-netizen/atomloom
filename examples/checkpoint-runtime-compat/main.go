//go:build darwin || linux || freebsd

// Local synthetic fixture only; not a migration tool.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
)

var revision = "baseline"

func run(mode, dir string) (al.Inputs, error) {
	ctx := context.Background()
	var r al.Registry
	for _, name := range []string{"first", "second"} {
		spec := al.Spec{Name: "fixture." + name, Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure}
		if err := r.Register(al.Func{Descriptor: spec, Apply: func(_ context.Context, in al.Inputs) (any, error) {
			n := in["n"].(int64)
			if name == "first" && revision == "drift" {
				return n, nil
			}
			return n + 1, nil
		}}); err != nil {
			return nil, err
		}
	}
	f := al.New("runtime-compat", al.Ports{"n": al.Int})
	first := f.Add("first", "fixture.first@1.0.0", al.Args{"n": al.Ref("inputs.n")})
	second := f.Add("second", "fixture.second@1.0.0", al.Args{"n": first})
	f.Outputs = al.Args{"n": second}
	p, err := al.Compile(r.Snapshot(), f)
	if err != nil {
		return nil, err
	}
	out := al.Inputs{"plan": p.Hash(), "runtime": revision}
	input := al.Inputs{"n": int64(math.MaxInt64 - 2)}
	if mode == "fresh" {
		value, err := p.Execute(ctx, input, al.Limits{})
		out["output"] = value
		return out, err
	}
	var db *al.FileStore
	if mode == "commit" {
		db, err = al.OpenFileStore(dir)
	} else if mode == "resume" {
		db, err = al.OpenExistingFileStore(dir)
	} else {
		return nil, al.Reject(al.Invalid)
	}
	if err != nil {
		return nil, err
	}
	defer db.Close()
	h := process.PrefixHost{DB: db}
	var status process.PrefixStatus
	if mode == "commit" {
		status, err = h.Start(ctx, "synthetic", p, input, process.PrefixLimits{Steps: 10, Bytes: 65536, Retries: 2, TimeoutMS: 2000})
		if err == nil {
			status, err = h.Advance(ctx, "synthetic", status.Revision, p)
		}
	} else {
		status, err = h.Status("synthetic")
		for err == nil && !status.Done {
			status, err = h.Advance(ctx, "synthetic", status.Revision, p)
		}
		if err == nil {
			out["output"], err = h.Result("synthetic")
		}
	}
	out["status"] = status
	return out, err
}

func main() {
	if len(os.Args) != 3 {
		os.Exit(2)
	}
	out, err := run(os.Args[1], os.Args[2])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err = json.NewEncoder(os.Stdout).Encode(out); err != nil {
		os.Exit(1)
	}
}
