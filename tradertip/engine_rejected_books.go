package main

import (
	"context"
	"encoding/json"
	"log"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/researchstore"
	"tradertip/internal/trades"
)

const (
	rejectedBookTag          = "режим"
	rejectedBookSchema       = "sandbox-rejected-book-v1"
	rejectedFilterBookSchema = "sandbox-rejected-filter-book-v2"
	rejectedBookLimit        = 64
	rejectedBookHorizon      = 5 * time.Minute
	rejectedFollowupHorizon  = 2 * rejectedBookHorizon
	rejectedBookRetryDelay   = 200 * time.Millisecond
	rejectedBookPendingLimit = 3
	rejectedBookReplayLimit  = 12
	rejectedBookReplayBudget = 800 * time.Millisecond
	rejectedBookRotatingPick = "rotating_pick"
	rejectedBookReplayedBuy  = "replayed_buy"
)

// These gates have identifiable strategy and price inputs in the decision
// envelope. Operational, account and risk holds are outside this experiment.
var rejectedResearchFilters = []string{rejectedBookTag, "min-score", "конфликт", "обороты", "фильтр-тренд", "RVOL"}

func rejectedBookSchemaFor(tag string) string {
	switch tag {
	case rejectedBookTag:
		return rejectedBookSchema
	case "min-score", "конфликт", "обороты", "фильтр-тренд", "RVOL":
		return rejectedFilterBookSchema
	default:
		return ""
	}
}

func rejectedReasonMatches(tag, reason string) bool {
	switch tag {
	case rejectedBookTag:
		return reason == "Фильтр боковика закрыл вход" || strings.HasPrefix(reason, "Боковик. Сила сигнала ")
	case "min-score":
		return strings.HasPrefix(reason, "Сила сигнала ")
	case "конфликт":
		return strings.Contains(reason, "даёт сигнал на продажу")
	case "обороты":
		return strings.HasPrefix(reason, "Медианный оборот ")
	case "фильтр-тренд":
		return strings.HasPrefix(reason, "Цена ниже или равна средней ")
	case "RVOL":
		return strings.HasPrefix(reason, "Относительный объём ") &&
			!strings.HasPrefix(reason, "Относительный объём недоступен")
	}
	return false
}

type rejectedBookOrigin struct {
	Cycle, CodeID, EnvelopeDigest, CycleEndDigest string
	Ticker, Tag, Direction, VolumeReceiptID       string
	CandidateIndex                                int
	BuyLimit                                      float64
	Score                                         float64 `json:",omitempty"`
	Strategy                                      string  `json:",omitempty"`
	Reason                                        string  `json:",omitempty"`
	Selection                                     string  `json:"selection,omitempty"`
	DecisionAt, SampleAt, BarBegin                time.Time
	EntryDeadline, PhaseEnd                       time.Time
}

type rejectedBookSample struct {
	Schema     string                  `json:"schema"`
	Origin     rejectedBookOrigin      `json:"origin"`
	Horizon    int                     `json:"horizonSeconds"`
	TargetAt   time.Time               `json:"targetAt"`
	FinishedAt time.Time               `json:"finishedAt"`
	Status     string                  `json:"status"`
	Issue      string                  `json:"issue,omitempty"`
	Book       *broker.SandboxBookRead `json:"book,omitempty"`
}

