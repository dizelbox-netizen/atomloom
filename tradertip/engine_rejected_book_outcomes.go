package main

import (
	"encoding/json"
	"errors"
	"log"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/marketmeta"
	"tradertip/internal/researchstore"
)

const (
	rejectedOutcomeSchema   = "sandbox-rejected-entry-outcome-v1"
	rejectedOutcomeLegacy   = "five-minute-book-max5000-min1000-fee5bp-slip3bp-v1"
	rejectedOutcomeRules    = "five-minute-book-max5000-min1000-fee5bp-slip3bp-limit-capped-v2"
	rejectedOutcomeFollow   = "two-exit-books-max5000-min1000-fee5bp-slip3bp-limit-capped-v3"
	rejectedOutcomeRetry    = "retry-exit-book-max5000-min1000-fee5bp-slip3bp-limit-capped-v4"
	rejectedBookTickPricing = "exchange_tick_v1"
	rejectedOutcomeCap      = 5000
	rejectedOutcomeMin      = 1000
	rejectedOutcomeFee      = .0005
	rejectedOutcomeSlip     = .0003
)

type rejectedBookOutcome struct {
	Schema         string                  `json:"schema"`
	Rules          string                  `json:"rules"`
	PriceModel     string                  `json:"priceModel,omitempty"`
	TickNanoRub    int64                   `json:"tickNanoRub,omitempty"`
	ID             string                  `json:"id"`
	Origin         rejectedBookOrigin      `json:"origin"`
	EntrySHA256    string                  `json:"entrySHA256"`
	ExitSHA256     string                  `json:"exitSHA256,omitempty"`
	FollowupSHA256 string                  `json:"followupSHA256,omitempty"`
	At             time.Time               `json:"at"`
	Status         string                  `json:"status"`
	EntryObserved  string                  `json:"entryObservation"`
	ExitObserved   string                  `json:"exitObservation,omitempty"`
	FollowupStatus string                  `json:"followupObservation,omitempty"`
	EntryIssue     string                  `json:"entryIssue,omitempty"`
	ExitIssue      string                  `json:"exitIssue,omitempty"`
	FollowupIssue  string                  `json:"followupIssue,omitempty"`
	ObservedAsk    float64                 `json:"observedAskRub,omitempty"`
	ModeledBuyRub  float64                 `json:"modeledBuyRub,omitempty"`
	Shares         int                     `json:"shares,omitempty"`
	EntryRub       float64                 `json:"entryPriceRub,omitempty"`
	ExitRub        float64                 `json:"exitPriceRub,omitempty"`
	FeeRub         float64                 `json:"commissionRub,omitempty"`
	NetRub         *float64                `json:"netRub,omitempty"`
	ExitProgress   *rejectedExitProgress   `json:"exitProgress,omitempty"`
	DecisionReplay *rejectedDecisionReplay `json:"decisionReplay,omitempty"`
	ReplayFill     *rejectedReplayFill     `json:"replayFill,omitempty"`
}

type rejectedReplayFill struct {
	Status        string                `json:"status"`
	ModeledBuyRub float64               `json:"modeledBuyRub,omitempty"`
	Shares        int                   `json:"shares,omitempty"`
	NetRub        *float64              `json:"netRub,omitempty"`
	ExitProgress  *rejectedExitProgress `json:"exitProgress,omitempty"`
}

type rejectedExitProgress struct {
	Remaining int                `json:"remainingShares"`
	Fills     []rejectedExitFill `json:"fills,omitempty"`
}

type rejectedExitFill struct {
	Horizon    int       `json:"horizonSeconds"`
	ObservedAt time.Time `json:"observedAt"`
	Shares     int       `json:"shares"`
	PriceRub   float64   `json:"priceRub"`
}

func (p *rejectedExitProgress) sell(row *rejectedBookSample, shares int, price float64) {
	if shares == 0 {
		return
	}
	p.Fills = append(p.Fills, rejectedExitFill{row.Horizon, row.Book.Document.ReceivedAt, shares, price})
	p.Remaining -= shares
}

func (o rejectedBookOutcome) reportedStatus() string {
	if o.Rules == rejectedOutcomeLegacy && o.Status == "entry_limit_exceeded" {
		if o.ObservedAsk <= 0 || !fillNumber(o.ObservedAsk) {
			return "entry_limit_unverified_legacy"
		}
		if o.ObservedAsk <= o.Origin.BuyLimit {
			return "exit_unobserved_legacy"
		}
	}
	return o.Status
}

func rejectedBookID(origin rejectedBookOrigin) string {
	return researchstore.Hash([]byte(origin.CycleEndDigest + ":" + strconv.Itoa(origin.CandidateIndex)))
}

func rejectedReceiptHash(row *rejectedBookSample) string {
	if row == nil {
		return ""
	}
	data, err := json.Marshal(row)
	if err != nil {
		return ""
	}
	return researchstore.Hash(append(data, '\n'))
}

