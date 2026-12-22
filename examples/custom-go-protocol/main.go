// This standalone consumer exposes only the AtomLoom pure JSON adapter.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"example.org/atomloom-custom-protocol/custom"
	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/protocol"
)

func run() int {
	if len(os.Args) != 2 || os.Args[1] != "invoke" {
		fmt.Fprintln(os.Stderr, "usage: custom-engine invoke")
		return 2
	}
	var reg al.Registry
	if e := custom.Register(&reg); e != nil {
		fmt.Fprintln(os.Stderr, "cannot register custom fixture catalog")
		return 1
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	return (protocol.Adapter{Atoms: reg.Snapshot(), Build: "custom-example"}).Invoke(ctx, os.Stdin, os.Stdout, os.Stderr)
}

func main() { os.Exit(run()) }