// Sample a fresh rejected signal only after the decision journal has recorded
// the end of its cycle. The sampler never takes part in decision or sizing.
func (e *Engine) sampleRejectedBook(trace *decisionCycleAudit, at time.Time, bars map[string]sandboxExecBar) {
	audit := e.decisionAudit.activeSegment()
	if audit == nil || audit.books == nil || trace == nil ||
		trace.journal != audit.journal || trace.envelope == nil || trace.endHash == "" || trace.journal.Err() != nil {
		return
	}
	s := audit.books
	env := trace.envelope
	buys := make(map[string]bool)
	for _, action := range env.Output.Actions {
		if action.IsBuy && !action.Cover {
			buys[action.Ticker] = true
		}
	}
	reasons := make(map[string][]string)
	for _, rejection := range env.Output.Rejections {
		if rejection.Direction == "лонг" {
			reasons[rejection.Ticker] = append(reasons[rejection.Ticker], rejection.Reason)
		}
	}
	var selected rejectedBookOrigin
	var rank string
	var candidates []rankedRejectedBook
	var breadthCandidates []rankedRejectedBook
	var breadthMinimum float64
	pairedBreadth := json.Unmarshal(env.Input.Config["BreadthMin"], &breadthMinimum) == nil && breadthMinimum > 0
	for index, candidate := range env.Output.Candidates {
		if rejectedBookSchemaFor(candidate.Tag) == "" || candidate.Direction != "long" || !candidate.At.Equal(env.Input.At) ||
			at.Before(candidate.At) || !at.Before(candidate.At.Add(trades.EntrySignalTTL)) {
			continue
		}
		q, err := candidate.Quote.restore()
		if err != nil || !s.allowed[q.Ticker] || buys[q.Ticker] || env.Input.State.Positions[q.Ticker] != 0 ||
			candidate.Tag == rejectedBookTag && q.Regime != "боковик" ||
			q.BuyLimit <= 0 || !fillNumber(q.Score) || math.IsNaN(q.BuyLimit) || math.IsInf(q.BuyLimit, 0) {
			continue
		}
		var reason string
		for _, recorded := range reasons[q.Ticker] {
			if rejectedReasonMatches(candidate.Tag, recorded) {
				reason = recorded
			}
		}
		if candidate.Tag != rejectedBookTag && reason == "" {
			continue
		}
		switch q.Ticker {
		case "SBER", "GAZP", "LKOH":
			continue
		}
		bar, ok := bars[q.Ticker]
		m := q.EntryMarket
		if !ok || bar.gap || bar.receiptID == "" || m.ValidateFreshness(at) != nil ||
			bar.receiptID != m.VolumeReceiptID || !bar.begin.Equal(m.BarBegin) || !bar.observedAt.Equal(m.ObservedAt) {
			continue
		}
		deadline := e.candidateBookDeadline(at, bar, candidate.At, m)
		if !at.Before(deadline) || !at.Add(rejectedBookHorizon).Before(bar.phaseUntil) {
			continue
		}
		// Rotate the first pick between candles without making the order depend
		// on the launch, strategy score or the book we are about to observe.
		window := strconv.FormatInt(bar.begin.Unix(), 10)
		order := researchstore.Hash([]byte(window+":"+candidate.Tag)) + researchstore.Hash([]byte(window+":"+q.Ticker))
		origin := rejectedBookOrigin{Cycle: trace.id, CodeID: env.CodeID, EnvelopeDigest: env.Digest, CycleEndDigest: trace.endHash,
			Ticker: q.Ticker, Tag: candidate.Tag, Direction: candidate.Direction, VolumeReceiptID: bar.receiptID,
			CandidateIndex: index, BuyLimit: q.BuyLimit, Score: q.Score, Strategy: q.Strategy, Reason: reason,
			DecisionAt: candidate.At, SampleAt: at,
			BarBegin: bar.begin, EntryDeadline: deadline, PhaseEnd: bar.phaseUntil}
		if rank == "" || order < rank {
			rank, selected = order, origin
		}
		candidates = append(candidates, rankedRejectedBook{order, origin})
		if pairedBreadth && (candidate.Tag == "обороты" || candidate.Tag == "min-score") {
			breadthCandidates = append(breadthCandidates, rankedRejectedBook{order, origin})
		}
	}
	if rank != "" {
		s.enqueueRejected(selected, trace, candidates...)
	}
	if len(breadthCandidates) > 0 {
		s.enqueueRejectedBreadth(breadthCandidates, trace)
	}
}

