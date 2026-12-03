package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestManualControlCheckpointRetainsOwnerRestriction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	e.SetManual(true)
	e.saveState()
	restored := recoveryEngine(t, path, &fakeBroker{}, nil)
	restored.RestoreState()
	if !restored.Manual() {
		t.Fatal("checkpoint lost the owner's manual confirmation restriction")
	}
}

func TestManualControlHTTPAcknowledgementIsDurable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	w := httptest.NewRecorder()
	(&dashboard{eng: e}).handler().ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/mode", strings.NewReader(`{"manual":true}`)))
	if w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body.String())
	}
	restored := recoveryEngine(t, path, &fakeBroker{}, nil)
	restored.RestoreState()
	if !restored.Manual() {
		t.Fatal("HTTP 200 acknowledged a mode that did not survive an immediate restart")
	}
}

func TestManualControlAutomaticSubmissionRespectsCurrentRestriction(t *testing.T) {
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), &fakeBroker{}, nil)
	e.SetManual(true)
	err := e.placeAutomatic(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100})
	if err == nil || e.br.(*fakeBroker).buys != 0 || e.entryAttempts != 0 {
		t.Fatal("automatic request bypassed the current manual mode", err)
	}
}

func TestManualControlLateRestrictionRevokesNativeSubmission(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &revocationEngineBroker{snapshotBroker: validSnapshotBroker(), t: t, path: path}
	e := recoveryEngine(t, path, b, nil)
	a := freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, time.Now())
	b.beforePost = func() { e.SetManual(true) }
	err := e.placeAutomatic(context.Background(), a)
	if b.entered != 1 || err == nil || b.effects != 0 || e.entryCountSnapshot() != 0 || e.entryAttempts != 1 {
		t.Fatalf("manual switch after intent reached Post: entered=%d effects=%d attempts=%d err=%v", b.entered, b.effects, e.entryAttempts, err)
	}
	pending, readErr := readPendingSubmissions(path + ".submissions.jsonl")
	if readErr != nil || len(pending) != 0 || e.uncertainTickers["A"] {
		t.Fatal("locally refused intent became an uncertain exchange order", readErr)
	}
}
