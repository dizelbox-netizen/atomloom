package researchstore

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"sync"
	"testing"
	"time"
)

func sourceFixture(t *testing.T) ([]byte, []byte, string) {
	t.Helper()
	files := map[string]string{"main.go": "package main\nfunc main(){}\n", "go.mod": "module engineering\ngo 1.21\n", "go.sum": ""}
	hashes := map[string]string{}
	var names []string
	for name, raw := range files {
		hashes[name] = Hash([]byte(raw))
		names = append(names, name)
	}
	sort.Strings(names)
	manifest, e := json.Marshal(hashes)
	if e != nil {
		t.Fatal(e)
	}
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	for _, name := range names {
		raw := []byte(files[name])
		if e = tw.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: int64(len(raw))}); e != nil {
			t.Fatal(e)
		}
		if _, e = tw.Write(raw); e != nil {
			t.Fatal(e)
		}
	}
	if e = tw.Close(); e != nil {
		t.Fatal(e)
	}
	if e = gz.Close(); e != nil {
		t.Fatal(e)
	}
	return manifest, b.Bytes(), Hash(manifest)
}
func testRoot(t *testing.T) string {
	t.Helper()
	p, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	return p
}
func fixture(t *testing.T) *Store {
	t.Helper()
	m, a, id := sourceFixture(t)
	s, e := Open(testRoot(t), m, a, id)
	if e != nil {
		t.Fatal(e)
	}
	return s
}
func TestResearchStoreRoundtripDistinctAttemptsDeduplicateObjects(t *testing.T) {
	s := fixture(t)
	m, a, id := sourceFixture(t)
	again, e := Open(s.root, m, a, id)
	if e != nil {
		t.Fatal(e)
	}
	var ids []string
	count := 0
	for i := 0; i < 2; i++ {
		attempt, e := again.Begin("BASKET")
		if e != nil {
			t.Fatal(e)
		}
		state, e := s.Inspect(attempt.ID())
		if e != nil || state.State != "STARTED" || state.ResumeAllowed || state.LiveAuthorized {
			t.Fatalf("not durable before work: %+v %v", state, e)
		}
		if e = attempt.Capture(map[string][]byte{"data": []byte(`[1,2,3]`), "parameters": []byte(`{"risk":0.01}`)}); e != nil {
			t.Fatal(e)
		}
		if _, e = attempt.Finish("TESTED", []byte(`{"net":-1}`), ""); e != nil {
			t.Fatal(e)
		}
		state, e = s.Inspect(attempt.ID())
		if e != nil || state.State != "TESTED" || state.Inputs == nil || state.Terminal == nil {
			t.Fatalf("lost attempt: %+v %v", state, e)
		}
		raw, e := s.Object(state.Inputs.Objects["data"])
		if e != nil {
			t.Fatal(e)
		}
		raw[0] = 'X'
		raw, e = s.Object(state.Inputs.Objects["data"])
		if e != nil || raw[0] != '[' {
			t.Fatal("object alias")
		}
		files, e := os.ReadDir(filepath.Join(s.root, "objects"))
		if e != nil {
			t.Fatal(e)
		}
		if i == 0 {
			count = len(files)
		} else if count != len(files) {
			t.Fatal("identical snapshots not deduplicated")
		}
		ids = append(ids, attempt.ID())
	}
	if ids[0] == ids[1] {
		t.Fatal("attempt history deduplicated")
	}
	list, e := s.List(10)
	if e != nil || len(list) != 2 {
		t.Fatal(list, e)
	}
}
func TestResearchStoreRejectsRepeatedTransitions(t *testing.T) {
	s := fixture(t)
	a, e := s.Begin("BASKET")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = a.Finish("TESTED", []byte(`{}`), ""); e == nil {
		t.Fatal("TESTED without inputs")
	}
	if e = a.Capture(map[string][]byte{"data": []byte(`[]`)}); e != nil {
		t.Fatal(e)
	}
	if e = a.Capture(map[string][]byte{"data": []byte(`[2]`)}); e == nil {
		t.Fatal("input overwritten")
	}
	if _, e = a.Finish("FAILED", nil, "controlled failure"); e != nil {
		t.Fatal(e)
	}
	if _, e = a.Finish("TESTED", []byte(`{}`), ""); e == nil {
		t.Fatal("terminal replaced")
	}
	state, e := s.Inspect(a.ID())
	if e != nil || state.State != "FAILED" {
		t.Fatal(state, e)
	}
}
func TestResearchStoreConcurrentWriters(t *testing.T) {
	s := fixture(t)
	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			a, e := s.Begin("BASKET")
			if e == nil {
				e = a.Capture(map[string][]byte{"data": []byte(`[1,2,3]`)})
			}
			if e == nil {
				_, e = a.Finish("REJECTED", []byte(`{"reason":"engineering"}`), "declared rejection")
			}
			errs <- e
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		if e != nil {
			t.Fatal(e)
		}
	}
	ids, e := s.List(16)
	if e != nil || len(ids) != 16 {
		t.Fatal(ids, e)
	}
	for _, id := range ids {
		if _, e = s.Inspect(id); e != nil {
			t.Fatal(e)
		}
	}
}
func TestResearchStoreChangedAndTruncatedEvidenceFails(t *testing.T) {
	for _, part := range []string{"data", "inputs", "started", "finished", "source"} {
		t.Run(part, func(t *testing.T) {
			s := fixture(t)
			a, _ := s.Begin("BASKET")
			if e := a.Capture(map[string][]byte{"data": []byte(`[1]`)}); e != nil {
				t.Fatal(e)
			}
			if _, e := a.Finish("TESTED", []byte(`{}`), ""); e != nil {
				t.Fatal(e)
			}
			state, e := s.Inspect(a.ID())
			if e != nil {
				t.Fatal(e)
			}
			path := filepath.Join(s.root, "attempts", a.ID(), part+".json")
			if part == "data" {
				path = filepath.Join(s.root, "objects", state.Inputs.Objects["data"])
			}
			if part == "source" {
				path = filepath.Join(s.root, "objects", state.Start.SourceManifest)
			}
			if e = os.WriteFile(path, []byte(`{`), 0600); e != nil {
				t.Fatal(e)
			}
			if _, e = s.Inspect(a.ID()); e == nil {
				t.Fatal("corruption accepted")
			}
		})
	}
}
func TestResearchStoreRestrictedAndLinkedPathsRejected(t *testing.T) {
	m, a, id := sourceFixture(t)
	root := testRoot(t)
	// These names are rejected before filesystem access; no such files are opened.
	for _, name := range []string{filepath.Join(root, ".hidden", "store"), filepath.Join(root, "Library", "store"), root + "/../escape"} {
		if _, e := Open(name, m, a, id); e == nil {
			t.Fatal("restricted path accepted")
		}
	}
	link := filepath.Join(root, "linked")
	if e := os.Symlink(root, link); e != nil {
		t.Fatal(e)
	}
	if _, e := Open(filepath.Join(link, "store"), m, a, id); e == nil {
		t.Fatal("linked root accepted")
	}
	s, e := Open(filepath.Join(root, "actual"), m, a, id)
	if e != nil {
		t.Fatal(e)
	}
	obj := filepath.Join(s.root, "objects", Hash([]byte("foreign")))
	if e = os.Symlink(filepath.Join(root, "missing"), obj); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Object(filepath.Base(obj)); e == nil {
		t.Fatal("linked object accepted")
	}
	if _, e = s.Inspect("../outside"); e == nil {
		t.Fatal("unsafe ID accepted")
	}
}
func TestResearchStoreInvalidSourceNeverCreatesStore(t *testing.T) {
	m, a, id := sourceFixture(t)
	root := filepath.Join(testRoot(t), "not-created")
	if _, e := Open(root, m, append(a, 1), id); e == nil {
		t.Fatal("changed source accepted")
	}
	if _, e := os.Stat(root); !os.IsNotExist(e) {
		t.Fatal("invalid source created state")
	}
}
func TestResearchStoreKilledProcessRemainsIncomplete(t *testing.T) {
	root := testRoot(t)
	bin, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-test.run=^TestResearchStoreProcessHelper$")
	cmd.Env = []string{"RESEARCH_STORE_CHILD=1", "RESEARCH_STORE_ROOT=" + root}
	stdout, e := cmd.StdoutPipe()
	if e != nil {
		t.Fatal(e)
	}
	if e = cmd.Start(); e != nil {
		t.Fatal(e)
	}
	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	}()
	scanner := bufio.NewScanner(stdout)
	if !scanner.Scan() {
		_ = cmd.Wait()
		t.Fatal("child did not commit STARTED/input")
	}
	id := scanner.Text()
	if !validID(id) {
		t.Fatal("invalid child ID")
	}
	if e = cmd.Process.Kill(); e != nil {
		t.Fatal(e)
	}
	if e = cmd.Wait(); e == nil {
		t.Fatal("child unexpectedly succeeded")
	}
	m, a, sourceID := sourceFixture(t)
	s, e := Open(root, m, a, sourceID)
	if e != nil {
		t.Fatal(e)
	}
	state, e := s.Inspect(id)
	if e != nil || state.State != "INTERRUPTED_OR_RUNNING" || state.Terminal != nil || state.ResumeAllowed || state.LiveAuthorized {
		t.Fatalf("killed attempt promoted: %+v %v", state, e)
	}
	list, e := s.List(10)
	if e != nil || len(list) != 1 {
		t.Fatal("inspection replayed a new attempt")
	}
}
func TestResearchStoreProcessHelper(t *testing.T) {
	if os.Getenv("RESEARCH_STORE_CHILD") != "1" {
		t.Skip("isolated helper process only")
	}
	m, a, id := sourceFixture(t)
	s, e := Open(os.Getenv("RESEARCH_STORE_ROOT"), m, a, id)
	if e != nil {
		t.Fatal(e)
	}
	run, e := s.Begin("BASKET")
	if e != nil {
		t.Fatal(e)
	}
	if e = run.Capture(map[string][]byte{"data": []byte(`[1,2,3]`)}); e != nil {
		t.Fatal(e)
	}
	fmt.Println(run.ID())
	select {}
}

