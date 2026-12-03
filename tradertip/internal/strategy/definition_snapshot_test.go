package strategy

import (
	"bytes"
	"encoding/json"
	"errors"
	"sync"
	"testing"
)

func mustStrategyDefinition(t *testing.T, s *Set) *DefinitionSnapshot {
	t.Helper()
	d, err := s.SnapshotDefinition()
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestStrategyDefinitionOwnsParametersAndSelection(t *testing.T) {
	c := NewComposite()
	s := NewSet(SetConfig{Composite: c})
	d := mustStrategyDefinition(t, s)
	parsed, err := ParseDefinition(d.Artifact())
	if err != nil || parsed.Info().ID != d.Info().ID {
		t.Fatal("round trip", err)
	}
	raw := d.Artifact()
	raw[0] = '!'
	i := d.Info()
	i.Names[0] = "edited"
	c.BuyThr += .1 // Existing caller-owned, serialized configuration API.
	if d.Artifact()[0] != '{' || d.Info().Names[0] == "edited" || mustStrategyDefinition(t, s).Info().ID == d.Info().ID {
		t.Fatal("parameters were omitted or aliased")
	}
	selected := mustStrategyDefinition(t, NewSet(SetConfig{Enabled: map[string]bool{"композит": true}}))
	if selected.Info().ID == d.Info().ID || len(selected.Info().Names) != 1 {
		t.Fatal("selection missing")
	}
}

func TestStrategyDefinitionRuntimeWindowsAndConcurrentProviders(t *testing.T) {
	s := NewSet(SetConfig{})
	d := mustStrategyDefinition(t, s)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 300; i++ {
			s.SetBreakoutWindow(i%2 == 0)
		}
	}()
	for i := 0; i < 300; i++ {
		view, err := s.SnapshotDefinition()
		if errors.Is(err, ErrDefinitionBusy) {
			continue
		}
		if err != nil || view.Info().ID != d.Info().ID {
			t.Fatal("runtime state changed definition", err)
		}
	}
	wg.Wait()
	s.SetAISignal(func(string) Result { panic("capture called provider") })
	attached := mustStrategyDefinition(t, s)
	if !attached.Info().ExternalBindingsRequired || attached.Info().ID == d.Info().ID {
		t.Fatal("active provider omitted")
	}
	s = NewSet(SetConfig{Enabled: map[string]bool{"композит": true}, AISignal: func(string) Result { panic("capture called disabled provider") }})
	if mustStrategyDefinition(t, s).Info().ExternalBindingsRequired {
		t.Fatal("disabled provider declared active")
	}
	s.mu.Lock()
	view, err := s.SnapshotDefinition()
	s.mu.Unlock()
	if view != nil || !errors.Is(err, ErrDefinitionBusy) {
		t.Fatal("busy snapshot reused or waited", err)
	}
}

func TestStrategyDefinitionRejectsMalformedContracts(t *testing.T) {
	d := mustStrategyDefinition(t, NewSet(SetConfig{}))
	for _, change := range []func(*strategyDefinitionDocument){
		func(v *strategyDefinitionDocument) { v.ExternalSources = nil },
		func(v *strategyDefinitionDocument) { v.Enabled = map[string]bool{"unknown": true} },
		func(v *strategyDefinitionDocument) { cs := v.Candles.Components; cs[0], cs[1] = cs[1], cs[0] },
	} {
		var v strategyDefinitionDocument
		json.Unmarshal(d.Artifact(), &v)
		change(&v)
		raw, _ := json.Marshal(v)
		if got, err := ParseDefinition(raw); err == nil || got != nil {
			t.Fatal("malformed definition accepted")
		}
	}
	for _, raw := range [][]byte{
		bytes.Replace(d.Artifact(), []byte(`"ИИ-модуль":false`), []byte(`"ИИ-модуль":null`), 1),
		bytes.Replace(d.Artifact(), []byte(`"enabled":null`), []byte(`"enabled":{"композит":null}`), 1),
		bytes.Replace(d.Artifact(), []byte(`"scope":`), []byte(`"extra":true,"scope":`), 1),
		bytes.Replace(d.Artifact(), []byte(`"Fast":9,`), nil, 1),
		bytes.Replace(d.Artifact(), []byte(`"MinAgree":0`), []byte(`"MinAgree":null`), 1),
	} {
		if bytes.Equal(raw, d.Artifact()) {
			t.Fatal("malformed fixture did not change")
		}
		if got, err := ParseDefinition(raw); err == nil || got != nil {
			t.Fatal("malformed definition accepted", string(raw))
		}
	}
	if _, err := ParseDefinition(append(d.Artifact(), '\n')); err == nil {
		t.Fatal("noncanonical bytes accepted")
	}
	s := NewSet(SetConfig{})
	s.list = append(s.list, unsupportedResearchStrategy{})
	if _, err := s.SnapshotDefinition(); err == nil {
		t.Fatal("unknown adapter omitted")
	}
	if !bytes.Equal(d.Artifact(), mustStrategyDefinition(t, NewSet(SetConfig{})).Artifact()) {
		t.Fatal("producer changed")
	}
}
