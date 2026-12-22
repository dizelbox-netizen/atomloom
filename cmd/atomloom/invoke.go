package main

import (
	"context"
	"io"
	"runtime/debug"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/protocol"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

const protocolVersion = protocol.Version

func fieldsOnly(in al.Inputs, allowed ...string) bool {
	for field := range in {
		if !slices.Contains(allowed, field) {
			return false
		}
	}
	return true
}

func invoke(ctx context.Context, in io.Reader, out, stderr io.Writer) int {
	reg := std.Registry()
	if err := webdata.Register(reg); err != nil {
		_, _ = io.WriteString(stderr, "cannot register runtime catalog\n")
		return 1
	}
	var build string
	if info, ok := debug.ReadBuildInfo(); ok {
		build = info.Main.Version
	}
	return (protocol.Adapter{Atoms: reg.Snapshot(), Build: build}).Invoke(ctx, in, out, stderr)
}
