package broker

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"

	"github.com/google/uuid"
	"github.com/russianinvestments/invest-api-go-sdk/investgo"
	pb "github.com/russianinvestments/invest-api-go-sdk/proto"

	"tradertip/internal/datacenter"
)

// Эндпоинты Т-Инвестиций (см. https://tinkoff.github.io/investAPI/url_difference/).
const (
	EndpointSandbox = "sandbox-invest-public-api.tbank.ru:443"
	EndpointProd    = "invest-public-api.tinkoff.ru:443"
)

// Разовый пополнение песочницы виртуальными рублями на новый открытый счёт.
const sandboxPayInRub = 1_000_000

// TinkoffConfig — параметры подключения к Т-Инвестициям.
type TinkoffConfig struct {
	Token         string  // API-токен (никогда не хардкодить)
	Endpoint      string  // EndpointSandbox или EndpointProd
	AccountID     string  // пусто → авто-выбор/открытие счёта
	Watchlist     []Ref   // бумаги, которыми занимается движок
	FigiCache     string  // путь к файлу кэша figi→{figi,lot,step} (пусто → без кэша)
	FigiCacheSave bool    // перезаписывать кэш при изменении
	RPS           float64 // лимит запросов/сек к API (0 → без лимита). Защита от
	// burst при параллельной загрузке свечей по всему списку.
}

// Tinkoff — реализация Broker поверх официального SDK Т-Инвестиций.
type Tinkoff struct {
	sandbox bool
	accID   string

	client      *investgo.Client
	instruments *investgo.InstrumentsServiceClient
	orders      *investgo.OrdersServiceClient
	operations  *investgo.OperationsServiceClient
	sandboxSvc  *investgo.SandboxServiceClient
	marketData  *investgo.MarketDataServiceClient

	limiter *datacenter.RateLimiter // контроль RPS рыночных запросов (nil → нет)

	mu     sync.RWMutex
	figis  map[string]figiInfo
	byFigi map[string]string // figi -> MOEX тикер рабочего списка
	pairs  map[string]Ref    // MOEX тикер -> ссылка
}

type figiInfo struct {
	Figi     string  `json:"figi"`
	Lot      int     `json:"lot"`
	MinStep  float64 `json:"minStep"`
	Currency string  `json:"currency"`
}

// sdkLogger — минимальный Logger для investgo (пишет в стандартный лог).
type sdkLogger struct{}

func (sdkLogger) Infof(t string, a ...any)  { log.Printf("[tinkoff] "+t, a...) }
func (sdkLogger) Errorf(t string, a ...any) { log.Printf("[tinkoff] "+t, a...) }
func (sdkLogger) Fatalf(t string, a ...any) { log.Fatalf("[tinkoff] "+t, a...) }

