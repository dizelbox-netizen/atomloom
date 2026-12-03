package portfoliorelease

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/filljournal"
	"tradertip/internal/reconciliation"
	"tradertip/internal/risk"
)

const PortfolioEvaluationSchema = "tradertip-sandbox-portfolio-evaluation-v3"
const priceOnlyPortfolioEvaluationSchema = "tradertip-sandbox-portfolio-evaluation-v2"
const legacyPortfolioEvaluationSchema = "tradertip-sandbox-portfolio-evaluation-v1"
const PortfolioEvaluationMaxBytes = 8 << 20

// PortfolioEvaluation carries the independent reviewer's inputs for one
// cash-funded run. MarketTape retains the source request, response and clocks
// for the prices. The reviewer attests the archive's origin and coverage.
type PortfolioEvaluation struct {
	Schema           string                    `json:"schema"`
	DefinitionSHA256 string                    `json:"definitionSHA256"`
	DataSHA256       string                    `json:"dataSHA256"`
	Ledger           reconciliation.Export     `json:"ledger"`
	Equity           []PortfolioEquityMark     `json:"equity,omitempty"`
	FillReferences   map[string]FillReference  `json:"fillReferences"` // operation ID -> reference quote
	MarketTape       string                    `json:"marketTape,omitempty"`
	EntryOrders      []broker.EvidenceDocument `json:"entryOrders,omitempty"`
	RecomputeEquity  bool                      `json:"recomputeEquity,omitempty"`
}

type PortfolioEquityMark = reconciliation.EquityMark

type FillReference struct {
	At         time.Time `json:"at"`
	Instrument string    `json:"instrument"`
	Bid        float64   `json:"bid"`
	Ask        float64   `json:"ask"`
}

type PortfolioPeriod struct {
	Period string  `json:"period"`
	PnL    float64 `json:"pnl"`
}

type PortfolioPerformance struct {
	ValuationBasis       string                   `json:"valuationBasis"`
	MarketTapeSHA256     string                   `json:"marketTapeSHA256,omitempty"`
	MarketCoverage       *PortfolioMarketCoverage `json:"marketCoverage,omitempty"`
	From                 time.Time                `json:"from"`
	Until                time.Time                `json:"until"`
	InitialEquity        float64                  `json:"initialEquity"`
	FinalEquity          float64                  `json:"finalEquity"`
	NetPnL               float64                  `json:"netPnL"`
	Return               float64                  `json:"return"`
	AnnualizedReturn     float64                  `json:"annualizedReturn"`
	MaxDrawdown          float64                  `json:"maxDrawdown"`
	Commission           float64                  `json:"commission"`
	Spread               float64                  `json:"spread"`
	Slippage             float64                  `json:"slippage"`
	TradingCosts         float64                  `json:"tradingCosts"`
	Fills                int                      `json:"fills"`
	AcceptedEntriesByDay map[string]int           `json:"acceptedEntriesByDay,omitempty"`
	WorstDay             PortfolioPeriod          `json:"worstDay"`
	WorstMonth           PortfolioPeriod          `json:"worstMonth"`
}

