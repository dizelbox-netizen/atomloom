package broker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"sync"
	"time"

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

const DefaultInstrumentMetadataMaxAge = 24 * time.Hour

// TinkoffConfig — параметры подключения к Т-Инвестициям.
type TinkoffConfig struct {
	LiveAuthorized   bool    // immutable owner startup authorisation; read-only production access otherwise
	LiveCapitalLimit float64 // gross RUB exposure cap, including working entry orders
	Token            string  // API-токен (никогда не хардкодить)
	Endpoint         string  // EndpointSandbox или EndpointProd
	AccountID        string  // пусто → авто-выбор/открытие счёта
	Watchlist        []Ref   // бумаги, которыми занимается движок
	FigiCache        string  // путь к файлу кэша figi→{figi,lot,step} (пусто → без кэша)
	FigiCacheSave    bool    // перезаписывать кэш при изменении
	RPS              float64 // лимит запросов/сек к API (0 → без лимита). Защита от
	// burst при параллельной загрузке свечей по всему списку.
	InstrumentMetadataMaxAge time.Duration // zero selects the positive default; cannot disable reference checks
}

// Tinkoff — реализация Broker поверх официального SDK Т-Инвестиций.
type Tinkoff struct {
	lifetime         context.Context
	reads            brokerReadAccess
	sandboxAdmin     sandboxAdministration
	liveAuthorized   bool
	liveCapitalLimit float64
	tradeMu          submissionMutex // serialise pretrade snapshot and submission
	uncertainOrder   string          // blocks repeat submissions after an uncertain network result
	uncertainCancels map[string]bool // exchange IDs; guarded by tradeMu, never cleared by a read
	sandbox          bool
	accID            string

	client              *investgo.Client
	lookupOrderState    orderStateLookup
	lookupTradingStatus tradingStatusLookup
	evidenceReads       evidenceReads
	submission          submissionAccess
	lifecycle           orderLifecycleAccess
	instruments         *investgo.InstrumentsServiceClient
	orders              *investgo.OrdersServiceClient
	operations          accountOperations
	sandboxSvc          *investgo.SandboxServiceClient
	marketData          *investgo.MarketDataServiceClient

	limiter *datacenter.RateLimiter // контроль RPS рыночных запросов (nil → нет)

	mu     sync.RWMutex
	figis  map[string]figiInfo
	byFigi map[string]string // figi -> MOEX тикер рабочего списка
	pairs  map[string]Ref    // MOEX тикер -> ссылка

	metadataMaxAge  time.Duration
	metadataLocks   map[string]*submissionMutex         // guarded by mu; one cancellable refresh per identity
	orderReferences map[string]orderInstrumentReference // original execution units, guarded by mu
}

type figiInfo struct {
	KnownAt     time.Time `json:"knownAt,omitempty"`
	Figi        string    `json:"figi"`
	Lot         int       `json:"lot"`
	MinStep     float64   `json:"minStep"`
	Currency    string    `json:"currency"`
	PreviousLot int       `json:"previousLot,omitempty"` // observed conversion change; unknown old orders require their recorded request
}

// sdkLogger — минимальный Logger для investgo (пишет в стандартный лог).
type sdkLogger struct{}

func (sdkLogger) Infof(t string, a ...any)  { log.Printf("[tinkoff] "+t, a...) }
func (sdkLogger) Errorf(t string, a ...any) { log.Printf("[tinkoff] "+t, a...) }
func (sdkLogger) Fatalf(t string, a ...any) { log.Fatalf("[tinkoff] "+t, a...) }

// NewTinkoff создаёт подключение к Т-Инвестициям, резолвит FIGI для всего
// рабочего списка и выбирает/открывает счёт.
func NewTinkoff(ctx context.Context, cfg TinkoffConfig) (*Tinkoff, error) {
	return newTinkoffWithSDK(ctx, cfg, func(ctx context.Context, config investgo.Config) (*investgo.Client, error) {
		return investgo.NewClient(ctx, config, sdkLogger{})
	})
}