// NewTinkoff создаёт подключение к Т-Инвестициям, резолвит FIGI для всего
// рабочего списка и выбирает/открывает счёт.
func NewTinkoff(ctx context.Context, cfg TinkoffConfig) (*Tinkoff, error) {
	if cfg.Token == "" {
		return nil, fmt.Errorf("токен Т-Инвестиций не задан (используйте --token или переменную окружения TINKOFF_TOKEN)")
	}
	if cfg.Endpoint == "" {
		cfg.Endpoint = EndpointSandbox
	}
	client, err := investgo.NewClient(ctx, investgo.Config{
		Token:     cfg.Token,
		EndPoint:  cfg.Endpoint,
		AppName:   "tradertip",
		AccountId: cfg.AccountID,
		// DisableResourceExhaustedRetry — быстрый отказ на троттлинге API. Штатный
		// ретрай SDK по Resource Exhausted ждёт retryInfo сервера (60 с и более) до
		// MaxRetries раз при lifetime-контексте без дедлайна: на давке API вызовы
		// копились горутинами (инцидент 16.10.2026: 1210 шт) и watchdog убивал
		// процесс за зависший цикл. Ошибку троттлинга возвращает движку — тот
		// повторит запрос в следующем цикле (собственный RPS-лимитер — первая линия).
		DisableResourceExhaustedRetry: true,
	}, sdkLogger{})
	if err != nil {
		return nil, fmt.Errorf("tinkoff: подключение: %w", err)
	}

	t := &Tinkoff{
		sandbox:     cfg.Endpoint == EndpointSandbox,
		figis:       map[string]figiInfo{},
		byFigi:      map[string]string{},
		pairs:       map[string]Ref{},
		client:      client,
		instruments: client.NewInstrumentsServiceClient(),
		orders:      client.NewOrdersServiceClient(),
		operations:  client.NewOperationsServiceClient(),
		sandboxSvc:  client.NewSandboxServiceClient(),
		marketData:  client.NewMarketDataServiceClient(),
	}
	if cfg.RPS > 0 {
		t.limiter = datacenter.NewRateLimiter(cfg.RPS)
	}
	for _, r := range cfg.Watchlist {
		t.pairs[r.Ticker] = r
	}

	// Кэш FIGI: загрузим известные, дозаполним отсутствующие.
	t.loadFigiCache(cfg.FigiCache)
	var missing []Ref
	for _, r := range cfg.Watchlist {
		if _, ok := t.figis[r.Ticker]; !ok {
			missing = append(missing, r)
		}
	}
	for _, r := range missing {
		info, err := t.resolveFigi(ctx, r)
		if err != nil {
			log.Printf("[tinkoff] не удалось определить FIGI для %s: %v", r.Ticker, err)
			continue
		}
		t.mu.Lock()
		t.figis[r.Ticker] = info
		t.byFigi[info.Figi] = r.Ticker
		t.mu.Unlock()
	}
	if cfg.FigiCacheSave {
		t.saveFigiCache(cfg.FigiCache)
	}

	// Счёт: если не задан — в песочнице открываем новый (с виртуальными деньгами),
	// в бою берём первый открытый.
	if cfg.AccountID == "" {
		if t.sandbox {
			// Песочница переживает рестарты: если счет уже есть, продолжаем в нем,
			// иначе каждый запуск создавал бы новый счет и новые виртуальные деньги.
			accs, accErr := t.accounts()
			switch {
			case accErr != nil:
				log.Printf("[tinkoff] список счетов песочницы: %v", accErr)
			case len(accs) > 0:
				t.accID = accs[0].ID
			}
			if t.accID == "" {
				resp, err := sdkCall("открытие счёта песочницы", t.sandboxSvc.OpenSandboxAccount)
				if err != nil {
					return nil, fmt.Errorf("tinkoff: открытие счёта песочницы: %w", err)
				}
				t.accID = resp.AccountId
				if _, err := sdkCall("пополнение песочницы", func() (*investgo.SandboxPayInResponse, error) {
					return t.sandboxSvc.SandboxPayIn(&investgo.SandboxPayInRequest{
						AccountId: t.accID,
						Currency:  "RUB",
						Unit:      sandboxPayInRub,
					})
				}); err != nil {
					log.Printf("[tinkoff] пополнение песочницы: %v", err)
				}
			}
		} else {
			accs, err := t.accounts()
			if err != nil {
				return nil, fmt.Errorf("tinkoff: список счетов: %w", err)
			}
			if len(accs) == 0 {
				return nil, fmt.Errorf("tinkoff: нет открытых счетов в боевом контуре")
			}
			t.accID = accs[0].ID
		}
	} else {
		t.accID = cfg.AccountID
	}
	return t, nil
}

func (t *Tinkoff) Name() string {
	if t.sandbox {
		return "tinkoff (песочница)"
	}
	return "tinkoff (боевой)"
}

// Live — работает ли подключение с реальным (боевым) счётом Т-Инвестиций,
// а не с песочницей. Используется при выборе источника данных по умолчанию.
func (t *Tinkoff) Live() bool { return !t.sandbox }

