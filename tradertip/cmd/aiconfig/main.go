// aiconfig is an offline settings tool. It has no broker, token or trade flags.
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
		fmt.Fprintln(errOut, "usage: aiconfig defaults [--out NEW_FILE] | inspect --config FILE")
		return 2
	}
	flags := flag.NewFlagSet("aiconfig "+args[0], flag.ContinueOnError)
	flags.SetOutput(errOut)
	path := flags.String("config", "", "explicit configuration file to inspect without writes")
	destination := flags.String("out", "", "create a new file; parent must already exist")
	storage := flags.String("storage-root", "", "explicit new absolute storage selector; never creates storage")
	relocated := flags.String("relocated", "", "explicit prepared configuration to verify without writes")
	if err := flags.Parse(args[1:]); err != nil {
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(errOut, "unexpected arguments")
		return 2
	}
	switch args[0] {
	case "defaults":
		if *path != "" || *storage != "" || *relocated != "" {
			fmt.Fprintln(errOut, "defaults accepts --out only")
			return 2
		}
		if *destination != "" {
			if err := aistrat.WriteDefaultConfigNew(*destination); err != nil {
				fmt.Fprintln(errOut, err)
				return 2
			}
			if err := json.NewEncoder(out).Encode(map[string]any{"status": "CREATED_NOT_ACTIVATED", "schema": aistrat.ConfigFileSchema, "executionAuthorized": false, "liveApproved": false}); err != nil {
				fmt.Fprintln(errOut, "cannot write creation receipt")
				return 2
			}
			return 0
		}
		raw, err := aistrat.DefaultConfigDocument()
		if err != nil {
			fmt.Fprintln(errOut, "cannot encode builtins")
			return 2
		}
		if _, err = out.Write(raw); err != nil {
			fmt.Fprintln(errOut, "cannot write defaults")
			return 2
		}
		return 0
	case "inspect":
		if *path == "" || *destination != "" || *storage != "" || *relocated != "" {
			fmt.Fprintln(errOut, "inspect requires --config and accepts no --out")
			return 2
		}
		_, evidence, err := aistrat.ReadConfigSource(*path)
		if writeErr := json.NewEncoder(out).Encode(evidence); writeErr != nil {
			fmt.Fprintln(errOut, "cannot write inspection")
			return 2
		}
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 2
		}
		return 0
	case "relocate", "verify-relocation":
		if *path == "" || *storage == "" || (args[0] == "relocate" && (*destination == "" || *relocated != "")) || (args[0] == "verify-relocation" && (*relocated == "" || *destination != "")) {
			fmt.Fprintln(errOut, "relocation requires explicit compatible selectors")
			return 2
		}
		var result aistrat.ConfigRelocation
		var err error
		if args[0] == "relocate" {
			result, err = aistrat.WriteRelocatedConfigNew(*path, *destination, *storage)
		} else {
			result, err = aistrat.ReadConfigRelocation(*path, *relocated, *storage)
		}
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 2
		}
		if json.NewEncoder(out).Encode(result) != nil {
			fmt.Fprintln(errOut, "cannot write relocation receipt")
			return 2
		}
		return 0
	default:
		fmt.Fprintln(errOut, "unknown operation")
		return 2
	}
}
func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }
