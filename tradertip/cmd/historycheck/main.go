// historycheck audits one explicit offline snapshot. It never starts tradertip.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"tradertip/internal/history"
	"tradertip/internal/researchstore"
)

func run(args []string) int {
	f := flag.NewFlagSet("historycheck", flag.ContinueOnError)
	source := f.String("source", "", "explicit compact JSON gzip snapshot")
	ticker := f.String("ticker", "", "declared ticker")
	identity := f.String("sha256", "", "expected compressed SHA256")
	from := f.String("from", "", "inclusive MSK date YYYY-MM-DD")
	until := f.String("until", "", "exclusive MSK date YYYY-MM-DD")
	unit := f.String("volume-unit", "", "must explicitly declare shares")
	session := f.String("session", "", "declared research window")
	interval := f.Int("interval", 0, "explicit target interval in minutes")
	export := f.Bool("include-candles", false, "include audited candles for independent comparison")
	if f.Parse(args) != nil || f.NArg() != 0 {
		return 2
	}
	zone := time.FixedZone("MSK", 3*3600)
	start, e1 := time.ParseInLocation("2006-01-02", *from, zone)
	end, e2 := time.ParseInLocation("2006-01-02", *until, zone)
	if e1 != nil || e2 != nil || start.Format("2006-01-02") != *from || end.Format("2006-01-02") != *until {
		fmt.Fprintln(os.Stderr, "explicit canonical MSK dates required")
		return 2
	}
	raw, err := researchstore.ReadFile(*source, history.MaxCompressedBytes)
	if err != nil {
		fmt.Fprintln(os.Stderr, "explicit offline snapshot unavailable or restricted")
		return 2
	}
	candles, audit, err := history.LoadCompactGzip(bytes.NewReader(raw), history.Config{Ticker: *ticker, SHA256: *identity, From: start, Until: end, VolumeUnit: *unit, Session: *session, TargetMinutes: *interval})
	var output interface{} = audit
	if *export {
		output = map[string]interface{}{"audit": audit, "candles": candles}
	}
	encoder := json.NewEncoder(os.Stdout)
	if encoder.Encode(output) != nil {
		return 2
	}
	if err != nil {
		return 1
	}
	return 0
}

func main() { os.Exit(run(os.Args[1:])) }
