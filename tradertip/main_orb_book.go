package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/researchstore"
	"tradertip/internal/risk"
)

const orbBookSchema = "sandbox-orb-entry-book-v1"

type sandboxORBBook struct {
	Schema        string                  `json:"schema"`
	ObservationID string                  `json:"observationId"`
	FinishedAt    time.Time               `json:"finishedAt"`
	Status        string                  `json:"status"`
	Book          *broker.SandboxBookRead `json:"book,omitempty"`
}

type sandboxORBBookView struct {
	Status     string     `json:"status"`
	Bid        float64    `json:"bidRub,omitempty"`
	Ask        float64    `json:"askRub,omitempty"`
	BidLots    int64      `json:"bidLots,omitempty"`
	AskLots    int64      `json:"askLots,omitempty"`
	LotSize    int        `json:"lotSize,omitempty"`
	SpreadBP   float64    `json:"spreadBP,omitempty"`
	ReceivedAt *time.Time `json:"receivedAt,omitempty"`
}

func orbBookDevelopmentDay(at time.Time) bool {
	day := at.In(risk.MSK)
	date := day.Format(time.DateOnly)
	return date >= "2026-11-30" && date <= "2026-12-25" && day.Weekday() != time.Saturday && day.Weekday() != time.Sunday
}

func orbBookDeadline(doc sandboxORBObservation, phaseEnd time.Time) time.Time {
	end := doc.DecisionAt.Add(candidateBookTimeout)
	if nextMinute := doc.Through.Add(time.Minute); nextMinute.Before(end) {
		end = nextMinute
	}
	if phaseEnd.Before(end) {
		end = phaseEnd
	}
	return end
}

func (r sandboxORBBook) view(doc sandboxORBObservation, id string, phaseEnd time.Time) sandboxORBBookView {
	invalid := sandboxORBBookView{Status: "invalid_receipt"}
	if r.Schema != orbBookSchema || r.ObservationID != id || r.FinishedAt.Before(doc.DecisionAt) ||
		!orbBookDevelopmentDay(doc.Through) || !orbHasBuy(doc.Signals) {
		return invalid
	}
	if r.Book == nil {
		switch r.Status {
		case "read_failed", "deadline_elapsed", "invalid_receipt":
			return sandboxORBBookView{Status: r.Status}
		default:
			return invalid
		}
	}
	book := r.Book
	received := book.Document.ReceivedAt
	quote, ok := verifyORBBook(book, doc.Ticker, doc.DecisionAt, orbBookDeadline(doc, phaseEnd), r.FinishedAt)
	if r.Status != "received" || !ok {
		return invalid
	}
	return sandboxORBBookView{Status: r.Status, Bid: quote.Bid, Ask: quote.Ask, BidLots: quote.Book.BidLots,
		AskLots: quote.Book.AskLots, LotSize: quote.Book.LotSize,
		SpreadBP: (quote.Ask - quote.Bid) * 20000 / (quote.Bid + quote.Ask), ReceivedAt: &received}
}

func verifyORBBook(book *broker.SandboxBookRead, ticker string, target, deadline, finished time.Time) (broker.Quote, bool) {
	if book == nil || book.Ticker != ticker || book.Document.RequestedAt.Before(target) ||
		!book.Document.ReceivedAt.Before(deadline) || book.Document.ReceivedAt.After(finished) ||
		len(book.Document.Request)+len(book.Document.Response) > 16<<10 {
		return broker.Quote{}, false
	}
	quote, err := book.VerifiedQuote()
	return quote, err == nil
}

func readORBBook(ctx context.Context, reader researchSandboxBookReader, ticker string, budget time.Duration) (string, *broker.SandboxBookRead) {
	if budget <= 0 {
		return "deadline_elapsed", nil
	}
	read, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	book, err := reader.SandboxBookContext(read, ticker)
	if err != nil || read.Err() != nil {
		return "read_failed", nil
	}
	return "received", &book
}

func (f *sandboxORBFeed) recordEntryBook(ctx context.Context, doc sandboxORBObservation, id string, phaseEnd time.Time, clock func() time.Time) *sandboxORBBookView {
	if f.bookReader == nil || !orbBookDevelopmentDay(doc.Through) || !orbHasBuy(doc.Signals) || ctx.Err() != nil {
		return nil
	}
	row := sandboxORBBook{Schema: orbBookSchema, ObservationID: id}
	row.Status, row.Book = readORBBook(ctx, f.bookReader, doc.Ticker, orbBookDeadline(doc, phaseEnd).Sub(clock()))
	row.FinishedAt = clock().UTC()
	view := row.view(doc, id, phaseEnd)
	if view.Status != row.Status {
		row.Status, row.Book = view.Status, nil
	}
	raw, err := json.Marshal(row)
	if err != nil || researchstore.WriteNew(doc.path(f.journal)+".book", raw) != nil {
		return &sandboxORBBookView{Status: "archive_unavailable"}
	}
	return &view
}

func (f *sandboxORBFeed) archivedEntryBook(doc sandboxORBObservation, id string) *sandboxORBBookView {
	sample, _, err := loadORBEntryBook(doc.path(f.journal))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return &sandboxORBBookView{Status: "invalid_receipt"}
	}
	phase := doc.Calendar.closedObservation(doc.Ticker, doc.Through, doc.DecisionAt, doc.Through.Sub(doc.Open))
	view := sample.view(doc, id, phase.PhaseUntil)
	return &view
}

func loadORBEntryBook(path string) (sandboxORBBook, string, error) {
	var sample sandboxORBBook
	raw, err := researchstore.ReadFile(path+".book", 32<<10)
	if err != nil {
		return sample, "", err
	}
	if err := json.Unmarshal(raw, &sample); err != nil {
		return sample, "", err
	}
	canonical, err := json.Marshal(sample)
	if err != nil || !bytes.Equal(canonical, raw) {
		return sample, "", errors.New("invalid ORB entry book receipt")
	}
	return sample, researchstore.Hash(raw), nil
}
