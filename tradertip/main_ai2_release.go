package main

import (
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"

	"tradertip/internal/ai2runtime"
	"tradertip/internal/release"
)

type ai2ReleaseTrust struct {
	key         ed25519.PublicKey
	binding     release.Binding
	certificate string
}

type ai2ReleaseProof struct {
	grant     release.Grant
	recordSHA string
}

// ConfigureExecutionRelease pins externally provisioned sandbox trust once.
// No HTTP route, producer JSON field or automatic discovery can configure it.
// Production wiring is intentionally absent until the complete runtime profile
// and independent evaluator can supply these identities. Default is NO_TRADE.
func (a *AI2) ConfigureExecutionRelease(key ed25519.PublicKey, binding release.Binding, certificate string) error {
	if len(key) != ed25519.PublicKeySize || binding.Validate() != nil || certificate == "" {
		return fmt.Errorf("complete independent sandbox release trust is required")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.release != nil {
		return fmt.Errorf("AI2 execution trust is pinned; controlled restart/release required")
	}
	a.release = &ai2ReleaseTrust{key: append(ed25519.PublicKey(nil), key...), binding: binding, certificate: certificate}
	return nil
}

func readAI2ReleaseArtifact(path string, maximum int64) ([]byte, error) {
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > maximum {
		return nil, fmt.Errorf("release artifact missing, nonregular or outside size budget")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(st, opened) {
		return nil, fmt.Errorf("release artifact changed while opening")
	}
	raw, err := io.ReadAll(io.LimitReader(f, maximum+1))
	if err != nil || int64(len(raw)) > maximum {
		return nil, fmt.Errorf("release artifact read failed or exceeds budget")
	}
	return raw, nil
}

func ai2RecordHash(r AI2Rec) string {
	r.executionProof = nil
	r.ExecutionReleaseID, r.ExecutionReleaseReason = "", ""
	raw, err := json.Marshal(r)
	if err != nil {
		return ""
	}
	return release.Hash(raw)
}

func (r *AI2Rec) hasExecutionRelease(now time.Time) bool {
	if r == nil || r.executionProof == nil || r.executionProof.recordSHA == "" {
		return false
	}
	p := r.executionProof
	return p.recordSHA == ai2RecordHash(*r) && p.grant.ValidFor(p.grant.Binding(), now)
}

// Authorize exact bytes again, independent of the display cache and mtime.
// A malformed/unreadable replacement may leave old charts visible but never
// allows the old certificate to authorize another current recommendation.
func (a *AI2) executionRecommendation(ticker string, display AI2Rec, now time.Time) AI2Rec {
	return a.executionRecommendationObserved(ticker, display, now, nil)
}
func (a *AI2) executionRecommendationObserved(ticker string, display AI2Rec, now time.Time, inputs *ai2runtime.Inputs) AI2Rec {
	a.mu.Lock()
	trust := a.release
	max := a.maxUnc
	a.mu.Unlock()
	if inputs != nil {
		inputs.Policy = ai2runtime.BuiltinPolicy(max)
		if trust != nil {
			inputs.Trust = &ai2runtime.Trust{PublicKey: hex.EncodeToString(trust.key), Binding: trust.binding}
		}
	}
	display.executionProof = nil
	display.ExecutionReleaseID = ""
	display.ExecutionReleaseReason = "independent_release_required"
	if trust == nil {
		return display
	}
	fail := func() AI2Rec {
		display.ExecutionReleaseReason = "independent_release_not_verified"
		return display
	}
	raw, err := readAI2ReleaseArtifact(a.path, 16<<20)
	var certificateRaw []byte
	var certificateErr error
	if inputs != nil {
		if err != nil {
			inputs.CurrentIssue = "artifact_unavailable"
		} else {
			inputs.Current = string(raw)
		}
		// Detached observations preserve both external inputs, including an
		// unused certificate after an earlier artifact refusal. Read once only.
		certificateRaw, certificateErr = readAI2ReleaseArtifact(trust.certificate, 1<<20)
		if certificateErr != nil {
			inputs.CertificateIssue = "artifact_unavailable"
		} else {
			inputs.Certificate = string(certificateRaw)
		}
	}
	if err != nil || release.CheckJSON(raw) != nil || release.Hash(raw) != trust.binding.ArtifactSHA256 {
		return fail()
	}
	var file ai2File
	if err := json.Unmarshal(raw, &file); err != nil {
		return fail()
	}
	current, ok := file.Tickers[ticker]
	if issue := ai2runtime.PublicationIssue(file.GeneratedAt, current.AsOf, current.PublishedAt, now); issue != "" {
		display.ExecutionReleaseReason = issue
		return display
	}
	if !ok {
		return fail()
	}
	if inputs == nil {
		certificateRaw, certificateErr = readAI2ReleaseArtifact(trust.certificate, 1<<20)
	}
	if certificateErr != nil {
		return fail()
	}
	certificate, err := release.Decode(certificateRaw)
	if err != nil {
		return fail()
	}
	grant, err := release.Verify(certificate, trust.key, trust.binding, now)
	if err != nil {
		return fail()
	}
	current.executionProof = &ai2ReleaseProof{grant: grant, recordSHA: ai2RecordHash(current)}
	current.ExecutionReleaseID, current.ExecutionReleaseReason = grant.ID(), "verified_sandbox_artifact"
	current.publishedAt = ai2runtime.RecordPublicationAt(file.GeneratedAt, current.AsOf, current.PublishedAt)
	return current
}
