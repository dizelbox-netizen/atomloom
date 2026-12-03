package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"time"
)

// This entry is dispatched before normal flags, accounts, models or brokers.
func runBehaviorSourceCheck(args []string, out, errOut io.Writer) error {
	f := flag.NewFlagSet("--behavior-source-check", flag.ContinueOnError)
	f.SetOutput(errOut)
	data := f.String("data", "", "explicit local data root; read metadata only")
	enabled := f.Bool("enabled", true, "whether behavior is explicitly requested")
	at := f.String("at", "", "optional RFC3339 observation time; default now")
	if f.Parse(args) != nil || f.NArg() != 0 || *data == "" {
		return fmt.Errorf("behavior source check: explicit data root required; no extra arguments")
	}
	when := time.Now()
	if *at != "" {
		var err error
		when, err = time.Parse(time.RFC3339Nano, *at)
		if err != nil {
			return fmt.Errorf("behavior source check: invalid observation time")
		}
	}
	evidence := newStartupBehaviorConfiguration(*data, *enabled, when).Evidence()
	if json.NewEncoder(out).Encode(evidence) != nil {
		return fmt.Errorf("behavior source check: output failed")
	}
	if evidence.EntryBlocked {
		return fmt.Errorf("behavior source check: review required")
	}
	return nil
}
