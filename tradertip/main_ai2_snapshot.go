package main

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"
	"tradertip/internal/ai2runtime"
	"tradertip/internal/strategy"
)

var errAI2SnapshotBusy = errors.New("AI2 snapshot busy")

func ai2RuntimeRecord(r *AI2Rec) *ai2runtime.Record {
	if r == nil {
		return nil
	}
	return &ai2runtime.Record{
		SchemaVersion: r.SchemaVersion, SourceBar: r.SourceBar, AsOf: r.AsOf, PublishedAt: r.PublishedAt,
		ValidUntil: r.ValidUntil, ValidationStatus: r.ValidationStatus, ExecutionApproval: r.ExecutionApproval,
		NoBuy: r.NoBuy, Direction: r.Direction, Confidence: r.Confidence, ExpectedReturn: r.ExpectedReturn,
		ExpectedHorizonMinutes: r.ExpectedHorizonMinutes, SourceClose: r.SourceClose,
		RiskScore: r.RiskScore, MetaPass: r.MetaPass, EntryCheck: r.EntryCheck, PathUncertainty: r.PathUncertainty,
		SignalAgreement: r.SignalAgreement, Forecast: r.Forecast, ForecastQuality: r.ForecastQuality,
	}
}
func ai2DisplayRaw(f *ai2File) string {
	if f == nil {
		return ""
	}
	if f.sourceRaw != "" {
		return f.sourceRaw
	}
	raw, _ := json.Marshal(f)
	return string(raw)
}

// No load(), callbacks or file I/O under the component/Engine mutex.
func (a *AI2) tryRuntimeSnapshot() (*ai2runtime.Snapshot, error) {
	if a == nil {
		return nil, errors.New("AI2 absent")
	}
	if !a.mu.TryLock() {
		return nil, errAI2SnapshotBusy
	}
	f, trust, max, path := a.data, a.release, a.maxUnc, a.path
	a.mu.Unlock()
	in := ai2runtime.Inputs{Policy: ai2runtime.BuiltinPolicy(max), Display: ai2DisplayRaw(f)}
	if trust != nil {
		in.Trust = &ai2runtime.Trust{PublicKey: hex.EncodeToString(trust.key), Binding: trust.binding}
		if raw, e := readAI2ReleaseArtifact(path, 16<<20); e != nil {
			in.CurrentIssue = "artifact_unavailable"
		} else {
			in.Current = string(raw)
		}
		if raw, e := readAI2ReleaseArtifact(trust.certificate, 1<<20); e != nil {
			in.CertificateIssue = "artifact_unavailable"
		} else {
			in.Certificate = string(raw)
		}
	}
	return ai2runtime.Capture(in)
}

type ai2ProviderTrace struct {
	At       time.Time       `json:"at"`
	Ticker   string          `json:"ticker"`
	State    string          `json:"state"`
	Module   strategy.Result `json:"module"`
	Forecast strategy.Result `json:"forecast"`
	Issue    string          `json:"issue"`
}
