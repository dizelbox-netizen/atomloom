package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tradertip/internal/marketmeta"
)

func manifestFixture(t *testing.T) (string, inputManifest) {
	t.Helper()
	directory := t.TempDir()
	write := func(name, body string) sourceBinding {
		raw := []byte(body)
		if err := os.WriteFile(filepath.Join(directory, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
		return sourceBinding{Path: name, SHA256: sha(raw)}
	}
	manifest := inputManifest{Schema: "offline-volume-comparison-input-v1", Ticker: "A", Day: "2019-11-05",
		Definition: write("definition.json", `{"history":{"columns":["name","title","type","precision"],"data":[["VOLUME","Объем сделок за день, штук ценных бумаг","number",0]]}}`),
		Daily:      write("daily.json", `{"history":{"columns":["SECID","BOARDID","TRADEDATE","VOLUME","TRADINGSESSION"],"data":[["A","TQBR","2019-11-05",600,3]]}}`),
		Pages:      []sourceBinding{write("page.json", `{"candles":{"columns":["begin","volume"],"data":[["2019-11-05 10:00:00",600]]}}`), write("terminal.json", `{"candles":{"columns":["begin","volume"],"data":[]}}`)}}
	return filepath.Join(directory, "input.json"), manifest
}

func writeManifest(t *testing.T, path string, manifest inputManifest) string {
	t.Helper()
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return sha(raw)
}

func TestVolumeReviewCLIReadsExactManifestAndSourcesWithoutWriting(t *testing.T) {
	file, manifest := manifestFixture(t)
	expected := writeManifest(t, file, manifest)
	before := map[string]string{}
	for _, name := range []string{"input.json", "definition.json", "daily.json", "page.json", "terminal.json"} {
		raw, err := os.ReadFile(filepath.Join(filepath.Dir(file), name))
		if err != nil {
			t.Fatal(err)
		}
		before[name] = sha(raw)
	}
	var out bytes.Buffer
	if err := run([]string{"--input=" + file, "--expected-sha256=" + expected}, &out); err != nil {
		t.Fatal(err)
	}
	var report struct {
		ReadOnly    bool
		InputSHA256 string
		marketmeta.VolumeComparison
	}
	if json.Unmarshal(out.Bytes(), &report) != nil || !report.ReadOnly || report.InputSHA256 != expected || report.CandleVolume != "600" || report.Ratio != "1" || report.Status != "MATCHED_OBSERVED_TOTALS" || report.LegacyVolumeUnitsVerified || report.ExecutionAuthorized || report.LiveAuthorized {
		t.Fatal("wrong or authorized output", out.String())
	}
	for name, identity := range before {
		raw, err := os.ReadFile(filepath.Join(filepath.Dir(file), name))
		if err != nil || sha(raw) != identity {
			t.Fatal("read-only review changed input", name, err)
		}
	}
}

func TestVolumeReviewCLIRejectsUnknownSecretAndMissingOptions(t *testing.T) {
	for _, args := range [][]string{nil, {"--input=not-read"}, {"--input=not-read", "--expected-sha256=private-token"}, {"--token=private-token"}, {"--broker=tinkoff"}, {"--live"}, {"--capture"}, {"private-token"}} {
		var out bytes.Buffer
		err := run(args, &out)
		if err == nil || out.Len() != 0 || strings.Contains(err.Error(), "private-token") {
			t.Fatal("invalid option leaked/reached output", err)
		}
	}
}

func TestVolumeReviewCLIRejectsHashDriftTraversalAndLinks(t *testing.T) {
	file, manifest := manifestFixture(t)
	expected := writeManifest(t, file, manifest)
	for _, badHash := range []string{strings.Repeat("0", 64), strings.ToUpper(expected)} {
		if err := run([]string{"--input=" + file, "--expected-sha256=" + badHash}, &bytes.Buffer{}); err == nil {
			t.Fatal("wrong identity admitted")
		}
	}
	for _, change := range []func(*inputManifest){
		func(m *inputManifest) { m.Daily.SHA256 = strings.Repeat("0", 64) },
		func(m *inputManifest) { m.Daily.Path = "../not-read" },
		func(m *inputManifest) { m.Daily.Path = "/absolute-not-read" },
		func(m *inputManifest) { m.Pages = make([]sourceBinding, marketmeta.MaxVolumeComparisonPages+1) },
	} {
		copy := manifest
		change(&copy)
		expected = writeManifest(t, file, copy)
		var out bytes.Buffer
		if err := run([]string{"--input=" + file, "--expected-sha256=" + expected}, &out); err == nil || out.Len() != 0 {
			t.Fatal("invalid source binding admitted", err)
		}
	}
	linked := filepath.Join(filepath.Dir(file), "linked.json")
	if err := os.Symlink(filepath.Join(filepath.Dir(file), manifest.Daily.Path), linked); err != nil {
		t.Fatal(err)
	}
	manifest.Daily.Path = "linked.json"
	expected = writeManifest(t, file, manifest)
	if err := run([]string{"--input=" + file, "--expected-sha256=" + expected}, &bytes.Buffer{}); err == nil {
		t.Fatal("linked source accepted")
	}
}

func TestVolumeReviewCLISavesNegativeDiagnosticInOutput(t *testing.T) {
	file, manifest := manifestFixture(t)
	page := filepath.Join(filepath.Dir(file), manifest.Pages[0].Path)
	raw := []byte(`{"candles":{"columns":["begin","volume"],"data":[["2019-11-05 10:00:00",60]]}}`)
	if err := os.WriteFile(page, raw, 0600); err != nil {
		t.Fatal(err)
	}
	manifest.Pages[0].SHA256 = sha(raw)
	expected := writeManifest(t, file, manifest)
	var out bytes.Buffer
	err := run([]string{"--input=" + file, "--expected-sha256=" + expected}, &out)
	if err == nil || !strings.Contains(out.String(), "DIFFERENT_OBSERVED_TOTALS") || !strings.Contains(out.String(), "1/10") {
		t.Fatal("negative comparison hidden or rescaled", out.String(), err)
	}
}
