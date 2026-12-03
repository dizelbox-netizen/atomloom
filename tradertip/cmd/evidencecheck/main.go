// evidencecheck inspects saved observations offline. No connection or token
// flags exist, and no code path clears holds or changes financial state.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"tradertip/internal/evidence"
)

func run(args []string, stdout io.Writer) error {
	f := flag.NewFlagSet("evidencecheck", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	input := f.String("capture", "", "saved captures/*.json manifest")
	out := f.String("out", "", "new diagnostic report; never overwritten")
	if err := f.Parse(args); err != nil {
		return err
	}
	if *input == "" || *out == "" || len(f.Args()) != 0 {
		return fmt.Errorf("--capture and --out are required")
	}
	r, err := evidence.Inspect(*input)
	if err != nil {
		return err
	}
	raw, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	file, err := os.OpenFile(*out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return fmt.Errorf("report requires a new writable file")
	}
	n, writeErr := file.Write(append(raw, '\n'))
	syncErr, closeErr := file.Sync(), file.Close()
	if writeErr != nil || n != len(raw)+1 || syncErr != nil || closeErr != nil {
		return fmt.Errorf("report write incomplete; retained for inspection")
	}
	_, err = fmt.Fprintf(stdout, "%s; pages=%d operations=%d accounting_blockers=%d; holds unchanged\n", r.Status, r.OperationPages, r.Operations, len(r.AccountingBlockers))
	return err
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "evidencecheck:", err)
		os.Exit(2)
	}
}
