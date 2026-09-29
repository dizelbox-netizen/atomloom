// Пакет broker — абстракция «брокер» и реализация поверх официального SDK
// Т-Инвестиций (github.com/russianinvestments/invest-api-go-sdk).
//
// Вся логика работает с биржевыми тикерами рабочего списка (как в конфиге
// tradertip), а не с FIGI: перевод тикер -> FIGI/лот/шаг цены делает реализация,
// вызывающему коду (стратегия/движок/UI) это не нужно.
package broker

import (
	"errors"
	"math"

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
	Bid float64
	Ask float64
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

// Order — результат (или намерение) выставления заявки.
type Order struct {
	ID     string  `json:"id"`
	Ticker string  `json:"ticker"`
	IsBuy  bool    `json:"isBuy"`
	Shares int     `json:"shares"`
	Price  float64 `json:"price"`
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
	Status       string
	FilledShares int
	Price        float64 // средняя цена одной штуки по исполненному объему
}

// DetailedOrderStatus — опциональное расширение Broker: расширенный статус с
// исполненным количеством и средней ценой. Если брокер его реализует, движок может
// корректно учитывать последовательные частичные исполнения.
type DetailedOrderBroker interface {
	OrderState(orderID string) (*OrderState, error)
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

// fillPriceFromOrderState извлекает цену исполнения ОДНОЙ бумаги из состояния заявки.
// ExecutedOrderPrice — ОБЩАЯ стоимость исполненных лотов (в рублях), поэтому делим её
// на число исполненных акций shares. Если shares неизвестен (≤0), возвращаем 0 и
// полагаемся на InitialSecurityPrice (цена за единицу лимитной заявки). Раньше код
// трактовал ExecutedOrderPrice как цену за единицу — это давало exitPrice = номинал
// сделки и вздувало P/L в qty× раз (см. trades data: продажа 58000×0.478 давала 27724).
func fillPriceFromOrderState(state *pb.OrderState, shares int) float64 {
	if state == nil {
		return 0
	}
	if p := moneyToFloat(state.ExecutedOrderPrice, "rub"); p > 0 {
		if shares > 0 {
			return p / float64(shares)
		}
		return 0
	}
	return moneyToFloat(state.InitialSecurityPrice, "rub")
}

// fillPriceFromPostOrderUnit извлекает цену исполнения ОДНОЙ акции из ответа на
// размещение заявки. Предпочитает InitialSecurityPrice — в пути чтения OrderState/
// WorkingOrders он трактуется однозначно как ЦЕНА ЗА 1 АКЦИЮ (без деления; см.
// fillPriceFromOrderState). Трактовать ExecutedOrderPrice делением на shares опасно:
// в реальных ответах он бывает то ОБЩЕЙ стоимостью (делить верно), то уже ценой за
// бумагу — для заказа qty>1 деление даёт РОВНО долю лимита (PHOR 5043→2521.5,
// LKOH 23.09 5429→2715.75 — оба qty=2), уводя P/L в фантомный минус при плоском
// ходе цены. Поэтому делим на shares только в запасном пути, когда per-unit
// InitialSecurityPrice недоступен.
func fillPriceFromPostOrderUnit(pr *pb.PostOrderResponse, executedShares int) float64 {
	if pr == nil || executedShares <= 0 {
		return 0
	}
	if p := moneyToFloat(pr.InitialSecurityPrice, "rub"); p > 0 {
		return p
	}
	if p := moneyToFloat(pr.ExecutedOrderPrice, "rub"); p > 0 {
		return p / float64(executedShares)
	}
	return 0
}

// fillPriceFromPostOrder извлекает цену исполнения одной бумаги из ответа на
// размещение заявки. В отличие от OrderState, здесь возможен частичный филл,
// поэтому нельзя использовать InitialSecurityPrice как факт исполнения.
// ExecutedOrderPrice — общая стоимость исполненных лотов: делим на shares (акций).
func fillPriceFromPostOrder(resp *investgo.PostOrderResponse, shares int) float64 {
	if resp == nil || resp.PostOrderResponse == nil {
		return 0
	}
	pr := resp.PostOrderResponse
	if p := moneyToFloat(pr.ExecutedOrderPrice, "rub"); p > 0 {
		if shares > 0 {
			return p / float64(shares)
		}
		return 0
	}
	return 0
}
