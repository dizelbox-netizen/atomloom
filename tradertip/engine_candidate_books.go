package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/risk"
	"tradertip/internal/trades"
)

const (
	candidateBookLimit            = 128
	candidateBookWaitingSeries    = 4
	candidateBookConfirmedReserve = 8
	candidateBookTimeout          = 2 * time.Second
	candidateBookEntryFollowup    = 15 * time.Second
)

var errCandidateBookReadSlot = errors.New("candidate book read slot unavailable before deadline")

type candidateBookOrigin struct {
	Cycle, CodeID, DecisionID, Ticker string
	DecisionAt, CandidateAt, BarBegin time.Time
	EntryDeadline, PhaseEnd           time.Time
	Streak, RequiredBars              int
	Confirmed                         bool `json:"Confirmed,omitempty"`
}

type candidateBookConfirmation struct {
	action Action
	streak int
}

type candidateBookSample struct {
	Schema     string                  `json:"schema"`
	Origin     candidateBookOrigin     `json:"origin"`
	Horizon    int                     `json:"horizonSeconds"`
	TargetAt   time.Time               `json:"targetAt"`
	FinishedAt time.Time               `json:"finishedAt"`
	Status     string                  `json:"status"`
	Issue      string                  `json:"issue,omitempty"`
	Book       *broker.SandboxBookRead `json:"book,omitempty"`
}

type candidateBookKey struct {
	ticker    string
	bar       int64
	confirmed bool
}

// Keep broker concurrency and shutdown shared across segments, including
// while a retired segment's follow-up samples are still running.
type candidateBookSampling struct {
	ctx                   context.Context
	cancel                context.CancelFunc
	readSlot              chan struct{}
	jobs                  sync.WaitGroup
	mu                    sync.Mutex
	active, activeWaiting int
	candidateReads        int
	candidateReadDone     chan struct{} // closed when the current reservations clear
	lastRejectedBar       int64
	rejectedPending       map[int64]bool
	rejectedReadCancel    context.CancelFunc
	recentRejected        []rejectedBookOutcome
	rejectedLearning      *rejectedEntryLearning
	rejectedRecoveryDir   string
	rejectedAuditRoot     string
	lastBreadthBar        int64
	breadthPending        int
	breadthHistoryDir     string
	recentBreadth         []rejectedBreadthOutcome
}

// Each segment owns the deduplication keys and the output for its samples.
type candidateBookSampler struct {
	*candidateBookSampling
	dir      string
	reader   researchSandboxBookReader
	allowed  map[string]bool
	horizons []time.Duration
	seen     map[candidateBookKey]bool
}

func (e *Engine) configureDecisionBookSamples(auditDir, tickers string) error {
	if tickers == "" {
		return nil
	}
	reader, ok := e.br.(researchSandboxBookReader)
	if auditDir == "" || e.decisionAudit == nil || !ok || executionEnvironment(e.br) != "SANDBOX" || e.decisionAudit.books != nil {
		return fmt.Errorf("candidate book sampling requires a new Sandbox decision audit")
	}
	allowed := make(map[string]bool)
	for _, ticker := range strings.Split(tickers, ",") {
		if ticker == "*" || restrictionScope(ticker) != ticker || ticker == "UNKNOWN" || allowed[ticker] || len(allowed) >= 256 {
			return fmt.Errorf("invalid ticker list for candidate book sampling")
		}
		allowed[ticker] = true
	}
	ctx, cancel := context.WithCancel(context.Background())
	sampling := &candidateBookSampling{ctx: ctx, cancel: cancel, readSlot: make(chan struct{}, 1),
		rejectedPending: make(map[int64]bool)}
	sampler, err := newCandidateBookSampler(auditDir, reader, allowed, sampling)
	if err != nil {
		cancel()
		return err
	}
	e.decisionAudit.books = sampler
	return nil
}

