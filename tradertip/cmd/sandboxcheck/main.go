// sandboxcheck only observes an existing broker Sandbox account. It does not
// import the trading engine or load any account/model/cache files.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"os/signal"
	"strings"
	"time"

	"tradertip/internal/broker"
)

var sourceID = "UNATTESTED" // set by the isolated build, never a profit claim

type healthReader interface {
	ReadSandboxHealthWithHoldings(context.Context, []broker.Ref, []broker.Ref) (broker.SandboxHealth, error)
	Close() error
}
type healthConnector func(context.Context, broker.EvidenceConfig) (healthReader, error)

func run(parent context.Context, args []string, out, errOut io.Writer, getenv func(string) string, connect healthConnector) int {
	flags := flag.NewFlagSet("sandboxcheck", flag.ContinueOnError)
	// Parser errors may contain a pasted credential. Only fixed errors escape.
	flags.SetOutput(io.Discard)
	account := flags.String("account", "", "explicit existing sandbox account")
	tickers := flags.String("tickers", "", "one to three comma-separated TQBR tickers")
	holdings := flags.String("holdings", "", "up to three additional held TQBR tickers; metadata only, no quotes")
	rps := flags.Float64("rps", 10, "read requests per second; existing application default")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 {
		fmt.Fprintln(errOut, "invalid options; use --account ID --tickers A,B,C [--holdings D,E,F] [--rps 10]; credentials only through TINKOFF_TOKEN")
		return 2
	}
	refs := []broker.Ref{}
	for _, ticker := range strings.Split(*tickers, ",") {
		refs = append(refs, broker.Ref{Ticker: ticker, Tinkoff: ticker})
	}
	heldRefs := []broker.Ref{}
	if *holdings != "" {
		for _, ticker := range strings.Split(*holdings, ",") {
			heldRefs = append(heldRefs, broker.Ref{Ticker: ticker, Tinkoff: ticker})
		}
	}
	if parent == nil || parent.Err() != nil || strings.TrimSpace(*account) == "" || strings.TrimSpace(*account) != *account ||
		broker.ValidateSandboxHealthSelection(refs, heldRefs) != nil || math.IsNaN(*rps) || math.IsInf(*rps, 0) || *rps <= 0 {
		fmt.Fprintln(errOut, "explicit account, one to three unique uppercase tickers, positive finite read rate and active context required")
		return 2
	}
	token := getenv("TINKOFF_TOKEN")
	if token == "" {
		fmt.Fprintln(errOut, "TINKOFF_TOKEN is required in the external sandbox process")
		return 2
	}
	ctx, cancel := context.WithTimeout(parent, 45*time.Second)
	defer cancel()
	client, err := connect(ctx, broker.EvidenceConfig{Token: token, AccountID: *account, Endpoint: broker.EndpointSandbox, RPS: *rps})
	if err != nil || client == nil {
		fmt.Fprintln(errOut, "sandbox evidence connection unavailable")
		return 2
	}
	result, readErr := client.ReadSandboxHealthWithHoldings(ctx, refs, heldRefs)
	closeErr := client.Close()
	if closeErr != nil {
		result.ChecksPassed = false
		if result.Failure == "" {
			result.Failure = "connection_close_failed"
		}
	}
	report := struct {
		Schema   string               `json:"schema"`
		SourceID string               `json:"sourceID"`
		Health   broker.SandboxHealth `json:"health"`
	}{"sandbox-health-run-v1", sourceID, result}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	if encoder.Encode(report) != nil {
		fmt.Fprintln(errOut, "sandbox health report could not be written")
		return 2
	}
	if readErr != nil || closeErr != nil || !result.ChecksPassed {
		fmt.Fprintln(errOut, "sandbox observation incomplete or checks refused; partial evidence retained in JSON")
		return 3
	}
	return 0
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr, os.Getenv,
		func(ctx context.Context, cfg broker.EvidenceConfig) (healthReader, error) {
			return broker.NewSandboxEvidenceClient(ctx, cfg)
		})
	os.Exit(code)
}