func newTinkoffWithSDK(ctx context.Context, cfg TinkoffConfig, open func(context.Context, investgo.Config) (*investgo.Client, error)) (*Tinkoff, error) {
	if ctx == nil {
		return nil, fmt.Errorf("broker lifetime context required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if cfg.Token == "" {
		return nil, fmt.Errorf("токен Т-Инвестиций не задан (используйте --token или переменную окружения TINKOFF_TOKEN)")
	}
	if cfg.InstrumentMetadataMaxAge < 0 {
		return nil, fmt.Errorf("instrument metadata max age must be positive")
	}
	if cfg.InstrumentMetadataMaxAge == 0 {
		cfg.InstrumentMetadataMaxAge = DefaultInstrumentMetadataMaxAge
	}
	if cfg.Endpoint == "" {
		cfg.Endpoint = EndpointSandbox
	}
	client, err := open(ctx, investgo.Config{
		Token:     cfg.Token,
		EndPoint:  cfg.Endpoint,
		AppName:   "tradertip",
		AccountId: sdkConnectionAccount(cfg.AccountID),
		// DisableResourceExhaustedRetry — быстрый отказ на троттлинге API. Штатный
		// ретрай SDK по Resource Exhausted ждёт retryInfo сервера (60 с и более) до
		// MaxRetries раз при lifetime-контексте без дедлайна: на давке API вызовы
		// копились горутинами (инцидент 16.10.2026: 1210 шт) и watchdog убивал
		// процесс за зависший цикл. Ошибку троттлинга возвращает движку — тот
		// повторит запрос в следующем цикле (собственный RPS-лимитер — первая линия).
		DisableResourceExhaustedRetry: true,
	})
	if err != nil {
		return nil, fmt.Errorf("tinkoff: подключение: %w", err)
	}

	t := &Tinkoff{
		lifetime:            ctx,
		reads:               newBrokerReadAccess(client.Conn, cfg.Endpoint == EndpointSandbox),
		sandboxAdmin:        newSandboxAdministration(client.Conn),
		sandbox:             cfg.Endpoint == EndpointSandbox,
		figis:               map[string]figiInfo{},
		byFigi:              map[string]string{},
		pairs:               map[string]Ref{},
		metadataMaxAge:      cfg.InstrumentMetadataMaxAge,
		client:              client,
		lookupOrderState:    newOrderStateLookup(client.Conn, cfg.Endpoint == EndpointSandbox),
		lookupTradingStatus: newTradingStatusLookup(client.Conn),
		evidenceReads:       newEvidenceReads(client.Conn, cfg.Endpoint == EndpointSandbox),
		submission:          newSubmissionAccess(client.Conn, cfg.Endpoint == EndpointSandbox),
		lifecycle:           newOrderLifecycleAccess(client.Conn, cfg.Endpoint == EndpointSandbox),
		liveAuthorized:      cfg.LiveAuthorized, liveCapitalLimit: cfg.LiveCapitalLimit,
		instruments: client.NewInstrumentsServiceClient(),
		orders:      client.NewOrdersServiceClient(),
		operations:  nativeAccountOperations{reads: newEvidenceReads(client.Conn, cfg.Endpoint == EndpointSandbox)},
		sandboxSvc:  client.NewSandboxServiceClient(),
		marketData:  client.NewMarketDataServiceClient(),
	}
	ready := false
	defer func() {
		if !ready {
			_ = client.Conn.Close()
		}
	}()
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
		if info, ok := t.figis[r.Ticker]; !ok || !referenceFresh(info, time.Now(), t.metadataMaxAge) {
			missing = append(missing, r)
		}
	}
	for _, r := range missing {
		info, err := t.resolveFigi(ctx, r)
		if err != nil {
			log.Printf("[tinkoff] не удалось определить FIGI для %s: %v", r.Ticker, err)
			continue
		}
		if err := t.retainReference(r.Ticker, info); err != nil {
			log.Printf("[tinkoff] reference identity conflict for %s; unavailable", r.Ticker)
		}
	}
	if cfg.FigiCacheSave {
		t.saveFigiCache(cfg.FigiCache)
	}

	if err := t.selectAccountContext(ctx, cfg.AccountID); err != nil {
		return nil, err
	}
	client.Config.AccountId = t.accID
	ready = true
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

// SelectedAccountID exposes only immutable bootstrap identity, without SDK IO.
func (t *Tinkoff) SelectedAccountID() string {
	if t == nil {
		return ""
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.accID
}

// SandboxTopUp пополняет виртуальный счёт ПЕСОЧНИЦЫ Т-Инвестиций (SandboxPayIn)
// на rub рублей — «добавить деньги на тестовый аккаунт». В боевом контуре
// недоступно: баланс там берётся из API счёта/переводов и меняется только брокером.
func (t *Tinkoff) SandboxTopUp(ctx context.Context, rub float64) error {
	return t.sandboxTopUpContext(ctx, rub)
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
	return t.AccountsContext(context.Background())
}

func (t *Tinkoff) Accounts() ([]Account, error) { return t.accounts() }

// resolveFigi определяет FIGI, лотность и шаг цены акции по её тикеру.
func (t *Tinkoff) resolveFigi(ctx context.Context, r Ref) (figiInfo, error) {
	// Справочник тоже внешнее API: при стартовой загрузке всего списка не должны
	// обходить настроенный RPS и ловить Resource Exhausted.
	if t == nil || t.reads.share == nil {
		return figiInfo{}, fmt.Errorf("instrument service unavailable")
	}
	classCode := "TQBR"
	info, _, err := t.readReference(ctx, &pb.InstrumentRequest{IdType: pb.InstrumentIdType_INSTRUMENT_ID_TYPE_TICKER, ClassCode: &classCode, Id: r.Tinkoff}, "", r.Tinkoff, false)
	return info, err
}

func (t *Tinkoff) figiFor(ticker string) (figiInfo, error) {
	if t == nil {
		return figiInfo{}, fmt.Errorf("broker metadata cache unavailable")
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	info, ok := t.figis[ticker]
	if !ok {
		return figiInfo{}, fmt.Errorf("FIGI для %s не определён (инструмент вне рабочего списка или не найден)", ticker)
	}
	if t.metadataMaxAge > 0 && !referenceFresh(info, time.Now(), t.metadataMaxAge) {
		return figiInfo{}, fmt.Errorf("instrument reference is missing, expired or from the future")
	}
	return info, nil
}

// Positions returns a complete supported stock portfolio or an error. Unknown
// holdings must not silently disappear from exposure or reconciliation.
func (t *Tinkoff) Positions() ([]Position, error) {
	return t.PositionsContext(context.Background())
}

// Balance возвращает свободные рублёвые средства счёта.
func (t *Tinkoff) Balance() (float64, error) {
	return t.BalanceContext(context.Background())
}

func (t *Tinkoff) portfolio() (*investgo.PortfolioResponse, error) {
	return t.portfolioContext(context.Background())
}

// Lot возвращает размер лота бумаги (0, если FIGI не определён).
func (t *Tinkoff) Lot(ticker string) int {
	info, err := t.figiFor(ticker)
	if err != nil || info.Lot <= 0 {
		return 0
	}
	return info.Lot
}

// Quote возвращает живую котировку уровня L1 (лучшие bid/ask) по инструменту из
// биржевого стакана. Если FIGI не известен, стакан пуст или запрос упал — возвращает
// broker.ErrNoLiveQuote: движок тогда использует расчётную цену из свечей MOEX.
func (t *Tinkoff) Quote(ticker string) (Quote, error) {
	return t.QuoteContext(context.Background(), ticker)
}

func (t *Tinkoff) Buy(ticker string, shares int, limit float64) (*Order, error) {
	return t.trade(ticker, shares, limit, true)
}

func (t *Tinkoff) Sell(ticker string, shares int, limit float64) (*Order, error) {
	return t.trade(ticker, shares, limit, false)
}

func (t *Tinkoff) trade(ticker string, shares int, limit float64, isBuy bool) (*Order, error) {
	return t.SubmitOrder(OrderRequest{RequestID: genOrderID(), Ticker: ticker, Shares: shares, Limit: limit, IsBuy: isBuy})
}

// SubmitOrder preserves the client ID already committed by the engine.
func (t *Tinkoff) SubmitOrder(input OrderRequest) (*Order, error) {
	return t.SubmitOrderContext(context.Background(), input)
}

func (t *Tinkoff) SubmitOrderContext(parent context.Context, input OrderRequest) (*Order, error) {
	if t == nil {
		return nil, fmt.Errorf("broker disconnected")
	}
	if parent == nil {
		return nil, fmt.Errorf("submission context required")
	}
	ctx, cancel, err := t.operationContext(parent)
	if err != nil {
		return nil, &UnsentSubmissionError{Cause: err}
	}
	defer cancel()
	if err := t.tradeMu.LockContext(ctx); err != nil {
		return nil, &UnsentSubmissionError{Cause: err}
	}
	defer t.tradeMu.Unlock()
	if !t.sandbox && (!t.liveAuthorized || !(t.liveCapitalLimit > 0) || math.IsInf(t.liveCapitalLimit, 0)) {
		return nil, fmt.Errorf("LIVE requires owner authorisation and a finite capital limit")
	}
	if t.uncertainOrder != "" {
		return nil, &UncertainExecutionError{RequestID: t.uncertainOrder, Cause: fmt.Errorf("previous submission requires broker reconciliation")}
	}
	if len(t.uncertainCancels) != 0 {
		return nil, &UnsentSubmissionError{Cause: fmt.Errorf("previous cancellation requires broker reconciliation")}
	}
	if err := input.Validate(); err != nil {
		return nil, err
	}
	ticker, shares := input.Ticker, input.Shares
	t.mu.RLock()
	previousReference := t.figis[ticker]
	t.mu.RUnlock()
	// Native clients refresh official lot/tick identity immediately before an
	// effect. Failure is known-unsent; never fall back to stale disk metadata.
	info, err := t.instrumentInfoContext(ctx, ticker, true, true)
	if err != nil {
		return nil, &UnsentSubmissionError{Cause: err}
	}
	if input.Limit > 0 && previousReference.MinStep > 0 && info.MinStep != previousReference.MinStep {
		before, beforeErr := limitQuotation(input.Limit, previousReference.MinStep, input.IsBuy)
		after, afterErr := limitQuotation(input.Limit, info.MinStep, input.IsBuy)
		if beforeErr != nil || afterErr != nil || compareProtectiveQuotation(before, after) != 0 {
			return nil, &UnsentSubmissionError{Cause: fmt.Errorf("instrument tick changed the prepared limit; prepare a new intent")}
		}
	}
	if info.Lot <= 0 || shares%info.Lot != 0 {
		return nil, fmt.Errorf("%s: quantity must be a positive exact lot multiple", ticker)
	}
	req, err := buildPostOrderRequest(input, info, t.accID)
	if err != nil {
		return nil, err
	}
	if t.submission.post == nil {
		return nil, fmt.Errorf("order service unavailable before submission")
	}
	var view *submissionView
	if !t.sandbox {
		view = &submissionView{Tinkoff: t, ctx: ctx, started: time.Now()}
		if err := checkConstructedOrderCapital(view, t.liveCapitalLimit, input, req); err != nil {
			return nil, markUnsentSubmissionContextError(err)
		}
	}
	if err := t.checkTradingStatusContext(ctx, info, req.OrderType); err != nil {
		return nil, markUnsentSubmissionContextError(err)
	}
	if err := t.waitRateLimit(ctx); err != nil {
		return nil, &UnsentSubmissionError{Cause: err}
	}
	if err := CheckSubmissionGuard(ctx, input); err != nil {
		return nil, err
	}
	if view != nil {
		if err := view.validate(time.Now()); err != nil {
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, &UnsentSubmissionError{Cause: err}
	}
	resp, err := t.submission.post(ctx, req)
	if err != nil {
		if uncertainSubmission(err) {
			// A lost Sandbox acknowledgement can be recovered within this
			// transaction by reading the exact request, without another post.
			if t.sandbox && t.lookupOrderState != nil && ctx.Err() == nil {
				observed, lookupErr := t.lookupSandboxSubmissionAfterPost(ctx, input, &orderInstrumentReference{ticker: ticker, info: info})
				if lookupErr == nil {
					order := observed.Order
					if order.Status != StatusRejected {
						log.Printf("[broker] Sandbox: заявка %s подтверждена по ID запроса %s после потери ответа", order.ID, req.OrderId)
						return &order, nil
					}
					if order.Commission == nil || *order.Commission == 0 {
						return nil, errBrokerRejected
					}
					lookupErr = fmt.Errorf("rejected order has a reported commission")
				}
				err = errors.Join(err, lookupErr)
			}
			t.uncertainOrder = req.OrderId
			return nil, &UncertainExecutionError{RequestID: req.OrderId, Cause: err}
		}
		return nil, fmt.Errorf("tinkoff: submission %s: %w", ticker, err)
	}
	return t.submittedOrderFromResponse(resp, req, ticker, info)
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
	return t.getOrderStateResponseContext(context.Background(), orderID)
}

// OrderStatus — актуальный статус ранее выставленной заявки по её биржевому id.
func (t *Tinkoff) OrderStatus(orderID string) (string, error) {
	st, err := t.getOrderStateResponse(orderID)
	if err != nil {
		return "", fmt.Errorf("tinkoff: статус заявки %s: %w", orderID, err)
	}
	state, err := t.orderStateFromResponse(orderID, st)
	if err != nil {
		return "", err
	}
	return state.Status, nil
}

// OrderState — расширенный статус заявки с фактически исполненным объемом и средней
// ценой филла. Движок использует его для корректного учета последовательных филлов.
func (t *Tinkoff) OrderState(orderID string) (*OrderState, error) {
	return t.OrderStateContext(context.Background(), orderID)
}

func (t *Tinkoff) orderStateFromResponse(orderID string, st *investgo.GetOrderStateResponse) (*OrderState, error) {
	if st == nil || st.OrderState == nil || orderID == "" {
		return nil, fmt.Errorf("missing broker order response or requested ID")
	}
	decoded, err := t.decodeOrderState(st.OrderState, orderID)
	if err != nil {
		return nil, err
	}
	return &OrderState{Status: decoded.Status, FilledShares: decoded.FilledShares, Price: decoded.FilledPrice, Commission: decoded.Commission}, nil
}

// WorkingOrders возвращает активные неисполненные заявки брокера по счёту: для каждой —
// биржевой id, MOEX-тикер, направление, количество в штуках и цену. Используется при
// старте для синхронизации списка заявок и учёта зарезервированных средств. Заявки по
// неизвестным инструментам или неполный ответ запрещают доверять списку целиком.
func (t *Tinkoff) WorkingOrders() ([]Order, error) {
	return t.WorkingOrdersContext(context.Background())
}

func (t *Tinkoff) workingOrdersFromResponse(resp *investgo.GetOrdersResponse) ([]Order, error) {
	if resp == nil || resp.GetOrdersResponse == nil {
		return nil, fmt.Errorf("missing broker working-order response")
	}
	out := make([]Order, 0, len(resp.Orders))
	seen := map[string]bool{}
	for _, state := range resp.Orders {
		o, err := t.decodeOrderState(state, "")
		if err != nil {
			return nil, err
		}
		if seen[o.ID] {
			return nil, fmt.Errorf("duplicate exchange order in working-order response")
		}
		seen[o.ID] = true
		if (o.Status != StatusWorking && o.Status != StatusPartial) || o.FilledShares == o.Shares {
			continue
		}
		switch state.OrderType {
		case pb.OrderType_ORDER_TYPE_LIMIT:
			o.ExecutionType = OrderTypeLimit
		case pb.OrderType_ORDER_TYPE_MARKET:
			o.ExecutionType = OrderTypeMarket
		}
		// Market sells can have no limit price. Their outstanding shares are
		// needed for reduction safety, while entry admission checks cash and
		// margin reservations separately.
		if o.Price <= 0 && (o.IsBuy || o.ExecutionType != OrderTypeMarket) {
			return nil, fmt.Errorf("cannot reserve an unpriced working order")
		}
		out = append(out, o)
	}
	return out, nil
}

// CancelOrder отменяет ранее выставленную заявку по её биржевому id (тот же id и режим,
// что в OrderStatus). Для песочницы — свой вызов API.
func (t *Tinkoff) CancelOrder(orderID string) error {
	return t.CancelOrderContext(context.Background(), orderID)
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
	if t.figis == nil {
		t.figis = map[string]figiInfo{}
	}
	if t.byFigi == nil {
		t.byFigi = map[string]string{}
	}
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
