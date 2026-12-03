package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/strictjson"
)

// Runtime-only concurrency references, not brokerage credentials or permission
// to trade. No secret, reference cache or generation is restored from disk.
type positionReferenceSigner struct {
	key    [32]byte
	prefix string
	ready  bool
}
type positionVersion struct{ Life, Revision uint64 }
type positionBasis struct {
	LifeID   string
	Revision uint64
	Quantity int
	Average  float64
}
type positionReference struct {
	Version    int       `json:"version"`
	Ticker     string    `json:"ticker"`
	LifeID     string    `json:"lifeId"`
	Revision   uint64    `json:"revision"`
	Quantity   int       `json:"quantity"`
	ObservedAt time.Time `json:"observedAt"`
	ValidUntil time.Time `json:"validUntil"`
}
type positionReferenceView struct {
	Reference       string                  `json:"reference,omitempty"`
	PositionVersion string                  `json:"positionVersion,omitempty"`
	ValidUntil      time.Time               `json:"validUntil"`
	Issue           string                  `json:"issue,omitempty"`
	Protection      *positionProtectionView `json:"protection,omitempty"`
	Exit            *positionExitView       `json:"exit,omitempty"`
}

func newPositionReferenceSigner() positionReferenceSigner {
	var s positionReferenceSigner
	if _, err := rand.Read(s.key[:]); err != nil {
		return s
	}
	h := sha256.Sum256(s.key[:])
	s.prefix = hex.EncodeToString(h[:16])
	s.ready = true
	return s
}

func positionReferenceError() error {
	return fmt.Errorf("позиция или её снимок изменились; обновите портфель и повторите поручение")
}

// Caller holds mu. Prefix/epoch also prevent ABA across restarts and restores.
func (e *Engine) positionLifeLocked(ticker string) string {
	p := e.ledger[ticker]
	if !e.positionSigner.ready || e.positionReferenceBroken || p == nil || p.qty == 0 {
		return ""
	}
	return fmt.Sprintf("%s:%d:%d", e.positionSigner.prefix, e.positionEpoch, e.positionVersions[ticker].Life)
}

func (e *Engine) positionChangedLocked(ticker string, before, after int) {
	e.invalidatePositionExitProposalsLocked(ticker)
	if e.positionVersions == nil {
		e.positionVersions = map[string]positionVersion{}
	}
	v := e.positionVersions[ticker]
	if v.Revision == math.MaxUint64 {
		e.positionReferenceBroken = true
		return
	}
	v.Revision++
	if before == 0 || after == 0 || (before < 0) != (after < 0) {
		if v.Life == math.MaxUint64 {
			e.positionReferenceBroken = true
			return
		}
		v.Life++
	}
	e.positionVersions[ticker] = v
}

const stalePositionProposal = "позиция изменилась; предложение устарело"

func localExitProposal(p *PendingOrder) bool {
	return p != nil && p.Status == statusProposed && p.OrderID == "" && p.Filled == 0 &&
		(p.PositionLifeID != "" || p.Cover || !p.IsBuy && !p.Short)
}

// Caller holds mu. Only unsubmitted local proposals are invalidated. Working
// orders, broker reservations and protection remain owned by execution.
func (e *Engine) invalidatePositionExitProposalsLocked(ticker string) {
	for _, p := range e.pending {
		if p != nil && p != e.confirmingProposal && p.Ticker == ticker && localExitProposal(p) && e.pendingUsableLocked(p) {
			p.Status, p.Updated, p.ErrMsg, p.Revision = statusCanceled, time.Now(), stalePositionProposal, ""
		}
	}
}

// Also covers an old checkpoint whose position was already closed before this
// fix. Display derives a non-actionable local status without rewriting source
// rows during GET or relaxing the confirmation boundary.
func (e *Engine) stalePositionExitProposalLocked(p *PendingOrder) bool {
	if !localExitProposal(p) || p == e.confirmingProposal {
		return false
	}
	lp := e.ledger[p.Ticker]
	if lp == nil || lp.qty == 0 || (lp.qty < 0) != p.IsBuy || lp.qty == -int(^uint(0)>>1)-1 {
		return true
	}
	capacity := lp.qty
	if capacity < 0 {
		capacity = -capacity
	}
	return p.Shares > capacity || p.PositionLifeID != "" && p.PositionLifeID != e.positionLifeLocked(p.Ticker)
}

