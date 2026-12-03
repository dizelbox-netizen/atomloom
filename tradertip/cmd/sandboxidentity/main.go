// sandboxidentity verifies an existing Sandbox account without market/P&L reads.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"time"

	"tradertip/internal/broker"
)

var sourceID = "UNATTESTED"

type identityReader interface {
	ReadSandboxIdentity(context.Context) (broker.SandboxIdentity, error)
	Close() error
}
type connector func(context.Context, broker.EvidenceConfig) (identityReader, error)

func run(parent context.Context, args []string, out, errOut io.Writer, getenv func(string) string, connect connector) int {
	f := flag.NewFlagSet("sandboxidentity", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	account := f.String("account", "", "explicit existing Sandbox account")
	if f.Parse(args) != nil || f.NArg() != 0 || *account == "" || strings.TrimSpace(*account) != *account || parent == nil || parent.Err() != nil {
		fmt.Fprintln(errOut, "use --account ID; credential only through TINKOFF_TOKEN; Sandbox identity reads only")
		return 2
	}
	token := getenv("TINKOFF_TOKEN")
	if token == "" {
		fmt.Fprintln(errOut, "TINKOFF_TOKEN is required in the external Sandbox process")
		return 2
	}
	ctx, stop := context.WithTimeout(parent, 15*time.Second)
	defer stop()
	c, err := connect(ctx, broker.EvidenceConfig{Token: token, AccountID: *account, Endpoint: broker.EndpointSandbox})
	if err != nil || c == nil {
		fmt.Fprintln(errOut, "Sandbox identity connection unavailable")
		return 2
	}
	r, readErr := c.ReadSandboxIdentity(ctx)
	closeErr := c.Close()
	if closeErr != nil {
		r.ChecksPassed = false
		r.Failure = "connection_close_failed"
	}
	if json.NewEncoder(out).Encode(struct {
		Schema   string                 `json:"schema"`
		SourceID string                 `json:"sourceID"`
		Identity broker.SandboxIdentity `json:"identity"`
	}{"sandbox-identity-run-v1", sourceID, r}) != nil {
		fmt.Fprintln(errOut, "Sandbox identity report could not be written")
		return 2
	}
	if readErr != nil || closeErr != nil || !r.ChecksPassed {
		fmt.Fprintln(errOut, "Sandbox identity not verified; no execution authorized")
		return 3
	}
	return 0
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr, os.Getenv,
		func(ctx context.Context, cfg broker.EvidenceConfig) (identityReader, error) {
			return broker.NewSandboxEvidenceClient(ctx, cfg)
		}))
}
