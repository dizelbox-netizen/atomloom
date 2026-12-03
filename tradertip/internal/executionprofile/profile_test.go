package executionprofile

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"tradertip/internal/adaptation"
	"tradertip/internal/model"
)

func configurationFixture(t *testing.T, enabled ...string) []byte {
	t.Helper()
	flags := map[string]bool{"adaptive": false, "tuning": false, "ai": false, "ai2": false, "forecastBuffer": false, "experienceModel": false}
	for _, name := range enabled {
		flags[name] = true
	}
	raw, err := json.Marshal(map[string]any{"schema": "execution-configuration-v1", "configuredComponents": flags, "safetyLatches": map[string]bool{"experienceRequired": flags["experienceModel"], "tuningRequired": flags["tuning"]}, "behaviorPassports": nil, "activeProactiveConfig": nil})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func profileFixture(t *testing.T) *Snapshot {
	t.Helper()
	s, err := Build(Input{Artifacts: map[string][]byte{"configuration": configurationFixture(t)}})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestProfileRoundTripHasNoReleaseAuthority(t *testing.T) {
	s := profileFixture(t)
	parsed, err := Parse(s.Artifact())
	if err != nil || parsed.Info().ID != s.Info().ID {
		t.Fatal("candidate bytes are not reproducible", err)
	}
	info := s.Info()
	if len(info.Components) != 9 || len(info.MissingBindings) != 5 || info.FullProfileReady || info.ExecutionAuthorized || info.LiveAuthorized {
		t.Fatal("candidate received authority")
	}
	if info.Components[0].ID != hash(configurationFixture(t)) || info.Components[0].State != "CAPTURED" {
		t.Fatal("configuration identity lost")
	}
}

func TestProfileAdaptiveArtifactKeepsQuarantineAndReleaseBindings(t *testing.T) {
	a, err := adaptation.Capture(adaptation.Config{Streak: 1, Scale: .5, MinTrades: 1}, adaptation.State{NeedsRebuild: true, DatasetSHA256: strings.Repeat("a", 64), Tickers: map[string]adaptation.Statistic{}, TickerResets: map[string]time.Time{}})
	if err != nil {
		t.Fatal(err)
	}
	s, err := Build(Input{Artifacts: map[string][]byte{"configuration": configurationFixture(t, "adaptive"), "adaptive": a.Artifact()}})
	if err != nil {
		t.Fatal(err)
	}
	p, err := Parse(s.Artifact())
	if err != nil || p.Info().ID != s.Info().ID {
		t.Fatal("adaptive tuple cannot replay", err)
	}
	if c := s.Info().Components[3]; c.State != "CAPTURED" || c.ID != a.Info().ID {
		t.Fatal("exact adaptive identity not bound", c)
	}
	missing := strings.Join(s.Info().MissingBindings, ",")
	if !strings.Contains(missing, "adaptive_entries_blocked") || !strings.Contains(missing, "adaptive_release_binding") || s.Info().ExecutionAuthorized {
		t.Fatal("adaptive quarantine disappeared")
	}
}

func TestProfileRequiresExplicitComponentAndLatchContracts(t *testing.T) {
	for _, change := range []func(map[string]any){
		func(d map[string]any) { delete(d, "safetyLatches") },
		func(d map[string]any) { d["configuredComponents"].(map[string]any)["newAI"] = true },
		func(d map[string]any) { d["safetyLatches"].(map[string]any)["tuningRequired"] = true },
		func(d map[string]any) { d["schema"] = "configuration-v999" },
	} {
		var doc map[string]any
		json.Unmarshal(configurationFixture(t), &doc)
		change(doc)
		raw, _ := json.Marshal(doc)
		if s, err := Build(Input{Artifacts: map[string][]byte{"configuration": raw}}); err == nil || s != nil {
			t.Fatal("unknown dependency or dropped latch accepted")
		}
	}
}

func TestProfileUnavailableAndUnsupportedDependenciesAreNotDisabled(t *testing.T) {
	s, err := Build(Input{Artifacts: map[string][]byte{"configuration": configurationFixture(t, "experienceModel", "tuning", "ai2", "forecastBuffer")}, Issues: map[string]string{"tuning": "snapshot_busy"}})
	if err != nil {
		t.Fatal(err)
	}
	states := map[string]Component{}
	for _, c := range s.Info().Components {
		states[c.Name] = c
	}
	if states["experienceModel"].State != "UNAVAILABLE" || states["tuning"].State != "UNAVAILABLE" || states["tuning"].Issue != "snapshot_busy" || states["ai2"].State != "UNSUPPORTED" || states["forecastBuffer"].State != "UNSUPPORTED" {
		t.Fatal("incomplete tuple gained optional dependencies", states)
	}
	if _, err := Parse(s.Artifact()); err != nil {
		t.Fatal("negative results are not retained reproducibly", err)
	}
}

func TestProfileCapturedEmptyModelStillRequiresEvidenceAndRelease(t *testing.T) {
	an, _ := model.NewAnalyzer("")
	view, err := an.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	s, err := Build(Input{Artifacts: map[string][]byte{"configuration": configurationFixture(t, "experienceModel"), "experienceModel": view.Artifact()}})
	if err != nil {
		t.Fatal(err)
	}
	if s.Info().Components[1].ID != view.Info().ID || !strings.Contains(strings.Join(s.Info().MissingBindings, ","), "experience_model_unusable") || s.Info().ExecutionAuthorized {
		t.Fatal("empty model acquired a validation result")
	}
}

func TestProfileRejectsDisabledOrUnsupportedArtifactInjection(t *testing.T) {
	for _, name := range []string{"experienceModel", "tuning", "ai2", "unlisted"} {
		if s, err := Build(Input{Artifacts: map[string][]byte{"configuration": configurationFixture(t), name: []byte(`{}`)}}); err == nil || s != nil {
			t.Fatal("undeclared artifact injected", name)
		}
	}
	if _, err := Build(Input{Artifacts: map[string][]byte{"configuration": configurationFixture(t, "tuning")}, Issues: map[string]string{"tuning": "file: forbidden detail"}}); err == nil {
		t.Fatal("arbitrary internal error leaked into profile")
	}
}

func TestProfileCannotForgeComponentIdentityStateOrReadiness(t *testing.T) {
	s := profileFixture(t)
	for _, change := range []func(*document){
		func(d *document) { d.Components[0].ID = strings.Repeat("0", 64) },
		func(d *document) { d.Components[0].State = "DISABLED" },
		func(d *document) { d.Components = d.Components[:8] },
		func(d *document) { d.Components[1] = d.Components[0] },
		func(d *document) { d.MissingBindings = nil },
	} {
		var doc document
		json.Unmarshal(s.Artifact(), &doc)
		change(&doc)
		raw, _ := json.Marshal(doc)
		if got, err := Parse(raw); err == nil || got != nil {
			t.Fatal("forged profile accepted")
		}
	}
	bad := strings.TrimSuffix(string(s.Artifact()), "}") + `,"executionAuthorized":true}`
	if _, err := Parse([]byte(bad)); err == nil {
		t.Fatal("producer supplied release flag")
	}
	if _, err := Parse(append(s.Artifact(), '\n')); err == nil {
		t.Fatal("canonical identity silently changed")
	}
}

func TestProfileOwnsInputsOutputsAndTracksChangedConfiguration(t *testing.T) {
	raw := configurationFixture(t)
	s, err := Build(Input{Artifacts: map[string][]byte{"configuration": raw}})
	if err != nil {
		t.Fatal(err)
	}
	raw[0] = '!'
	out := s.Artifact()
	out[0] = '!'
	info := s.Info()
	info.Components[0].ID = "edited"
	info.MissingBindings[0] = "edited"
	if s.Artifact()[0] != '{' || s.Info().Components[0].ID == "edited" || s.Info().MissingBindings[0] == "edited" {
		t.Fatal("mutable profile escaped")
	}
	other, err := Build(Input{Artifacts: map[string][]byte{"configuration": configurationFixture(t, "ai2")}})
	if err != nil || other.Info().ID == s.Info().ID {
		t.Fatal("dependency activation omitted from identity", err)
	}
}