func rejectedReceiptQuote(row *rejectedBookSample, horizon int, target, until time.Time) (broker.Quote, bool) {
	if row == nil || row.Book == nil || row.Status != "received" ||
		row.Schema != rejectedBookSchemaFor(row.Origin.Tag) || row.Book.Ticker != row.Origin.Ticker ||
		row.Horizon != horizon || !row.TargetAt.Equal(target) {
		return broker.Quote{}, false
	}
	d := row.Book.Document
	if d.RequestedAt.Before(target) || !d.ReceivedAt.Before(target.Add(candidateBookTimeout)) ||
		!d.ReceivedAt.Before(until) || d.ReceivedAt.After(row.FinishedAt) {
		return broker.Quote{}, false
	}
	q, err := row.Book.VerifiedQuote()
	return q, err == nil
}

// Scores independent signals under a fixed diagnostic size and cash control.
// It has no access to order mutations or the realized adaptive ledger.
func rejectedBookResult(entry, exit, followup *rejectedBookSample) rejectedBookOutcome {
	return priceRejectedBook(entry, exit, followup, entry.Origin.BuyLimit, 0)
}

func rejectedReplayBookResult(entry, exit, followup *rejectedBookSample, replay *rejectedDecisionReplay) *rejectedReplayFill {
	if replay == nil || replay.Status != rejectedReplayBuy {
		return nil
	}
	out := priceRejectedBook(entry, exit, followup, replay.BuyLimit, replay.Shares)
	return &rejectedReplayFill{Status: out.Status, ModeledBuyRub: out.ModeledBuyRub, Shares: out.Shares, NetRub: out.NetRub, ExitProgress: out.ExitProgress}
}

func priceRejectedBook(entry, exit, followup *rejectedBookSample, limit float64, shareLimit int) rejectedBookOutcome {
	origin := entry.Origin
	retry := retryRejectedExit(exit)
	out := rejectedBookOutcome{Schema: rejectedOutcomeSchema, Rules: rejectedOutcomeRules,
		ID: rejectedBookID(origin), Origin: origin, At: entry.FinishedAt,
		PriceModel:  rejectedBookTickPricing,
		EntrySHA256: rejectedReceiptHash(entry), ExitSHA256: rejectedReceiptHash(exit),
		Status: "entry_unavailable", EntryObserved: entry.Status, EntryIssue: entry.Issue}
	if exit != nil {
		out.At, out.ExitObserved, out.ExitIssue = exit.FinishedAt, exit.Status, exit.Issue
	}
	if followup != nil {
		out.Rules, out.At, out.FollowupStatus = rejectedOutcomeFollow, followup.FinishedAt, followup.Status
		out.FollowupIssue = followup.Issue
		if retry {
			out.Rules = rejectedOutcomeRetry
		}
		out.FollowupSHA256 = rejectedReceiptHash(followup)
	}
	if out.EntrySHA256 == "" || exit != nil && out.ExitSHA256 == "" ||
		followup != nil && (out.FollowupSHA256 == "" || exit == nil || followup.Origin != origin || !followup.FinishedAt.After(exit.FinishedAt)) ||
		!decisionValidHash(origin.CycleEndDigest) || !decisionValidHash(origin.EnvelopeDigest) ||
		!decisionValidHash(origin.CodeID) || !decisionValidHash(origin.VolumeReceiptID) || origin.CandidateIndex < 0 ||
		rejectedBookSchemaFor(origin.Tag) == "" || origin.Direction != "long" || origin.SampleAt.Before(origin.DecisionAt) ||
		origin.Tag != rejectedBookTag && !rejectedReasonMatches(origin.Tag, origin.Reason) ||
		origin.BuyLimit <= 0 || math.IsNaN(origin.BuyLimit) || math.IsInf(origin.BuyLimit, 0) {
		out.Status = "invalid_origin"
		return out
	}
	start, ok := rejectedReceiptQuote(entry, 0, origin.SampleAt, origin.EntryDeadline)
	if !ok {
		return out
	}
	out.ObservedAsk = start.Ask
	out.TickNanoRub = entry.Book.TickNanoRub
	tick := float64(out.TickNanoRub) / 1e9
	price, status := rejectedBuyOnTick(start.Ask, limit, tick)
	if status != "" {
		out.Status = status
		return out
	}
	out.ModeledBuyRub = price
	lot := float64(start.Book.LotSize)
	lots := math.Floor(rejectedOutcomeCap / (price * lot * (1 + rejectedOutcomeFee)))
	lots = math.Min(lots, float64(start.Book.AskLots))
	if shareLimit > 0 {
		lots = math.Min(lots, math.Floor(float64(shareLimit)/lot))
	}
	shares := lots * lot
	if shares < lot || shares > math.MaxInt32 || price*shares < rejectedOutcomeMin {
		out.Status = "insufficient_entry_size"
		return out
	}
	out.EntryRub, out.Shares = price, int(shares)
	out.ExitProgress = &rejectedExitProgress{Remaining: out.Shares}
	out.Status = "exit_unavailable"
	if exit == nil || exit.Origin != origin {
		return out
	}
	target := start.Book.ReceivedAt.Add(rejectedBookHorizon)
	var sold, exitPrice float64
	exchangeClock := start.At
	if !retry {
		end, ok := rejectedReceiptQuote(exit, int(rejectedBookHorizon/time.Second), target, origin.PhaseEnd)
		if !ok || !rejectedExitMatches(entry, exit, start, end, exchangeClock) {
			return out
		}
		exchangeClock = end.At
		var issue string
		exitPrice, issue = marketmeta.SyntheticAdversePriceOnTick(tick, end.Bid, 0, 0, rejectedOutcomeSlip, false)
		if issue != "" {
			return out
		}
		sold = math.Min(lots, float64(end.Book.BidLots))
		out.ExitProgress.sell(exit, int(sold*lot), exitPrice)
		out.Status = "insufficient_exit_depth"
	} else if exit.Schema != entry.Schema || exit.Horizon != int(rejectedBookHorizon/time.Second) ||
		!exit.TargetAt.Equal(target) || exit.FinishedAt.Before(target) {
		return out
	}
	if sold < lots {
		if followup == nil {
			return out
		}
		target := start.Book.ReceivedAt.Add(rejectedFollowupHorizon)
		later, ok := rejectedReceiptQuote(followup, int(rejectedFollowupHorizon/time.Second), target, origin.PhaseEnd)
		remaining := lots - sold
		if !ok || (retry && !exit.FinishedAt.Before(target)) ||
			!rejectedExitMatches(entry, followup, start, later, exchangeClock) {
			return out
		}
		laterPrice, issue := marketmeta.SyntheticAdversePriceOnTick(tick, later.Bid, 0, 0, rejectedOutcomeSlip, false)
		if issue != "" {
			out.Status = "exit_unavailable"
			return out
		}
		laterSold := math.Min(remaining, float64(later.Book.BidLots))
		out.ExitProgress.sell(followup, int(laterSold*lot), laterPrice)
		if laterSold < remaining {
			out.Status = "insufficient_exit_depth"
			return out
		}
		exitPrice = (sold*exitPrice + remaining*laterPrice) / lots
	}
	fee := shares * (price + exitPrice) * rejectedOutcomeFee
	net := shares*(exitPrice-price) - fee
	if math.IsInf(net, 0) || math.IsNaN(net) {
		return out
	}
	out.ExitRub, out.FeeRub, out.NetRub = exitPrice, fee, &net
	out.Status = "closed"
	return out
}

