package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"tradertip/internal/researchstore"
)

const (
	rejectedBreadthBookDirectory = "rejected-breadth-books"
	rejectedBreadthOutcomeSchema = "sandbox-rejected-breadth-outcome-v1"
)

type rankedRejectedBook struct {
	rank   string
	origin rejectedBookOrigin
}

type rejectedBreadthOutcome struct {
	Schema       string                  `json:"schema"`
	SecondFilter string                  `json:"secondFilter"`
	FirstReplay  *rejectedDecisionReplay `json:"firstReplay"`
	PairReplay   *rejectedDecisionReplay `json:"pairReplay"`
	Outcome      rejectedBookOutcome     `json:"outcome"`
}

// Observe one verified buying decision from the pair per M5. This selection
// has its own archive and is excluded from single-filter threshold training.
func (s *candidateBookSampler) enqueueRejectedBreadth(candidates []rankedRejectedBook, trace *decisionCycleAudit) {
	bar := candidates[0].origin.BarBegin.Unix()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil || bar <= s.lastBreadthBar || s.breadthPending >= rejectedBookPendingLimit {
		return
	}
	s.lastBreadthBar = bar
	s.runRejectedBreadth(func() { s.observeRejectedBreadth(candidates, trace) })
}

// The caller holds the shared sampler lock.
func (s *candidateBookSampler) runRejectedBreadth(observe func()) {
	s.breadthPending++
	s.jobs.Add(1)
	go func() {
		defer s.jobs.Done()
		defer func() {
			s.mu.Lock()
			s.breadthPending--
			s.mu.Unlock()
		}()
		observe()
	}()
}

func (s *candidateBookSampler) observeRejectedBreadth(candidates []rankedRejectedBook, trace *decisionCycleAudit) {
	until := time.Now().Add(rejectedBookReplayBudget)
	cycle := rejectedReplayCycle{envelope: trace.envelope, evidence: trace.rejectedProactive}
	slices.SortFunc(candidates, func(a, b rankedRejectedBook) int { return strings.Compare(a.rank, b.rank) })
	for _, candidate := range candidates[:min(len(candidates), rejectedBookReplayLimit)] {
		if s.ctx.Err() != nil || !time.Now().Before(until) {
			return
		}
		origin := candidate.origin
		if !time.Now().Before(origin.EntryDeadline) {
			continue
		}
		first, pair := cycle.breadthPair(origin)
		if pair == nil {
			continue
		}
		origin.SampleAt = time.Now()
		if !origin.SampleAt.Before(until) || !origin.SampleAt.Before(origin.EntryDeadline) ||
			!origin.SampleAt.Add(rejectedBookHorizon).Before(origin.PhaseEnd) {
			continue
		}
		s.captureRejectedBreadth(origin, first, pair)
		return
	}
}

func (s *candidateBookSampler) captureRejectedBreadth(origin rejectedBookOrigin, first, pair *rejectedDecisionReplay) {
	checkpoint := s.checkpointRejectedBook(origin, pair, first)
	entry := s.captureRejectedBookIn(rejectedBreadthBookDirectory, origin, 0, origin.SampleAt, origin.EntryDeadline)
	s.finishRejectedBreadth(checkpoint, entry, first, pair)
}

func (s *candidateBookSampler) finishRejectedBreadth(checkpoint string, entry *rejectedBookSample, first, pair *rejectedDecisionReplay) {
	if s.ctx.Err() != nil {
		return
	}
	if entry == nil {
		removeRejectedBookCheckpoint(checkpoint)
		return
	}
	const folder = rejectedBreadthBookDirectory
	origin := entry.Origin
	path := filepath.Join(filepath.Dir(s.dir), folder, rejectedBookID(origin)+".json")
	var row rejectedBreadthOutcome
	err := readRejectedBookEvidence(path, &row)
	if errors.Is(err, os.ErrNotExist) {
		out := priceRejectedBook(entry, nil, nil, pair.BuyLimit, pair.Shares)
		if out.Shares > 0 {
			exit := s.rejectedExitObservation(folder, entry, rejectedBookHorizon)
			out = priceRejectedBook(entry, exit, nil, pair.BuyLimit, pair.Shares)
			if retryRejectedExit(exit) || out.Status == "insufficient_exit_depth" {
				followup := s.rejectedExitObservation(folder, entry, rejectedFollowupHorizon)
				out = priceRejectedBook(entry, exit, followup, pair.BuyLimit, pair.Shares)
			}
		}
		if s.ctx.Err() != nil {
			return
		}
		row = rejectedBreadthOutcome{Schema: rejectedBreadthOutcomeSchema, SecondFilter: rejectedBreadthRule,
			FirstReplay: first, PairReplay: pair, Outcome: out}
		err = saveCandidateBook(path, row)
	}
	if err != nil || !validRejectedBreadthOutcome(row) || row.Outcome.Origin != origin ||
		*row.FirstReplay != *first || *row.PairReplay != *pair || row.Outcome.EntrySHA256 != rejectedReceiptHash(entry) ||
		!s.recordRejectedBreadth(row) {
		log.Printf("[rejected-breadth-book] %s %s: исход не подтверждён", origin.Cycle, origin.Ticker)
		return
	}
	removeRejectedBookCheckpoint(checkpoint)
}

