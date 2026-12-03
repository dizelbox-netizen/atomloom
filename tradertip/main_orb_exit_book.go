package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/marketmeta"
	"tradertip/internal/researchstore"
	"tradertip/internal/sessioncalendar"
)

const (
	orbExitBookSchema   = "sandbox-orb-exit-book-v1"
	orbExitBookHorizon  = 5 * time.Minute
	orbBookCommission   = 0.0005
	orbBookSlippage     = 0.0005
	orbExitBookMaxBytes = orbObservationMaxBytes + (32 << 10)
)

type sandboxORBEntryBook struct {
	decision            sandboxORBObservation
	id, receiptID, path string
	book                broker.SandboxBookRead
	quote               broker.Quote
	target              time.Time
	entryPhase          sessioncalendar.Decision
}

type sandboxORBExitBook struct {
	Schema         string                  `json:"schema"`
	ObservationID  string                  `json:"observationId"`
	EntryReceiptID string                  `json:"entryReceiptId"`
	TargetAt       time.Time               `json:"targetAt"`
	SampleAt       time.Time               `json:"sampleAt"`
	FinishedAt     time.Time               `json:"finishedAt"`
	Calendar       *scheduleCheckpoint     `json:"calendar,omitempty"`
	Status         string                  `json:"status"`
	Book           *broker.SandboxBookRead `json:"book,omitempty"`
}

type sandboxORBExitBookView struct {
	Status     string     `json:"status"`
	TargetAt   time.Time  `json:"targetAt"`
	ReceivedAt *time.Time `json:"receivedAt,omitempty"`
	Bid        float64    `json:"bidRub,omitempty"`
	BidLots    int64      `json:"bidLots,omitempty"`
	Commission float64    `json:"commissionPerLotRub,omitempty"`
	Net        *float64   `json:"estimatedNetPerLotRub,omitempty"`
}

func openORBEntryBook(path string, doc sandboxORBObservation, id string) (sandboxORBEntryBook, bool) {
	entry, receiptID, err := loadORBEntryBook(path)
	if err != nil {
		return sandboxORBEntryBook{}, false
	}
	phase := doc.Calendar.closedObservation(doc.Ticker, doc.Through, doc.DecisionAt, doc.Through.Sub(doc.Open))
	if !phase.Allowed || entry.view(doc, id, phase.PhaseUntil).Status != "received" {
		return sandboxORBEntryBook{}, false
	}
	quote, err := entry.Book.VerifiedQuote()
	if err != nil {
		return sandboxORBEntryBook{}, false
	}
	return sandboxORBEntryBook{decision: doc, id: id, receiptID: receiptID, path: path, book: *entry.Book,
		quote: quote, target: entry.Book.Document.ReceivedAt.Add(orbExitBookHorizon), entryPhase: phase}, true
}

func (e sandboxORBEntryBook) exitPath() string { return e.path + ".exit5m" }

func (e sandboxORBEntryBook) deadline() time.Time {
	deadline := e.target.Add(candidateBookTimeout)
	if e.entryPhase.PhaseUntil.Before(deadline) {
		return e.entryPhase.PhaseUntil
	}
	return deadline
}

// An exchange publication may renew the same continuous phase with a new
// record ID. The exit still needs coverage of the original phase at its clock.
func (e sandboxORBEntryBook) confirmsExitPhase(phase sessioncalendar.Decision, at time.Time) bool {
	return phase.InContinuousPhase(at) && phase.PhaseFrom.Equal(e.entryPhase.PhaseFrom) &&
		phase.PhaseUntil.Equal(e.entryPhase.PhaseUntil)
}

