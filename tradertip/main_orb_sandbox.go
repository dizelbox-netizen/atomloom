package main

import (
	"context"
	"errors"
	"os"
	"slices"
	"sync"
	"time"

	"tradertip/internal/candlevolume"
	"tradertip/internal/moex"
	"tradertip/internal/openingrange"
	"tradertip/internal/researchstore"
	"tradertip/internal/sessionstrategy"
)

const (
	orbFirstReadDelay = 12 * time.Second
	orbRetryDelay     = 38 * time.Second
	orbReadTimeout    = 5 * time.Second
)

var sandboxORBTickers = [...]string{"SBER", "GAZP", "LKOH"}
var sandboxORBVariants = openingrange.Names()

type sandboxORBFeed struct {
	reader         sandboxCandleBatchReader
	bookReader     researchSandboxBookReader
	schedule       *runtimeSessionSchedule
	config         sessionstrategy.OpeningRangeConfig
	signalMinutes  int
	rules          []sandboxORBRule
	tickers        []string
	journal        string
	archive        *sandboxORBReceiptArchive
	archiveRead    sync.Mutex
	exitBooks      sync.WaitGroup
	prefixes       []orbCandlePrefix // one writer per ticker during a sweep
	mu             sync.RWMutex
	sampledThrough time.Time
	rows           []sandboxORBRow
}

type sandboxORBRule struct {
	id, definitionID string
	evaluator        *openingrange.Rule
}

type orbCandlePrefix struct {
	open, through, observedAt  time.Time
	codeID, policyID, recordID string
	lastReceipt, evidenceID    string
	receipts                   []string
	observationID              string
	archivedSignals            []sandboxORBSignal
	entryBook                  *sandboxORBBookView
	candles                    []moex.Candle
}

type sandboxORBRow struct {
	Ticker        string              `json:"ticker"`
	Status        string              `json:"status"`
	Expected      int                 `json:"expected"`
	Confirmed     int                 `json:"confirmed"`
	Through       *time.Time          `json:"through,omitempty"`
	ObservedAt    *time.Time          `json:"observedAt,omitempty"`
	LastReceipt   string              `json:"lastReceipt,omitempty"`
	EvidenceID    string              `json:"evidenceID,omitempty"`
	ObservationID string              `json:"observationID,omitempty"`
	Signals       []sandboxORBSignal  `json:"signals,omitempty"`
	EntryBook     *sandboxORBBookView `json:"entryBook,omitempty"`
	recordID      string
}

type sandboxORBSignal struct {
	Variant      string `json:"variant"`
	DefinitionID string `json:"definitionID"`
	Buy          bool   `json:"buy"`
	Reason       string `json:"reason"`
}

func newSandboxORBFeed(source CandleSource, schedule *runtimeSessionSchedule, stocks []Stock, journal string) *sandboxORBFeed {
	sandbox, ok := source.(*sandboxTradingCandles)
	if !ok || sandbox == nil || schedule == nil {
		return nil
	}
	reader, ok := sandbox.intraday.(sandboxCandleBatchReader)
	if !ok || !decisionNonNil(reader) {
		return nil
	}
	f := &sandboxORBFeed{reader: reader, schedule: schedule, journal: journal,
		config: sessionstrategy.DefaultOpeningRangeConfig(), signalMinutes: openingrange.ReviewedSignalMinutes}
	for _, ticker := range sandboxORBTickers {
		if slices.ContainsFunc(stocks, func(stock Stock) bool { return stock.Ticker == ticker }) {
			f.tickers = append(f.tickers, ticker)
		}
	}
	if len(f.tickers) == 0 {
		return nil
	}
	f.rules = sandboxORBRules(f.config)
	if len(f.rules) != len(sandboxORBVariants) {
		return nil
	}
	f.prefixes = make([]orbCandlePrefix, len(f.tickers))
	return f
}

func sandboxORBRules(config sessionstrategy.OpeningRangeConfig) []sandboxORBRule {
	var rules []sandboxORBRule
	for _, variant := range sandboxORBVariants {
		cfg, _ := config.ForVariant(variant)
		rule, err := openingrange.New(cfg)
		if err != nil {
			return nil
		}
		definition, err := rule.ResearchDefinition()
		if err != nil {
			return nil
		}
		rules = append(rules, sandboxORBRule{variant, researchstore.Hash(definition), rule})
	}
	return rules
}