func (s *candidateBookSampler) enqueueRejected(origin rejectedBookOrigin, trace *decisionCycleAudit, candidates ...rankedRejectedBook) {
	s.mu.Lock()
	defer s.mu.Unlock()
	bar := origin.BarBegin.Unix()
	if s.ctx.Err() != nil || bar <= s.lastRejectedBar ||
		len(s.rejectedPending) >= rejectedBookPendingLimit ||
		s.rejectedLearning.hasObservation(bar) {
		return
	}
	// The entry deadline expires before the next M5 closes. Share the
	// latest scheduled candle across segments to reject repeats in constant space.
	s.lastRejectedBar = bar
	// Two earlier candles can still have exit timers. All reads use readSlot.
	s.rejectedPending[bar] = true
	s.jobs.Add(1)
	go func() {
		defer s.jobs.Done()
		defer func() {
			s.mu.Lock()
			delete(s.rejectedPending, bar)
			s.mu.Unlock()
		}()
		origin, replay := s.pickRejectedBook(origin, trace, candidates)
		if replay == nil && trace != nil {
			replay = replayRejectedDecision(trace.envelope, origin, trace.rejectedProactive)
		}
		checkpoint := s.checkpointRejectedBook(origin, replay, nil)
		entry := s.captureRejectedBook(origin, 0, origin.SampleAt, origin.EntryDeadline)
		s.finishRejectedBookObservation(checkpoint, entry, replay)
	}()
}

func (s *candidateBookSampler) finishRejectedBookObservation(checkpoint string, entry *rejectedBookSample, replay *rejectedDecisionReplay) {
	var exit, followup *rejectedBookSample
	if entry != nil {
		folder := rejectedBookDirectory(entry.Origin)
		initial := rejectedBookResult(entry, nil, nil)
		alternative := rejectedReplayBookResult(entry, nil, nil, replay)
		if initial.Shares > 0 || alternative != nil && alternative.Shares > 0 {
			exit = s.rejectedExitObservation(folder, entry, rejectedBookHorizon)
			alternative = rejectedReplayBookResult(entry, exit, nil, replay)
			if retryRejectedExit(exit) || rejectedBookResult(entry, exit, nil).Status == "insufficient_exit_depth" ||
				alternative != nil && alternative.Status == "insufficient_exit_depth" {
				followup = s.rejectedExitObservation(folder, entry, rejectedFollowupHorizon)
			}
		}
	}
	if s.ctx.Err() != nil && checkpoint != "" {
		return
	}
	if entry == nil || s.recordRejectedBookOutcome(entry, exit, followup, replay) {
		removeRejectedBookCheckpoint(checkpoint)
	}
}

// Use the same rotating order, but prefer an independently reproduced buy
// over a candidate stopped by another gate. This runs before any book read.
func (s *candidateBookSampler) pickRejectedBook(fallback rejectedBookOrigin, trace *decisionCycleAudit, candidates []rankedRejectedBook) (rejectedBookOrigin, *rejectedDecisionReplay) {
	if trace == nil || len(candidates) == 0 {
		return fallback, nil
	}
	fallback.Selection = rejectedBookRotatingPick
	slices.SortStableFunc(candidates, func(a, b rankedRejectedBook) int { return strings.Compare(a.rank, b.rank) })
	until := time.Now().Add(rejectedBookReplayBudget)
	cycle := rejectedReplayCycle{envelope: trace.envelope, evidence: trace.rejectedProactive}
	var fallbackReplay *rejectedDecisionReplay
	for _, candidate := range candidates[:min(len(candidates), rejectedBookReplayLimit)] {
		at := time.Now()
		if s.ctx.Err() != nil || !at.Before(until) || !at.Before(fallback.EntryDeadline) {
			break
		}
		origin := candidate.origin
		if !origin.BarBegin.Equal(fallback.BarBegin) || !at.Before(origin.EntryDeadline) {
			continue
		}
		replay := cycle.replayDecision(origin)
		if origin.CandidateIndex == fallback.CandidateIndex {
			fallbackReplay = replay
		}
		at = time.Now()
		if replay != nil && replay.Status == rejectedReplayBuy && at.Before(until) && at.Before(origin.EntryDeadline) &&
			at.Add(rejectedBookHorizon).Before(origin.PhaseEnd) {
			origin.SampleAt, origin.Selection = at, rejectedBookReplayedBuy
			return origin, replay
		}
	}
	return fallback, fallbackReplay
}

func retryRejectedExit(exit *rejectedBookSample) bool {
	if exit == nil || exit.Book != nil {
		return false
	}
	switch exit.Status {
	case "read_failed", "sampler_busy", "deadline_elapsed":
		return true
	default:
		return false
	}
}

func (s *candidateBookSampler) awaitRejectedExit(entry *rejectedBookSample, horizon time.Duration) *rejectedBookSample {
	return s.awaitRejectedExitIn(rejectedBookDirectory(entry.Origin), entry, horizon)
}

