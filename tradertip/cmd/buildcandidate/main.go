// buildcandidate compiles verified source bytes in two private trees. The
// resulting program is never run, deployed or authorized for trading.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"tradertip/internal/buildcandidate"
)

func run(ctx context.Context, args []string, out, errs io.Writer) error {
	f := flag.NewFlagSet("buildcandidate", flag.ContinueOnError)
	f.SetOutput(errs)
	var o buildcandidate.Options
	f.StringVar(&o.Manifest, "source-manifest", "", "explicit Go/UI source SHA256 table")
	f.StringVar(&o.Archive, "source-archive", "", "matching bounded source tar.gz")
	f.StringVar(&o.ExpectedCodeSHA256, "expected-code-sha256", "", "independently expected manifest identity")
	f.StringVar(&o.Go, "go", "", "absolute explicitly trusted local Go executable")
	f.StringVar(&o.ModuleCache, "module-cache", "", "existing module cache; downloads disabled")
	f.StringVar(&o.BuildCache, "build-cache", "", "existing parent for two private initially empty build caches")
	f.StringVar(&o.Output, "out", "", "new artifact directory; never overwrite")
	f.DurationVar(&o.Timeout, "command-timeout", 180*time.Second, "deadline per compiler command, at most 10m")
	inspect := f.String("inspect", "", "check retained build record without executing Go")
	expected := f.String("expected-report-sha256", "", "independently expected exact report hash for inspection")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 {
		return fmt.Errorf("unexpected positional arguments")
	}
	if *inspect != "" {
		if *expected == "" || o.Manifest != "" || o.Archive != "" || o.ExpectedCodeSHA256 != "" || o.Go != "" || o.ModuleCache != "" || o.BuildCache != "" || o.Output != "" {
			return fmt.Errorf("inspection requires only artifact directory and expected report hash")
		}
		result, err := buildcandidate.Inspect(*inspect, *expected)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(result)
	}
	if *expected != "" || o.Manifest == "" || o.Archive == "" || o.ExpectedCodeSHA256 == "" || o.Go == "" || o.ModuleCache == "" || o.BuildCache == "" || o.Output == "" {
		return fmt.Errorf("explicit source, code identity, toolchain, caches and new output required")
	}
	result, err := buildcandidate.Run(ctx, o)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(struct {
		Status              string `json:"status"`
		CodeSHA256          string `json:"codeSHA256"`
		BinarySHA256        string `json:"binarySHA256"`
		Reproducible        bool   `json:"reproducible"`
		FullProfileReady    bool   `json:"fullProfileReady"`
		ExecutionAuthorized bool   `json:"executionAuthorized"`
		LiveAuthorized      bool   `json:"liveAuthorized"`
	}{Status: result.Status, CodeSHA256: result.CodeSHA256, BinarySHA256: result.BinarySHA256, Reproducible: result.Reproducible})
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx, os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
