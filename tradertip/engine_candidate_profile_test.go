package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/executionprofile"
	"tradertip/internal/model"
	"tradertip/internal/tune"
)

func mustCandidate(t *testing.T, e *Engine) *executionprofile.Snapshot {
	t.Helper()
	s, err := e.captureCandidateProfile()
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func candidatePart(t *testing.T, s *executionprofile.Snapshot, name string) executionprofile.Component {
	t.Helper()
	for _, c := range s.Info().Components {
		if c.Name == name {
			return c
		}
	}
	t.Fatal("component absent", name)
	return executionprofile.Component{}
}

func TestCandidateProfileMatchesFrozenExperienceAndPolicy(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	an, _ := model.NewAnalyzer("")
	an.Rebuild(experienceIsolationTrades(t, true))
	e.SetModel(an)
	p := profileProvider(t, true, false)
	e.SetParamProvider(p)
	s := mustCandidate(t, e)
	view, err := p.SnapshotExecution(engineFlagBases(e.cfg))
	if err != nil {
		t.Fatal(err)
	}
	if candidatePart(t, s, "experienceModel").ID != e.modelState().Snapshot.ID || candidatePart(t, s, "tuning").ID != view.Info().ID || candidatePart(t, s, "configuration").ID != mustConfiguration(t, e).Info().ID {
		t.Fatal("tuple does not bind exact component artifacts")
	}
	parsed, err := executionprofile.Parse(s.Artifact())
	if err != nil || parsed.Info().ID != s.Info().ID {
		t.Fatal("profile cannot be independently read", err)
	}
	if s.Info().FullProfileReady || s.Info().ExecutionAuthorized || s.Info().LiveAuthorized {
		t.Fatal("content capture became a release")
	}
}

func TestCandidateProfileResearchLearningCannotChangeCapturedTuple(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	an, _ := model.NewAnalyzer("")
	an.Rebuild(experienceIsolationTrades(t, true))
	e.SetModel(an)
	s := mustCandidate(t, e)
	configID := mustConfiguration(t, e).Info().ID
	an.Rebuild(experienceIsolationTrades(t, false))
	if mustCandidate(t, e).Info().ID != s.Info().ID {
		t.Fatal("research changed pinned component")
	}
	e.SetModel(an)
	if mustConfiguration(t, e).Info().ID != configID || mustCandidate(t, e).Info().ID == s.Info().ID {
		t.Fatal("new frozen weights are absent from tuple identity")
	}
	if _, err := executionprofile.Parse(s.Artifact()); err != nil {
		t.Fatal("replacement destroyed existing tuple", err)
	}
}

func TestCandidateProfilePolicyModeChangeCreatesAnotherTuple(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	p := profileProvider(t, true, false)
	e.SetParamProvider(p)
	s := mustCandidate(t, e)
	configID := mustConfiguration(t, e).Info().ID
	if err := p.SetMode(tune.ModeOff); err != nil {
		t.Fatal(err)
	}
	if mustConfiguration(t, e).Info().ID != configID || mustCandidate(t, e).Info().ID == s.Info().ID {
		t.Fatal("mutable policy mode absent from tuple")
	}
	if candidatePart(t, s, "tuning").State != "CAPTURED" {
		t.Fatal("old view was invalidated by mutation")
	}
}

func TestCandidateProfileDetachedDependenciesRemainRequired(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	an, _ := model.NewAnalyzer("")
	e.SetModel(an)
	p := profileProvider(t, false, false)
	e.SetParamProvider(p)
	e.SetModel(nil)
	e.SetParamProvider(nil)
	s := mustCandidate(t, e)
	for _, name := range []string{"experienceModel", "tuning"} {
		if candidatePart(t, s, name).State != "UNAVAILABLE" {
			t.Fatal("detaching dependency made it optional", name)
		}
	}
}

type busyCandidatePolicy struct{ fakeTuneProvider }

func (*busyCandidatePolicy) TrySnapshotExecution(tune.Bases) (*tune.ExecutionSnapshot, error) {
	return nil, tune.ErrExecutionSnapshotBusy
}
func (*busyCandidatePolicy) SnapshotExecution(tune.Bases) (*tune.ExecutionSnapshot, error) {
	panic("blocking capture was used")
}

func TestCandidateProfileBusyPolicyDoesNotWaitOrReuse(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.SetParamProvider(&busyCandidatePolicy{})
	s := mustCandidate(t, e)
	part := candidatePart(t, s, "tuning")
	if part.State != "UNAVAILABLE" || part.Issue != "snapshot_busy" || part.ID != "" {
		t.Fatal("busy component inherited an older identity", part)
	}
}

func TestCandidateProfileConfiguredEmptySourcesAreExplicit(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.SetAI2Store(&AI2{})
	e.SetForecastBuffer(&forecastBuffer{})
	s := mustCandidate(t, e)
	for _, name := range []string{"ai2"} {
		if candidatePart(t, s, name).State != "CAPTURED" {
			t.Fatal("empty configured source was silently omitted", name)
		}
	}
}

func TestCandidateProfileReturnsOwnedArtifactsAndMetadata(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	s := mustCandidate(t, e)
	raw := s.Artifact()
	raw[0] = '!'
	info := s.Info()
	info.Components[0].ID = "changed"
	info.MissingBindings[0] = "changed"
	if s.Artifact()[0] != '{' || s.Info().Components[0].ID == "changed" || s.Info().MissingBindings[0] == "changed" {
		t.Fatal("caller modified frozen tuple")
	}
	if mustCandidate(t, e).Info().ID != s.Info().ID {
		t.Fatal("unchanged tuple is not deterministic")
	}
}

func TestCandidateProfileMetadataAPIIsReadOnlyAndBoundedInTime(t *testing.T) {
	b := &fakeBroker{}
	e := recoveryEngine(t, "", b, nil)
	d := &dashboard{eng: e}
	w := httptest.NewRecorder()
	d.apiCandidateProfileHandler(w, httptest.NewRequest(http.MethodGet, "/api/execution/profile", nil))
	var response candidateProfileResponse
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || !response.Available || len(response.Components) != 9 || response.ValidUntil.Sub(response.ObservedAt) != candidateProfileTTL || time.Since(response.ObservedAt) > time.Second {
		t.Fatal("invalid metadata response", w.Body.String())
	}
	if w.Header().Get("Cache-Control") == "" || strings.Contains(w.Body.String(), `"artifact":`) {
		t.Fatal("artifact bytes leaked or response was cacheable")
	}
	w = httptest.NewRecorder()
	d.apiCandidateProfileHandler(w, httptest.NewRequest(http.MethodPost, "/api/execution/profile", nil))
	if w.Code != 405 || b.buys+b.sells+b.cancels != 0 {
		t.Fatal("metadata route mutated execution")
	}
}

func TestCandidateProfileBusyOrAbsentEngineReturnsUnavailable(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.mu.Lock()
	d := &dashboard{eng: e}
	w := httptest.NewRecorder()
	d.apiCandidateProfileHandler(w, httptest.NewRequest(http.MethodGet, "/api/execution/profile", nil))
	e.mu.Unlock()
	for _, item := range []*httptest.ResponseRecorder{w, func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		(&dashboard{}).apiCandidateProfileHandler(w, httptest.NewRequest(http.MethodGet, "/api/execution/profile", nil))
		return w
	}()} {
		var state candidateProfileResponse
		if item.Code != 503 || json.Unmarshal(item.Body.Bytes(), &state) != nil || state.Available || state.ID != "" || state.ExecutionAuthorized {
			t.Fatal("failed capture reused state", item.Body.String())
		}
	}
}

func TestCandidateProfileCaptureDoesNotAuthorizeOrBlockReduction(t *testing.T) {
	for _, held := range []int{10, -10} {
		b := &fakeBroker{}
		e := manualReduceFixture(t, held, b)
		an, _ := model.NewAnalyzer("")
		e.SetModel(an)
		before := e.modelState()
		s := mustCandidate(t, e)
		if !reflect.DeepEqual(e.modelState(), before) || s.Info().ExecutionAuthorized || s.Info().FullProfileReady {
			t.Fatal("capturing profile changed admission")
		}
		side := "long"
		if held < 0 {
			side = "short"
		}
		if err := e.ReducePosition(context.Background(), "A", 4, side); err != nil || b.buys+b.sells != 1 {
			t.Fatal("capture interfered with bounded reduction", err)
		}
	}
}