func (e *Engine) resetPositionReferencesLocked() {
	if e.positionEpoch == math.MaxUint64 {
		e.positionReferenceBroken = true
		return
	}
	e.positionEpoch++
	e.positionVersions = map[string]positionVersion{}
}

func (e *Engine) positionPublicationBasis() map[string]positionBasis {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make(map[string]positionBasis, len(e.ledger))
	for ticker, p := range e.ledger {
		if p != nil && p.qty != 0 {
			out[ticker] = positionBasis{e.positionLifeLocked(ticker), e.positionVersions[ticker].Revision, p.qty, p.avg}
		}
	}
	return out
}

// Basis is captured BEFORE the account RPC. Matching endpoint quantities alone
// cannot prove that no local close/reopen happened while it was in flight.
func (e *Engine) publishPositionReferences(snapshot broker.AccountSnapshot, basis map[string]positionBasis, now time.Time) map[string]positionReferenceView {
	validSnapshot := snapshot.Validate(now) == nil
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make(map[string]positionReferenceView, len(snapshot.Positions))
	for _, p := range snapshot.Positions {
		view := positionReferenceView{Issue: "Позиция не подтверждена движком; обновите портфель",
			Protection: &positionProtectionView{State: "unavailable", Issue: "position_unconfirmed"}}
		b, ok := basis[p.Ticker]
		local := e.ledger[p.Ticker]
		if ok && b.LifeID != "" && local != nil && b.LifeID == e.positionLifeLocked(p.Ticker) && b.Revision == e.positionVersions[p.Ticker].Revision && b.Quantity == local.qty && b.Quantity == p.Qty && b.Average == local.avg && math.Abs(local.avg-p.AvgPrice) <= .01 && !e.orderUncertainLocked(p.Ticker) && validSnapshot {
			ref := positionReference{Version: 1, Ticker: p.Ticker, LifeID: b.LifeID, Revision: b.Revision, Quantity: p.Qty, ObservedAt: snapshot.RetrievedAt.UTC(), ValidUntil: snapshot.RetrievedAt.Add(broker.AccountSnapshotTTL).UTC()}
			raw, err := json.Marshal(ref)
			if err == nil {
				mac := hmac.New(sha256.New, e.positionSigner.key[:])
				_, _ = mac.Write(raw)
				view = positionReferenceView{Reference: base64.RawURLEncoding.EncodeToString(raw) + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), ValidUntil: ref.ValidUntil,
					PositionVersion: fmt.Sprintf("%s:%d", ref.LifeID, ref.Revision),
					Protection:      e.positionProtectionLocked(p.Ticker, local)}
			}
		}
		if in, exists := e.exitContinuations[p.Ticker]; exists {
			view.Exit = e.positionExitViewLocked(p, view.Reference != "", in)
		}
		out[p.Ticker] = view
	}
	return out
}

// Caller holds mu. Expiry applies when accepting the client's request. After
// acceptance the same bounded intent can consume confirmed late fills; every
// later boundary still checks its life and current broker reduction capacity.
func (e *Engine) decodePositionReferenceLocked(encoded string, ticker string, now time.Time) (positionReference, error) {
	var ref positionReference
	if !e.positionSigner.ready || len(encoded) > 2048 {
		return ref, positionReferenceError()
	}
	parts := strings.Split(encoded, ".")
	if len(parts) != 2 {
		return ref, positionReferenceError()
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return ref, positionReferenceError()
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ref, positionReferenceError()
	}
	mac := hmac.New(sha256.New, e.positionSigner.key[:])
	_, _ = mac.Write(raw)
	if !hmac.Equal(sig, mac.Sum(nil)) || strictjson.Check(raw) != nil {
		return ref, positionReferenceError()
	}
	d := json.NewDecoder(strings.NewReader(string(raw)))
	d.DisallowUnknownFields()
	if d.Decode(&ref) != nil || ref.Version != 1 || ref.Ticker != ticker || ref.Quantity == 0 || ref.Quantity == -int(^uint(0)>>1)-1 || ref.ObservedAt.IsZero() || now.Before(ref.ObservedAt) || !now.Before(ref.ValidUntil) || !ref.ValidUntil.Equal(ref.ObservedAt.Add(broker.AccountSnapshotTTL)) || ref.LifeID == "" || ref.LifeID != e.positionLifeLocked(ticker) || ref.Revision != e.positionVersions[ticker].Revision || e.ledger[ticker] == nil || ref.Quantity != e.ledger[ticker].qty {
		return positionReference{}, positionReferenceError()
	}
	return ref, nil
}