func (s *candidateBookSampler) awaitRejectedExitIn(folder string, entry *rejectedBookSample, horizon time.Duration) *rejectedBookSample {
	origin := entry.Origin
	target := entry.Book.Document.ReceivedAt.Add(horizon)
	if !target.Before(origin.PhaseEnd) {
		return nil
	}
	timer := time.NewTimer(time.Until(target))
	defer timer.Stop()
	select {
	case <-s.ctx.Done():
		return nil
	case <-timer.C:
		return s.captureRejectedBookIn(folder, origin, horizon, target, origin.PhaseEnd)
	}
}

func (s *candidateBookSampler) readRejectedBook(ctx context.Context, ticker string) (broker.SandboxBookRead, error) {
	select {
	case <-ctx.Done():
		return broker.SandboxBookRead{}, errCandidateBookReadSlot
	case s.readSlot <- struct{}{}:
	}
	s.mu.Lock()
	if ctx.Err() != nil || s.candidateReads != 0 {
		s.mu.Unlock()
		<-s.readSlot
		return broker.SandboxBookRead{}, errCandidateBookReadSlot
	}
	readCtx, cancel := context.WithCancel(ctx)
	s.rejectedReadCancel = cancel
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.rejectedReadCancel = nil
		cancel()
		<-s.readSlot
		s.mu.Unlock()
	}()

	book, err := s.reader.SandboxBookContext(readCtx, ticker)
	if readErr := readCtx.Err(); readErr != nil {
		if ctx.Err() == nil {
			return broker.SandboxBookRead{}, errCandidateBookReadSlot
		}
		return broker.SandboxBookRead{}, readErr
	}
	return book, err
}

// A priority read or a temporary broker failure may clear before the window closes.
// Both paths share one retry at the original deadline.
func (s *candidateBookSampler) readRejectedBookWithRetry(ctx context.Context, ticker string) (broker.SandboxBookRead, error) {
	book, err := s.readRejectedBook(ctx, ticker)
	if err != errCandidateBookReadSlot {
		if ctx.Err() != nil || !transientBrokerReadError(err) {
			return book, err
		}
		wait := time.NewTimer(rejectedBookRetryDelay)
		defer wait.Stop()
		select {
		case <-ctx.Done():
			return broker.SandboxBookRead{}, ctx.Err()
		case <-wait.C:
		}
	}
	s.mu.Lock()
	ready := s.candidateReadDone
	s.mu.Unlock()
	if ready != nil {
		select {
		case <-ctx.Done():
			return broker.SandboxBookRead{}, errCandidateBookReadSlot
		case <-ready:
		}
	}
	return s.readRejectedBook(ctx, ticker)
}

func (s *candidateBookSampler) captureRejectedBook(origin rejectedBookOrigin, horizon time.Duration,
	target, until time.Time) *rejectedBookSample {
	return s.captureRejectedBookIn(rejectedBookDirectory(origin), origin, horizon, target, until)
}

func rejectedBookDirectory(origin rejectedBookOrigin) string {
	if rejectedBookSchemaFor(origin.Tag) == rejectedBookSchema {
		return "rejected-books"
	}
	return "rejected-filter-books"
}

func (s *candidateBookSampler) captureRejectedBookIn(folder string, origin rejectedBookOrigin, horizon time.Duration,
	target, until time.Time) *rejectedBookSample {
	if s.ctx.Err() != nil {
		return nil
	}
	status, issue, book := s.sampleBook(origin.Ticker, target, until, s.readRejectedBookWithRetry)
	if s.ctx.Err() != nil && book == nil {
		return nil
	}
	row := rejectedBookSample{Schema: rejectedBookSchemaFor(origin.Tag), Origin: origin, Horizon: int(horizon / time.Second),
		TargetAt: target, FinishedAt: time.Now(), Status: status, Issue: issue, Book: book}
	id := rejectedBookID(origin)
	name := id + "-" + strconv.Itoa(row.Horizon) + ".json"
	if err := saveCandidateBook(filepath.Join(filepath.Dir(s.dir), folder, name), row); err != nil {
		log.Printf("[rejected-book] %s %s: запись недоступна", origin.Cycle, origin.Ticker)
		return nil
	}
	return &row
}