// SandboxTopUp пополняет виртуальный счёт ПЕСОЧНИЦЫ Т-Инвестиций (SandboxPayIn)
// на rub рублей — «добавить деньги на тестовый аккаунт». В боевом контуре
// недоступно: баланс там берётся из API счёта/переводов и меняется только брокером.
func (t *Tinkoff) SandboxTopUp(ctx context.Context, rub float64) error {
	if !t.sandbox {
		return fmt.Errorf("пополнение доступно только для песочницы Т-Инвестиций, а не боевого счёта")
	}
	if rub <= 0 {
		return fmt.Errorf("сумма пополнения должна быть положительной")
	}
	t.mu.RLock()
	acc := t.accID
	t.mu.RUnlock()
	if acc == "" {
		return fmt.Errorf("счёт песочницы не выбран")
	}
	// SandboxPayIn в текущей версии SDK не принимает context (используется глобальный таймаут).
	_, err := sdkCall("пополнение песочницы", func() (*investgo.SandboxPayInResponse, error) {
		return t.sandboxSvc.SandboxPayIn(&investgo.SandboxPayInRequest{
			AccountId: acc,
			Currency:  "RUB",
			Unit:      int64(rub),
		})
	})
	return err
}

// MarketOrderSupported — Т-Инвестиции (песочница и бой) принимают цену 0 как рыночную
// заявку (ORDER_TYPE_MARKET, см. trade(): limit<=0 → MARKET). Поэтому движок отправляет
// настоящий рыночный выход ценой 0, а не лимиткой по запомненной цене.
func (t *Tinkoff) MarketOrderSupported() bool { return true }

// waitRateLimit сериализует рыночные запросы к API под контроль RPS
// (token bucket). nil-лимитер — без ограничения.
func (t *Tinkoff) waitRateLimit(ctx context.Context) error {
	if t.limiter == nil {
		return nil
	}
	return t.limiter.Wait(ctx)
}

func (t *Tinkoff) accounts() ([]Account, error) {
	var resp *investgo.GetAccountsResponse
	var err error
	if t.sandbox {
		resp, err = sdkCall("список счетов песочницы", t.sandboxSvc.GetSandboxAccounts)
	} else {
		resp, err = sdkCall("список счетов", func() (*investgo.GetAccountsResponse, error) {
			return t.client.NewUsersServiceClient().GetAccounts(nil)
		})
	}
	if err != nil {
		return nil, err
	}
	out := make([]Account, 0, len(resp.Accounts))
	for _, a := range resp.Accounts {
		out = append(out, Account{ID: a.Id, Name: a.Name})
	}
	return out, nil
}

func (t *Tinkoff) Accounts() ([]Account, error) { return t.accounts() }

// resolveFigi определяет FIGI, лотность и шаг цены акции по её тикеру.
func (t *Tinkoff) resolveFigi(ctx context.Context, r Ref) (figiInfo, error) {
	// Справочник тоже внешнее API: при стартовой загрузке всего списка не должны
	// обходить настроенный RPS и ловить Resource Exhausted.
	if err := t.waitRateLimit(ctx); err != nil {
		return figiInfo{}, err
	}
	resp, err := sdkCall("справочник "+r.Tinkoff, func() (*investgo.ShareResponse, error) {
		return t.instruments.ShareByTicker(r.Tinkoff, "TQBR")
	})
	if err != nil {
		return figiInfo{}, err
	}
	s := resp.Instrument
	if s == nil {
		return figiInfo{}, fmt.Errorf("инструмент %s не найден", r.Tinkoff)
	}
	if s.Figi == "" || s.Lot <= 0 || s.MinPriceIncrement == nil || quotationToFloat(s.MinPriceIncrement) <= 0 {
		return figiInfo{}, fmt.Errorf("инструмент %s: пустой FIGI, некорректный лот (%d) или шаг цены", r.Tinkoff, s.Lot)
	}
	return figiInfo{
		Figi:     s.Figi,
		Lot:      int(s.Lot),
		MinStep:  quotationToFloat(s.MinPriceIncrement),
		Currency: s.Currency,
	}, nil
}