func (r sandboxORBExitBook) view(e sandboxORBEntryBook) sandboxORBExitBookView {
	view := sandboxORBExitBookView{Status: "invalid_receipt", TargetAt: e.target}
	if r.Schema != orbExitBookSchema || r.ObservationID != e.id || r.EntryReceiptID != e.receiptID ||
		!r.TargetAt.Equal(e.target) || r.SampleAt.Before(e.target) || r.FinishedAt.Before(r.SampleAt) {
		return view
	}
	if r.Book == nil {
		switch r.Status {
		case "read_failed", "deadline_elapsed", "calendar_unconfirmed", "invalid_receipt":
			view.Status = r.Status
		}
		return view
	}
	if r.Status != "received" || r.Calendar == nil || r.Calendar.Calendar == nil {
		return view
	}
	through := e.target.Truncate(time.Minute)
	phase := r.Calendar.closedObservation(e.decision.Ticker, through, r.SampleAt, through.Sub(e.decision.Open))
	if !e.confirmsExitPhase(phase, r.SampleAt) {
		return view
	}
	deadline := earlierORBTime(e.deadline(), phase.PhaseUntil)
	quote, ok := verifyORBBook(r.Book, e.decision.Ticker, r.SampleAt, deadline, r.FinishedAt)
	if !ok || quote.Book.FIGI != e.quote.Book.FIGI || quote.Book.InstrumentUID != e.quote.Book.InstrumentUID ||
		r.Book.Lot != e.book.Lot || r.Book.TickNanoRub != e.book.TickNanoRub || !quote.At.After(e.quote.At) {
		return view
	}
	tick := float64(e.book.TickNanoRub) / 1e9
	buy, buyIssue := marketmeta.SyntheticAdversePriceOnTick(tick, e.quote.Ask, 0, 0, orbBookSlippage, true)
	sell, sellIssue := marketmeta.SyntheticAdversePriceOnTick(tick, quote.Bid, 0, 0, orbBookSlippage, false)
	if buyIssue != "" || sellIssue != "" {
		return view
	}
	view.Status, view.Bid, view.BidLots = r.Status, quote.Bid, quote.Book.BidLots
	received := r.Book.Document.ReceivedAt
	view.ReceivedAt = &received
	view.Commission = float64(e.book.Lot) * (buy + sell) * orbBookCommission
	net := float64(e.book.Lot)*(sell-buy) - view.Commission
	view.Net = &net
	return view
}

func (f *sandboxORBFeed) recordExitBook(ctx context.Context, entry sandboxORBEntryBook, clock func() time.Time) {
	at := clock().UTC()
	if ctx.Err() != nil || at.Before(entry.target) || !at.Before(entry.deadline()) {
		return
	}
	ticker, through := entry.decision.Ticker, entry.target.Truncate(time.Minute)
	step := through.Sub(entry.decision.Open)
	phase, calendar := f.schedule.closedObservationCheckpoint(ticker, through, at, step)
	row := sandboxORBExitBook{Schema: orbExitBookSchema, ObservationID: entry.id, EntryReceiptID: entry.receiptID,
		TargetAt: entry.target, SampleAt: at, Status: "calendar_unconfirmed"}
	if entry.confirmsExitPhase(phase, at) {
		row.Calendar = &calendar
		budget := earlierORBTime(entry.deadline(), phase.PhaseUntil).Sub(clock())
		row.Status, row.Book = readORBBook(ctx, f.bookReader, ticker, budget)
	}
	row.FinishedAt = clock().UTC()
	if ctx.Err() != nil {
		return
	}
	if row.Book != nil {
		latest := f.schedule.closedObservation(ticker, through, row.FinishedAt, step)
		if !entry.confirmsExitPhase(latest, row.FinishedAt) {
			row.Status, row.Book = "calendar_unconfirmed", nil
		}
	}
	if row.view(entry).Status != row.Status {
		row.Status, row.Book = "invalid_receipt", nil
	}
	if raw, err := json.Marshal(row); err == nil {
		_ = researchstore.WriteNew(entry.exitPath(), raw)
	}
}

func earlierORBTime(first, second time.Time) time.Time {
	if second.Before(first) {
		return second
	}
	return first
}