func (e PortfolioEvaluation) measure(account string) (PortfolioPerformance, error) {
	var p PortfolioPerformance
	x := e.Ledger
	if (e.Schema != PortfolioEvaluationSchema && e.Schema != priceOnlyPortfolioEvaluationSchema && e.Schema != legacyPortfolioEvaluationSchema) || x.Account != account || len(e.Equity) < 3 || len(e.Equity) > 200000 ||
		len(x.Opening.Positions) != 0 || len(x.Closing.Positions) != 0 {
		return p, fmt.Errorf("нужен полный денежный портфель с явными границами наблюдения")
	}
	var reconciled reconciliation.Report
	var err error
	if e.Schema != legacyPortfolioEvaluationSchema {
		reconciled, err = reconciliation.CheckWithValuations(x, e.Equity)
		p.ValuationBasis = "cash_and_position_prices"
	} else {
		reconciled, err = reconciliation.Check(x)
		p.ValuationBasis = "reported_equity"
	}
	if err != nil {
		return p, fmt.Errorf("не сошлась сверка торгового журнала и оценок капитала: %w", err)
	}
	if reconciled.Status != "EXPORT_CONSISTENT" {
		return p, fmt.Errorf("исполнения, комиссии, деньги или позиции в отчёте не сходятся")
	}
	if len(e.EntryOrders) != 0 {
		p.AcceptedEntriesByDay, err = e.entryOrderCounts()
		if err != nil {
			return p, err
		}
	}
	p.From, p.Until = x.Opening.At, x.Closing.At
	if e.Schema == PortfolioEvaluationSchema {
		p.MarketCoverage = &PortfolioMarketCoverage{}
		if err := e.verifyMarketTape(p.MarketCoverage); err != nil {
			return p, err
		}
		p.ValuationBasis = "retained_order_book_bid"
		p.MarketTapeSHA256 = portfolioMarketTapeID(e.MarketTape)
	} else if e.MarketTape != "" {
		return p, fmt.Errorf("рыночный архив требует новую версию финансового отчёта")
	}
	p.InitialEquity, _ = strconv.ParseFloat(x.Opening.Cash, 64) // validated by reconciliation.Check
	p.FinalEquity, _ = strconv.ParseFloat(x.Closing.Cash, 64)
	if p.InitialEquity <= 0 || p.FinalEquity <= 0 {
		return p, fmt.Errorf("начальный и конечный капитал должны быть положительными")
	}
	first, last := e.Equity[0], e.Equity[len(e.Equity)-1]
	if !first.At.Equal(p.From) || !last.At.Equal(p.Until) || !filljournal.SameAmount(first.Equity, p.InitialEquity) ||
		!filljournal.SameAmount(last.Equity, p.FinalEquity) || !filljournal.SameAmount(e.Equity[len(e.Equity)-2].Equity, p.FinalEquity) {
		return p, fmt.Errorf("границы ряда капитала расходятся с денежным журналом")
	}
	markTimes := make(map[time.Time]bool, len(e.Equity))
	sessions := make([]PortfolioEquityMark, 0)
	peak := p.InitialEquity
	for i, point := range e.Equity {
		if !filljournal.Finite(point.Equity) || point.Equity <= 0 || i > 0 && !point.At.After(e.Equity[i-1].At) {
			return p, fmt.Errorf("некорректное время или значение в ряду капитала")
		}
		peak = math.Max(peak, point.Equity)
		p.MaxDrawdown = math.Max(p.MaxDrawdown, 1-point.Equity/peak)
		markTimes[point.At.UTC()] = true
		if i == 0 || i == len(e.Equity)-1 {
			continue // accounting boundaries are not market observations
		}
		day := point.At.In(risk.MSK).Format(time.DateOnly)
		if n := len(sessions); n > 0 && sessions[n-1].At.In(risk.MSK).Format(time.DateOnly) == day {
			sessions[n-1] = point
		} else {
			sessions = append(sessions, point)
		}
	}
	for _, op := range x.Operations {
		if !markTimes[op.At.UTC()] {
			return p, fmt.Errorf("в ряду капитала пропущено денежное событие")
		}
		switch op.Kind {
		case "FEE":
			if op.OrderID == "" {
				return p, fmt.Errorf("комиссия не привязана к поручению")
			}
			amount, _ := strconv.ParseFloat(op.CashDelta, 64)
			p.Commission -= amount
		case "BUY", "SELL":
			ref, ok := e.FillReferences[op.ID]
			if !ok || ref.Instrument != op.Instrument || ref.At.Before(p.From) || ref.At.After(op.At) ||
				ref.Bid <= 0 || ref.Ask < ref.Bid || !filljournal.Finite(ref.Bid) || !filljournal.Finite(ref.Ask) {
				return p, fmt.Errorf("для исполнения нет исходных bid и ask на допустимое время")
			}
			price, _ := strconv.ParseFloat(op.Price, 64)
			spread, slippage := execution.BookCosts(ref.Bid, ref.Ask, price, float64(op.Quantity), op.Kind == "BUY")
			p.Fills++
			p.Spread += spread
			p.Slippage += slippage
		default:
			return p, fmt.Errorf("денежный журнал содержит неторговую операцию")
		}
	}
	p.TradingCosts = p.Commission + p.Spread + p.Slippage
	if p.Fills == 0 || p.Fills != len(e.FillReferences) || !filljournal.Finite(p.TradingCosts) {
		return p, fmt.Errorf("нужны сверенные сделки и полный расчёт торговых издержек")
	}
	p.NetPnL = p.FinalEquity - p.InitialEquity
	p.Return = p.NetPnL / p.InitialEquity
	p.AnnualizedReturn = math.Expm1(math.Log1p(p.Return) * (365.25 * 24) / p.Until.Sub(p.From).Hours())
	if !filljournal.Finite(p.AnnualizedReturn) {
		return p, fmt.Errorf("годовой пересчёт за этот период не определён")
	}
	sessionStart, monthStart := p.InitialEquity, p.InitialEquity
	for i, close := range sessions {
		day := close.At.In(risk.MSK).Format(time.DateOnly)
		daily := close.Equity - sessionStart
		if i == 0 || daily < p.WorstDay.PnL {
			p.WorstDay = PortfolioPeriod{Period: day, PnL: daily}
		}
		sessionStart = close.Equity
		month := day[:7]
		if i+1 == len(sessions) || sessions[i+1].At.In(risk.MSK).Format("2006-01") != month {
			monthly := close.Equity - monthStart
			if p.WorstMonth.Period == "" || monthly < p.WorstMonth.PnL {
				p.WorstMonth = PortfolioPeriod{Period: month, PnL: monthly}
			}
			monthStart = close.Equity
		}
	}
	return p, nil
}

