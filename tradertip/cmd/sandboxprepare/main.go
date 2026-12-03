// sandboxprepare creates one distinct broker Sandbox test account. It cannot
// trade, select an existing account, choose funding, or access production.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"tradertip/internal/broker"
)

var sourceID = "UNATTESTED"

type preparer interface {
	Prepare(context.Context, func(broker.SandboxProvisionEvent) error) (broker.SandboxProvisionResult, error)
	Close() error
}
type connector func(context.Context, string) (preparer, error)

func syncDirectory(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

func newOutputDirectory(path string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return fmt.Errorf("absolute clean output path required")
	}
	for p := path; p != filepath.Dir(p); p = filepath.Dir(p) {
		name := filepath.Base(p)
		if name == ".idea" || name == ".env" || strings.HasPrefix(name, ".env.") {
			return fmt.Errorf("restricted output name")
		}
		if p == path {
			continue
		}
		info, err := os.Lstat(p)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("output parent must be an existing directory without symlinks")
		}
	}
	if err := os.Mkdir(path, 0700); err != nil {
		return err
	}
	return syncDirectory(filepath.Dir(path))
}

func writeNewJSON(path string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	n, writeErr := f.Write(append(raw, '\n'))
	if writeErr == nil && n != len(raw)+1 {
		writeErr = io.ErrShortWrite
	}
	if writeErr == nil {
		writeErr = f.Sync()
	}
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return syncDirectory(filepath.Dir(path))
}

func run(parent context.Context, args []string, out, errOut io.Writer, getenv func(string) string, connect connector) int {
	f := flag.NewFlagSet("sandboxprepare", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	create := f.Bool("create", false, "explicitly create one new virtual Sandbox account")
	dir := f.String("out", "", "new absolute private evidence directory; existing directory prohibits a retry")
	if f.Parse(args) != nil || f.NArg() != 0 || !*create || *dir == "" || !filepath.IsAbs(*dir) || filepath.Clean(*dir) != *dir || parent == nil || parent.Err() != nil {
		fmt.Fprintln(errOut, "use --create --out ABSOLUTE_NEW_DIRECTORY; credential only through TINKOFF_TOKEN; Sandbox only")
		return 2
	}
	if newOutputDirectory(*dir) != nil {
		fmt.Fprintln(errOut, "new private output directory unavailable; no connection attempted")
		return 2
	}
	journal, err := os.OpenFile(filepath.Join(*dir, "events.jsonl"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		fmt.Fprintln(errOut, "durable journal unavailable; no connection attempted")
		return 2
	}
	defer journal.Close()
	record := func(event any) error {
		raw, err := json.Marshal(event)
		if err != nil {
			return err
		}
		n, err := journal.Write(append(raw, '\n'))
		if err != nil {
			return err
		}
		if n != len(raw)+1 {
			return io.ErrShortWrite
		}
		if err = journal.Sync(); err != nil {
			return err
		}
		return syncDirectory(*dir)
	}
	if record(struct {
		Schema, SourceID, State string
		At                      time.Time
	}{"sandbox-prepare-attempt-v1", sourceID, "STARTED", time.Now().UTC()}) != nil {
		fmt.Fprintln(errOut, "durable intent unavailable; no connection attempted")
		return 2
	}
	token := getenv("TINKOFF_TOKEN")
	if token == "" {
		fmt.Fprintln(errOut, "TINKOFF_TOKEN is required in the external Sandbox process; attempt retained")
		return 2
	}
	ctx, stop := context.WithTimeout(parent, 40*time.Second)
	defer stop()
	c, err := connect(ctx, token)
	if err != nil || c == nil {
		fmt.Fprintln(errOut, "Sandbox preparation connection unavailable; attempt retained")
		return 2
	}
	result, prepareErr := c.Prepare(ctx, func(e broker.SandboxProvisionEvent) error { return record(e) })
	closeErr := c.Close()
	if result.ExecutionAuthorized || result.LiveApproved || result.Environment != "SANDBOX" || result.Endpoint != broker.EndpointSandbox ||
		result.Ready && (!result.Created || !result.Funded || result.Uncertain || result.CreateAttempts != 1 || result.FundingAttempts != 1 || result.RPCAttempts != 8 || result.FundingRUB != broker.SandboxTestAccountFundingRUB) {
		result.Ready = false
		result.Failure = "preparation_contract_invalid"
	}
	if closeErr != nil {
		result.Ready = false
		result.Failure = "connection_close_failed"
	}
	artifact := struct {
		Schema   string                        `json:"schema"`
		SourceID string                        `json:"sourceID"`
		Result   broker.SandboxProvisionResult `json:"result"`
	}{"sandbox-provision-run-v1", sourceID, result}
	if err = writeNewJSON(filepath.Join(*dir, "result.json"), artifact); err != nil {
		fmt.Fprintln(errOut, "final preparation receipt unavailable; inspect retained intent, do not retry automatically")
		return 2
	}
	summary := struct {
		Schema              string `json:"schema"`
		SourceID            string `json:"sourceID"`
		AccountSHA256       string `json:"accountSHA256,omitempty"`
		Ready               bool   `json:"ready"`
		CreateAttempts      int    `json:"createAttempts"`
		FundingAttempts     int    `json:"fundingAttempts"`
		Failure             string `json:"failure,omitempty"`
		ExecutionAuthorized bool   `json:"executionAuthorized"`
		LiveApproved        bool   `json:"liveApproved"`
	}{Schema: "sandbox-provision-summary-v1", SourceID: sourceID, Ready: result.Ready, CreateAttempts: result.CreateAttempts, FundingAttempts: result.FundingAttempts, Failure: result.Failure}
	if result.AccountID != "" {
		summary.AccountSHA256 = fmt.Sprintf("%x", sha256.Sum256([]byte(result.AccountID)))
	}
	if json.NewEncoder(out).Encode(summary) != nil {
		fmt.Fprintln(errOut, "preparation summary unavailable; inspect private receipt")
		return 2
	}
	if prepareErr != nil || closeErr != nil || !result.Ready {
		fmt.Fprintln(errOut, "Sandbox account not ready; attempt retained, no automatic retry")
		return 3
	}
	return 0
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr, os.Getenv, func(ctx context.Context, token string) (preparer, error) {
		return broker.NewSandboxTestAccountClient(ctx, token)
	}))
}
