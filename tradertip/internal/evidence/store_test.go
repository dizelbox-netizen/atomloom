package evidence

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/broker"
)

func fixture() broker.AccountEvidence {
	at := time.Now().UTC()
	doc := broker.EvidenceDocument{Kind: "operations", RequestedAt: at, ReceivedAt: at, Request: json.RawMessage(`{"accountId":"fixture"}`), Response: json.RawMessage(`{"items":[]}`)}
	return broker.AccountEvidence{Version: 1, AccountID: "fixture", StartedAt: at, FinishedAt: at, Failure: "read_rpc_failed", Documents: []broker.EvidenceDocument{doc, doc}}
}

func TestStoreDeduplicatesBytesButPreservesEveryPartialObservation(t *testing.T) {
	dir := t.TempDir()
	x := fixture()
	first, err := Store(dir, x)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Store(dir, x)
	if err != nil || first == second {
		t.Fatal("observation overwritten", err)
	}
	objects, _ := filepath.Glob(filepath.Join(dir, "objects", "*.json"))
	if len(objects) != 1 {
		t.Fatal("identical responses not deduplicated")
	}
	raw, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	var m Manifest
	if json.Unmarshal(raw, &m) != nil {
		t.Fatal("invalid manifest")
	}
	if m.Capture.Complete || m.MayClearHolds || m.Capture.Failure != "read_rpc_failed" || len(m.Documents) != 2 {
		t.Fatal("partial evidence was certified", m)
	}
	for _, p := range []string{first, objects[0]} {
		s, _ := os.Stat(p)
		if s.Mode().Perm() != 0600 {
			t.Fatal("private account evidence permissions", s.Mode())
		}
	}
}

func TestStoreRejectsChangedContentAndSymlinkObject(t *testing.T) {
	for _, symlink := range []bool{false, true} {
		dir := t.TempDir()
		x := fixture()
		if _, err := Store(dir, x); err != nil {
			t.Fatal(err)
		}
		objects, _ := filepath.Glob(filepath.Join(dir, "objects", "*.json"))
		p := objects[0]
		if symlink {
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(dir, "missing"), p); err != nil {
				t.Fatal(err)
			}
		} else if err := os.WriteFile(p, []byte(`{"changed":true}`), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Store(dir, x); err == nil {
			t.Fatal("changed evidence object accepted")
		}
	}
}
