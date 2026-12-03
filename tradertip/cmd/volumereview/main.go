// volumereview compares hash-bound historical volume-only files offline.
// It has no network,broker,credential loading or file publication path.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"tradertip/internal/marketmeta"
	"tradertip/internal/researchstore"
	"tradertip/internal/strictjson"
)

type sourceBinding struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

type inputManifest struct {
	Schema     string          `json:"schema"`
	Ticker     string          `json:"ticker"`
	Day        string          `json:"day"`
	Definition sourceBinding   `json:"definition"`
	Daily      sourceBinding   `json:"daily"`
	Pages      []sourceBinding `json:"pages"`
}

func sha(raw []byte) string { value := sha256.Sum256(raw); return hex.EncodeToString(value[:]) }

func validHash(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 32 && strings.ToLower(value) == value
}

func readSource(directory string, binding sourceBinding, maximum int) ([]byte, error) {
	if !validHash(binding.SHA256) || binding.Path == "" || filepath.IsAbs(binding.Path) || filepath.Clean(binding.Path) != binding.Path {
		return nil, fmt.Errorf("invalid source binding")
	}
	for _, part := range strings.Split(binding.Path, string(filepath.Separator)) {
		if strings.HasPrefix(part, ".") || part == "Library" {
			return nil, fmt.Errorf("restricted source binding")
		}
	}
	raw, err := researchstore.ReadFile(filepath.Join(directory, binding.Path), maximum)
	if err != nil || len(raw) == 0 || sha(raw) != binding.SHA256 {
		return nil, fmt.Errorf("source unavailable or differs from expected identity")
	}
	return raw, nil
}

func run(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("volumereview", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	file := flags.String("input", "", "exact offline volume manifest")
	expected := flags.String("expected-sha256", "", "independently expected manifest identity")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 || *file == "" || !validHash(*expected) {
		return fmt.Errorf("requires input and exact expected SHA256;unknown options rejected")
	}
	raw, err := researchstore.ReadFile(*file, 64<<10)
	if err != nil || sha(raw) != *expected || strictjson.Check(raw) != nil {
		return fmt.Errorf("input unavailable,ambiguous or differs from expected identity")
	}
	var manifest inputManifest
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&manifest) != nil || manifest.Schema != "offline-volume-comparison-input-v1" || len(manifest.Pages) == 0 || len(manifest.Pages) > marketmeta.MaxVolumeComparisonPages {
		return fmt.Errorf("input schema or page budget invalid")
	}
	directory := filepath.Dir(*file)
	remaining := marketmeta.MaxVolumeComparisonBytes
	read := func(binding sourceBinding) ([]byte, error) {
		raw, err := readSource(directory, binding, min(marketmeta.MaxVolumeSourceBytes, remaining))
		remaining -= len(raw)
		return raw, err
	}
	definition, err := read(manifest.Definition)
	if err != nil {
		return err
	}
	daily, err := read(manifest.Daily)
	if err != nil {
		return err
	}
	input := marketmeta.VolumeSourceInput{Ticker: manifest.Ticker, Day: manifest.Day, Definition: definition, Daily: daily}
	for _, binding := range manifest.Pages {
		raw, err := read(binding)
		if err != nil {
			return err
		}
		input.Pages = append(input.Pages, raw)
	}
	comparison, err := marketmeta.CompareVolumeSources(input)
	if err != nil {
		return err
	}
	if err := json.NewEncoder(out).Encode(struct {
		ReadOnly    bool   `json:"readOnly"`
		InputSHA256 string `json:"inputSha256"`
		*marketmeta.VolumeComparison
	}{true, *expected, comparison}); err != nil {
		return err
	}
	if comparison.Status != "MATCHED_OBSERVED_TOTALS" {
		return fmt.Errorf("volume evidence not matched: %s", comparison.Status)
	}
	return nil
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