// Trusted synchronous Go callers act on the state at invocation. External HTTP
// callers use signed observations instead; they cannot mint a new local target.
func (e *Engine) bindCurrentPosition(a *Action) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if p := e.ledger[a.Ticker]; p != nil && !manualEntry(*a, p.qty) {
		a.PositionLifeID = e.positionLifeLocked(a.Ticker)
		a.positionMaxShares = a.Shares
		a.positionAccepted = true
		a.positionRequired = true
	}
}

func (e *Engine) acceptPositionAction(a *Action, ref *PendingOrder, now time.Time) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	held := 0
	if p := e.ledger[a.Ticker]; p != nil {
		held = p.qty
	}
	reduction := !manualEntry(*a, held)
	if a.manualRoleKnown && reduction != a.positionExpectedReduction {
		return positionReferenceError()
	}
	if !a.positionAccepted && (a.PositionRef != "" || a.positionClient && (reduction || a.positionRequired)) {
		observed, err := e.decodePositionReferenceLocked(a.PositionRef, a.Ticker, now)
		if err != nil {
			return err
		}
		capacity := observed.Quantity
		if capacity < 0 {
			capacity = -capacity
		}
		if !reduction || (observed.Quantity < 0) != a.IsBuy || a.Shares > capacity {
			return positionReferenceError()
		}
		a.PositionLifeID = observed.LifeID
		a.positionMaxShares = a.Shares
		a.positionAccepted = true
		a.positionRequired = true
	}
	if ref != nil && reduction && !a.Protect {
		a.positionRequired = true
	}
	if a.PositionLifeID != "" {
		a.positionRequired = true
		if a.positionMaxShares == 0 {
			a.positionMaxShares = a.Shares
		}
	}
	return e.checkPositionActionLocked(*a)
}

func (e *Engine) checkPositionActionLocked(a Action) error {
	if !a.positionRequired && a.PositionLifeID == "" {
		return nil
	}
	if a.PositionLifeID == "" || a.PositionLifeID != e.positionLifeLocked(a.Ticker) || a.positionMaxShares <= 0 || a.Shares > a.positionMaxShares {
		return positionReferenceError()
	}
	p := e.ledger[a.Ticker]
	if p == nil || (a.IsBuy && p.qty >= 0) || (!a.IsBuy && p.qty <= 0) {
		return positionReferenceError()
	}
	return nil
}

func (e *Engine) checkPositionAction(a Action) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.checkPositionActionLocked(a)
}

// A digest names exactly the proposal shown to a client. It is not a trading
// permit. Updated proposal contents require another explicit confirmation.
func proposalRevision(p *PendingOrder) string {
	if p == nil || p.Status != statusProposed {
		return ""
	}
	raw, err := json.Marshal(struct {
		Ticker                                                                          string
		Buy, Short, Cover, Protect, Trial                                               bool
		Shares                                                                          int
		Price                                                                           float64
		StopDist                                                                        float64
		Reason, Strategy, PolicyID, PolicyContextID, DecisionID, ExitID, LifeID, Branch string
		Strats                                                                          []float64
		Multiplier                                                                      float64
		OriginalProactiveExit                                                           any
		ProactiveMCID                                                                   string
		CycleID, DecisionActionID                                                       string
		PilotFlags                                                                      pilotEntryFlags `json:"pilotFlags,omitempty"`
		PortfolioSelectionID                                                            string          `json:"portfolioSelectionId,omitempty"`
	}{p.Ticker, p.IsBuy, p.Short, p.Cover, p.Protect, p.Trial, p.Shares, p.Price, p.StopDist, p.Reason, p.Strategy, p.PolicyID, p.PolicyContextID, entryDecisionID(p.EntryDecision), p.ExitIntentID, p.PositionLifeID, p.ProactBranch, p.Strats, p.ProactMul, p.ProactExit, p.ProactMCID, p.CycleID, p.DecisionActionID, p.pilotFlags, p.PortfolioSelectionID})
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
