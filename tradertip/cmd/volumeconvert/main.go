// volumeconvert emits a detached research dataset; it never trades or rewrites inputs.
package main

import (
	"bytes"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"tradertip/internal/ai2"
	"tradertip/internal/marketmeta"
	"tradertip/internal/moex"
	"tradertip/internal/researchstore"
)

type metadataFlags []string

func (v *metadataFlags) String() string { return strings.Join(*v, ",") }
func (v *metadataFlags) Set(s string) error {
	if len(*v) >= 256 {
		return fmt.Errorf("metadata input budget exceeded")
	}
	*v = append(*v, s)
	return nil
}

type metadataIdentity struct{ ID, SHA256 string }
type conversionOutput struct {
	Schema, Scope, DeclaredCodeID, InputSHA256, DeclaredInputUnit   string
	Metadata                                                        []metadataIdentity
	Candles                                                         []moex.Candle
	Audit                                                           marketmeta.VolumeNormalization
	SourceIndependentlyAttested, EconomicsValidated, LiveAuthorized bool
}

func validSHA(value string) bool {
	b, err := hex.DecodeString(value)
	return err == nil && len(b) == 32 && hex.EncodeToString(b) == value
}

func readCSV(raw []byte, unit string) ([]moex.Candle, error) {
	if bytes.HasPrefix(raw, []byte(ai2.CSVPrelude)) || bytes.HasPrefix(raw, []byte(ai2.CompleteM15Prelude)) {
		if unit != "shares" {
			return nil, fmt.Errorf("CSV declares shares; conflicting source unit")
		}
		return ai2.DecodeCSV(raw)
	}
	r := csv.NewReader(bytes.NewReader(raw))
	r.FieldsPerRecord = 6
	header, err := r.Read()
	if err != nil || strings.Join(header, ",") != "date,open,high,low,close,volume" {
		return nil, fmt.Errorf("explicit OHLCV CSV header required")
	}
	var out []moex.Candle
	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil || len(out) >= 500000 {
			return nil, fmt.Errorf("CSV row shape or input budget invalid")
		}
		at, err := time.Parse(time.RFC3339Nano, row[0])
		if err != nil {
			return nil, fmt.Errorf("CSV time invalid")
		}
		values := make([]float64, 4)
		for i := range values {
			v, e := strconv.ParseFloat(row[i+1], 64)
			if e != nil {
				return nil, fmt.Errorf("CSV price invalid")
			}
			values[i] = v
		}
		volume, err := strconv.ParseInt(row[5], 10, 64)
		if err != nil || int64(int(volume)) != volume {
			return nil, fmt.Errorf("CSV volume must be an exact integer")
		}
		c := moex.Candle{Begin: at, Open: values[0], High: values[1], Low: values[2], Close: values[3], Volume: int(volume)}
		if unit == "lots" {
			c.VolumeUnit = moex.VolumeLots
		}
		out = append(out, c)
	}
	return out, nil
}

func run(args []string, out, diagnostics io.Writer) int {
	f := flag.NewFlagSet("volumeconvert", flag.ContinueOnError)
	f.SetOutput(diagnostics)
	input := f.String("input", "", "explicit CSV path (read only)")
	inputID := f.String("input-sha256", "", "SHA256 of exact input CSV bytes")
	ticker := f.String("ticker", "", "explicit instrument ticker")
	minutes := f.Int("interval-minutes", 0, "source candle interval")
	unit := f.String("source-unit", "", "explicit shares or lots declaration; never inferred")
	codeID := f.String("declared-code-id", "", "source ID recorded by the research caller")
	var refs metadataFlags
	f.Var(&refs, "metadata", "repeatable SHA256=path to an existing immutable metadata snapshot")
	if f.Parse(args) != nil {
		return 1
	}
	if f.NArg() != 0 || *input == "" || !validSHA(*inputID) || !validSHA(*codeID) || (*unit != "shares" && *unit != "lots") || *ticker == "" || *minutes <= 0 || *minutes > 1440 {
		fmt.Fprintln(diagnostics, "explicit input/hash, code ID, ticker, interval and source unit required")
		return 1
	}
	raw, err := researchstore.ReadFile(*input, researchstore.ObjectMaxBytes)
	if err != nil || researchstore.Hash(raw) != *inputID {
		fmt.Fprintln(diagnostics, "input unavailable, restricted or SHA256 differs")
		return 1
	}
	bars, err := readCSV(raw, *unit)
	if err != nil {
		fmt.Fprintln(diagnostics, err)
		return 1
	}
	var snapshots []*marketmeta.Snapshot
	var identities []metadataIdentity
	for _, ref := range refs {
		parts := strings.SplitN(ref, "=", 2)
		if len(parts) != 2 || !validSHA(parts[0]) {
			fmt.Fprintln(diagnostics, "metadata requires SHA256=path")
			return 1
		}
		data, e := researchstore.ReadFile(parts[1], marketmeta.MaxArtifactBytes)
		if e != nil || researchstore.Hash(data) != parts[0] {
			fmt.Fprintln(diagnostics, "metadata unavailable, restricted or SHA256 differs")
			return 1
		}
		snapshot, e := marketmeta.Parse(data)
		if e != nil {
			fmt.Fprintln(diagnostics, "metadata snapshot rejected")
			return 1
		}
		snapshots = append(snapshots, snapshot)
		identities = append(identities, metadataIdentity{snapshot.Info().ID, parts[0]})
	}
	converted, audit, err := marketmeta.NormalizeVolumes(*ticker, *minutes, bars, snapshots)
	if err != nil {
		fmt.Fprintln(diagnostics, err)
		return 1
	}
	sort.Slice(identities, func(i, j int) bool { return identities[i].ID < identities[j].ID })
	result := conversionOutput{Schema: "volumeconvert-research-dataset-v1", Scope: "declared_volume_conversion_not_source_or_trading_approval",
		DeclaredCodeID: *codeID, InputSHA256: *inputID, DeclaredInputUnit: *unit, Metadata: identities, Candles: converted, Audit: audit}
	if json.NewEncoder(out).Encode(result) != nil {
		return 1
	}
	return 0
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }
