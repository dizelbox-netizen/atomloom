// researchinspect reads recorded BACKTEST evidence. It never runs a strategy.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"tradertip/internal/researchstore"
	"tradertip/internal/sourcebundle"
)

func run(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("researchinspect", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	root := flags.String("store", "", "existing isolated research store")
	manifestPath := flags.String("source-manifest", "", "exact declared Go source table")
	archivePath := flags.String("source-archive", "", "exact declared Go source archive")
	code := flags.String("code-id", "", "expected manifest SHA256")
	id := flags.String("id", "", "attempt UUID; empty lists up to --limit IDs")
	limit := flags.Int("limit", 1000, "maximum attempt entries")
	if e := flags.Parse(args); e != nil {
		return e
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments")
	}
	manifest, e := researchstore.ReadFile(*manifestPath, sourcebundle.ManifestMaxBytes)
	if e != nil {
		return e
	}
	archive, e := researchstore.ReadFile(*archivePath, sourcebundle.ArchiveMaxBytes)
	if e != nil {
		return e
	}
	store, e := researchstore.OpenExisting(*root, manifest, archive, *code)
	if e != nil {
		return e
	}
	if *id != "" {
		state, e := store.Inspect(*id)
		if e != nil {
			return e
		}
		return json.NewEncoder(out).Encode(state)
	}
	ids, e := store.List(*limit)
	if e != nil {
		return e
	}
	return json.NewEncoder(out).Encode(struct {
		CodeID                        string
		Attempts                      []string
		ResumeAllowed, LiveAuthorized bool
	}{store.CodeID(), ids, false, false})
}
func main() {
	if e := run(os.Args[1:], os.Stdout); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
