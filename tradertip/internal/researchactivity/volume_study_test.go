package researchactivity

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/marketmeta"
)

func volumeActivityFixture(t *testing.T, root string, mutate func(map[string]any, map[string]any)) Input {
	t.Helper()
	definition := []byte(`{"history":{"columns":["name","title","type","precision"],"data":[["VOLUME","Объем сделок за день, штук ценных бумаг","number",0]]}}`)
	input := marketmeta.VolumeSourceInput{Ticker: "A", Day: "2019-11-05", Definition: definition,
		Daily: []byte(`{"history":{"columns":["SECID","BOARDID","TRADEDATE","VOLUME","TRADINGSESSION"],"data":[["A","TQBR","2019-11-05",600,3]]}}`),
		Pages: [][]byte{[]byte(`{"candles":{"columns":["begin","volume"],"data":[["2019-11-05 10:00:00",600]]}}`), []byte(`{"candles":{"columns":["begin","volume"],"data":[]}}`)}}
	reg := map[string]any{"schema": "bounded-candle-vs-daily-volume-consistency-v1", "id": "volume-fixture", "cases": []any{map[string]any{"ticker": "A", "day": "2019-11-05"}}, "dailyDefinitionSHA256": Hash(definition), "financialExperimentBudget": 0, "brokerRequestBudget": 0}
	result := map[string]any{"schema": VolumeDiagnosticSchema, "researchID": "volume-fixture", "registrationPath": "research/fixture/registration.json", "inputs": []marketmeta.VolumeSourceInput{input}, "decision": "NO_TRADE", "newFinancialRuns": 0, "brokerCalls": 0, "traderRestarts": 0, "previouslyViewedData": true, "trainingEligible": false, "executionAuthorized": false, "validatedOOS": false, "liveApproved": false}
	if mutate != nil {
		mutate(result, reg)
	}
	regRaw := activityJSON(t, reg)
	code := activityJSON(t, map[string]string{"internal/marketmeta/volume_source.go": strings.Repeat("a", 64), "research/fixture/registration.json": Hash(regRaw)})
	result["producerCodeID"], result["registrationSHA256"] = Hash(code), Hash(regRaw)
	sources := map[string][]byte{"result": activityJSON(t, result), "registration": regRaw, "code": code}
	in := Input{Schema: Schema, Kind: "DIAGNOSTIC", Title: "Сверка объёма · синтетическая проверка", Sources: map[string]Ref{}}
	manifest := map[string]string{}
	for role, raw := range sources {
		name := role + ".json"
		if role == "registration" {
			name = "registration.json"
		}
		activityWrite(t, root, "research/fixture/"+name, raw)
		in.Sources[role] = Ref{Path: "research/fixture/" + name, SHA256: Hash(raw)}
		manifest[name] = Hash(raw)
	}
	evidence := activityJSON(t, manifest)
	activityWrite(t, root, "research/fixture/evidence.json", evidence)
	in.Sources["evidence"] = Ref{Path: "research/fixture/evidence.json", SHA256: Hash(evidence)}
	return in
}

func TestActivityVolumeRecomputesImmutableNoTradeEvidenceAndDeduplicates(t *testing.T) {
	root := t.TempDir()
	in := volumeActivityFixture(t, root, nil)
	now := time.Now().UTC()
	entry, err := Publish(root, in, now)
	if err != nil {
		t.Fatal(err)
	}
	study := entry.Facts.VolumeStudy
	if entry.State != "RECORDED_DIAGNOSTIC" || entry.Facts.Scope != "OBSERVED_VOLUME_SOURCE_DIAGNOSTICS" || entry.Facts.Outcome != "NO_TRADE" || study == nil || study.Matched != 1 || study.Rows != 1 || study.Cases[0].CandleVolume != "600" || study.ConfigurationID != in.Sources["registration"].SHA256 || entry.Facts.CodeID != in.Sources["code"].SHA256 || len(entry.Facts.Runs) != 0 || study.TrainingEligible || study.ExecutionAuthorized || study.ValidatedOOS || study.LiveApproved {
		t.Fatal("sample entered financial authority", entry)
	}
	again, err := Publish(root, in, now.Add(time.Second))
	if err != nil || again.ID != entry.ID {
		t.Fatal("binding duplicated", err)
	}
	activityWrite(t, root, in.Sources["result"].Path, []byte("changed producer"))
	view, err := Load(root, 0, 20, "DIAGNOSTIC", now.Add(time.Second))
	if err != nil || len(view.Items) != 1 || view.Items[0].Facts.VolumeStudy.Matched != 1 || view.ExecutionAuthorized || view.ValidatedOOS || view.LiveApproved {
		t.Fatal("captured evidence not immutable", view, err)
	}
}

