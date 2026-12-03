// Пакет broker — абстракция «брокер» и реализация поверх официального SDK
// Т-Инвестиций (github.com/russianinvestments/invest-api-go-sdk).
//
// Вся логика работает с биржевыми тикерами рабочего списка (как в конфиге
// tradertip), а не с FIGI: перевод тикер -> FIGI/лот/шаг цены делает реализация,
// вызывающему коду (стратегия/движок/UI) это не нужно.
package broker

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/russianinvestments/invest-api-go-sdk/investgo"
	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
)

// Position — позиция в портфеле брокера в штуках бумаг (не лотов).
// Ticker — MOEX тикер из рабочего списка (см. Stock).
// Qty — знаковое количество: положительное = длинная позиция (владение),
// отрицательное = короткая позиция (шорт, заём бумаг для продажи без покрытия).
type Position struct {
	Ticker   string  `json:"ticker"`
	Qty      int     `json:"qty"`
	AvgPrice float64 `json:"avgPrice"` // средневзвешенная цена покупки
}

// Quote — лучшие цены спроса и предложения (уровень L1) по инструменту.
// Bid — лучшая цена покупки (какой максимум готовы заплатить покупатели),
// Ask — лучшая цена продажи (минимум, за который готовы продать).
type Quote struct {
	At   time.Time // exchange order-book timestamp; zero means unknown
	Bid  float64
	Ask  float64
	Book *TopOfBook `json:",omitempty"`
}

// ErrNoLiveQuote — брокер/инструмент не даёт живой котировки уровня L1
// (например, «бумажный» портфель или инструмент вне торговли). Движок в этом
// случае откатывается на расчётную цену из свечей.
var ErrNoLiveQuote = errors.New("живая котировка недоступна")

// Account — брокерский счёт.
type Account struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Статусы заявок, которые сообщает брокерский API. Совпадают с текстом,
// отображаемым в секции «Заявки и автоторговля» веб-интерфейса.
const (
	StatusFilled   = "исполнена"
	StatusWorking  = "в работе"
	StatusPartial  = "частично исполнена"
	StatusRejected = "отклонена"
)

const (
	OrderTypeLimit  = "limit"
	OrderTypeMarket = "market"
)

// Order — результат (или намерение) выставления заявки.
type Order struct {
	ReferencePriceConvention string   `json:"referencePriceConvention,omitempty"`
	QuantityConvention       string   `json:"quantityConvention,omitempty"` // explicit, validated Sandbox protocol correction
	FilledPrice              float64  `json:"filledPrice,omitempty"`        // cumulative executed unit price when Price is working limit
	Commission               *float64 `json:"commission,omitempty"`         // broker cumulative fee; nil = unknown
	ExecutionType            string   `json:"executionType,omitempty"`      // broker-confirmed type of a working order
	ID                       string   `json:"id"`
	Ticker                   string   `json:"ticker"`
	IsBuy                    bool     `json:"isBuy"`
	Shares                   int      `json:"shares"`
	Price                    float64  `json:"price"`
	// FilledShares — уже исполненный объём заявки. Для полной заявки равен Shares,
	// для частично исполненной меньше, для новой «в работе» равен 0. Движку он нужен,
	// чтобы не применить один и тот же филл дважды.
	FilledShares int `json:"filledShares,omitempty"`
	// Status — фактический статус заявки со стороны брокера: StatusWorking
	// (в работе на бирже) или StatusFilled (исполнена). Paper-брокер сразу
	// возвращает StatusFilled.
	Status string `json:"status,omitempty"`
}

// OrderState — расширенный статус ранее выставленной заявки. Не все брокеры умеют
// отдавать исполненный объём; движок использует реализацию через optional interface.
type OrderState struct {
	Commission   *float64 // broker cumulative fee for FilledShares; nil = unknown
	Status       string
	FilledShares int
	Price        float64 // средняя цена одной штуки по исполненному объему
}

func reportedCommission(v *pb.MoneyValue) *float64 {
	if v == nil || (v.Currency != "rub" && v.Currency != "RUB") {
		return nil
	}
	f := moneyToFloat(v, v.Currency)
	return &f
}

// DetailedOrderStatus — опциональное расширение Broker: расширенный статус с
// исполненным количеством и средней ценой. Если брокер его реализует, движок может
// корректно учитывать последовательные частичные исполнения.
type DetailedOrderBroker interface {
	OrderState(orderID string) (*OrderState, error)
}

// TradingAvailability supplies fresh instrument and order-type status for
// maintenance decisions. Submission still performs its own pretrade check.
type TradingAvailability interface {
	TradingAvailableContext(ctx context.Context, ticker string, market bool) error
}

// Ref — ссылка на бумагу рабочего списка с её тикером на Т-Инвестициях.
type Ref struct {
	Ticker  string // MOEX тикер (ключ во всех операциях)
	Tinkoff string // тикер на Т-Инвестициях (обычно совпадает с MOEX)
}

