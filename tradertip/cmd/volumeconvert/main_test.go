package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/marketmeta"
	"tradertip/internal/researchstore"
)

func cliVolumeFixture(t *testing.T) ([]string, string, string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2020, 1, 2, 10, 0, 0, 0, time.UTC)
	raw := []byte("date,open,high,low,close,volume\n2020-01-02T10:00:00Z,100,102,99,101,5\n2020-01-02T10:01:00Z,101,103,100,102,7\n")
	input := filepath.Join(root, "input.csv")
	if err := os.WriteFile(input, raw, 0600); err != nil {
		t.Fatal(err)
	}
	d := marketmeta.Declaration{Schema: marketmeta.DeclaredSchema, Ticker: "A", Board: "TQBR", Lot: 10, Tick: "0.01", KnownAt: at.Add(-time.Hour), EffectiveFrom: at, EffectiveUntil: at.Add(time.Hour)}
	declared, _ := json.Marshal(d)
	snapshot, err := marketmeta.Declared(declared, at.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	meta := filepath.Join(root, "metadata.json")
	if err := os.WriteFile(meta, snapshot.Artifact(), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"-input", input, "-input-sha256", researchstore.Hash(raw), "-declared-code-id", strings.Repeat("a", 64), "-ticker", "A", "-interval-minutes", "1", "-source-unit", "lots", "-metadata", researchstore.Hash(snapshot.Artifact()) + "=" + meta}
	return args, input, meta
}

func TestCausalVolumeCLIExactOutputAndInputPreservation(t *testing.T) {
	args, input, meta := cliVolumeFixture(t)
	a, _ := os.ReadFile(input)
	b, _ := os.ReadFile(meta)
	var out, diagnostics bytes.Buffer
	if run(args, &out, &diagnostics) != 0 {
		t.Fatal(diagnostics.String())
	}
	var got conversionOutput
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Candles) != 2 || got.Candles[0].Volume != 50 || got.Candles[1].Volume != 70 || got.InputSHA256 != researchstore.Hash(a) || got.Audit.ConvertedRows != 2 || got.SourceIndependentlyAttested || got.EconomicsValidated || got.LiveAuthorized {
		t.Fatal("CLI arithmetic, lineage or authority incorrect", out.String())
	}
	after, _ := os.ReadFile(input)
	second, _ := os.ReadFile(meta)
	if !bytes.Equal(a, after) || !bytes.Equal(b, second) {
		t.Fatal("read-only converter rewrote inputs")
	}
}

func TestCausalVolumeCLIRejectsIncompleteIdentityAndUnsafeDataBeforeOutput(t *testing.T) {
	for _, scenario := range []string{"missing-flags", "missing-unit", "missing-metadata", "wrong-input-hash", "wrong-meta-hash", "fractional-volume", "truncated-row", "future-metadata"} {
		t.Run(scenario, func(t *testing.T) {
			base, input, _ := cliVolumeFixture(t)
			args := append([]string(nil), base...)
			if scenario == "missing-flags" {
				args = nil
			}
			if scenario == "missing-unit" {
				args[11] = ""
			}
			if scenario == "missing-metadata" {
				args = args[:12]
			}
			if scenario == "wrong-input-hash" {
				args[3] = strings.Repeat("b", 64)
			}
			if scenario == "wrong-meta-hash" {
				args[13] = strings.Repeat("b", 64) + "=" + strings.SplitN(args[13], "=", 2)[1]
			}
			if scenario == "fractional-volume" || scenario == "truncated-row" {
				raw := []byte("date,open,high,low,close,volume\n2020-01-02T10:00:00Z,100,102,99,101,1.5\n")
				if scenario == "truncated-row" {
					raw = []byte("date,open,high,low,close,volume\n2020-01-02T10:00:00Z,100,102\n")
				}
				if err := os.WriteFile(input, raw, 0600); err != nil {
					t.Fatal(err)
				}
				args[3] = researchstore.Hash(raw)
			}
			if scenario == "future-metadata" {
				at := time.Date(2020, 1, 2, 10, 0, 0, 0, time.UTC)
				d := marketmeta.Declaration{Schema: marketmeta.DeclaredSchema, Ticker: "A", Board: "TQBR", Lot: 10, Tick: "0.01", KnownAt: at.Add(time.Second), EffectiveFrom: at, EffectiveUntil: at.Add(time.Hour)}
				raw, _ := json.Marshal(d)
				s, e := marketmeta.Declared(raw, at.AddDate(0, 0, 1))
				if e != nil {
					t.Fatal(e)
				}
				name := strings.SplitN(args[13], "=", 2)[1]
				if err := os.WriteFile(name, s.Artifact(), 0600); err != nil {
					t.Fatal(err)
				}
				args[13] = researchstore.Hash(s.Artifact()) + "=" + name
			}
			var out, diagnostics bytes.Buffer
			if run(args, &out, &diagnostics) == 0 || out.Len() != 0 || diagnostics.Len() == 0 {
				t.Fatal("invalid input produced a dataset", scenario, out.String(), diagnostics.String())
			}
		})
	}
}

func TestCausalVolumeCLIShareDeclarationNeedsNoLotAndDoesNotMultiply(t *testing.T) {
	args, _, _ := cliVolumeFixture(t)
	args = args[:12]
	args[11] = "shares"
	var out, diagnostics bytes.Buffer
	if run(args, &out, &diagnostics) != 0 {
		t.Fatal(diagnostics.String())
	}
	var got conversionOutput
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Candles[0].Volume != 5 || got.Audit.ConvertedRows != 0 || got.DeclaredInputUnit != "shares" || got.SourceIndependentlyAttested {
		t.Fatal("explicit shares were multiplied or attested", got)
	}
}
