// modelcopy transfers only explicitly offline model stores, never accounts.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"tradertip/internal/aistrat"
)

func run(args []string, out, errOut io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(errOut, "usage: modelcopy export --config FILE --out NEW_DIR --source-is-offline | verify --bundle DIR --manifest-sha256 PIN")
		return 2
	}
	f := flag.NewFlagSet("modelcopy "+args[0], flag.ContinueOnError)
	f.SetOutput(errOut)
	config := f.String("config", "", "explicit AI config; source root is storage.path")
	destination := f.String("out", "", "NEW disjoint bundle directory in an existing parent")
	offline := f.Bool("source-is-offline", false, "owner explicitly confirms an offline source")
	bundle := f.String("bundle", "", "saved bundle to verify without writes")
	pin := f.String("manifest-sha256", "", "external original manifest SHA256")
	if f.Parse(args[1:]) != nil {
		return 2
	}
	if f.NArg() != 0 {
		fmt.Fprintln(errOut, "unexpected arguments")
		return 2
	}
	var receipt aistrat.ModelTransferReceipt
	var err error
	switch args[0] {
	case "export":
		if *config == "" || *destination == "" || !*offline || *bundle != "" || *pin != "" {
			fmt.Fprintln(errOut, "explicit config, new destination and offline source required")
			return 2
		}
		var cfg aistrat.Config
		cfg, _, err = aistrat.ReadConfigSource(*config)
		if err == nil {
			receipt, err = aistrat.ExportModelStoreBundle(cfg, *destination, true)
		}
	case "verify":
		if *bundle == "" || *pin == "" || *config != "" || *destination != "" || *offline {
			fmt.Fprintln(errOut, "verify requires bundle and external manifest pin only")
			return 2
		}
		receipt, err = aistrat.VerifyModelStoreBundle(*bundle, *pin)
	default:
		fmt.Fprintln(errOut, "unknown operation")
		return 2
	}
	if err != nil {
		fmt.Fprintln(errOut, err)
		return 2
	}
	if json.NewEncoder(out).Encode(receipt) != nil {
		fmt.Fprintln(errOut, "cannot write transfer receipt")
		return 2
	}
	return 0
}
func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }
