// aisandboxcandidate checks a saved candidate or explicitly selects it for a
// future Broker Sandbox bootstrap. No broker SDK, tokens, training or restart.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"tradertip/internal/aistrat"
)

func run(args []string, out io.Writer) error {
	f := flag.NewFlagSet("aisandboxcandidate", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	action := f.String("action", "review", "review or select")
	config := f.String("config", "", "existing AI configuration, including storage.path")
	id := f.String("candidate", "", "immutable candidate SHA256")
	expected := f.String("expected-generation", "", "NONE for first selection, otherwise exact preceding generation SHA256")
	account := f.String("account", "", "explicit broker Sandbox account UUID")
	sandbox := f.Bool("sandbox", false, "selection is only for the broker Sandbox")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 || *config == "" || *id == "" || (*action != "review" && *action != "select") {
		return fmt.Errorf("explicit configuration, candidate and supported action required")
	}
	if *action == "select" && (!*sandbox || *account == "" || *expected == "") || *action == "review" && (*sandbox || *account != "" || *expected != "") {
		return fmt.Errorf("select requires --sandbox, --account and --expected-generation; review has no selection flags")
	}
	cfg, source, err := aistrat.ReadConfigSource(*config)
	if err != nil {
		return err
	}
	if source.FilePresent == nil || !*source.FilePresent {
		return fmt.Errorf("existing configuration required; defaults cannot select model storage")
	}
	ai := aistrat.NewAIStrategy(cfg, nil)
	if *action == "review" {
		review, err := ai.ReviewSandboxCandidateContext(context.Background(), *id, time.Now())
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(review)
	}
	status, err := ai.SelectSandboxCandidateContext(context.Background(), *id, *expected, aistrat.SandboxAccountScope{Broker: "tinkoff", Account: *account})
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(status)
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "aisandboxcandidate:", err)
		os.Exit(2)
	}
}
