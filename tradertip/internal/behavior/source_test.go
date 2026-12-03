package behavior

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sourceFixture(t *testing.T) ([]byte, time.Time) {
	t.Helper()
	f, _ := draftFixture(t)
	raw, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	return raw, time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)
}

func TestBehaviorSourceOwnedRoundTripAndProvenance(t *testing.T) {
	raw, at := sourceFixture(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "stock-behavior.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	f, info, err := ReadSource(dir, at)
	if err != nil || f == nil || info.Status != "LOADED" || !info.Available || !info.Requested || info.EntryBlocked || info.SourceSHA256 == nil || *info.SourceSHA256 != parametersHash(raw) || *info.SourceBytes != len(raw) || *info.Passports != 1 {
		t.Fatal(info, err)
	}
	if info.TrainingEligible || info.ExecutionAuthorized || info.ValidatedOOS || info.LiveApproved {
		t.Fatal("source integrity became authority")
	}
	owned := f.Clone()
	owned.Tickers["FIXTURE"].Ticker = "CHANGED"
	owned.Tickers["FIXTURE"].Gaps[0].N++
	if f.Tickers["FIXTURE"].Ticker != "FIXTURE" || f.Tickers["FIXTURE"].Gaps[0].N == owned.Tickers["FIXTURE"].Gaps[0].N {
		t.Fatal("source clone aliases")
	}
	copy := info.Clone()
	*copy.SourceSHA256 = "changed"
	*copy.Passports = 99
	*copy.FilePresent = false
	if *info.SourceSHA256 != parametersHash(raw) || *info.Passports != 1 || !*info.FilePresent {
		t.Fatal("evidence clone aliases")
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(raw) {
		t.Fatal("read mutated source")
	}
	var doc map[string]json.RawMessage
	json.Unmarshal(raw, &doc)
	doc["days"] = json.RawMessage(`0`)
	legacy, _ := json.Marshal(doc)
	if f, info, err := DecodeSource(legacy, at); err != nil || f == nil || !info.LegacyAggregateUnspecified {
		t.Fatal("legacy zero aggregate no longer explicit", err)
	}
}

func TestBehaviorSourceRejectsAmbiguityAndInvalidStatistics(t *testing.T) {
	raw, at := sourceFixture(t)
	for _, kind := range []string{"duplicate", "alias", "unknown", "null-record", "null-field", "null-map", "missing", "wrong-identity", "future-build", "future-history", "bad-schema", "excess-count", "bad-total", "nonfinite", "trailing", "node-budget"} {
		t.Run(kind, func(t *testing.T) {
			var doc map[string]json.RawMessage
			json.Unmarshal(raw, &doc)
			var passports map[string]json.RawMessage
			json.Unmarshal(doc["tickers"], &passports)
			var passport map[string]json.RawMessage
			json.Unmarshal(passports["FIXTURE"], &passport)
			body := append([]byte(nil), raw...)
			switch kind {
			case "duplicate":
				body = append([]byte(`{"schema":"wrong",`), raw[1:]...)
			case "alias":
				doc["Schema"] = doc["schema"]
				delete(doc, "schema")
			case "unknown":
				doc["unreviewed"] = json.RawMessage(`true`)
			case "null-record":
				passports["FIXTURE"] = json.RawMessage(`null`)
			case "null-field":
				passport["momentum"] = json.RawMessage(`null`)
			case "null-map":
				doc["tickers"] = json.RawMessage(`null`)
			case "missing":
				delete(passport, "last")
			case "wrong-identity":
				passport["ticker"] = json.RawMessage(`"OTHER"`)
			case "future-build":
				doc["built"], _ = json.Marshal(at.Add(time.Hour))
			case "future-history":
				passport["last"], _ = json.Marshal(at.AddDate(0, 0, 1))
			case "bad-schema":
				doc["schema"] = json.RawMessage(`"behavior-study-draft-v1"`)
			case "excess-count":
				passport["streakUp"] = json.RawMessage(`[{"k":1,"n":999999,"continue":0.6,"mean":1,"stable":true}]`)
			case "bad-total":
				doc["days"] = json.RawMessage(`1`)
			case "nonfinite":
				body = []byte(`{"schema":NaN}`)
			case "trailing":
				body = append(body, []byte(` {}`)...)
			case "node-budget":
				body = []byte(strings.Repeat("[", 34) + "0" + strings.Repeat("]", 34))
			}
			if kind != "duplicate" && kind != "nonfinite" && kind != "trailing" && kind != "node-budget" {
				if kind != "null-record" {
					passports["FIXTURE"], _ = json.Marshal(passport)
				}
				if kind != "null-map" {
					doc["tickers"], _ = json.Marshal(passports)
				}
				body, _ = json.Marshal(doc)
			}
			f, info, err := DecodeSource(body, at)
			if err == nil || f != nil || info.Available || !info.EntryBlocked || info.Status != "REVIEW_REQUIRED" || info.SourceSHA256 != nil || info.Passports != nil {
				t.Fatal("invalid source returned usable partial state", info, err)
			}
		})
	}
}

func TestBehaviorSourceMissingUnsafeAndByteBudget(t *testing.T) {
	raw, at := sourceFixture(t)
	dir := t.TempDir()
	if f, e, err := ReadSource(dir, at); err == nil || f != nil || e.Status != "MISSING" || e.FilePresent == nil || *e.FilePresent || !e.EntryBlocked || e.SourceBytes != nil {
		t.Fatal(e, err)
	}
	for _, kind := range []string{"link", "directory", "oversized"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "stock-behavior.json")
			switch kind {
			case "link":
				target := filepath.Join(t.TempDir(), "target.json")
				os.WriteFile(target, raw, 0600)
				if err := os.Symlink(target, path); err != nil {
					t.Fatal(err)
				}
			case "directory":
				if err := os.Mkdir(path, 0700); err != nil {
					t.Fatal(err)
				}
			case "oversized":
				f, err := os.Create(path)
				if err != nil {
					t.Fatal(err)
				}
				err = f.Truncate(SourceMaxBytes + 1)
				f.Close()
				if err != nil {
					t.Fatal(err)
				}
			}
			if f, e, err := ReadSource(root, at); err == nil || f != nil || e.Status != "REVIEW_REQUIRED" || !e.EntryBlocked || e.Available {
				t.Fatal(e, err)
			}
		})
	}
	if f, e, err := ReadSource(dir, time.Time{}); err == nil || f != nil || e.FilePresent != nil {
		t.Fatal("invalid time touched source", e)
	}
}

func TestBehaviorSourcePublicationIsExplicitValidatedAndAtomic(t *testing.T) {
	raw, _ := sourceFixture(t)
	var f File
	if json.Unmarshal(raw, &f) != nil {
		t.Fatal("fixture")
	}
	dir := t.TempDir()
	if err := Save(dir, &f); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "stock-behavior.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	changed := f.Clone()
	changed.Tickers["FIXTURE"].Ticker = "INVALID"
	if err := Save(dir, changed); err == nil {
		t.Fatal("invalid publication accepted")
	}
	after, err := os.ReadFile(path)
	if err != nil || string(before) != string(after) {
		t.Fatal("invalid publication changed active source")
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("source permissions", err)
	}
}