func TestActivityVolumeNegativeAndZeroObservationsRemainRecorded(t *testing.T) {
	for _, kind := range []string{"different", "zero"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			in := volumeActivityFixture(t, root, func(result, reg map[string]any) {
				inputs := result["inputs"].([]marketmeta.VolumeSourceInput)
				volume := "60"
				if kind == "zero" {
					volume = "0"
					inputs[0].Daily = []byte(strings.Replace(string(inputs[0].Daily), ",600,", ",0,", 1))
				}
				inputs[0].Pages[0] = []byte(strings.Replace(string(inputs[0].Pages[0]), ",600]", ","+volume+"]", 1))
				result["inputs"] = inputs
			})
			entry, err := Publish(root, in, time.Now().UTC())
			if err != nil {
				t.Fatal(err)
			}
			s := entry.Facts.VolumeStudy
			if entry.State != "RECORDED_DIAGNOSTIC" || s.Status != "VOLUME_REVIEW_REQUIRED" || s.Decision != "NO_TRADE" || len(entry.Facts.Runs) != 0 || s.TrainingEligible || s.ExecutionAuthorized || len(s.GateReasons) != 5 {
				t.Fatal("negative record dropped or authorized", s)
			}
			if kind == "different" && (s.Different != 1 || s.Cases[0].Ratio != "1/10") || kind == "zero" && s.Insufficient != 1 {
				t.Fatal("negative result repaired", s)
			}
		})
	}
}

func TestActivityVolumeRejectsPromotingUnregisteredAndEditableCounters(t *testing.T) {
	for _, kind := range []string{"training", "execution", "live", "oos", "missing flag", "runs", "broker", "restarts", "decision", "unseen", "foreign case", "definition", "unregistered", "counter"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			in := volumeActivityFixture(t, root, func(r, reg map[string]any) {
				switch kind {
				case "training":
					r["trainingEligible"] = true
				case "execution":
					r["executionAuthorized"] = true
				case "live":
					r["liveApproved"] = true
				case "oos":
					r["validatedOOS"] = true
				case "missing flag":
					delete(r, "trainingEligible")
				case "runs":
					r["newFinancialRuns"] = 1
				case "broker":
					r["brokerCalls"] = 1
				case "restarts":
					r["traderRestarts"] = 1
				case "decision":
					r["decision"] = "TRADE"
				case "unseen":
					r["previouslyViewedData"] = false
				case "foreign case":
					inputs := r["inputs"].([]marketmeta.VolumeSourceInput)
					inputs[0].Ticker = "B"
					r["inputs"] = inputs
				case "definition":
					reg["dailyDefinitionSHA256"] = strings.Repeat("0", 64)
				case "unregistered":
					reg["cases"] = []any{}
				case "counter":
					r["matched"] = 999
				}
			})
			if entry, err := Publish(root, in, time.Now().UTC()); err == nil || entry.Facts != nil {
				t.Fatal("unsafe evidence published", entry, err)
			}
			if _, err := os.Stat(filepath.Join(root, Directory)); !os.IsNotExist(err) {
				t.Fatal("failed projection persisted catalogue", err)
			}
		})
	}
}

func TestActivityVolumeCorruptObjectsCannotRetainSuccessfulFacts(t *testing.T) {
	root := t.TempDir()
	in := volumeActivityFixture(t, root, nil)
	entry, err := Publish(root, in, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	object := filepath.Join(root, Directory, "objects", entry.Sources["result"].SHA256)
	if err := os.WriteFile(object, []byte(`{"matched":999}`), 0600); err != nil {
		t.Fatal(err)
	}
	view, err := Load(root, 0, 20, "", time.Now().UTC())
	if err != nil || len(view.Items) != 1 || view.Items[0].Facts != nil || view.Issues != 1 || view.CompletePageCoverage {
		t.Fatal("corrupt proof retained facts", view, err)
	}
}

func TestActivityVolumeBindsRegistrationAndCodeIdentity(t *testing.T) {
	root := t.TempDir()
	in := volumeActivityFixture(t, root, nil)
	var code map[string]string
	raw, err := os.ReadFile(filepath.Join(root, in.Sources["code"].Path))
	if err != nil || json.Unmarshal(raw, &code) != nil {
		t.Fatal(err)
	}
	code["research/fixture/registration.json"] = strings.Repeat("0", 64)
	newCode := activityJSON(t, code)
	var result map[string]any
	raw, err = os.ReadFile(filepath.Join(root, in.Sources["result"].Path))
	if err != nil || json.Unmarshal(raw, &result) != nil {
		t.Fatal(err)
	}
	result["producerCodeID"] = Hash(newCode)
	newResult := activityJSON(t, result)
	for role, raw := range map[string][]byte{"code": newCode, "result": newResult} {
		activityWrite(t, root, in.Sources[role].Path, raw)
		ref := in.Sources[role]
		ref.SHA256 = Hash(raw)
		in.Sources[role] = ref
	}
	manifest := map[string]string{}
	for role, ref := range in.Sources {
		if role != "evidence" {
			manifest[filepath.Base(ref.Path)] = ref.SHA256
		}
	}
	evidence := activityJSON(t, manifest)
	activityWrite(t, root, in.Sources["evidence"].Path, evidence)
	ref := in.Sources["evidence"]
	ref.SHA256 = Hash(evidence)
	in.Sources["evidence"] = ref
	if _, err := Publish(root, in, time.Now().UTC()); err == nil {
		t.Fatal("unbound registration identity accepted")
	}
}