// MarshalPortfolioEvaluation omits derived valuations when the explicit report
// is too large. The original archive and ledger remain in the signed payload.
func MarshalPortfolioEvaluation(e PortfolioEvaluation) ([]byte, error) {
	raw, err := json.Marshal(e)
	if err != nil {
		return nil, err
	}
	if len(raw) >= PortfolioEvaluationMaxBytes && e.Schema == PortfolioEvaluationSchema && strings.HasPrefix(e.MarketTape, compressedMarketTapePrefix) {
		e.Equity, e.RecomputeEquity = nil, true
		raw, err = json.Marshal(e)
		if err != nil {
			return nil, err
		}
	}
	if len(raw) >= PortfolioEvaluationMaxBytes {
		return nil, fmt.Errorf("финансовый отчёт превышает допустимый размер")
	}
	return raw, nil
}

func readPortfolioEvaluation(raw []byte) (PortfolioEvaluation, error) {
	var e PortfolioEvaluation
	if len(raw) == 0 || len(raw) > PortfolioEvaluationMaxBytes || decodePortfolio(raw, &e) != nil || !portfolioDigest(e.DefinitionSHA256) || !portfolioDigest(e.DataSHA256) {
		return PortfolioEvaluation{}, fmt.Errorf("неверный формат отчёта или идентификаторов проверки")
	}
	if e.RecomputeEquity {
		if e.Schema != PortfolioEvaluationSchema || e.Equity != nil || !strings.HasPrefix(e.MarketTape, compressedMarketTapePrefix) {
			return PortfolioEvaluation{}, fmt.Errorf("для восстановления капитала нужен один сжатый исходный архив без готового ряда")
		}
		books, index, err := decodeMarketBooks([]byte(e.MarketTape), e.Ledger.Opening.At, e.Ledger.Closing.At)
		if err != nil {
			return PortfolioEvaluation{}, err
		}
		e.Equity, err = buildMarketValuations(e.Ledger, books, index)
		if err != nil {
			return PortfolioEvaluation{}, err
		}
		e.RecomputeEquity = false
	}
	return e, nil
}

// MeasurePortfolioEvaluation recomputes the review figures offline without a
// signature, selected profile, broker connection or execution authorization.
func MeasurePortfolioEvaluation(raw []byte) (PortfolioPerformance, error) {
	e, err := readPortfolioEvaluation(raw)
	if err != nil {
		return PortfolioPerformance{}, err
	}
	return e.measure(e.Ledger.Account)
}

func (e PortfolioEvaluation) verify(review PortfolioReview, account string) (PortfolioPerformance, error) {
	if e.Schema != PortfolioEvaluationSchema {
		return PortfolioPerformance{}, fmt.Errorf("для допуска нужен отчёт с проверяемыми ценами открытых позиций и ответами стакана")
	}
	if e.DefinitionSHA256 != review.DefinitionSHA256 || e.DataSHA256 != review.DataSHA256 || portfolioMarketTapeID(e.MarketTape) != review.MarketTapeSHA256 {
		return PortfolioPerformance{}, fmt.Errorf("отчёт не связан с проверяемыми данными и настройками")
	}
	p, err := e.measure(account)
	if err != nil {
		return PortfolioPerformance{}, err
	}
	if p.MarketCoverage.StalePositionPrices > 0 {
		return PortfolioPerformance{}, fmt.Errorf("в ряду капитала есть устаревшие цены открытых позиций, предел свежести %g с", broker.TopOfBookBenchmarkMaxAge.Seconds())
	}
	if p.MarketCoverage.UnpricedPositionSeconds > 0 {
		return PortfolioPerformance{}, fmt.Errorf("открытая позиция была без свежего стакана суммарно %g с, предел свежести %g с",
			p.MarketCoverage.UnpricedPositionSeconds, broker.TopOfBookBenchmarkMaxAge.Seconds())
	}
	if !p.From.Equal(review.EvaluationStart) || !p.Until.Equal(review.EvaluationEnd) || p.NetPnL <= 0 ||
		!filljournal.SameAmount(p.InitialEquity, review.InitialEquity) || !filljournal.SameAmount(p.FinalEquity, review.FinalEquity) ||
		!filljournal.SameAmount(p.TradingCosts, review.Costs) || math.Abs(p.MaxDrawdown-review.MaxDrawdown) > 1e-10 {
		return PortfolioPerformance{}, fmt.Errorf("подписанные показатели не совпадают с пересчётом портфеля")
	}
	return p, nil
}
