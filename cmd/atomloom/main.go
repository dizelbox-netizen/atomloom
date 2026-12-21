package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/signal"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func read(path string) ([]byte, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, al.Reject(al.Unavailable)
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, al.MaxBytes+1))
	if e != nil {
		return nil, al.Reject(al.Unavailable)
	}
	return b, nil
}

func command(ctx context.Context, args []string) (any, error) {
	r := std.Registry()
	if err := webdata.Register(r); err != nil {
		return nil, err
	}
	s := r.Snapshot()
	compiler := al.Compiler{Atoms: s}
	if len(args) == 1 {
		switch args[0] {
		case "atoms":
			return s.Catalog(), nil
		case "catalog":
			return compiler.Catalog(), nil
		case "operators":
			return al.Operators(), nil
		case "schema":
			return al.Schema(), nil
		}
	}
	if len(args) == 2 && args[0] == "atom" {
		spec, ok := s.Lookup(args[1])
		if !ok {
			return nil, al.Reject(al.Version)
		}
		return spec, nil
	}
	if len(args) != 2 && len(args) != 4 {
		return nil, al.Reject(al.Invalid)
	}
	b, e := read(args[1])
	if e != nil {
		return nil, e
	}
	p, e := compiler.CompileJSON(b)
	if e != nil {
		return nil, e
	}
	if len(args) == 2 {
		switch args[0] {
		case "validate":
			return al.Inputs{"valid": true, "hash": p.Hash()}, nil
		case "explain":
			return p.Explain(), nil
		}
	}
	if len(args) != 4 || (args[0] != "run" && args[0] != "validate") || args[2] != "--input" {
		return nil, al.Reject(al.Invalid)
	}
	b, e = read(args[3])
	if e != nil {
		return nil, e
	}
	v, e := al.Decode(b)
	if e != nil {
		return nil, e
	}
	in, ok := v.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if args[0] == "validate" {
		if e := p.ValidateInputs(in); e != nil {
			return nil, e
		}
		return al.Inputs{"valid": true, "hash": p.Hash(), "inputs_checked": true}, nil
	}
	return p.Run(ctx, in)
}

func execute(ctx context.Context, args []string, out, stderr io.Writer) int {
	v, e := command(ctx, args)
	if e != nil {
		var detail *al.Error
		if !errors.As(e, &detail) {
			detail = &al.Error{Code: al.Failed, Message: "command failed"}
		}
		json.NewEncoder(stderr).Encode(detail)
		return 1
	}
	if json.NewEncoder(out).Encode(v) != nil {
		return 1
	}
	return 0
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	code := execute(ctx, os.Args[1:], os.Stdout, os.Stderr)
	cancel()
	os.Exit(code)
}
