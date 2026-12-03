package tune

import (
	"encoding/json"
	"testing"
	"time"

	"tradertip/internal/trades"
)

func TestTransferInspectionPreservesPolicyHoldsAndOriginalCounters(t *testing.T) {
	stamp := time.Now().UTC()
	hold := &EntryHoldState{Version: 1, At: stamp.Format(time.RFC3339Nano), Reason: "synthetic review", PolicyVersion: 7}
	hold.ID = entryHoldID(*hold)
	table := &LiveTable{SchemaVersion: PolicyStateSchema, Version: 7, Cells: map[string]*CellState{}, Axes: map[string]*CellState{}, EntryHold: hold, Candidate: &ShadowState{Status: "shadow", LiveN: 4, AdaptN: 2, Days: []string{"2026-01-12"}}}
	raw, _ := json.Marshal(table)
	marker, _ := json.Marshal(hold)
	ledger, _ := json.Marshal(ledgerFile{Version: trades.LearningPolicyVersion, Days: []ledgerRecJSON{}})
	view, err := InspectTransferState(raw, ledger, nil, marker, stamp)
	if err != nil || !view.NativeFieldsChecked || !view.HoldPresent || view.PolicyVersion != 7 || view.ExecutionAuthorized {
		t.Fatal(view, err)
	}
	after, _ := json.Marshal(table)
	if string(raw) != string(after) || table.Candidate.LiveN != 4 || len(table.Candidate.Days) != 1 {
		t.Fatal("inspection reset canary state")
	}
	if _, err := InspectTransferState(append([]byte(`{"version":99,`), raw[1:]...), ledger, nil, marker, stamp); err == nil {
		t.Fatal("duplicate policy accepted")
	}
	if _, err := InspectTransferState(raw, ledger, nil, []byte(`null`), stamp); err == nil {
		t.Fatal("invalid hold accepted")
	}
	invalid := []byte(`{"pinned":{"minScore":0,"rvolMin":0,"minTurnover":0},"flags":{"minScore":1,"rvolMin":1,"minTurnover":1}}`)
	if _, err := InspectTransferState(raw, ledger, invalid, marker, stamp); err == nil {
		t.Fatal("risk-relaxing or malformed bases accepted")
	}
}