func newCandidateBookSampler(auditDir string, reader researchSandboxBookReader, allowed map[string]bool, sampling *candidateBookSampling) (*candidateBookSampler, error) {
	dir := filepath.Join(auditDir, "candidate-books")
	if err := os.Mkdir(dir, 0700); err != nil {
		return nil, err
	}
	if err := os.Mkdir(filepath.Join(dir, "entry-followups"), 0700); err != nil {
		return nil, err
	}
	if err := os.Mkdir(filepath.Join(auditDir, "rejected-books"), 0700); err != nil {
		return nil, err
	}
	if err := os.Mkdir(filepath.Join(auditDir, "rejected-books", "outcomes"), 0700); err != nil {
		return nil, err
	}
	if err := os.Mkdir(filepath.Join(auditDir, "rejected-filter-books"), 0700); err != nil {
		return nil, err
	}
	if err := os.Mkdir(filepath.Join(auditDir, rejectedBreadthBookDirectory), 0700); err != nil {
		return nil, err
	}
	return &candidateBookSampler{candidateBookSampling: sampling, dir: dir, reader: reader, allowed: allowed,
		seen:     make(map[candidateBookKey]bool),
		horizons: []time.Duration{candidateBookEntryFollowup, time.Minute, 3 * time.Minute, 5 * time.Minute}}, nil
}

func (e *Engine) sampleCandidateBooks(trace *decisionCycleAudit, at time.Time, bars map[string]sandboxExecBar, actions []Action,
	waiting []obsInfo, confirmed, windowBlocked []candidateBookConfirmation) {
	audit := e.decisionAudit.activeSegment()
	if audit == nil || audit.books == nil || len(bars) == 0 || len(waiting)+len(confirmed)+len(windowBlocked) == 0 ||
		trace == nil || !trace.captured || trace.journal != audit.journal || trace.journal.Err() != nil {
		return
	}
	sampler := audit.books
	for _, observation := range confirmed {
		action := observation.action
		e.sampleCandidateBook(sampler, trace, at, bars[action.Ticker], action, observation.streak, e.cfg.ExecConfirm, true)
	}
	for _, observation := range waiting {
		if observation.Kind != "enterLong" || !observation.ClosedBars || observation.WaitingForBar {
			continue
		}
		for _, action := range actions {
			if action.Ticker == observation.Ticker {
				e.sampleCandidateBook(sampler, trace, at, bars[action.Ticker], action, observation.Streak, observation.Need, false)
			}
		}
	}
	for _, observation := range windowBlocked {
		action := observation.action
		e.sampleCandidateBook(sampler, trace, at, bars[action.Ticker], action, observation.streak, e.cfg.ExecConfirm, false)
	}
}

func (e *Engine) sampleCandidateBook(sampler *candidateBookSampler, trace *decisionCycleAudit, at time.Time,
	bar sandboxExecBar, action Action, streak, need int, confirmed bool) {
	d := action.EntryDecision
	if !sampler.allowed[action.Ticker] || !action.IsBuy || action.Cover || action.Short || d == nil || d.Market == nil ||
		d.Ticker != action.Ticker || !d.Buy || !d.Market.BarBegin.Equal(bar.begin) || !d.Market.ObservedAt.Equal(bar.observedAt) ||
		d.Market.VolumeReceiptID != bar.receiptID || bar.gap || d.ValidateFreshness(at, true) != nil {
		return
	}
	deadline := e.candidateBookDeadline(at, bar, d.At, d.Market)
	if at.Before(deadline) && at.Before(bar.phaseUntil) {
		sampler.enqueue(candidateBookOrigin{Cycle: trace.id, CodeID: trace.journal.codeID, DecisionID: d.ID, Ticker: d.Ticker,
			DecisionAt: d.At, CandidateAt: at, BarBegin: bar.begin, EntryDeadline: deadline, PhaseEnd: bar.phaseUntil,
			Streak: streak, RequiredBars: need, Confirmed: confirmed})
	}
}