func sandboxORBSignals(rules []sandboxORBRule, candles []moex.Candle, signalMinutes int) []sandboxORBSignal {
	signals := make([]sandboxORBSignal, 0, len(rules))
	for _, rule := range rules {
		var signal openingrange.Decision
		if signalMinutes == openingrange.ReviewedSignalMinutes {
			signal = rule.evaluator.EvaluateClosedMinutes(candles)
		} else {
			signal = rule.evaluator.EvaluateClosed(candles, 1)
		}
		signals = append(signals, sandboxORBSignal{rule.id, rule.definitionID, signal.Buy, signal.Reason})
	}
	return signals
}

func (f *sandboxORBFeed) observationSchema() string {
	if f.signalMinutes == openingrange.ReviewedSignalMinutes {
		return orbObservationM5Schema
	}
	return orbObservationSchema
}

func orbHasBuy(signals []sandboxORBSignal) bool {
	return slices.ContainsFunc(signals, func(signal sandboxORBSignal) bool { return signal.Buy })
}

func (f *sandboxORBFeed) observationWindow(at time.Time) (open, firstClose, lastClose time.Time) {
	day := behaviorMidnight(at)
	open = day.Add(time.Duration(f.config.SessionStartMinute) * time.Minute)
	firstClose = open.Add(time.Duration(f.config.RangeMinutes) * time.Minute)
	lastClose = day.Add(time.Duration(f.config.LastEntryMinute) * time.Minute)
	return
}

func (f *sandboxORBFeed) nextObservation(now time.Time) time.Time {
	_, first, last := f.observationWindow(now)
	step := time.Duration(orbSignalMinutes(f.observationSchema())) * time.Minute
	closeAt := now.Truncate(step)
	switch {
	case now.Before(first.Add(orbFirstReadDelay)):
		return first.Add(orbFirstReadDelay)
	case closeAt.After(last):
		return first.AddDate(0, 0, 1).Add(orbFirstReadDelay)
	case now.Before(closeAt.Add(orbFirstReadDelay)):
		return closeAt.Add(orbFirstReadDelay)
	case now.Before(closeAt.Add(orbRetryDelay)):
		return closeAt.Add(orbRetryDelay)
	case closeAt.Before(last):
		return closeAt.Add(step + orbFirstReadDelay)
	default:
		return first.AddDate(0, 0, 1).Add(orbFirstReadDelay)
	}
}

func (f *sandboxORBFeed) start(parent context.Context) func() {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer f.exitBooks.Wait()
		for _, entry := range f.pendingExitBooks(ctx, time.Now()) {
			f.enqueueExitBook(ctx, entry)
		}
		for ctx.Err() == nil {
			f.observe(ctx, time.Now)
			if !waitTradeUntil(ctx, f.nextObservation(time.Now())) {
				return
			}
		}
	}()
	return func() { cancel(); <-done }
}

func (f *sandboxORBFeed) observe(ctx context.Context, clock func() time.Time) {
	at := clock()
	open, first, last := f.observationWindow(at)
	through := at.Truncate(time.Minute)
	step := time.Duration(orbSignalMinutes(f.observationSchema())) * time.Minute
	if !through.Equal(through.Truncate(step)) || through.Before(first) || through.After(last) || at.Before(through.Add(orbFirstReadDelay)) {
		return
	}
	rows := make([]sandboxORBRow, len(f.tickers))
	var workers sync.WaitGroup
	for i, ticker := range f.tickers {
		workers.Add(1)
		go func(i int, ticker string) {
			defer workers.Done()
			rows[i] = f.observeTicker(ctx, &f.prefixes[i], ticker, open, through, at, clock)
		}(i, ticker)
	}
	workers.Wait()
	if ctx.Err() == nil {
		f.mu.Lock()
		f.sampledThrough = through
		f.rows = rows
		f.mu.Unlock()
	}
}

