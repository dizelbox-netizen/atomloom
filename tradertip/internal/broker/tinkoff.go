package broker

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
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
	figi     string
	lot      int
	minStep  float64
	currency string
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
		t.byFigi[info.figi] = r.Ticker
		t.mu.Unlock()
	}
	if cfg.FigiCacheSave {
		t.saveFigiCache(cfg.FigiCache)
	}

	// Счёт: если не задан — в песочнице открываем новый (с виртуальными деньгами),
	// в бою берём первый открытый.
	if cfg.AccountID == "" {
		if t.sandbox {
			resp, err := t.sandboxSvc.OpenSandboxAccount()
			if err != nil {
				return nil, fmt.Errorf("tinkoff: открытие счёта песочницы: %w", err)
			}
			t.accID = resp.AccountId
			if _, err := t.sandboxSvc.SandboxPayIn(&investgo.SandboxPayInRequest{
				AccountId: t.accID,
				Currency:  "RUB",
				Unit:      sandboxPayInRub,
			}); err != nil {
				log.Printf("[tinkoff] пополнение песочницы: %v", err)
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

// waitRateLimit сериализует рыночные запросы к API под контроль RPS
// (token bucket). nil-лимитер — без ограничения.
func (t *Tinkoff) waitRateLimit(ctx context.Context) error {
	if t.limiter == nil {
		return nil
	}
	return t.limiter.Wait(ctx)
}

func (t *Tinkoff) accounts() ([]Account, error) {
	users := t.client.NewUsersServiceClient()
	resp, err := users.GetAccounts(nil)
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
	resp, err := t.instruments.ShareByTicker(r.Tinkoff, "TQBR")
	if err != nil {
		return figiInfo{}, err
	}
	s := resp.Instrument
	if s == nil {
		return figiInfo{}, fmt.Errorf("инструмент %s не найден", r.Tinkoff)
	}
	return figiInfo{
		figi:     s.Figi,
		lot:      int(s.Lot),
		minStep:  quotationToFloat(s.MinPriceIncrement),
		currency: s.Currency,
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
		return t.sandboxSvc.GetSandboxPortfolio(t.accID, pb.PortfolioRequest_RUB)
	}
	return t.operations.GetPortfolio(t.accID, pb.PortfolioRequest_RUB)
}

// Lot возвращает размер лота бумаги (0, если FIGI не определён).
func (t *Tinkoff) Lot(ticker string) int {
	info, err := t.figiFor(ticker)
	if err != nil {
		return 0
	}
	return info.lot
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
	ob, err := t.marketData.GetOrderBook(info.figi, 1)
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
	lots := shares / info.lot
	if lots <= 0 {
		return nil, fmt.Errorf("%s: %d шт меньше одного лота (%d шт)", ticker, shares, info.lot)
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
		price = quotationOf(stepRound(limit, info.minStep))
	}
	req := &investgo.PostOrderRequest{
		InstrumentId: info.figi,
		Quantity:     int64(lots),
		Price:        price,
		Direction:    dir,
		AccountId:    t.accID,
		OrderType:    orderType,
		OrderId:      genOrderID(),
	}
	var resp *investgo.PostOrderResponse
	if t.sandbox {
		resp, err = t.sandboxSvc.PostSandboxOrder(req)
	} else {
		resp, err = t.orders.PostOrder(req)
	}
	if err != nil {
		return nil, fmt.Errorf("tinkoff: %s %d × %s: %w", op, lots, ticker, err)
	}
	orderID := ""
	priceFilled := 0.0
	st := StatusWorking
	if resp != nil && resp.PostOrderResponse != nil {
		pr := resp.PostOrderResponse
		orderID = pr.OrderId
		st = orderStatus(pr.ExecutionReportStatus)
		if st == StatusRejected {
			return nil, fmt.Errorf("tinkoff: заявка на %s %d × %s отклонена: %s", op, lots, ticker, pr.Message)
		}
		if p := pr.ExecutedOrderPrice; p != nil {
			priceFilled = moneyToFloat(p, "rub")
		}
	}
	if priceFilled == 0 {
		priceFilled = limit
	}
	// Для частичного исполнения в леджер должно попадать только исполненное
	// количество. Полный requested объём здесь приводил к фантомной позиции до
	// фактического филла.
	executedShares := 0
	if resp.PostOrderResponse != nil {
		executedShares = int(resp.PostOrderResponse.GetLotsExecuted()) * info.lot
	}
	requestedShares := lots * info.lot
	orderShares := requestedShares
	if st == StatusFilled || st == StatusPartial {
		orderShares = executedShares
	}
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

// OrderStatus — актуальный статус ранее выставленной заявки по её биржевому id.
func (t *Tinkoff) OrderStatus(orderID string) (string, error) {
	st, err := t.orders.GetOrderState(t.accID, orderID, pb.PriceType_PRICE_TYPE_CURRENCY, nil)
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
	st, err := t.orders.GetOrderState(t.accID, orderID, pb.PriceType_PRICE_TYPE_CURRENCY, nil)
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
	if ticker == "" || info.lot <= 0 {
		return nil, fmt.Errorf("tinkoff: инструмент заявки %s вне рабочего списка (figi %s)", orderID, state.Figi)
	}
	filled := int(state.LotsExecuted) * info.lot
	price := fillPriceFromOrderState(state)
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
		resp, err = t.sandboxSvc.GetSandboxOrders(t.accID)
	} else {
		resp, err = t.orders.GetOrders(t.accID, nil)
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
		if !ok {
			continue // инструмент вне рабочего списка — движок им не занимается
		}
		remainingLots := st.LotsRequested - st.LotsExecuted
		if remainingLots <= 0 {
			continue
		}
		requested := int(st.LotsRequested)
		filled := int(st.LotsExecuted)
		if infoOK && info.lot > 0 {
			requested *= info.lot
			filled *= info.lot
		}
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
		_, err := t.sandboxSvc.CancelSandboxOrder(t.accID, orderID)
		if err != nil {
			return fmt.Errorf("tinkoff: отмена заявки %s: %w", orderID, err)
		}
		return nil
	}
	_, err := t.orders.CancelOrder(t.accID, orderID, nil)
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
		if info.figi == "" {
			continue
		}
		t.figis[ticker] = info
		t.byFigi[info.figi] = ticker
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
	data, _ := json.MarshalIndent(m, "", "  ")
	_ = os.WriteFile(path, data, 0o600)
}

// genOrderID — уникальный клиентский идентификатор заявки (идempотентность).
// API Т-Инвестиций требует, чтобы OrderId был валидным UUID (36 символов) — иначе
// заявка отклоняется биржей с кодом 30028 ("'order id' is invalid UUID format").
func genOrderID() string {
	return uuid.NewString()
}