func (e *Engine) candidateBookDeadline(at time.Time, bar sandboxExecBar, decisionAt time.Time, market *trades.EntryMarketData) time.Time {
	deadline := bar.entryDeadline
	if e.cfg.LastEntryMinute > 0 {
		local := at.In(risk.MSK)
		cutoff := time.Date(local.Year(), local.Month(), local.Day(), 0, e.cfg.LastEntryMinute, 0, 0, risk.MSK)
		if cutoff.Before(deadline) {
			deadline = cutoff
		}
	}
	for _, until := range []time.Time{decisionAt.Add(trades.EntrySignalTTL), market.ObservedAt.Add(trades.EntrySignalTTL),
		market.BarValidUntil()} {
		if until.Before(deadline) {
			deadline = until
		}
	}
	for _, dep := range market.Dependencies {
		for _, until := range []time.Time{dep.BarValidUntil(), dep.ObservedAt.Add(trades.EntrySignalTTL)} {
			if until.Before(deadline) {
				deadline = until
			}
		}
	}
	return deadline
}

func (s *candidateBookSampler) enqueue(origin candidateBookOrigin) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := candidateBookKey{origin.Ticker, origin.BarBegin.Unix(), origin.Confirmed}
	if s.ctx.Err() != nil || s.seen[key] {
		return
	}
	if len(s.seen) >= candidateBookLimit || s.active >= candidateBookWaitingSeries+1 ||
		!origin.Confirmed && (s.activeWaiting >= candidateBookWaitingSeries || len(s.seen) >= candidateBookLimit-candidateBookConfirmedReserve) {
		log.Printf("[candidate-book] %s %s: лимит выборки", origin.Cycle, origin.Ticker)
		return
	}
	s.seen[key] = true
	s.active++
	s.reserveCandidateReadLocked()
	if !origin.Confirmed {
		s.activeWaiting++
	}
	s.jobs.Add(1)
	go func() {
		defer s.jobs.Done()
		defer func() {
			s.mu.Lock()
			s.active--
			if !origin.Confirmed {
				s.activeWaiting--
			}
			s.mu.Unlock()
		}()
		entry := s.captureReserved(origin, 0, origin.CandidateAt, origin.EntryDeadline)
		if entry == nil {
			return
		}
		s.captureFollowups(origin, entry.Document.ReceivedAt)
	}()
}

func (s *candidateBookSampler) reserveCandidateReadLocked() {
	if s.candidateReads == 0 {
		s.candidateReadDone = make(chan struct{})
	}
	s.candidateReads++
	if s.rejectedReadCancel != nil {
		s.rejectedReadCancel()
	}
}