func TestResearchStoreReadOnlyOpenDoesNotCreateOrRepair(t *testing.T) {
	m, a, id := sourceFixture(t)
	root := filepath.Join(testRoot(t), "missing")
	if _, e := OpenExisting(root, m, a, id); e == nil {
		t.Fatal("missing store opened")
	}
	if _, e := os.Stat(root); !os.IsNotExist(e) {
		t.Fatal("inspection created store")
	}
	s, e := Open(root, m, a, id)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = OpenExisting(root, m, a, id); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(s.root, "objects", id), []byte("changed"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = OpenExisting(root, m, a, id); e == nil {
		t.Fatal("inspection repaired corrupted source")
	}
	if _, e = s.Begin("BASKET"); e == nil {
		t.Fatal("corrupted source permitted another attempt")
	}
}

func TestResearchStoreTamperBeforeFinishBlocksCompletion(t *testing.T) {
	s := fixture(t)
	a, e := s.Begin("BASKET")
	if e != nil {
		t.Fatal(e)
	}
	if e = a.Capture(map[string][]byte{"data": []byte(`[1]`)}); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(s.root, "objects", Hash([]byte(`[1]`))), []byte(`[2]`), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = a.Finish("TESTED", []byte(`{}`), ""); e == nil {
		t.Fatal("changed input received a successful terminal")
	}
	if _, e = os.Stat(filepath.Join(s.root, "attempts", a.ID(), "finished.json")); !os.IsNotExist(e) {
		t.Fatal("completion committed despite changed input")
	}
}
