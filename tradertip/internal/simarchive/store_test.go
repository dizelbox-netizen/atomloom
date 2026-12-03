package simarchive

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func archiveFiles(label string, months ...string) map[string]json.RawMessage {
	files := map[string]json.RawMessage{}
	for _, month := range months {
		files["trades/"+month+".json"] = json.RawMessage(fmt.Sprintf(`[{"marker":%q}]`, label))
	}
	for _, name := range []string{"summary.json", "bootstrap.json"} {
		files[name] = json.RawMessage(fmt.Sprintf(`{"trades":%d,"marker":%q}`, len(months), label))
	}
	return files
}

func assertSnapshot(t *testing.T, root, label string, n int) *Snapshot {
	t.Helper()
	snapshot, err := Read(root)
	if err != nil || snapshot == nil {
		t.Fatalf("selected snapshot unavailable: %+v %v", snapshot, err)
	}
	if len(snapshot.Files) != n+2 {
		t.Fatalf("stale/incomplete file set: %+v", snapshot.Files)
	}
	for name, raw := range snapshot.Files {
		if !bytes.Contains(raw, []byte(`"marker":"`+label+`"`)) {
			t.Errorf("mixed generation %s: %s", name, raw)
		}
	}
	return snapshot
}

func TestSimArchiveAtomicSelectionAndObservedFailures(t *testing.T) {
	for _, phase := range []string{"after_object", "before_select", "after_select"} {
		t.Run(phase, func(t *testing.T) {
			root := t.TempDir()
			if _, err := Publish(root, archiveFiles("old", "2026-01", "2026-02")); err != nil {
				t.Fatal(err)
			}
			next := archiveFiles("new", "2026-02")
			ref, err := publish(root, next, func(at string) error {
				if at == phase {
					return errors.New("injected storage boundary failure")
				}
				return nil
			})
			if err == nil {
				t.Fatal("fault was not exercised")
			}
			want, n := "old", 2
			if phase == "after_select" {
				want, n = "new", 1
			}
			assertSnapshot(t, root, want, n)
			// Repeating the same complete bytes selects exactly the same ID.
			retry, err := Publish(root, next)
			if err != nil || retry != ref {
				t.Fatalf("idempotent retry changed identity: %+v %+v %v", ref, retry, err)
			}
			assertSnapshot(t, root, "new", 1)
		})
	}
}

