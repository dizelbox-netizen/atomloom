package aistrat

import (
	"os"
	"testing"
)

func TestRecorderRecoveryPendingSurvivesNewInstance(t *testing.T) {
	first, cfg, row, path := recorderFlushFailureFixture(t)
	first.endRecording()                    // Failure persists; a new process must still see the row.
	if err := os.Remove(path); err != nil { // synthetic empty obstruction only
		t.Fatal(err)
	}
	second := NewDataRecorder(cfg, nil)
	if err := second.startRecording(); err != nil {
		t.Fatal(err)
	}
	defer second.endRecording()
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != encodeLine(row) {
		t.Fatalf("fresh instance lost or duplicated pending data: %q error%v", raw, err)
	}
	second.recordBar(row)
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(raw) {
		t.Fatal("source poll duplicated the restored row", err)
	}
}