func rejectedBuyOnTick(ask, limit, tick float64) (float64, string) {
	if limit < tick {
		return 0, "entry_limit_exceeded"
	}
	bound, err := broker.FloorPriceToTick(limit, tick)
	if err != nil {
		return 0, "entry_unavailable"
	}
	if ask > bound {
		return 0, "entry_limit_exceeded"
	}
	price, issue := marketmeta.SyntheticAdversePriceOnTick(tick, ask, 0, 0, rejectedOutcomeSlip, true)
	if issue != "" {
		return 0, "entry_unavailable"
	}
	return math.Min(price, bound), ""
}

func rejectedExitMatches(entry, exit *rejectedBookSample, start, end broker.Quote, after time.Time) bool {
	return start.Book.FIGI == end.Book.FIGI && start.Book.InstrumentUID == end.Book.InstrumentUID &&
		start.Book.LotSize == end.Book.LotSize && entry.Book.TickNanoRub == exit.Book.TickNanoRub && end.At.After(after)
}

func (s *candidateBookSampler) recordRejectedBookOutcome(entry, exit, followup *rejectedBookSample, replay *rejectedDecisionReplay) bool {
	if entry == nil {
		return false
	}
	out := rejectedBookResult(entry, exit, followup)
	out.DecisionReplay = replay
	out.ReplayFill = rejectedReplayBookResult(entry, exit, followup, replay)
	path := filepath.Join(filepath.Dir(s.dir), "rejected-books", "outcomes", out.ID+".json")
	if err := saveCandidateBook(path, out); err != nil {
		var previous rejectedBookOutcome
		if !errors.Is(err, os.ErrExist) || readRejectedBookEvidence(path, &previous) != nil ||
			previous.ID != out.ID || previous.EntrySHA256 != out.EntrySHA256 ||
			previous.ExitSHA256 != out.ExitSHA256 || previous.FollowupSHA256 != out.FollowupSHA256 {
			log.Printf("[rejected-book] %s %s: исход недоступен", out.Origin.Cycle, out.Origin.Ticker)
			return false
		}
		return s.rejectedLearning.record(previous)
	}
	learned := s.rejectedLearning.record(out)
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.recentRejected) >= rejectedBookLimit {
		copy(s.recentRejected, s.recentRejected[1:])
		s.recentRejected = s.recentRejected[:rejectedBookLimit-1]
	}
	s.recentRejected = append(s.recentRejected, out)
	return learned
}
