package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/behavior"
)

func behaviorCustomStudyFixture(t *testing.T) (behaviorPaths, *studyResult) {
	t.Helper()
	paths := behaviorPaths{Data: filepath.Join(t.TempDir(), "selected-data"), Raw: filepath.Join(t.TempDir(), "selected-raw")}
	bars := behaviorResearchFixture(t, time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC))
	if err := saveBehaviorCacheAt(paths, "FIXTURE", bars); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(paths.cacheDir(), "FIXTURE.json")
	before, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	res, err := runBehaviorStudyAt(paths, []Stock{{Ticker: "FIXTURE"}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(source)
	if err != nil || string(before) != string(after) {
		t.Fatal("source cache changed")
	}
	if _, err := os.Stat(paths.rulesPath()); !os.IsNotExist(err) {
		t.Fatal("active rules created")
	}
	return paths, res
}

func TestBehaviorResearchCustomRootsAndCancellation(t *testing.T) {
	paths, res := behaviorCustomStudyFixture(t)
	if res.Draft == nil || res.Status != "RESEARCH_ONLY" {
		t.Fatal("draft missing")
	}
	if _, err := behavior.InspectStudyDraft(paths.Data, res.Draft.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := behavior.InspectStudyDraft(t.TempDir(), res.Draft.ID); err == nil {
		t.Fatal("selected root ignored")
	}
	before, err := os.ReadDir(filepath.Join(paths.Data, "behavior", "research-drafts"))
	if err != nil {
		t.Fatal(err)
	}
	if result, err := runBehaviorStudyAt(paths, []Stock{{Ticker: "FIXTURE"}}, nil, func() bool { return true }); err != ErrStudyCancelled || result != nil {
		t.Fatal("cancelled study published", err)
	}
	after, _ := os.ReadDir(filepath.Join(paths.Data, "behavior", "research-drafts"))
	if len(before) != len(after) {
		t.Fatal("cancelled artifact created")
	}
	if _, err := runBehaviorStudyAt(paths, []Stock{{Ticker: "FIXTURE"}, {Ticker: "FIXTURE"}}, nil, nil); err == nil {
		t.Fatal("duplicate selected ticker")
	}
}

func TestBehaviorResearchInvalidCacheCannotDisappearIntoRawFallback(t *testing.T) {
	paths := behaviorPaths{Data: t.TempDir(), Raw: t.TempDir()}
	if err := os.MkdirAll(paths.cacheDir(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(paths.cacheDir(), "FIXTURE.json"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if result, err := runBehaviorStudyAt(paths, []Stock{{Ticker: "FIXTURE"}}, nil, nil); err == nil || result != nil {
		t.Fatal("invalid cache hidden")
	}
	if _, err := os.Stat(filepath.Join(paths.Data, "behavior", "research-drafts")); !os.IsNotExist(err) {
		t.Fatal("failed study published")
	}
}

func TestBehaviorResearchSavedSummaryRequiresMatchingArchive(t *testing.T) {
	paths, res := behaviorCustomStudyFixture(t)
	save := func(value any) {
		t.Helper()
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(paths.lastPath(), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	d := &dashboard{behPaths: &paths}
	request := func(code int) behaviorState {
		t.Helper()
		w := httptest.NewRecorder()
		d.apiBehaviorStateHandler(w, httptest.NewRequest("GET", "/api/behavior/state", nil))
		if w.Code != code {
			t.Fatalf("HTTP %d: %s", w.Code, w.Body.String())
		}
		var st behaviorState
		if json.Unmarshal(w.Body.Bytes(), &st) != nil {
			t.Fatal("invalid response")
		}
		return st
	}
	save(res)
	if st := request(200); st.Result == nil || st.Result.Draft.ID != res.Draft.ID {
		t.Fatal("selected result lost")
	}
	changed := *res
	changed.Rules++
	save(changed)
	if st := request(503); st.Result != nil || st.Error == "" {
		t.Fatal("unbound summary accepted")
	}
	save(res)
	if err := os.Remove(filepath.Join(paths.Data, "behavior", "research-drafts", res.Draft.ID+".json")); err != nil {
		t.Fatal(err)
	}
	if st := request(503); st.Result != nil {
		t.Fatal("missing archive promoted")
	}
	save(studyResult{Studied: 1, Rules: 3, BuiltAt: "legacy"})
	if st := request(200); st.Result == nil || st.Result.Status != "LEGACY_UNVERIFIED" || st.Result.Draft != nil {
		t.Fatal("legacy not disclosed")
	}
	if err := os.WriteFile(paths.lastPath(), []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	if st := request(503); st.Result != nil {
		t.Fatal("prior results leaked")
	}
	w := httptest.NewRecorder()
	d.apiBehaviorStateHandler(w, httptest.NewRequest(http.MethodPost, "/api/behavior/state", nil))
	if w.Code != 405 {
		t.Fatal("state accepted mutation")
	}
}
