// activitypublish imports completed local evidence. It has no broker or runner.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"tradertip/internal/researchactivity"
	"tradertip/internal/researchstore"
)

func run(args []string, out, stderr io.Writer) error {
	f := flag.NewFlagSet("activitypublish", flag.ContinueOnError)
	f.SetOutput(stderr)
	root := f.String("root", ".", "project root")
	spec := f.String("spec", "", "local research import descriptor")
	expected := f.String("expected-spec-sha256", "", "required exact descriptor hash")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 || *spec == "" || len(*expected) != 64 {
		return fmt.Errorf("root, spec and pinned spec hash required")
	}
	raw, err := researchstore.ReadFile(*spec, 64<<10)
	if err != nil {
		return fmt.Errorf("import descriptor unavailable")
	}
	if researchactivity.Hash(raw) != *expected {
		return fmt.Errorf("import descriptor identity differs")
	}
	in, err := researchactivity.ParseInput(raw)
	if err != nil {
		return err
	}
	entry, err := researchactivity.Publish(*root, in, time.Now().UTC())
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(entry)
}
func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