func validRejectedBreadthReplays(origin rejectedBookOrigin, first, pair *rejectedDecisionReplay) bool {
	return (origin.Tag == "обороты" || origin.Tag == "min-score") &&
		first != nil && first.Status == rejectedReplayBlocked && first.Shares == 0 && first.BuyLimit == 0 &&
		strings.HasPrefix(first.NextReason, trendBreadthRefusalPrefix) &&
		pair != nil && pair.Status == rejectedReplayBuy && pair.Shares > 0 && pair.BuyLimit > 0 && fillNumber(pair.BuyLimit)
}

func validRejectedBreadthOutcome(row rejectedBreadthOutcome) bool {
	origin := row.Outcome.Origin
	return row.Schema == rejectedBreadthOutcomeSchema && row.SecondFilter == rejectedBreadthRule &&
		validRejectedBreadthReplays(origin, row.FirstReplay, row.PairReplay) &&
		decisionValidHash(origin.EnvelopeDigest) && decisionValidHash(origin.CodeID) && decisionValidHash(origin.VolumeReceiptID) &&
		row.Outcome.PriceModel == rejectedBookTickPricing &&
		row.Outcome.DecisionReplay == nil && row.Outcome.ReplayFill == nil &&
		row.Outcome.Shares >= 0 && row.Outcome.Shares <= row.PairReplay.Shares &&
		row.Outcome.ModeledBuyRub >= 0 && row.Outcome.ModeledBuyRub <= row.PairReplay.BuyLimit &&
		validRejectedLearningRow(row.Outcome)
}

func (s *candidateBookSampler) recordRejectedBreadth(row rejectedBreadthOutcome) bool {
	if s.breadthHistoryDir != "" {
		bar := row.Outcome.Origin.BarBegin
		path := filepath.Join(s.breadthHistoryDir, decisionAuditDate(bar), strconv.FormatInt(bar.Unix(), 10)+".json")
		raw, err := json.Marshal(row)
		if err != nil {
			return false
		}
		raw = append(raw, '\n')
		if err := researchstore.WriteNew(path, raw); err != nil {
			if !errors.Is(err, os.ErrExist) {
				return false
			}
			saved, err := researchstore.ReadFile(path, 32<<10)
			if err != nil || !bytes.Equal(saved, raw) {
				return false
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, known := range s.recentBreadth {
		if known.Outcome.ID == row.Outcome.ID {
			return true
		}
	}
	s.recentBreadth = append(s.recentBreadth, row)
	slices.SortFunc(s.recentBreadth, func(a, b rejectedBreadthOutcome) int {
		return b.Outcome.Origin.BarBegin.Compare(a.Outcome.Origin.BarBegin)
	})
	s.recentBreadth = s.recentBreadth[:min(len(s.recentBreadth), rejectedBookLimit)]
	return true
}

func (s *candidateBookSampler) loadRejectedBreadthHistory(now time.Time) {
	for offset := 0; offset < rejectedLearningLookbackDays && len(s.recentBreadth) < rejectedBookLimit; offset++ {
		day := decisionAuditDate(now.AddDate(0, 0, -offset))
		folder := filepath.Join(s.breadthHistoryDir, day)
		files, err := os.ReadDir(folder)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				log.Printf("[rejected-breadth-book] история %s недоступна: %v", day, err)
			}
			continue
		}
		for i := len(files) - 1; i >= 0 && len(s.recentBreadth) < rejectedBookLimit; i-- {
			name := files[i].Name()
			stem, jsonFile := strings.CutSuffix(name, ".json")
			bar, err := strconv.ParseInt(stem, 10, 64)
			if !jsonFile || err != nil || bar <= 0 || bar%300 != 0 ||
				strconv.FormatInt(bar, 10) != stem || decisionAuditDate(time.Unix(bar, 0)) != day {
				continue
			}
			var row rejectedBreadthOutcome
			if err := readRejectedBookEvidence(filepath.Join(folder, name), &row); err != nil ||
				row.Outcome.Origin.BarBegin.Unix() != bar || row.Outcome.At.After(now) || !validRejectedBreadthOutcome(row) {
				log.Printf("[rejected-breadth-book] история %s не подтверждена", name)
				continue
			}
			s.lastBreadthBar = max(s.lastBreadthBar, bar)
			s.recentBreadth = append(s.recentBreadth, row)
		}
	}
}