func (f *sandboxORBFeed) enqueueExitBook(ctx context.Context, entry sandboxORBEntryBook) {
	if f.bookReader == nil || !entry.target.Before(entry.deadline()) || !time.Now().Before(entry.deadline()) {
		return
	}
	if _, err := researchstore.ReadFile(entry.exitPath(), orbExitBookMaxBytes); !errors.Is(err, os.ErrNotExist) {
		return
	}
	f.exitBooks.Add(1)
	go func() {
		defer f.exitBooks.Done()
		if waitTradeUntil(ctx, entry.target) {
			f.recordExitBook(ctx, entry, time.Now)
		}
	}()
}

func (f *sandboxORBFeed) pendingExitBooks(ctx context.Context, at time.Time) []sandboxORBEntryBook {
	if f.bookReader == nil || f.archive == nil || !orbBookDevelopmentDay(at) {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, orbReadTimeout)
	defer cancel()
	var pending []sandboxORBEntryBook
	// The entry response precedes its next minute. One preceding minute can
	// still be due within the two-second read window at the minute boundary.
	minute := at.Truncate(time.Minute)
	first := minute.Add(-orbExitBookHorizon - time.Minute)
	for _, ticker := range f.tickers {
		for through := first; !through.After(minute); through = through.Add(time.Minute) {
			for _, schema := range []string{orbObservationSchema, orbObservationM5Schema} {
				if ctx.Err() != nil {
					return pending
				}
				if entry, ok := f.pendingORBExitBook(ctx, ticker, through, at, schema); ok {
					pending = append(pending, entry)
				}
			}
		}
	}
	return pending
}

func (f *sandboxORBFeed) pendingORBExitBook(ctx context.Context, ticker string, through, at time.Time, schema string) (sandboxORBEntryBook, bool) {
	path := orbObservationPathForSchema(f.journal, ticker, through, schema)
	if _, err := os.Lstat(path + ".book"); err != nil {
		return sandboxORBEntryBook{}, false
	}
	if _, err := os.Lstat(path + ".exit5m"); !errors.Is(err, os.ErrNotExist) {
		return sandboxORBEntryBook{}, false
	}
	raw, err := researchstore.ReadFile(path, orbObservationMaxBytes)
	if err != nil {
		return sandboxORBEntryBook{}, false
	}
	doc, err := decodeSandboxORBObservation(raw)
	if err != nil || orbSignalMinutes(doc.Schema) != orbSignalMinutes(schema) || doc.Ticker != ticker ||
		!doc.Through.Equal(through) || doc.DecisionAt.After(at) {
		return sandboxORBEntryBook{}, false
	}
	entry, ok := openORBEntryBook(path, doc, researchstore.Hash(raw))
	if !ok || !at.Before(entry.deadline()) {
		return sandboxORBEntryBook{}, false
	}
	checked, cancel := context.WithTimeout(ctx, entry.deadline().Sub(at))
	defer cancel()
	return entry, f.archive.replay(checked, doc, nil) == nil
}

func (f *sandboxORBFeed) archivedExitBook(doc sandboxORBObservation, id string, at time.Time) *sandboxORBExitBookView {
	path := doc.path(f.journal)
	entry, ok := openORBEntryBook(path, doc, id)
	if !ok {
		return nil
	}
	view := sandboxORBExitBookView{Status: "invalid_receipt", TargetAt: entry.target}
	if !entry.target.Before(entry.deadline()) {
		view.Status = "outside_phase"
		return &view
	}
	raw, err := researchstore.ReadFile(entry.exitPath(), orbExitBookMaxBytes)
	if errors.Is(err, os.ErrNotExist) {
		view.Status = "unobserved"
		if at.Before(entry.deadline()) {
			view.Status = "pending"
		}
		return &view
	}
	var sample sandboxORBExitBook
	if err == nil && json.Unmarshal(raw, &sample) == nil && !sample.FinishedAt.After(at) {
		if encoded, err := json.Marshal(sample); err == nil && bytes.Equal(encoded, raw) {
			view = sample.view(entry)
		}
	}
	return &view
}
