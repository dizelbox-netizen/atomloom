package portfoliorelease

import (
	"encoding/base64"
	"fmt"
	"slices"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/reconciliation"
)

// BuildPortfolioEvaluation derives a draft from a reconciled ledger and the
// original order-book tape. Origin attestation and signing are separate.
func BuildPortfolioEvaluation(ledgerJSON, tapeJSON []byte, definitionID, dataID string) (PortfolioEvaluation, error) {
	var ledger reconciliation.Export
	if !portfolioDigest(definitionID) || !portfolioDigest(dataID) ||
		len(ledgerJSON) == 0 || len(ledgerJSON) > PortfolioEvaluationMaxBytes || decodePortfolio(ledgerJSON, &ledger) != nil {
		return PortfolioEvaluation{}, fmt.Errorf("неверный формат денежного журнала или идентификаторов проверки")
	}
	if len(ledger.Opening.Positions) != 0 || len(ledger.Closing.Positions) != 0 || !ledger.Closing.At.After(ledger.Opening.At) {
		return PortfolioEvaluation{}, fmt.Errorf("нужен полный денежный портфель с явными границами наблюдения")
	}
	// A .json.gz input can be retained in the existing string field without
	// losing its bytes or changing how the independent review binds it.
	if len(tapeJSON) >= 2 && tapeJSON[0] == 0x1f && tapeJSON[1] == 0x8b {
		if base64.StdEncoding.EncodedLen(len(tapeJSON))+len(compressedMarketTapePrefix) > PortfolioEvaluationMaxBytes {
			return PortfolioEvaluation{}, fmt.Errorf("сжатый архив стакана превышает допустимый размер")
		}
		tapeJSON = []byte(compressedMarketTapePrefix + base64.StdEncoding.EncodeToString(tapeJSON))
	}
	books, index, err := decodeMarketBooks(tapeJSON, ledger.Opening.At, ledger.Closing.At)
	if err != nil {
		return PortfolioEvaluation{}, err
	}
	draft := PortfolioEvaluation{
		Schema: PortfolioEvaluationSchema, DefinitionSHA256: definitionID, DataSHA256: dataID,
		Ledger: ledger, MarketTape: string(tapeJSON), FillReferences: make(map[string]FillReference),
	}
	for _, op := range ledger.Operations {
		switch op.Kind {
		case "BUY", "SELL":
			book, ok := index.latest(op.Instrument, op.At)
			if !ok || op.At.Sub(book.at) > broker.TopOfBookBenchmarkMaxAge {
				return PortfolioEvaluation{}, fmt.Errorf("для исполнения %s нет последнего свежего стакана до сделки", op.ID)
			}
			bid, _ := book.bid.Float64()
			ask, _ := book.ask.Float64()
			draft.FillReferences[op.ID] = FillReference{At: book.at, Instrument: op.Instrument, Bid: bid, Ask: ask}
		case "FEE":
			// Fees are applied by the reconciler at their own timestamps.
		default:
			return PortfolioEvaluation{}, fmt.Errorf("денежный журнал содержит неторговую операцию")
		}
	}
	draft.Equity, err = buildMarketValuations(ledger, books, index)
	if err != nil {
		return PortfolioEvaluation{}, err
	}
	if _, err := draft.measure(ledger.Account); err != nil {
		return PortfolioEvaluation{}, err
	}
	return draft, nil
}

func buildMarketValuations(ledger reconciliation.Export, books []marketBook, index marketBookIndex) ([]PortfolioEquityMark, error) {
	stamps := map[time.Time]struct{}{ledger.Opening.At.UTC(): {}, ledger.Closing.At.UTC(): {}}
	for _, book := range books {
		stamps[book.received] = struct{}{}
	}
	for _, op := range ledger.Operations {
		stamps[op.At.UTC()] = struct{}{}
	}
	times := make([]time.Time, 0, len(stamps))
	for stamp := range stamps {
		times = append(times, stamp)
	}
	slices.SortFunc(times, time.Time.Compare)
	return reconciliation.BuildValuations(ledger, times, func(instrument string, at time.Time) (reconciliation.InstrumentMark, bool) {
		book, ok := index.latest(instrument, at)
		if !ok {
			return reconciliation.InstrumentMark{}, false
		}
		return reconciliation.InstrumentMark{At: book.at, Price: book.bid.FloatString(9)}, true
	})
}
