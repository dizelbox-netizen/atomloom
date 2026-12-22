// Compare two shipping quotes using a bundle of pure, versioned formulas.
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

//go:embed flow.loom
var source []byte

//go:embed input.json
var request []byte

func compile(raw []byte) (*al.Plan, error) {
	bundle, err := textdsl.ParseBundle(raw)
	if err != nil {
		return nil, err
	}
	return bundle.Compile(al.Compiler{Atoms: std.Registry().Snapshot()})
}

func example() (*al.Plan, al.Inputs, error) {
	plan, err := compile(source)
	if err != nil {
		return nil, nil, err
	}
	value, err := al.Decode(request)
	if err != nil {
		return nil, nil, err
	}
	in, ok := value.(al.Inputs)
	if !ok {
		return nil, nil, al.Reject(al.Invalid)
	}
	return plan, in, nil
}

func run() error {
	plan, in, err := example()
	if err != nil {
		return err
	}
	out, err := plan.Execute(context.Background(), in, al.Limits{Workers: 2})
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(out)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
