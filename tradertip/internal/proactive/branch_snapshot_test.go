package proactive

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestBranchSnapshotPreservesHiddenRuntimeState(t *testing.T) {
	b := &Branch{ID: "b", Ticker: "SBER", Dir: 1, atr: 2.5, medianVol: 1234, SizeMul: .5}
	raw, err := json.Marshal(SnapshotBranch(b))
	if err != nil {
		t.Fatal(err)
	}
	var snap BranchSnapshot
	if err = json.Unmarshal(raw, &snap); err != nil {
		t.Fatal(err)
	}
	restored := snap.Restore()
	if !reflect.DeepEqual(b, restored) {
		t.Fatalf("lost branch state: %+v", restored)
	}
	restored.atr = 99
	restored.Level.Price = 99
	if b.atr != 2.5 || snap.ATR != 2.5 || b.Level.Price != 0 {
		t.Fatal("snapshot aliases source")
	}
	if SnapshotBranch(nil) != nil || ((*BranchSnapshot)(nil)).Restore() != nil {
		t.Fatal("nil branch not preserved")
	}
}