func (f *sandboxORBFeed) observeTicker(ctx context.Context, prefix *orbCandlePrefix, ticker string,
	open, through, at time.Time, clock func() time.Time) sandboxORBRow {
	schema := f.observationSchema()
	row := sandboxORBRow{Ticker: ticker, Expected: int(through.Sub(open) / time.Minute), Status: "calendar_unconfirmed"}
	phase := f.schedule.closedObservation(ticker, through, at, through.Sub(open))
	if !phase.Allowed || !at.Before(phase.PhaseUntil) {
		return row
	}
	if !prefix.open.Equal(open) || prefix.recordID != phase.RecordID || prefix.through.After(through) {
		*prefix = orbCandlePrefix{}
	}
	if len(prefix.candles) == 0 && f.archive != nil && f.journal != "" {
		if err := f.restoreArchivedMinute(ctx, prefix, ticker, open, through, at, phase.RecordID); err != nil {
			row.Status = "minute_evidence_unavailable"
			return row
		}
	}
	if !prefix.through.Equal(through) {
		from := open
		if len(prefix.candles) > 0 {
			from = prefix.through.Add(-time.Minute) // verify the seam on every append
		}
		budget := orbReadTimeout
		if remaining := through.Add(time.Minute).Sub(at); remaining < budget {
			budget = remaining
		}
		request, cancel := context.WithTimeout(ctx, budget)
		batch, err := f.reader.ReadBatch(request, ticker, 1, from, through)
		requestErr := request.Err()
		cancel()
		now := clock()
		checked := f.schedule.closedObservation(ticker, through, now, through.Sub(open))
		if !checked.Allowed || checked.RecordID != phase.RecordID || !now.Before(checked.PhaseUntil) {
			return row
		}
		row.Confirmed = len(prefix.candles)
		row.Status = "minute_source_unavailable"
		if err != nil || requestErr != nil {
			if reason := candleReadPriceIssue(err); reason != "" {
				row.Status = reason
			}
			return row
		}
		if !now.Before(through.Add(time.Minute)) {
			row.Status = "minute_observation_expired"
			return row
		}
		row.Status = prefix.append(batch, open, from, through, at, now, phase.RecordID, schema)
		if row.Status != "ready" {
			row.Confirmed = len(prefix.candles)
			return row
		}
	}
	row.Confirmed = len(prefix.candles)
	signals := sandboxORBSignals(f.rules, prefix.candles, orbSignalMinutes(schema))
	decidedAt := clock()
	if ctx.Err() != nil || decidedAt.Before(prefix.observedAt) || !decidedAt.Before(through.Add(time.Minute)) {
		row.Status = "minute_observation_expired"
		return row
	}
	phase, checkpoint := f.schedule.closedObservationCheckpoint(ticker, through, decidedAt, through.Sub(open))
	if !phase.Allowed || phase.RecordID != prefix.recordID || !decidedAt.Before(phase.PhaseUntil) {
		row.Status = "calendar_unconfirmed"
		return row
	}
	var published *sandboxORBObservation
	if prefix.observationID == "" && !slices.Equal(prefix.archivedSignals, signals) {
		doc := sandboxORBObservation{Schema: schema, Ticker: ticker,
			Open: open.UTC(), Through: through.UTC(), DecisionAt: decidedAt.UTC(),
			CalendarID: phase.CalendarID, RecordID: phase.RecordID, Calendar: checkpoint,
			CodeID: prefix.codeID, PolicyID: prefix.policyID, EvidenceID: prefix.evidenceID,
			ReceiptIDs: prefix.receipts, Signals: signals}
		id, err := doc.publish(f.journal)
		if err != nil {
			row.Status = "minute_evidence_unavailable"
			if errors.Is(err, os.ErrExist) {
				row.Status = "minute_signal_already_recorded"
			}
			return row
		}
		prefix.observationID = id
		prefix.archivedSignals = signals
		published = &doc
	}
	finished := clock()
	if ctx.Err() != nil || finished.Before(decidedAt) || !finished.Before(through.Add(time.Minute)) {
		row.Status = "minute_observation_expired"
		return row
	}
	latest := f.schedule.closedObservation(ticker, through, finished, through.Sub(open))
	if !latest.Allowed || latest.RecordID != phase.RecordID || !finished.Before(latest.PhaseUntil) {
		row.Status = "calendar_unconfirmed"
		return row
	}
	row.Status, row.Signals = "ready", signals
	closeAt, observedAt := prefix.through.UTC(), prefix.observedAt.UTC()
	row.Through, row.ObservedAt = &closeAt, &observedAt
	row.LastReceipt, row.EvidenceID = prefix.lastReceipt, prefix.evidenceID
	row.ObservationID = prefix.observationID
	row.recordID = prefix.recordID
	if published != nil {
		prefix.entryBook = f.recordEntryBook(ctx, *published, row.ObservationID, latest.PhaseUntil, clock)
		if f.archive != nil && prefix.entryBook != nil && prefix.entryBook.Status == "received" {
			path := published.path(f.journal)
			if entry, ok := openORBEntryBook(path, *published, row.ObservationID); ok {
				f.enqueueExitBook(ctx, entry)
			}
		}
	}
	row.EntryBook = prefix.entryBook
	return row
}

