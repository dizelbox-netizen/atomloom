package behavior

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func draftFixture(t *testing.T) (*File, map[string]StudyInput) {
	t.Helper()
	returns := make([]float64, 180)
	for i := range returns {
		returns[i] = .001
	}
	bars := mkBars(returns)
	sb := Study("FIXTURE", bars)
	if sb == nil {
		t.Fatal("fixture unavailable")
	}
	f := &File{Schema: Schema, Built: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Days: sb.Days, Tickers: map[string]*StockBehavior{"FIXTURE": sb}}
	raw, _ := json.Marshal(bars)
	inputs := map[string]StudyInput{"FIXTURE": {Source: "DAILY_CACHE", Status: "STUDIED", Rows: sb.Days, First: sb.First.Format("2006-01-02"), Last: sb.Last.Format("2006-01-02"), SHA256: parametersHash(raw)}}
	return f, inputs
}

func TestBehaviorStudyDraftRetainsCandidateWithoutPublication(t *testing.T) {
	root := t.TempDir()
	f, inputs := draftFixture(t)
	if err := os.Mkdir(filepath.Join(root, "behavior"), 0700); err != nil {
		t.Fatal(err)
	}
	active := filepath.Join(root, "behavior", "stock-behavior.json")
	if err := os.WriteFile(active, []byte("original active rules"), 0600); err != nil {
		t.Fatal(err)
	}
	first, err := SaveStudyDraft(root, f, inputs, []byte("Research only."), []byte(`{"status":"RESEARCH_ONLY"}`))
	if err != nil {
		t.Fatal(err)
	}
	second, err := SaveStudyDraft(root, f, inputs, []byte("Research only."), []byte(`{"status":"RESEARCH_ONLY"}`))
	if err != nil || first != second {
		t.Fatal("identical artifact not retained", err)
	}
	checked, err := InspectStudyDraft(root, first.ID)
	if err != nil || checked != first || first.ExecutionAuthorized || first.TrainingEligible || first.ValidatedOOS || first.LiveApproved {
		t.Fatal("invalid verification", err)
	}
	if first.DatasetID == "" || first.PolicyID == "" || first.SummarySHA256 == "" || first.Tickers != 1 {
		t.Fatal("lineage missing")
	}
	raw, err := os.ReadFile(filepath.Join(root, "behavior", "research-drafts", first.ID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var saved studyDraft
	if json.Unmarshal(raw, &saved) != nil || saved.GapDescriptions["FIXTURE"][0] != [2]float64{f.Tickers["FIXTURE"].Gaps[0].Lo, f.Tickers["FIXTURE"].Gaps[0].Hi} {
		t.Fatal("descriptive native-omitted fields lost")
	}
	got, err := os.ReadFile(active)
	if err != nil || string(got) != "original active rules" {
		t.Fatal("active source changed")
	}
}

func TestBehaviorStudyDraftRejectsTamperingAndExistingConflicts(t *testing.T) {
	root := t.TempDir()
	f, inputs := draftFixture(t)
	receipt, err := SaveStudyDraft(root, f, inputs, nil, []byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "behavior", "research-drafts", receipt.ID+".json")
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"authority", "dataID", "unknown", "duplicate", "payload"} {
		t.Run(kind, func(t *testing.T) {
			var doc map[string]json.RawMessage
			if json.Unmarshal(original, &doc) != nil {
				t.Fatal("fixture")
			}
			switch kind {
			case "authority":
				doc["executionAuthorized"] = json.RawMessage(`true`)
			case "dataID":
				doc["datasetID"] = json.RawMessage(`"wrong"`)
			case "unknown":
				doc["foreign"] = json.RawMessage(`true`)
			}
			raw, _ := json.Marshal(doc)
			if kind == "duplicate" {
				raw = append([]byte(`{"scope":"research_only",`), original[1:]...)
			}
			if kind == "payload" {
				raw = []byte("damaged")
			}
			id := parametersHash(raw)
			if err := os.WriteFile(filepath.Join(filepath.Dir(path), id+".json"), raw, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := InspectStudyDraft(root, id); err == nil {
				t.Fatal("coherently renamed tampering accepted")
			}
		})
	}
	if err := os.WriteFile(path, []byte("interrupted or changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := InspectStudyDraft(root, receipt.ID); err == nil {
		t.Fatal("changed bytes accepted")
	}
	if _, err := SaveStudyDraft(root, f, inputs, nil, []byte(`{}`)); err == nil {
		t.Fatal("existing conflicting artifact overwritten")
	}
	got, _ := os.ReadFile(path)
	if string(got) != "interrupted or changed" {
		t.Fatal("failed draft was repaired")
	}
}

func TestBehaviorStudyDraftUnsafeAndInvalidSources(t *testing.T) {
	f, inputs := draftFixture(t)
	for _, kind := range []string{"parent-link", "artifact-link", "bad-passport", "bad-period", "bad-hash", "report-budget"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			source, input := draftFixture(t)
			report := []byte{}
			switch kind {
			case "parent-link":
				target := t.TempDir()
				if err := os.Symlink(target, filepath.Join(root, "behavior")); err != nil {
					t.Fatal(err)
				}
			case "artifact-link":
				r, err := SaveStudyDraft(root, source, input, report, []byte(`{}`))
				if err != nil {
					t.Fatal(err)
				}
				p := filepath.Join(root, "behavior", "research-drafts", r.ID+".json")
				if err := os.Remove(p); err != nil {
					t.Fatal(err)
				}
				target := filepath.Join(t.TempDir(), "outside.json")
				if err := os.WriteFile(target, []byte("untouched"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, p); err != nil {
					t.Fatal(err)
				}
			case "bad-passport":
				source.Tickers["FIXTURE"] = nil
			case "bad-period":
				source.Built = source.Tickers["FIXTURE"].Last
			case "bad-hash":
				row := input["FIXTURE"]
				row.SHA256 = strings.Repeat("z", 64)
				input["FIXTURE"] = row
			case "report-budget":
				report = make([]byte, (1<<20)+1)
			}
			if _, err := SaveStudyDraft(root, source, input, report, []byte(`{}`)); err == nil {
				t.Fatal("unsafe/invalid source accepted")
			}
		})
	}
	if _, err := SaveStudyDraft(t.TempDir(), f, inputs, nil, []byte(`{"same":1,"same":2}`)); err == nil {
		t.Fatal("ambiguous summary")
	}
}

func TestBehaviorStudyReadMemberIsBoundedAndReadOnly(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "input.json")
	if err := os.WriteFile(path, []byte("1234"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadStudyMember(path, 3); err == nil {
		t.Fatal("size budget ignored")
	}
	raw, err := ReadStudyMember(path, 4)
	if err != nil || string(raw) != "1234" {
		t.Fatal(err)
	}
	if _, err := ReadStudyMember(filepath.Join(root, "missing.json"), 4); !os.IsNotExist(err) {
		t.Fatal("missing lost")
	}
	link := filepath.Join(root, "link.json")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadStudyMember(link, 4); err == nil {
		t.Fatal("followed link")
	}
}