func (t *Tinkoff) figiFor(ticker string) (figiInfo, error) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	info, ok := t.figis[ticker]
	if !ok {
		return figiInfo{}, fmt.Errorf("FIGI для %s не определён (инструмент вне рабочего списка или не найден)", ticker)
	}
	return info, nil
}

// Positions возвращает позиции рабочего списка (MOEX тикер -> количество,
// средняя цена покупки).
func (t *Tinkoff) Positions() ([]Position, error) {
	pf, err := t.portfolio()
	if err != nil {
		return nil, err
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	var out []Position
	for _, p := range pf.Positions {
		ticker, ok := t.byFigi[p.Figi]
		if !ok {
			continue // бумага вне рабочего списка — пропускаем
		}
		qty := int(quotationToFloat(p.Quantity))
		if qty == 0 {
			continue // нулевых позиций не бывает
		}
		// qty может быть отрицательным — это короткая позиция (шорт): оставляем знак.
		avg := moneyToFloat(p.AveragePositionPrice, "rub")
		out = append(out, Position{Ticker: ticker, Qty: qty, AvgPrice: avg})
	}
	return out, nil
}

// Balance возвращает свободные рублёвые средства счёта.
func (t *Tinkoff) Balance() (float64, error) {
	pf, err := t.portfolio()
	if err != nil {
		return 0, err
	}
	return moneyToFloat(pf.TotalAmountCurrencies, "rub"), nil
}

func (t *Tinkoff) portfolio() (*investgo.PortfolioResponse, error) {
	if t.sandbox {
		return sdkCall("портфель песочницы", func() (*investgo.PortfolioResponse, error) {
			return t.sandboxSvc.GetSandboxPortfolio(t.accID, pb.PortfolioRequest_RUB)
		})
	}
	return sdkCall("портфель", func() (*investgo.PortfolioResponse, error) {
		return t.operations.GetPortfolio(t.accID, pb.PortfolioRequest_RUB)
	})
}

// Lot возвращает размер лота бумаги (0, если FIGI не определён).
func (t *Tinkoff) Lot(ticker string) int {
	info, err := t.figiFor(ticker)
	if err != nil {
		return 0
	}
	return info.Lot
}

// Quote возвращает живую котировку уровня L1 (лучшие bid/ask) по инструменту из
// биржевого стакана. Если FIGI не известен, стакан пуст или запрос упал — возвращает
// broker.ErrNoLiveQuote: движок тогда использует расчётную цену из свечей MOEX.
func (t *Tinkoff) Quote(ticker string) (Quote, error) {
	info, err := t.figiFor(ticker)
	if err != nil {
		return Quote{}, ErrNoLiveQuote
	}
	if err := t.waitRateLimit(context.Background()); err != nil {
		return Quote{}, ErrNoLiveQuote
	}
	ob, err := sdkCall("стакан "+ticker, func() (*investgo.GetOrderBookResponse, error) {
		return t.marketData.GetOrderBook(info.Figi, 1)
	})
	if err != nil {
		return Quote{}, ErrNoLiveQuote
	}
	q := Quote{}
	if len(ob.GetOrderBookResponse.GetAsks()) > 0 {
		q.Ask = quotationToFloat(ob.GetOrderBookResponse.GetAsks()[0].GetPrice())
	}
	if len(ob.GetOrderBookResponse.GetBids()) > 0 {
		q.Bid = quotationToFloat(ob.GetOrderBookResponse.GetBids()[0].GetPrice())
	}
	if q.Ask <= 0 || q.Bid <= 0 {
		return Quote{}, ErrNoLiveQuote
	}
	return q, nil
}

func (t *Tinkoff) Buy(ticker string, shares int, limit float64) (*Order, error) {
	return t.trade(ticker, shares, limit, true)
}

func (t *Tinkoff) Sell(ticker string, shares int, limit float64) (*Order, error) {
	return t.trade(ticker, shares, limit, false)
}

func (t *Tinkoff) trade(ticker string, shares int, limit float64, isBuy bool) (*Order, error) {
	if shares <= 0 {
		return nil, fmt.Errorf("tinkoff: неположительное количество %d", shares)
	}
	info, err := t.figiFor(ticker)
	if err != nil {
		return nil, err
	}
	lots := shares / info.Lot
	if lots <= 0 {
		return nil, fmt.Errorf("%s: %d шт меньше одного лота (%d шт)", ticker, shares, info.Lot)
	}
	dir := pb.OrderDirection_ORDER_DIRECTION_BUY
	op := "покупку"
	if !isBuy {
		dir = pb.OrderDirection_ORDER_DIRECTION_SELL
		op = "продажу"
	}
	orderType := pb.OrderType_ORDER_TYPE_MARKET
	var price *pb.Quotation
	if limit > 0 {
		orderType = pb.OrderType_ORDER_TYPE_LIMIT
		price = quotationOf(stepRound(limit, info.MinStep))
	}
	req := &investgo.PostOrderRequest{
		InstrumentId: info.Figi,
		Quantity:     int64(lots),
		Price:        price,
		Direction:    dir,
		AccountId:    t.accID,
		OrderType:    orderType,
		OrderId:      genOrderID(),
	}
	var resp *investgo.PostOrderResponse
	if t.sandbox {
		resp, err = sdkCall("заявка "+ticker, func() (*investgo.PostOrderResponse, error) {
			return t.sandboxSvc.PostSandboxOrder(req)
		})
	} else {
		resp, err = sdkCall("заявка "+ticker, func() (*investgo.PostOrderResponse, error) {
			return t.orders.PostOrder(req)
		})
	}
	if err != nil {
		return nil, fmt.Errorf("tinkoff: %s %d × %s: %w", op, lots, ticker, err)
	}
	orderID := ""
	priceFilled := 0.0
	st := StatusWorking
	// Для частичного исполнения в леджер должно попадать только исполненное
	// количество. Полный requested объём здесь приводил к фантомной позиции до
	// фактического филла.
	executedShares := 0
	if resp != nil && resp.PostOrderResponse != nil {
		pr := resp.PostOrderResponse
		orderID = pr.OrderId
		st = orderStatus(pr.ExecutionReportStatus)
		if st == StatusRejected {
			return nil, fmt.Errorf("tinkoff: заявка на %s %d × %s отклонена: %s", op, lots, ticker, pr.Message)
		}
		executedShares = int(pr.GetLotsExecuted()) * info.Lot
		// Цена исполнения за 1 акцию: предпочитаем per-unit InitialSecurityPrice —
		// деление ExecutedOrderPrice на shares для заказа qty>1 даёт РОВНО долю лимита
		// (PHOR 5043→2521.5, LKOH 23.09 5429→2715.75, оба qty=2) и фантомный −50% при
		// плоском ходе цены (см. fillPriceFromPostOrderUnit).
		priceFilled = fillPriceFromPostOrderUnit(pr, executedShares)
	}
	if priceFilled == 0 && limit > 0 && st == StatusWorking {
		priceFilled = limit
	}
	// Без биржевого OrderId заявку нельзя отслеживать и отменять. Лучше вернуть
	// ошибку, чем оставить на счете «невидимую» заявку для движка.
	if orderID == "" {
		return nil, fmt.Errorf("tinkoff: брокер не вернул OrderId для %s %d × %s", op, lots, ticker)
	}
	requestedShares := lots * info.Lot
	// Отслеживаем исходный объем заявки, а не только уже исполненную часть.
	// Если ответ API содержит частичный филл, позднее может исполниться остаток:
	// иначе PendingOrder.Shares == Filled сразу и остаток терялся при опросе.
	orderShares := requestedShares
	return &Order{
		ID: orderID, Ticker: ticker, IsBuy: isBuy,
		Shares: orderShares, FilledShares: executedShares,
		Price: priceFilled, Status: st,
	}, nil
}

// orderStatus переводит статус исполнения из протокола Т-Инвестиций в
// человекочитаемый текст, который показывается в секции «Заявки и автоторговля».
func orderStatus(es pb.OrderExecutionReportStatus) string {
	switch es {
	case pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_FILL:
		return StatusFilled
	case pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_PARTIALLYFILL:
		return StatusPartial
	case pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_REJECTED:
		return StatusRejected
	case pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_CANCELLED:
		return "отменена"
	default: // UNSPECIFIED / NEW
		return StatusWorking
	}
}

// getOrderStateResponse возвращает состояние заявки из правильного контура:
// заявки песочницы видны только sandbox-методом, а боевые — обычным orders.
func (t *Tinkoff) getOrderStateResponse(orderID string) (*investgo.GetOrderStateResponse, error) {
	if t.sandbox {
		return sdkCall("статус заявки "+orderID, func() (*investgo.GetOrderStateResponse, error) {
			return t.sandboxSvc.GetSandboxOrderState(t.accID, orderID)
		})
	}
	return sdkCall("статус заявки "+orderID, func() (*investgo.GetOrderStateResponse, error) {
		return t.orders.GetOrderState(t.accID, orderID, pb.PriceType_PRICE_TYPE_CURRENCY, nil)
	})
}

// OrderStatus — актуальный статус ранее выставленной заявки по её биржевому id.
func (t *Tinkoff) OrderStatus(orderID string) (string, error) {
	st, err := t.getOrderStateResponse(orderID)
	if err != nil {
		return "", fmt.Errorf("tinkoff: статус заявки %s: %w", orderID, err)
	}
	if st == nil || st.OrderState == nil {
		return StatusWorking, nil
	}
	return orderStatus(st.OrderState.ExecutionReportStatus), nil
}

// OrderState — расширенный статус заявки с фактически исполненным объемом и средней
// ценой филла. Движок использует его для корректного учета последовательных филлов.
func (t *Tinkoff) OrderState(orderID string) (*OrderState, error) {
	st, err := t.getOrderStateResponse(orderID)
	if err != nil {
		return nil, fmt.Errorf("tinkoff: статус заявки %s: %w", orderID, err)
	}
	if st == nil || st.OrderState == nil {
		return &OrderState{Status: StatusWorking}, nil
	}
	state := st.OrderState
	t.mu.RLock()
	ticker := t.byFigi[state.Figi]
	info := t.figis[ticker]
	t.mu.RUnlock()
	if ticker == "" || info.Lot <= 0 {
		return nil, fmt.Errorf("tinkoff: инструмент заявки %s вне рабочего списка (figi %s)", orderID, state.Figi)
	}
	filled := int(state.LotsExecuted) * info.Lot
	price := fillPriceFromOrderState(state, filled)
	return &OrderState{
		Status:       orderStatus(state.ExecutionReportStatus),
		FilledShares: filled,
		Price:        price,
	}, nil
}

// WorkingOrders возвращает активные неисполненные заявки брокера по счёту: для каждой —
// биржевой id, MOEX-тикер, направление, количество в штуках и цену. Используется при
// старте для синхронизации списка заявок и учёта зарезервированных средств. Заявки по
// инструментам вне рабочего списка (тикер не сопоставлен по FIGI) пропускаются.
func (t *Tinkoff) WorkingOrders() ([]Order, error) {
	var resp *investgo.GetOrdersResponse
	var err error
	if t.sandbox {
		resp, err = sdkCall("активные заявки", func() (*investgo.GetOrdersResponse, error) {
			return t.sandboxSvc.GetSandboxOrders(t.accID)
		})
	} else {
		resp, err = sdkCall("активные заявки", func() (*investgo.GetOrdersResponse, error) {
			return t.orders.GetOrders(t.accID, nil)
		})
	}
	if err != nil {
		return nil, fmt.Errorf("tinkoff: список активных заявок: %w", err)
	}
	if resp == nil || resp.GetOrdersResponse == nil {
		return nil, nil
	}
	var out []Order
	for _, st := range resp.GetOrdersResponse.Orders {
		if st == nil {
			continue
		}
		s := orderStatus(st.ExecutionReportStatus)
		if s != StatusWorking && s != StatusPartial {
			continue // (ещё) не исполненные
		}
		t.mu.RLock()
		ticker, ok := t.byFigi[st.Figi]
		info, infoOK := t.figis[ticker]
		t.mu.RUnlock()
		// Без корректного лота нельзя перевести Lots* в штуки; такая заявка вне
		// рабочего списка/кэша не должна искажать резервы и объемы.
		if !ok || !infoOK || info.Lot <= 0 {
			continue
		}
		remainingLots := st.LotsRequested - st.LotsExecuted
		if remainingLots <= 0 {
			continue
		}
		requested := int(st.LotsRequested) * info.Lot
		filled := int(st.LotsExecuted) * info.Lot
		// Цена за 1 штуку: из цены инструмента, иначе из полной суммы заявки.
		price := moneyToFloat(st.InitialSecurityPrice, "rub")
		if price <= 0 && requested > 0 {
			price = moneyToFloat(st.InitialOrderPrice, "rub") / float64(requested)
		}
		out = append(out, Order{
			ID: st.OrderId, Ticker: ticker, IsBuy: st.Direction == pb.OrderDirection_ORDER_DIRECTION_BUY,
			Shares: requested, FilledShares: filled, Price: price, Status: s,
		})
	}
	return out, nil
}

// CancelOrder отменяет ранее выставленную заявку по её биржевому id (тот же id и режим,
// что в OrderStatus). Для песочницы — свой вызов API.
func (t *Tinkoff) CancelOrder(orderID string) error {
	if t.sandbox {
		_, err := sdkCall("отмена заявки "+orderID, func() (*investgo.CancelOrderResponse, error) {
			return t.sandboxSvc.CancelSandboxOrder(t.accID, orderID)
		})
		if err != nil {
			return fmt.Errorf("tinkoff: отмена заявки %s: %w", orderID, err)
		}
		return nil
	}
	_, err := sdkCall("отмена заявки "+orderID, func() (*investgo.CancelOrderResponse, error) {
		return t.orders.CancelOrder(t.accID, orderID, nil)
	})
	if err != nil {
		return fmt.Errorf("tinkoff: отмена заявки %s: %w", orderID, err)
	}
	return nil
}

// loadFigiCache читает кэш FIGI из JSON-файла.
func (t *Tinkoff) loadFigiCache(path string) {
	if path == "" {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var cached map[string]figiInfo
	if err := json.Unmarshal(data, &cached); err != nil {
		return
	}
	t.mu.Lock()
	for ticker, info := range cached {
		if ticker == "" || info.Figi == "" || info.Lot <= 0 || info.MinStep <= 0 {
			continue
		}
		t.figis[ticker] = info
		t.byFigi[info.Figi] = ticker
	}
	t.mu.Unlock()
}

// saveFigiCache пишет кэш FIGI в JSON-файл.
func (t *Tinkoff) saveFigiCache(path string) {
	if path == "" {
		return
	}
	t.mu.RLock()
	m := make(map[string]figiInfo, len(t.figis))
	for k, v := range t.figis {
		m[k] = v
	}
	t.mu.RUnlock()
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		log.Printf("[tinkoff] сериализация кэша FIGI: %v", err)
		return
	}
	// Кэш читается на старте: пишем атомарно, чтобы прерванный запуск не оставил
	// поврежденный JSON и не сбросил весь справочник FIGI.
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		log.Printf("[tinkoff] каталог кэша FIGI %s: %v", path, err)
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		log.Printf("[tinkoff] запись кэша FIGI %s: %v", tmp, err)
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		log.Printf("[tinkoff] замена кэша FIGI %s: %v", path, err)
	}
}

// genOrderID — уникальный клиентский идентификатор заявки (идempотентность).
// API Т-Инвестиций требует, чтобы OrderId был валидным UUID (36 символов) — иначе
// заявка отклоняется биржей с кодом 30028 ("'order id' is invalid UUID format").
func genOrderID() string {
	return uuid.NewString()
}