func (f *sandboxORBFeed) restoreArchivedMinute(ctx context.Context, prefix *orbCandlePrefix, ticker string,
	open, through, at time.Time, recordID string) error {
	schema := f.observationSchema()
	raw, err := researchstore.ReadFile(orbObservationPathForSchema(f.journal, ticker, through, schema), orbObservationMaxBytes)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	doc, err := decodeSandboxORBObservation(raw)
	if err != nil {
		return err
	}
	if orbSignalMinutes(doc.Schema) != orbSignalMinutes(schema) || doc.Ticker != ticker || !doc.Open.Equal(open) ||
		!doc.Through.Equal(through) || doc.DecisionAt.After(at) || doc.RecordID != recordID {
		return errors.New("ORB archive does not match the active observation")
	}
	budget := orbReadTimeout
	if remaining := through.Add(time.Minute).Sub(at); remaining < budget {
		budget = remaining
	}
	read, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	if err := f.archive.replay(read, doc, prefix); err != nil {
		return err
	}
	prefix.observationID = researchstore.Hash(raw)
	prefix.archivedSignals = doc.Signals
	prefix.entryBook = f.archivedEntryBook(doc, prefix.observationID)
	return nil
}

func (p *orbCandlePrefix) append(batch candlevolume.Batch, open, from, through, at, now time.Time, recordID, schema string) string {
	if batch.Schema != "sandbox-candle-volume-batch-v1" || batch.Environment != "SANDBOX" ||
		!decisionValidHash(batch.ReceiptID) || !decisionValidHash(batch.PolicyID) || !decisionValidHash(batch.CodeID) ||
		batch.ObservedAt.Before(at) || batch.ObservedAt.After(now) {
		return "minute_receipt_invalid"
	}
	if len(p.candles) > 0 && (batch.PolicyID != p.policyID || batch.CodeID != p.codeID) {
		*p = orbCandlePrefix{}
		return "minute_prefix_changed"
	}
	if len(batch.Candles) == 0 || len(batch.Candles) != int(through.Sub(from)/time.Minute) {
		return "minute_series_incomplete"
	}
	if moex.ShareVolumeIssue(batch.Candles) != "" {
		return "minute_volume_unconfirmed"
	}
	for i, bar := range batch.Candles {
		if !bar.Begin.Equal(from.Add(time.Duration(i) * time.Minute)) {
			return "minute_series_incomplete"
		}
		if bar.Volume == 0 && schema != orbObservationM5Schema {
			return "minute_volume_unconfirmed"
		}
	}
	start := 0
	if len(p.candles) > 0 {
		last, overlap := p.candles[len(p.candles)-1], batch.Candles[0]
		last.Begin, overlap.Begin = last.Begin.UTC(), overlap.Begin.UTC()
		if last != overlap {
			*p = orbCandlePrefix{}
			return "minute_prefix_changed"
		}
		start = 1
	}
	p.open, p.through, p.observedAt = open, through, batch.ObservedAt
	p.codeID, p.policyID, p.recordID = batch.CodeID, batch.PolicyID, recordID
	p.lastReceipt = batch.ReceiptID
	p.evidenceID = researchstore.Hash([]byte(p.evidenceID + ":" + recordID + ":" + batch.ReceiptID))
	p.receipts = append(p.receipts, batch.ReceiptID)
	p.observationID = ""
	p.entryBook = nil
	p.candles = append(p.candles, batch.Candles[start:]...)
	return "ready"
}
