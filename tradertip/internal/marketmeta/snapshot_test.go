package marketmeta

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var fixtureTime = time.Date(2026, 1, 12, 10, 0, 0, 0, time.UTC)
var referenceFixture = []byte("{\n\"securities\":{\"columns\":[\"SECID\",\"LOTSIZE\",\"MINSTEP\"],\"data\":[[\"A\",10,0.05]]}}\n")

func declaredFixture(t *testing.T, change func(*Declaration)) *Snapshot {
	t.Helper()
	d := Declaration{Schema: DeclaredSchema, Ticker: "A", Board: "TQBR", Lot: 10, Tick: "0.05",
		KnownAt: fixtureTime.Add(-time.Hour), EffectiveFrom: fixtureTime, EffectiveUntil: fixtureTime.Add(time.Hour)}
	if change != nil {
		change(&d)
	}
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Declared(raw, fixtureTime.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestCurrentReferenceKeepsExactSourceWithoutHistoricalOrFutureValidity(t *testing.T) {
	s, err := Current(referenceFixture, "A", fixtureTime, fixtureTime.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	i := s.Info()
	if i.Lot != 10 || i.Tick != "0.05" || !i.KnownAt.Equal(fixtureTime.Add(time.Second)) || !i.EffectiveFrom.IsZero() || i.DeclaredPeriod || i.SourceIndependentlyAttested || i.HistoricalValidityVerified || i.ExecutionAuthorized || i.LiveAuthorized {
		t.Fatalf("reference observation overstated: %+v", i)
	}
	var doc artifact
	if json.Unmarshal(s.Artifact(), &doc) != nil || doc.SourceSHA256 != digest(referenceFixture) {
		t.Fatal("exact source not bound")
	}
	parsed, err := Parse(s.Artifact())
	if err != nil || parsed.Info() != i || !bytes.Equal(parsed.Artifact(), s.Artifact()) {
		t.Fatal("exact roundtrip failed", err)
	}
	for _, at := range []time.Time{fixtureTime.Add(-24 * time.Hour), fixtureTime.Add(24 * time.Hour)} {
		if _, code := s.Coverage("A", at, at.Add(time.Minute)); code == "" {
			t.Fatal("current observation invented a validity period")
		}
	}
}

func TestDeclaredCoverageChecksWholeCandleAndKnowledgeBoundary(t *testing.T) {
	s := declaredFixture(t, nil)
	for _, pair := range [][2]time.Time{{fixtureTime, fixtureTime.Add(time.Minute)}, {fixtureTime, fixtureTime.Add(time.Hour)}} {
		i, code := s.Coverage("A", pair[0], pair[1])
		if code != "" || !i.DeclaredPeriod || i.HistoricalValidityVerified || i.LiveAuthorized {
			t.Fatalf("declared coverage failed/overclaimed: %+v %s", i, code)
		}
	}
	for _, pair := range [][2]time.Time{{fixtureTime.Add(-time.Second), fixtureTime.Add(time.Minute)}, {fixtureTime, fixtureTime.Add(time.Hour + time.Second)}, {fixtureTime, fixtureTime}} {
		if _, code := s.Coverage("A", pair[0], pair[1]); code == "" {
			t.Fatal("uncovered candle accepted")
		}
	}
	later := declaredFixture(t, func(d *Declaration) { d.KnownAt = fixtureTime.Add(time.Second) })
	if _, code := later.Coverage("A", fixtureTime, fixtureTime.Add(time.Minute)); code != "metadata_not_known_at_bar" {
		t.Fatal("future knowledge passed", code)
	}
}

func TestDecimalTickGridIsExactAndRejectsNonfinitePrices(t *testing.T) {
	s := declaredFixture(t, nil)
	for _, price := range []float64{100, 100.05, 100.15} {
		if !s.OnPriceGrid(price) {
			t.Fatalf("valid .05 tick rejected: %v", price)
		}
	}
	for _, price := range []float64{100.01, 100.15000000000002, 0, -1, math.NaN(), math.Inf(1)} {
		if s.OnPriceGrid(price) {
			t.Fatalf("off-grid/nonfinite price accepted: %v", price)
		}
	}
	small := declaredFixture(t, func(d *Declaration) { d.Tick = "1e-5" })
	if !small.OnPriceGrid(.00002) || small.OnPriceGrid(.000021) {
		t.Fatal("scientific decimal tick failed")
	}
}

func TestMetadataRejectsAmbiguousMissingAndMalformedReferenceValues(t *testing.T) {
	for _, raw := range []string{
		`{"securities":{"columns":["SECID","LOTSIZE"],"data":[["A",10]]}}`,
		`{"securities":{"columns":["SECID","LOTSIZE","MINSTEP","MINSTEP"],"data":[["A",10,0.05,0.05]]}}`,
		`{"securities":{"columns":["SECID","LOTSIZE","MINSTEP"],"data":[["A",10,0.05],["A",10,0.05]]}}`,
		`{"securities":{"columns":["SECID","LOTSIZE","MINSTEP"],"data":[["A",1.5,0.05]]}}`,
		`{"securities":{"columns":["SECID","LOTSIZE","MINSTEP"],"data":[["A",0,0.05]]}}`,
		`{"securities":{"columns":["SECID","LOTSIZE","MINSTEP"],"data":[["A",10,"0.05"]]}}`,
		`{"securities":{"columns":["SECID","LOTSIZE","MINSTEP"],"data":[["A",10,0]]}}`,
		`{"securities":{"columns":["SECID","LOTSIZE","MINSTEP"],"data":[["A",10,1e999]]}}`,
		`{"securities":{"columns":["SECID","LOTSIZE","MINSTEP"],"data":[["B",10,0.05]]}}`,
		`{"securities":{"columns":["SECID","LOTSIZE","MINSTEP"],"data":[["A",10]]}}`,
		`{"history":{"columns":["SECID","TRADEDATE"],"data":[["A","2018-01-10"]]}}`,
		`{"securities":{},"Securities":{}}`,
		`null`,
	} {
		if _, err := Current([]byte(raw), "A", fixtureTime, fixtureTime); err == nil {
			t.Fatalf("malformed reference accepted: %s", raw)
		}
	}
}

func TestMetadataRejectsBadTimingDeclarationAndNumericBudgets(t *testing.T) {
	for _, pair := range [][2]time.Time{{{}, fixtureTime}, {fixtureTime, {}}, {fixtureTime, fixtureTime.Add(-time.Second)}} {
		if _, err := Current(referenceFixture, "A", pair[0], pair[1]); err == nil {
			t.Fatal("invalid capture timing accepted")
		}
	}
	for _, change := range []func(*Declaration){
		func(d *Declaration) { d.Schema = "unknown" },
		func(d *Declaration) { d.Board = "OTHER" },
		func(d *Declaration) { d.Ticker = "../A" },
		func(d *Declaration) { d.Lot = 0 },
		func(d *Declaration) { d.Tick = "-0.1" },
		func(d *Declaration) { d.Tick = "1e-19" },
		func(d *Declaration) { d.KnownAt = time.Time{} },
		func(d *Declaration) { d.KnownAt = fixtureTime.Add(48 * time.Hour) },
		func(d *Declaration) { d.EffectiveUntil = d.EffectiveFrom },
	} {
		d := Declaration{Schema: DeclaredSchema, Ticker: "A", Board: "TQBR", Lot: 10, Tick: ".05", KnownAt: fixtureTime, EffectiveFrom: fixtureTime, EffectiveUntil: fixtureTime.Add(time.Hour)}
		d.Tick = "0.05"
		change(&d)
		raw, _ := json.Marshal(d)
		if _, err := Declared(raw, fixtureTime.Add(24*time.Hour)); err == nil {
			t.Fatalf("invalid declaration accepted: %s", raw)
		}
	}
	if _, err := Current(bytes.Repeat([]byte{'x'}, MaxSourceBytes+1), "A", fixtureTime, fixtureTime); err == nil {
		t.Fatal("oversized source accepted")
	}
}

func TestMetadataArtifactRejectsChangedSourceAndUnknownOrDuplicateFields(t *testing.T) {
	s := declaredFixture(t, nil)
	var doc artifact
	json.Unmarshal(s.Artifact(), &doc)
	for _, change := range []func(*artifact){
		func(a *artifact) { a.SourceSHA256 = strings.Repeat("0", 64) },
		func(a *artifact) { a.SourceBase64 = "bad!" },
		func(a *artifact) { a.Kind = "VERIFIED" },
		func(a *artifact) { a.Ticker = "B" },
	} {
		copy := doc
		change(&copy)
		raw, _ := json.Marshal(copy)
		if _, err := Parse(raw); err == nil {
			t.Fatal("changed artifact accepted")
		}
	}
	for _, suffix := range []string{`,"unknown":true}`, `,"Schema":"other"}`, `} {}`} {
		raw := append(append([]byte(nil), s.Artifact()[:len(s.Artifact())-1]...), []byte(suffix)...)
		if _, err := Parse(raw); err == nil {
			t.Fatal("ambiguous artifact accepted")
		}
	}
}

func TestMetadataSnapshotDoesNotAliasSourceArtifactOrInfo(t *testing.T) {
	raw := append([]byte(nil), referenceFixture...)
	s, _ := Current(raw, "A", fixtureTime, fixtureTime)
	id := s.Info().ID
	raw[0] = '!'
	a := s.Artifact()
	a[0] = '!'
	i := s.Info()
	i.Lot = 1
	if !json.Valid(s.Artifact()) || s.Info().ID != id || s.Info().Lot != 10 {
		t.Fatal("snapshot aliases mutable values")
	}
}

func TestMetadataSaveIsImmutableAndIdempotent(t *testing.T) {
	s := declaredFixture(t, nil)
	dir := t.TempDir()
	path, err := Save(dir, s)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := Save(dir, s); err != nil || again != path {
		t.Fatal("idempotent save failed", err)
	}
	changed := bytes.Repeat([]byte{'!'}, len(s.Artifact()))
	if err := os.WriteFile(path, changed, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Save(dir, s); err == nil {
		t.Fatal("different existing bytes replaced")
	}
	actual, _ := os.ReadFile(path)
	if !bytes.Equal(changed, actual) {
		t.Fatal("conflicting artifact overwritten")
	}
}

func TestMetadataSaveRejectsSymbolicDestinations(t *testing.T) {
	s := declaredFixture(t, nil)
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	os.WriteFile(target, s.Artifact(), 0600)
	os.Symlink(target, filepath.Join(dir, s.Info().ID+".json"))
	if _, err := Save(dir, s); err == nil {
		t.Fatal("symbolic destination followed")
	}
	if _, err := Save(dir, nil); err == nil {
		t.Fatal("missing snapshot saved")
	}
}

func TestDeclaredMetadataRejectsDuplicateAndUnknownSourceFields(t *testing.T) {
	s := declaredFixture(t, nil)
	var a artifact
	json.Unmarshal(s.Artifact(), &a)
	source, _ := base64.StdEncoding.DecodeString(a.SourceBase64)
	for _, suffix := range []string{`,"lot":999}`, `,"Lot":999}`, `,"unknown":true}`} {
		raw := append(append([]byte(nil), source[:len(source)-1]...), []byte(suffix)...)
		if _, err := Declared(raw, fixtureTime.Add(24*time.Hour)); err == nil {
			t.Fatal("ambiguous/unknown declared source accepted")
		}
	}
}