// Broker — минимальный контракт фондового брокера, которым пользуются
// автоторговый движок и статусная панель веб-интерфейса.
type Broker interface {
	// Name — имя реализации (paper | tinkoff).
	Name() string
	// Accounts — доступные счета.
	Accounts() ([]Account, error)
	// Positions — текущие позиции рабочего списка (ключ — MOEX тикер).
	Positions() ([]Position, error)
	// Balance — свободные рублёвые денежные средства.
	Balance() (float64, error)
	// Buy — заявка на покупку shares штук. limit<=0 — рыночная заявка,
	// иначе — лимитная по цене limit.
	Buy(ticker string, shares int, limit float64) (*Order, error)
	// Sell — заявка на продажу shares штук. limit — как в Buy.
	Sell(ticker string, shares int, limit float64) (*Order, error)
	// OrderStatus — актуальный статус заявки (StatusFilled/StatusWorking/…).
	// Возвращает текущее состояние ранее выставленной заявки по её биржевому
	// идентификатору.
	OrderStatus(orderID string) (string, error)
	// CancelOrder — отменяет ранее выставленную заявку по её биржевому id.
	CancelOrder(orderID string) error
	// WorkingOrders — список активных неисполненных заявок брокера по счёту
	// («в работе» и «частично исполнена») с MOEX-тикером. Shares — запрошенный
	// объем, FilledShares — уже исполненный объем. У бумажного брокера — пусто.
	// Нужен, чтобы при старте синхронизировать список заявок, учитывать остаток
	// резерва и не дублировать уже исполненные филлы.
	WorkingOrders() ([]Order, error)
	// Lot — размер лота бумаги в штуках (для расчёта количества заявки).
	// У бумажного брокера всегда 1.
	Lot(ticker string) int
	// Quote — живая котировка уровня L1 (лучшие bid/offer) по тикеру.
	// ErrNoLiveQuote — если инструмент/брокер живую котировку не даёт
	// (движок тогда использует расчётную цену из свечей).
	Quote(ticker string) (Quote, error)
}

// MarketOrders — брокер, который принимает цену 0 как рыночную заявку
// (ORDER_TYPE_MARKET). Т-Инвестиции (песочница и боевой контур) поддерживают это;
// бумажный брокер — нет (ему нужна положительная лимитная цена). Движок проверяет этот
// интерфейс, чтобы настоящий рыночный выход отправлять брокеру ценой 0, а НЕ лимиткой
// по запомненной цене (иначе на падающем рынке «рыночная» продажа не исполнялась бы).
type MarketOrders interface {
	MarketOrderSupported() bool
}

// moneyToFloat переводит MoneyValue (units + nano) в float64 рублей.
func moneyToFloat(m *pb.MoneyValue, currency string) float64 {
	if m == nil || m.Currency != currency {
		return 0
	}
	return float64(m.Units) + float64(m.Nano)/1e9
}

// quotationToFloat переводит Quotation (units + nano) в float64.
func quotationToFloat(q *pb.Quotation) float64 {
	if q == nil {
		return 0
	}
	return float64(q.Units) + float64(q.Nano)/1e9
}

// quotationOf строит Quotation из float64 цены.
func quotationOf(f float64) *pb.Quotation {
	if f <= 0 {
		return &pb.Quotation{}
	}
	units := int64(f)
	fraction := f - math.Floor(f)
	nano := int64(math.Round(fraction * 1e9))
	if nano >= 1e9 {
		units++
		nano -= 1e9
	}
	if nano < 0 {
		units--
		nano += 1e9
	}
	return &pb.Quotation{Units: units, Nano: int32(nano)}
}

// stepRound округляет цену до ближайшего кратного минимальному шагу цены —
// лимитная заявка с произвольной ценой может быть отклонена биржей.
func stepRound(f, minStep float64) float64 {
	if minStep <= 0 {
		return f
	}
	return math.Round(f/minStep) * minStep
}

// OrderState and PostOrderResponse use different units in SDK v1.40.1.
// Prefer execution stages (unit price weighted by lots). The OrderState total
// fallback divides by executed SHARES. InitialSecurityPrice is never a fill.
func fillPriceFromOrderState(state *pb.OrderState, shares int) float64 {
	if state == nil {
		return 0
	}
	var stageLots int64
	var stageNotional float64
	for _, stage := range state.Stages {
		if stage == nil || stage.Quantity <= 0 {
			continue
		}
		price := moneyToFloat(stage.Price, "rub")
		if price <= 0 {
			continue
		}
		stageLots += stage.Quantity
		stageNotional += price * float64(stage.Quantity)
	}
	if stageLots > 0 && stageLots == state.LotsExecuted {
		return stageNotional / float64(stageLots)
	}
	if p := moneyToFloat(state.ExecutedOrderPrice, "rub"); p > 0 {
		if shares > 0 {
			return p / float64(shares)
		}
		return 0
	}
	return 0
}

// PostOrderResponse.ExecutedOrderPrice is the executed average UNIT price
// (SDK proto/orders.pb.go), unlike OrderState's total. Do not divide it again
// or substitute the order's InitialSecurityPrice.
func fillPriceFromPostOrderUnit(pr *pb.PostOrderResponse, executedShares int) float64 {
	if pr == nil || executedShares <= 0 {
		return 0
	}
	return moneyToFloat(pr.ExecutedOrderPrice, "rub")
}

// fillPriceFromPostOrder unwraps the SDK response without changing units.
func fillPriceFromPostOrder(resp *investgo.PostOrderResponse, shares int) float64 {
	if resp == nil {
		return 0
	}
	return fillPriceFromPostOrderUnit(resp.PostOrderResponse, shares)
}
