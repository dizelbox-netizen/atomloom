package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/broker"
)

type evidenceOnlyFixture struct {
	calls int
	fail  bool
	stop  context.CancelFunc
}

func (f *evidenceOnlyFixture) ReadAccountEvidence(_ context.Context, from, to time.Time) (broker.AccountEvidence, error) {
	f.calls++
	if f.stop != nil {
		f.stop()
	}
	at := time.Now().UTC()
	r := broker.AccountEvidence{Version: 1, AccountID: "fixture", From: from, To: to, StartedAt: at, FinishedAt: at, Complete: !f.fail, Documents: []broker.EvidenceDocument{}}
	if f.fail {
		r.Failure = "read_rpc_failed"
		return r, errors.New("fixture metadata")
	}
	return r, nil
}

func TestHistoricalEvidenceModeCannotStartTradingOrGuessDates(t *testing.T) {
	from, to := "2026-01-01T00:00:00Z", "2026-01-31T00:00:00Z"
	if _, _, err := validateEvidenceCaptureRequest(true, false, from, to); err != nil {
		t.Fatal(err)
	}
	if _, _, err := validateEvidenceCaptureRequest(false, false, "", ""); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		enabled, trade bool
		from, to       string
	}{
		{true, true, from, to}, {false, false, from, to}, {true, false, "", to}, {true, false, from, ""},
		{true, false, from, from}, {true, false, from, "2026-03-01T00:00:00Z"}, {true, false, "2099-01-01T00:00:00Z", "2099-01-02T00:00:00Z"},
	} {
		if _, _, err := validateEvidenceCaptureRequest(x.enabled, x.trade, x.from, x.to); err == nil {
			t.Fatal("unsafe collection flags accepted", x)
		}
	}
}

func TestHistoricalEvidencePartialFailureIsSaved(t *testing.T) {
	dir := t.TempDir()
	f := &evidenceOnlyFixture{fail: true}
	to := time.Now()
	path, err := collectBrokerEvidence(context.Background(), f, dir, to.Add(-time.Hour), to)
	if err == nil || path == "" || f.calls != 1 {
		t.Fatal("failed capture lost", path, err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

func TestEvidenceLoopStopsWithoutRetryOrTradingCapability(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := &evidenceOnlyFixture{fail: true, stop: cancel}
	root := t.TempDir()
	brokerEvidenceLoop(ctx, f, root)
	files, _ := filepath.Glob(filepath.Join(root, "captures", "*.json"))
	if f.calls != 1 || len(files) != 1 {
		t.Fatal("failure retried or observation omitted", f.calls, len(files))
	}
}