func (s *candidateBookSampler) captureFollowups(origin candidateBookOrigin, receivedAt time.Time) {
	for _, horizon := range s.horizons {
		target := receivedAt.Add(horizon)
		if !target.Before(origin.PhaseEnd) {
			return
		}
		deadline := origin.PhaseEnd
		if horizon == candidateBookEntryFollowup && origin.EntryDeadline.Before(deadline) {
			deadline = origin.EntryDeadline
		}
		if !target.Before(deadline) {
			continue
		}
		timer := time.NewTimer(time.Until(target))
		select {
		case <-s.ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		s.mu.Lock()
		s.reserveCandidateReadLocked()
		s.mu.Unlock()
		s.captureReserved(origin, horizon, target, deadline)
	}
}

func (s *candidateBookSampler) readBook(ctx context.Context, ticker string) (broker.SandboxBookRead, error) {
	select {
	case <-ctx.Done():
		return broker.SandboxBookRead{}, errCandidateBookReadSlot
	case s.readSlot <- struct{}{}:
	}
	defer func() { <-s.readSlot }()
	if ctx.Err() != nil {
		return broker.SandboxBookRead{}, errCandidateBookReadSlot
	}
	return s.reader.SandboxBookContext(ctx, ticker)
}

// captureReserved consumes one reservation, including when the window expired
// or the sampler shut down before the read.
func (s *candidateBookSampler) captureReserved(origin candidateBookOrigin, horizon time.Duration, target, until time.Time) *broker.SandboxBookRead {
	defer func() {
		s.mu.Lock()
		s.candidateReads--
		if s.candidateReads == 0 {
			close(s.candidateReadDone)
			s.candidateReadDone = nil
		}
		s.mu.Unlock()
	}()
	if s.ctx.Err() != nil {
		return nil
	}
	status, issue, book := s.sampleBook(origin.Ticker, target, until, s.readBook)
	row := candidateBookSample{Schema: "sandbox-candidate-book-v1", Origin: origin, Horizon: int(horizon / time.Second),
		TargetAt: target, FinishedAt: time.Now(), Status: status, Issue: issue, Book: book}
	name := origin.DecisionID + "-" + strconv.Itoa(row.Horizon) + ".json"
	dir := s.dir
	if horizon == candidateBookEntryFollowup {
		dir = filepath.Join(dir, "entry-followups")
	}
	if err := saveCandidateBook(filepath.Join(dir, name), row); err != nil {
		log.Printf("[candidate-book] %s %s: запись недоступна", origin.Cycle, origin.Ticker)
		return nil
	}
	return row.Book
}

func (s *candidateBookSampler) sampleBook(ticker string, target, until time.Time,
	read func(context.Context, string) (broker.SandboxBookRead, error)) (status, issue string, book *broker.SandboxBookRead) {
	deadline := target.Add(candidateBookTimeout)
	if until.Before(deadline) {
		deadline = until
	}
	if !target.Before(deadline) || !time.Now().Before(deadline) {
		return "deadline_elapsed", "", nil
	}
	ctx, cancel := context.WithDeadline(s.ctx, deadline)
	defer cancel()
	// Timers may resume before a serialized wall-clock target. The broker
	// request must begin inside the same observation window used for replay.
	for delay := time.Until(target); delay > 0; delay = time.Until(target) {
		timer := time.NewTimer(delay)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return "read_failed", "", nil
		}
	}
	if ctx.Err() != nil || !time.Now().Before(deadline) {
		return "read_failed", "", nil
	}
	sampled, err := read(ctx, ticker)
	switch {
	case err == errCandidateBookReadSlot:
		return "sampler_busy", "", nil
	case err != nil || ctx.Err() != nil:
		return "read_failed", "", nil
	case sampled.Ticker != ticker || sampled.Document.Kind != broker.OrderBookEvidenceMethod:
		return "invalid_receipt", "book_identity_mismatch", nil
	case sampled.Document.RequestedAt.Before(target):
		return "invalid_receipt", "book_request_before_target", nil
	case sampled.Document.ReceivedAt.Before(sampled.Document.RequestedAt) || sampled.Document.ReceivedAt.After(time.Now()):
		return "invalid_receipt", "book_receipt_clock_inconsistent", nil
	case !sampled.Document.ReceivedAt.Before(deadline):
		return "invalid_receipt", "book_response_after_deadline", nil
	case len(sampled.Document.Request)+len(sampled.Document.Response) > 16<<10:
		return "invalid_receipt", "book_receipt_too_large", nil
	case sampled.Lot <= 0 || sampled.TickNanoRub <= 0:
		return "invalid_receipt", "book_metadata_unavailable", nil
	default:
		return "received", "", &sampled
	}
}

func saveCandidateBook(path string, row any) error {
	raw, err := json.Marshal(row)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "sample-pending-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	raw = append(raw, '\n')
	n, writeErr := f.Write(raw)
	syncErr := f.Sync()
	closeErr := f.Close()
	if n != len(raw) || writeErr != nil || syncErr != nil || closeErr != nil {
		return fmt.Errorf("candidate book sample write failed")
	}
	return os.Link(f.Name(), path)
}

func (s *candidateBookSampler) close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.cancel()
	s.mu.Unlock()
	s.jobs.Wait()
}