func TestSimArchiveZeroAndShortenedHistoryKeepPriorObjects(t *testing.T) {
	root := t.TempDir()
	old, err := Publish(root, archiveFiles("old", "2026-01", "2026-02"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Publish(root, archiveFiles("new", "2026-02")); err != nil {
		t.Fatal(err)
	}
	assertSnapshot(t, root, "new", 1)
	if _, err := Publish(root, archiveFiles("empty")); err != nil {
		t.Fatal(err)
	}
	assertSnapshot(t, root, "empty", 0)
	if _, err := os.Stat(filepath.Join(root, "tune", Directory, "objects", old.SHA256+".json")); err != nil {
		t.Fatal("previous evidence was erased", err)
	}
}

func TestSimArchiveCorruptSelectionNeverDowngradesToLegacy(t *testing.T) {
	for _, scenario := range []string{"missing_pointer", "missing_object", "object_corrupt", "pointer_corrupt", "duplicate_pointer", "pointer_alias", "traversal", "oversized_pointer", "oversized_object", "linked_object", "linked_pointer", "linked_objects_dir", "missing_marker", "missing_namespace", "bad_marker"} {
		t.Run(scenario, func(t *testing.T) {
			root := t.TempDir()
			ref, err := Publish(root, archiveFiles("old", "2026-01"))
			if err != nil {
				t.Fatal(err)
			}
			base := filepath.Join(root, "tune", Directory)
			selected := filepath.Join(base, "selected.json")
			object := filepath.Join(base, "objects", ref.SHA256+".json")
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			// This old positive report must never be used as recovery authority.
			must(os.WriteFile(filepath.Join(root, "tune", "sim-history.json"), []byte(`{"trades":999,"pnl":99999}`), 0600))
			switch scenario {
			case "missing_pointer":
				must(os.Remove(selected))
			case "missing_object":
				must(os.Remove(object))
			case "object_corrupt":
				must(os.WriteFile(object, []byte(`{}`), 0600))
			case "pointer_corrupt":
				must(os.WriteFile(selected, []byte(`{`), 0600))
			case "duplicate_pointer":
				must(os.WriteFile(selected, []byte(`{"schema":"x","schema":"y","sha256":"x","bytes":1}`), 0600))
			case "pointer_alias":
				must(os.WriteFile(selected, []byte(fmt.Sprintf(`{"schema":%q,"Schema":%q,"sha256":%q,"bytes":%d}`, SelectionSchema, SelectionSchema, ref.SHA256, ref.Bytes)), 0600))
			case "traversal":
				must(os.WriteFile(selected, []byte(`{"schema":"simulation-report-selection-v1","sha256":"../../other","bytes":1}`), 0600))
			case "oversized_pointer":
				must(os.WriteFile(selected, bytes.Repeat([]byte(" "), 4097), 0600))
			case "oversized_object":
				must(os.Truncate(object, MaxBytes+1))
			case "linked_object":
				must(os.Rename(object, object+".saved"))
				must(os.Symlink(object+".saved", object))
			case "linked_pointer":
				must(os.Rename(selected, selected+".saved"))
				must(os.Symlink(selected+".saved", selected))
			case "linked_objects_dir":
				must(os.Rename(filepath.Join(base, "objects"), filepath.Join(base, "saved-objects")))
				must(os.Symlink(filepath.Join(base, "saved-objects"), filepath.Join(base, "objects")))
			case "missing_marker":
				must(os.Remove(filepath.Join(root, "tune", MarkerName)))
			case "missing_namespace":
				must(os.Rename(base, base+".saved"))
			case "bad_marker":
				must(os.WriteFile(filepath.Join(root, "tune", MarkerName), []byte(`{}`), 0600))
			}
			if snapshot, err := Read(root); err == nil || snapshot != nil {
				t.Fatalf("corrupt report became a valid/legacy result: %+v %v", snapshot, err)
			}
		})
	}
}

func TestSimArchiveInvalidInputLeavesSelectionUnchanged(t *testing.T) {
	for _, scenario := range []string{"missing_bootstrap", "bad_month", "path_escape", "duplicate_json", "folded_json", "unicode_folded_json", "null_summary", "nonfinite", "wrong_count", "wrong_table_count", "unknown_file"} {
		t.Run(scenario, func(t *testing.T) {
			root := t.TempDir()
			old, err := Publish(root, archiveFiles("old"))
			if err != nil {
				t.Fatal(err)
			}
			files := archiveFiles("new")
			switch scenario {
			case "missing_bootstrap":
				delete(files, "bootstrap.json")
			case "bad_month":
				files["trades/2026-13.json"] = json.RawMessage(`[]`)
			case "path_escape":
				files["../other.json"] = json.RawMessage(`{}`)
			case "duplicate_json":
				files["summary.json"] = json.RawMessage(`{"trades":0,"trades":1}`)
			case "folded_json":
				files["summary.json"] = json.RawMessage(`{"trades":0,"pnl":0,"PnL":999}`)
			case "unicode_folded_json":
				files["bootstrap.json"] = json.RawMessage(`{"trades":0,"source":{"k":1,"K":2}}`)
			case "null_summary":
				files["summary.json"] = json.RawMessage(`null`)
			case "nonfinite":
				files["summary.json"] = json.RawMessage(`{"trades":0,"pnl":NaN}`)
			case "wrong_count":
				files["trades/2026-01.json"] = json.RawMessage(`[{}]`)
			case "wrong_table_count":
				files["bootstrap.json"] = json.RawMessage(`{"trades":1}`)
			case "unknown_file":
				files["unverified.json"] = json.RawMessage(`{}`)
			}
			if _, err := Publish(root, files); err == nil {
				t.Fatal("invalid publication accepted")
			}
			if got := assertSnapshot(t, root, "old", 0); got.Reference != old {
				t.Fatal("invalid publication replaced selection")
			}
		})
	}
}

func TestSimArchiveConcurrentPublishersReadersAndIdempotency(t *testing.T) {
	root := t.TempDir()
	if _, err := Publish(root, archiveFiles("a", "2026-01")); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for worker := 0; worker < 6; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < 8; i++ {
				label := "a"
				if worker%2 == 1 {
					label = "b"
				}
				if worker < 4 {
					if _, err := Publish(root, archiveFiles(label, "2026-01")); err != nil {
						t.Error(err)
						return
					}
				}
				snapshot, err := Read(root)
				if err != nil || snapshot == nil {
					t.Errorf("concurrent selection read: %v", err)
					return
				}
				var summary struct {
					Marker string `json:"marker"`
				}
				if err := json.Unmarshal(snapshot.Files["summary.json"], &summary); err != nil {
					t.Error(err)
					return
				}
				for name, raw := range snapshot.Files {
					if !bytes.Contains(raw, []byte(`"marker":"`+summary.Marker+`"`)) {
						t.Errorf("mixed %s: %s", name, raw)
						return
					}
				}
			}
		}(worker)
	}
	wg.Wait()
}

func TestSimArchiveProcessHelper(t *testing.T) {
	if os.Getenv("AP1_CHILD") != "writer" {
		t.Skip("child-only process control")
	}
	_, err := publish(os.Getenv("AP1_ROOT"), archiveFiles("new", "2026-02"), func(phase string) error {
		if phase == os.Getenv("AP1_PHASE") {
			fmt.Println("AP1_PROCESS_BOUNDARY=" + phase)
			for {
				time.Sleep(time.Minute)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Fatal("child did not stop at the declared boundary")
}

func TestSimArchiveActualProcessDeathAndDiskReopen(t *testing.T) {
	for _, phase := range []string{"after_object", "after_select"} {
		t.Run(phase, func(t *testing.T) {
			root := t.TempDir()
			if _, err := Publish(root, archiveFiles("old", "2026-01")); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestSimArchiveProcessHelper$")
			cmd.Env = []string{"PATH=/usr/bin:/bin", "TMPDIR=" + os.TempDir(), "AP1_CHILD=writer", "AP1_ROOT=" + root, "AP1_PHASE=" + phase}
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			pipe, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if cmd.ProcessState == nil {
					cmd.Process.Kill()
					cmd.Wait()
				}
			}()
			ready := make(chan bool, 1)
			go func() {
				scan := bufio.NewScanner(pipe)
				for scan.Scan() {
					if strings.Contains(scan.Text(), "AP1_PROCESS_BOUNDARY="+phase) {
						ready <- true
						return
					}
				}
				ready <- false
			}()
			select {
			case ok := <-ready:
				if !ok {
					t.Fatalf("child boundary unavailable: %s", stderr.String())
				}
			case <-time.After(15 * time.Second):
				t.Fatal("child boundary timeout")
			}
			if err := cmd.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			if err := cmd.Wait(); err == nil {
				t.Fatal("child unexpectedly completed normally")
			}
			want := "old"
			if phase == "after_select" {
				want = "new"
			}
			assertSnapshot(t, root, want, 1)
			t.Logf("AP1_PROCESS_DEATH phase=%s oldOrNew=%s exit=%s", phase, want, cmd.ProcessState.String())
		})
	}
}
