package main

import (
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/intraday"
	"tradertip/internal/model"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
	"tradertip/internal/tune"
)

func mq(ticker string, sig strategy.Signal, score float64) Quote {
	return Quote{Ticker: ticker, Name: ticker, Price: 100, Score: score, Signal: sig,
		Volatility: 2.5, Regime: "тренд", BuyBudget: 5000, Reason: "тест"}
}

func TestHistoryRecoversAfterMissingSource(t *testing.T) {
	d := &dashboard{}
	read := func() histResp {
		t.Helper()
		w := httptest.NewRecorder()
		d.apiHistoryHandler(w, httptest.NewRequest(http.MethodGet, "/api/history?ticker=SBER", nil))
		var result histResp
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatalf("history response %d: %s", w.Code, w.Body.String())
		}
		return result
	}
	missing := read()
	if missing.Best != "" || len(missing.Ranges) != len(historyRanges) || len(d.histCache) != 0 {
		t.Fatalf("missing history became cached market evidence: %+v", missing)
	}
	for _, series := range missing.Ranges {
		if series.DataIssue != "history_source_unavailable" || len(series.Points) != 0 {
			t.Fatalf("missing source presented as an observed range: %+v", series)
		}
	}
	d.SetHistoryClient(aiClosedSource{bars: []moex.Candle{{Begin: time.Now().Add(-time.Hour), Open: 100, High: 101, Low: 99, Close: 100, Volume: 10}}})
	if got := read(); len(got.Ranges["5м"].Points) != 1 || len(d.histCache) != 1 {
		t.Fatalf("history did not recover when the source connected: %+v", got)
	}
}

func TestMarketSummaryBullish(t *testing.T) {
	quotes := []Quote{mq("SBER", strategy.Buy, 0.8), mq("GAZP", strategy.Buy, 0.6), mq("LKOH", strategy.Hold, 0.1)}
	m := marketSummary(quotes, 100_000, nil)
	if m.Mood != "бычий" {
		t.Fatalf("ожидали «бычий» рынок, got %q (score %.2f)", m.Mood, m.MoodScore)
	}
	if m.Breadth.Buy != 2 || m.Breadth.Hold != 1 || m.Breadth.Total != 3 {
		t.Fatalf("широта посчитана неверно: %+v", m.Breadth)
	}
	if m.TopBuy != "SBER" {
		t.Fatalf("лидер покупок должен быть SBER, got %q", m.TopBuy)
	}
	if m.Vol.Avg != 2.5 {
		t.Fatalf("средняя волатильность должна быть 2.5, got %.2f", m.Vol.Avg)
	}
	if m.Vol.MostVol != "SBER" {
		t.Fatalf("самая волатильная должна быть SBER, got %q", m.Vol.MostVol)
	}
}

func TestMarketSummaryBearish(t *testing.T) {
	quotes := []Quote{mq("SBER", strategy.Sell, -0.7), mq("GAZP", strategy.Sell, -0.5)}
	m := marketSummary(quotes, 100_000, nil)
	if m.Mood != "медвежий" {
		t.Fatalf("ожидали «медвежий» рынок, got %q (score %.2f)", m.Mood, m.MoodScore)
	}
	if m.TopSell != "SBER" {
		t.Fatalf("лидер продаж должен быть SBER, got %q", m.TopSell)
	}
}

func TestMarketSummaryNeutral(t *testing.T) {
	quotes := []Quote{mq("SBER", strategy.Buy, 0.1), mq("GAZP", strategy.Sell, -0.1)}
	m := marketSummary(quotes, 100_000, nil)
	if m.Mood != "нейтральный" {
		t.Fatalf("ожидали «нейтральный» рынок, got %q", m.Mood)
	}
}

func TestTradeStatus(t *testing.T) {
	at := time.Date(2026, time.November, 23, 12, 0, 0, 0, risk.MSK)
	status := func(engine *Engine, marketOpen bool) string {
		return tradeStatusObserved(engine, marketOpen, engine.CycleObservation(), at)
	}
	// Без движка (нет --trade) — статус подсказывает про --trade.
	if s := status(nil, true); !strings.Contains(s, "--trade") {
		t.Fatalf("без движка должен быть намёк на --trade, got %q", s)
	}
	// Ручной режим.
	man := NewEngine(EngineConfig{Manual: true}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	if s := status(man, true); !strings.Contains(s, "вручную") {
		t.Fatalf("ручной режим должен сообщаться, got %q", s)
	}
	// The fixed engine clock can exclude hours when MOEX still publishes trades.
	if s := status(man, false); s != "Движок ожидает начала своего торгового окна" {
		t.Fatalf("ожидалось состояние торгового окна движка, got %q", s)
	}
	// Включённый процесс ещё не подтверждает первый цикл.
	auto := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	if s := status(auto, true); !strings.Contains(s, "ожидается первый торговый цикл") {
		t.Fatalf("нужен фактический статус первого цикла, got %q", s)
	}
}

func TestMarketSummarySkipsErrors(t *testing.T) {
	good := mq("SBER", strategy.Buy, 0.9)
	bad := mq("GAZP", strategy.Sell, -0.9)
	bad.Error = "нет данных"
	m := marketSummary([]Quote{good, bad}, 100_000, nil)
	if m.Breadth.Total != 1 || m.TopBuy != "SBER" {
		t.Fatalf("котировка с ошибкой не должна учитываться: %+v", m.Breadth)
	}
}

// TestMarketSummaryJSON — поля сводки рынка сериализуются в JSON с теми ключами,
// которые читает веб-интерфейс (lowerCamelCase: breadth.buy/sell/hold/total, vol.avg).
// Раньше теги отсутствовали и ключи были с большой буквы — фронтенд показывал undefined.
func TestMarketSummaryJSON(t *testing.T) {
	quotes := []Quote{
		mq("SBER", strategy.Buy, 0.8),
		mq("GAZP", strategy.Sell, -0.6),
		mq("LKOH", strategy.Hold, 0.1),
	}
	// волатильность задаём у первой бумаги (по умолчанию 2.5 в mq)
	quotes[0].Volatility = 2.5
	m := marketSummary(quotes, 100_000, nil)
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("маршалинг сводки не должен падать (NaN): %v", err)
	}
	s := string(data)
	for _, key := range []string{
		`"breadth":{"buy":1,"sell":1,"hold":1,"total":3}`,
		`"avg":2.5`,
		`"mood"`,
		`"topBuy":"SBER"`,
		`"topSell":"GAZP"`,
	} {
		if !strings.Contains(s, key) {
			t.Fatalf("ожидали фрагмент %q в JSON, got %s", key, s)
		}
	}
}

func TestPrepListReadyBuy(t *testing.T) {
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	q := mq("SBER", strategy.Buy, 0.8) // Score 0.8, BuyBudget 5000, лот 1 — все гейты проходимы
	prep := prepList([]Quote{q}, 100_000, eng, scheduleTestDay(11, 0))
	if len(prep) != 1 {
		t.Fatalf("ожидали одну строку подготовки, got %d", len(prep))
	}
	p := prep[0]
	if p.Action != "купить" || !p.Ready || p.Stage != "готова" || !p.EnterOK {
		t.Fatalf("покупка с капиталом должна пройти гейты и быть готовa, got %+v", p)
	}
	if len(p.Gates) != 0 {
		t.Fatalf("при прохождении гейтов причины блокировки должны быть пусты, got %v", p.Gates)
	}
}

func TestPrepListAgreesWithEngineOnLongBreadth(t *testing.T) {
	at := scheduleTestDay(11, 0)
	buy := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	up := mq("GAZP", strategy.Hold, 0)
	up.Indicators, up.TrendOK = []float64{1}, true
	down := mq("LKOH", strategy.Hold, 0)
	down.Indicators, down.TrendOK, down.TrendDown = []float64{1}, true, true
	for _, tc := range []struct {
		name    string
		quotes  []Quote
		base    float64
		add     float64
		breadth trendBreadth
		refusal string
	}{
		{"no indicators", []Quote{buy}, .5, 0, trendBreadth{}, "Для расчёта широты рынка нет бумаг с индикаторами"},
		{"below minimum", []Quote{buy, up, down}, .51, 0, trendBreadth{1, 2}, "Условие тренда для покупки прошли 1 из 2 бумаг (50.0%) при минимуме 51.0%"},
		{"tuned minimum", []Quote{buy, up, down}, .5, .1, trendBreadth{1, 2}, "Условие тренда для покупки прошли 1 из 2 бумаг (50.0%) при минимуме 60.0%"},
		{"exact minimum", []Quote{buy, up, down}, .5, 0, trendBreadth{1, 2}, ""},
		{"disabled", []Quote{buy}, 0, .1, trendBreadth{}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var decisionReason string
			cfg := EngineConfig{MaxShare: .2, BreadthMin: tc.base, NoteReject: func(_, _, reason string) { decisionReason = reason }}
			eng := NewEngine(cfg, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
			eng.tuneP = &fakeTuneProvider{th: tune.Thresholds{BreadthAdd: tc.add}}
			actions := decide(cfg, tc.quotes, nil, 100_000, 100_000, eng.br.Lot, nil, at, nil, nil, 1.003, nil, nil, eng.tuneP)
			wantEntry := tc.refusal == ""
			if (len(actions) > 0) != wantEntry || decisionReason != tc.refusal {
				t.Fatalf("engine actions=%+v reason=%q, want entry=%v reason=%q", actions, decisionReason, wantEntry, tc.refusal)
			}
			row := prepList(tc.quotes, 100_000, eng, at)[0]
			var prepReason string
			for _, gate := range row.Gates {
				if gate.Name == "широта" {
					prepReason = gate.Detail
				}
			}
			if row.EnterOK != wantEntry || prepReason != decisionReason {
				t.Fatalf("dashboard row=%+v, want entry=%v reason=%q", row, wantEntry, decisionReason)
			}
			if got := marketSummary(tc.quotes, 0, nil).TrendBreadth; got != tc.breadth {
				t.Fatalf("dashboard breadth=%+v, want %+v", got, tc.breadth)
			}
		})
	}
}

func TestPrepListReadyBuyNoEngine(t *testing.T) {
	// Движок автоторговли не запущен (нет --trade): рекомендация есть, но заявка НЕ
	// создастся — блок обязан это показать, а не обманчивую «готова».
	q := mq("SBER", strategy.Buy, 0.8)
	p := prepList([]Quote{q}, 100_000, nil, time.Now())[0]
	if p.Ready || p.EnterOK {
		t.Fatalf("без движка покупка не должна быть готовa, got %+v", p)
	}
	if len(p.Gates) == 0 {
		t.Fatalf("без движка должна быть причина блокировки, got %+v", p)
	}
}

func TestPrepListBuyNoCapital(t *testing.T) {
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	q := mq("SBER", strategy.Buy, 0.8)
	q.BuyBudget = 0
	p := prepList([]Quote{q}, 0, eng, scheduleTestDay(11, 0))[0]
	if p.Ready || p.EnterOK || p.Stage != "нет свободного капитала" {
		t.Fatalf("без капитала покупка не готова и показывает причину, got %+v", p)
	}
}

func TestPrepListBuyHeldAndSell(t *testing.T) {
	buy := mq("SBER", strategy.Buy, 0.8)
	buy.Held = 10 // уже есть в портфеле — теперь это ДОКУПКА (наращивание), идёт через гейты входа
	sell := mq("GAZP", strategy.Sell, -0.6)
	sell.Held = 3
	prep := prepList([]Quote{buy, sell}, 100_000, nil, time.Now())
	// Докупка при холостом движке (nil) блокируется первым же гейтом «движок не запущен»,
	// но стадия явно говорит «докупка», а не «уже в портфеле» — наращивание поддерживается.
	if !strings.HasPrefix(prep[0].Stage, "докупка") {
		t.Fatalf("докупка уже-в-портфеле должна показывать стадию докупки, got %+v", prep[0])
	}
	if prep[1].Action != "продать" || !prep[1].Ready || prep[1].Stage != "готова" {
		t.Fatalf("продажа по позиции должна быть готова, got %+v", prep[1])
	}
}

func TestPrepListShortNotAvailable(t *testing.T) {
	eng := NewEngine(EngineConfig{Short: true}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	q := mq("LKOH", strategy.Sell, -0.5) // позиции нет, бюджета шорта нет
	p := prepList([]Quote{q}, 100_000, eng, scheduleTestDay(11, 0))[0]
	if p.Ready || p.EnterOK || !strings.HasPrefix(p.Stage, "шорт недоступен") {
		t.Fatalf("шорт без бюджета не должен быть готов, got %+v", p)
	}
}

func TestPrepListHoldObserves(t *testing.T) {
	q := mq("LKOH", strategy.Hold, 0.1)
	p := prepList([]Quote{q}, 100_000, nil, time.Now())[0]
	if p.Action != "держать" || p.Stage != "наблюдение" {
		t.Fatalf("должно быть наблюдение, got %+v", p)
	}
}

// TestPrepListRiskHalt — рисковый стоп движка ставит все покупки «на паузу».
func TestPrepListRiskHalt(t *testing.T) {
	rk := risk.New(risk.Config{PerTradeRisk: 0.01, MaxPosShare: 0.2, UseVolStop: true,
		StopPct: 0.05, TakePct: 0.15, MaxDailyLoss: 0.03})
	// Утро — капитал в норме; днём — просадка 20% (> 3%) → робот остановлен.
	now := time.Date(2026, 9, 3, 10, 0, 0, 0, risk.MSK)
	rk.Update(100_000, now)
	rk.Update(80_000, now)
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), rk, execution.CostModel{}, false)

	q := mq("SBER", strategy.Buy, 0.8)
	p := prepList([]Quote{q}, 100_000, eng, time.Now())[0]
	if p.Ready || !strings.HasPrefix(p.Stage, "пауза по риску") {
		t.Fatalf("при остановке по риску покупка на паузе, got %+v", p)
	}
}

// TestPrepListIntradayEntryBlocked — внутридневной режим закрывает входы в зоне
// перед закрытием → покупка не готова с причиной.
func TestPrepListIntradayEntryBlocked(t *testing.T) {
	iday := intraday.New(intraday.DefaultConfig()) // входы запрещены с 22:15
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.SetIntraday(iday)

	// 22:25 МСК в торговый день (пятница) — вход уже в зоне запрета внутреннего режима
	// (вечерняя сессия, рубеж закрытия 22:45). Момент передаётся явно, чтобы тест не
	// зависел от реального времени суток.
	now := time.Date(2026, 9, 4, 22, 25, 0, 0, risk.MSK)
	q := mq("SBER", strategy.Buy, 0.8)
	p := prepList([]Quote{q}, 100_000, eng, now)[0]
	if p.Ready || p.Stage == "" || p.Stage == "готова" {
		t.Fatalf("в зоне запрета внутридневного входа покупка не готова, got %+v", p)
	}
}

// TestPrepListModelAndStrats — разворачиваемая деталь «подготовки заявок» несёт
// конкретные значения стратегий и рекомендации нейросети сделок по текущему сетапу.
func TestPrepListModelAndStrats(t *testing.T) {
	m, err := model.NewAnalyzer("") // без сохранения, модель «включена»
	if err != nil {
		t.Fatalf("NewAnalyzer: %v", err)
	}
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.SetModel(m)

	q := mq("SBER", strategy.Buy, 0.8)
	q.StratsMap = map[string]float64{"композит": 0.6, "пробой-ретест": 0.4, "отскок-уровень": -0.1}
	q.Strategy = "композит"
	q.traceModel = 0.3
	q.traceEdge = 0.4
	q.ExperienceModelID = eng.modelState().Snapshot.ID

	p := prepList([]Quote{q}, 100_000, eng, time.Now())[0]
	// Стратегии переносятся «как есть».
	if len(p.StratsMap) != 3 || p.Strategy != "композит" {
		t.Fatalf("стратегии не перенесены, got %+v", p.StratsMap)
	}
	// Трассировка относится к текущему закреплённому снимку, не к исследователю.
	if !p.ModelOn || p.ModelBias != 0.3 || p.ModelEdge != 0.4 {
		t.Fatalf("оценка модели не заполнена, got %+v", p)
	}
}

// TestRoundToLot проверяет округление количества до кратного лоту — безопасное
// и для покупки, и для продажи (вниз).
func TestRoundToLot(t *testing.T) {
	cases := []struct {
		lot, qty, want int
	}{
		{10, 15, 10}, // больше лота — округляем вниз
		{10, 20, 20}, // ровно лот
		{10, 5, 0},   // меньше лота → 0 (обрабатывается как ошибка вызывающим)
		{10, 0, 0},
		{0, 7, 0}, // неизвестный лот не разрешает количество
		{1, 3, 3},
	}
	for _, c := range cases {
		if got := roundToLot(c.lot, c.qty); got != c.want {
			t.Fatalf("roundToLot(%d, %d) = %d, ожидалось %d", c.lot, c.qty, got, c.want)
		}
	}
}

// TestFriendlyOrderErr проверяет перевод типовых ошибок Т-Инвестиций в понятное
// сообщение (код 30052 — инструмент не доступен для API-торговли).
func TestFriendlyOrderErr(t *testing.T) {
	// Код 30052 — инструмент не доступен для торговли через API: показываем код,
	// официальное название и подсказку.
	err30052 := errors.New("tinkoff: покупку 2 × YDEX: rpc error: code = InvalidArgument desc = 30052")
	got := friendlyOrderErr("YDEX", err30052).Error()
	if !strings.Contains(got, "код 30052") || !strings.Contains(got, "недоступна торговля через API") {
		t.Fatalf("для 30052 ожидали расшифровку с кодом, получили: %q", got)
	}

	// Код 30034 — недостаточно средств: расшифровка из справочника.
	err30034 := errors.New("tinkoff: покупку 191 × NKNC: rpc error: code = InvalidArgument desc = 30034")
	got30034 := friendlyOrderErr("NKNC", err30034).Error()
	if !strings.Contains(got30034, "30034") || !strings.Contains(got30034, "Недостаточно средств") {
		t.Fatalf("для 30034 ожидали расшифровку, получили: %q", got30034)
	}

	// Подсказка для кода 30078 (шаг цены) тоже подставляется.
	err30078 := errors.New("tinkoff: покупку 10 × SBER: rpc error: code = InvalidArgument desc = 30078")
	if got3 := friendlyOrderErr("SBER", err30078).Error(); !strings.Contains(got3, "шага цены") {
		t.Fatalf("для 30078 ожидали подсказку про шаг цены, получили: %q", got3)
	}

	// Неизвестная ошибка — возвращается как есть.
	other := errors.New("прочие неполадки")
	if friendlyOrderErr("SBER", other) != other {
		t.Fatal("незнакомую ошибку нужно вернуть без изменений")
	}
}

// TestErrIsInsufficientFunds проверяет распознавание отказов из-за нехватки средств:
// при нём движок останавливает новые входы цикла, чтобы не плодить повторные 30034.
func TestErrIsInsufficientFunds(t *testing.T) {
	cases := []struct {
		err  error
		want bool
	}{
		{errors.New("tinkoff: покупку 42 × LSRG: rpc error: code = InvalidArgument desc = 30034"), true},
		{errors.New("tinkoff: продажу 10 × SBER: rpc error: code = InvalidArgument desc = 30042"), true},
		{errors.New("tinkoff: покупку 2 × YDEX: rpc error: code = InvalidArgument desc = 30078"), false}, // шаг цены — не нехватка средств
		{errors.New("прочие неполадки"), false},
		{nil, false},
	}
	for _, c := range cases {
		if got := errIsInsufficientFunds(c.err); got != c.want {
			t.Fatalf("errIsInsufficientFunds(%v) = %v, хотим %v", c.err, got, c.want)
		}
	}
}

// TestTinkoffErrCodesCoverage — в справочнике есть основные коды ошибок Т-Инвестиций,
// и код корректно извлекается из текста ошибки.
func TestTinkoffErrCodesCoverage(t *testing.T) {
	// Ключевые коды, встречающиеся при торговле заявками, должны быть в справочнике.
	for _, code := range []int{30034, 30052, 30078, 30095, 30096, 30098, 30101, 40003, 50005, 80002, 90002, 90003} {
		if _, ok := tinkoffErrCodes[code]; !ok {
			t.Fatalf("в справочнике нет кода %d", code)
		}
	}
	if len(tinkoffErrCodes) < 100 {
		t.Fatalf("ожидали большинство кодов Т-Инвестиций (>=100), получили %d", len(tinkoffErrCodes))
	}

	// parseTinkoffCode: код из «desc = NNNNN» и из «просто кода» в тексте.
	if c, ok := parseTinkoffCode("rpc error: code = InvalidArgument desc = 30078"); !ok || c != 30078 {
		t.Fatalf("ожидали код 30078, получили %d (%v)", c, ok)
	}
	if _, ok := parseTinkoffCode("торги приостановлены, проверьте позже"); ok {
		t.Fatal("текст без кода не должен давать код")
	}
}

// TestRecentOrders проверяет подготовку списка заявок для веб-блока: новейшие сверху,
// включая исполненные старше минуты.
func TestRecentOrders(t *testing.T) {
	now := time.Now()
	mk := func(id string, created time.Time, st string, updated time.Time) *PendingOrder {
		return &PendingOrder{ID: id, Created: created, Status: st, Updated: updated,
			Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100}
	}
	orders := []*PendingOrder{
		mk("newest", now.Add(-10*time.Second), statusFilled, now.Add(-10*time.Second)), // свежая исполненная — остаётся
		mk("old-fill", now.Add(-5*time.Minute), statusFilled, now.Add(-2*time.Minute)), // исполнена давно — остаётся
		mk("working", now.Add(-3*time.Minute), statusWorking, now.Add(-3*time.Minute)), // «в работе» — остаётся
		mk("proposed", now.Add(-20*time.Minute), statusProposed, now.Add(-20*time.Minute)),
	}
	out := recentOrders(orders, now)

	// Новейшая созданная — первой.
	if len(out) != 4 || out[0].ID != "newest" {
		t.Fatalf("ожидали [newest, …], получили %d: %s", len(out), out[0].ID)
	}
	seen := map[string]bool{}
	for _, p := range out {
		seen[p.ID] = true
	}
	if !seen["old-fill"] {
		t.Fatal("исполненная старше минуты должна остаться в истории")
	}
	if !seen["working"] || !seen["proposed"] {
		t.Fatal("новые исполненная / «в работе» / «предложена» должны остаться в списке")
	}
}

// TestEnrichOrders: к заявкам привязывается средняя цена тикера из портфеля и дельта
// общей суммы между ценой заявки и портфельной ценой; для тикера без позиции — пусто.
func TestEnrichOrders(t *testing.T) {
	positions := []Position{
		{Ticker: "SBER", AvgPrice: 250}, // в портфеле куплено по 250
	}
	orders := []*PendingOrder{
		{ID: "b1", Ticker: "SBER", IsBuy: true, Shares: 10, Price: 260},  // дороже портфеля на 10 × 10 = 100 ₽
		{ID: "s1", Ticker: "SBER", IsBuy: false, Shares: 10, Price: 245}, // дешевле портфеля на −5 × 10 = −50 ₽
		{ID: "b2", Ticker: "GAZP", IsBuy: true, Shares: 5, Price: 300},   // нет в портфеле — без дельты
	}
	out := enrichOrders(orders, positions, 0.015)

	if len(out) != 3 {
		t.Fatalf("ожидали 3 заявки, получили %d", len(out))
	}
	b1 := out[0]
	if b1.PfAvg != 250 || b1.DeltaTotal != 100 || math.Abs(b1.DeltaPct-4) > 1e-6 {
		t.Fatalf("SBER покупка: ожидали pfAvg=250 delta=100 pct≈4, получили %v %v %v", b1.PfAvg, b1.DeltaTotal, b1.DeltaPct)
	}
	s1 := out[1]
	if s1.PfAvg != 250 || s1.DeltaTotal != -50 {
		t.Fatalf("SBER продажа: ожидали pfAvg=250 delta=-50, получили %v %v", s1.PfAvg, s1.DeltaTotal)
	}
	if out[2].PfAvg != 0 || out[2].DeltaTotal != 0 {
		t.Fatalf("GAZP без позиции: дельта должна быть пустой, получили %+v", out[2])
	}
}

func TestCleanEvents(t *testing.T) {
	j := broker.NewJournal("")
	base := time.Date(2026, 9, 4, 10, 0, 0, 0, time.UTC)
	j.Add(broker.Entry{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, Status: statusFilled, Message: "сигнал покупки", Time: base})
	j.Add(broker.Entry{Ticker: "NKNC", IsBuy: true, Shares: 191, Status: statusError, Message: "заявка отклонена брокером (код 30034)", Time: base.Add(time.Minute)})
	j.Add(broker.Entry{Ticker: "LKOH", IsBuy: false, Shares: 5, Price: 300, Status: statusCanceled, Message: "заявка висела дольше часа — отменена", Time: base.Add(2 * time.Minute)})
	j.Add(broker.Entry{Ticker: "GAZP", IsBuy: true, Shares: 3, Status: statusError, Message: "недостаточно средств", Time: base.Add(3 * time.Minute)})

	out := cleanEvents(j.Snapshot(), 25)
	if len(out) != 4 {
		t.Fatalf("ожидали все четыре события, включая ошибки: %+v", out)
	}
	if out[0].Ticker != "GAZP" || out[1].Ticker != "LKOH" || out[2].Ticker != "NKNC" || out[3].Ticker != "SBER" {
		t.Fatalf("ошибки и исполнения должны быть отсортированы по времени: %+v", out)
	}
}

// TestQuoteChgPct проверяет поле «динамика цены» для карты рынка: ChgPct — изменение
// последней свечи загруженного окна к первой (100 → 110 = +10%), а Price — последняя цена.
func TestQuoteChgPct(t *testing.T) {
	ind := strategy.NewComposite()
	s := Stock{Ticker: "SBER", Name: "Сбер", Sector: "Фин"}
	base := time.Date(2026, 9, 3, 10, 0, 0, 0, time.UTC)
	candles := []moex.Candle{
		{Open: 100, Close: 100, High: 101, Low: 99, Volume: 100, Begin: base},
		{Open: 100, Close: 110, High: 111, Low: 99, Volume: 200, Begin: base.Add(time.Hour)},
	}
	q := baseQuote(ind, s, candles, 0.005, 0.005, 0, 0, nil, 0, nil, 0, strategy.MTFCandles{})
	if q.Price != 110 {
		t.Fatalf("Price = %.2f, ожидали 110", q.Price)
	}
	if q.ChgPct < 9.99 || q.ChgPct > 10.01 {
		t.Fatalf("ChgPct = %.2f, ожидали ~+10%%", q.ChgPct)
	}
}

// TestHoldingsMarketValue проверяет рыночную стоимость позиций: Σ кол-во×цена;
// тикер без цены не учитывается.
// TestDashboardHandlerRoutes проверяет, что единая точка регистрации маршрутов
// (dashboard.handler()) — она же используется и графической оболочкой --gui —
// отдаёт страницы дашборда, Аналитики, Документации и пользовательский CSS.
// Рефакторинг не должен был сломать маршруты, общие для --web и --gui.
func TestAPIQuotesRespondsImmediately(t *testing.T) {
	stocks := []Stock{{Ticker: "SBER", Name: "Сбербанк"}}
	d := newDashboard(stocks, nil, nil, nil, nil, nil, nil, "test", 5, 5, 1, 0, 0, 0.02, false, true, 0.0001, 0.0001, "127.0.0.1:0")
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/api/quotes", nil)
	d.apiQuotesHandler(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("code=%d body=%s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"ticker":"SBER"`) {
		t.Fatalf("quotes should contain placeholder ticker, got %s", w.Body.String())
	}
}

func TestWebUICardNesting(t *testing.T) {
	// Удалённые карточки модулей (ИИ-модуль `aiCard` и новостной фон) не должны
	// присутствовать в дашборде. Сам ИИ-модуль на главной теперь легитимно присутствует
	// в виде графиков прогноза блока «Рынок» через /api/ai-strategy/forecasts, поэтому
	// общий префикс `/api/ai` уже не является признаком «удалённого» модуля.
	for _, gone := range []string{`id="aiCard"`, `id="newsCard"`, `/api/news`} {
		if strings.Contains(indexHTML, gone) {
			t.Fatalf("удалённый модуль всё ещё в дашборде: %q", gone)
		}
	}
	// Карточка модели существует и сбалансирована по <div>.
	a := strings.Index(indexHTML, `<div class="card shadow-sm mb-4" id="modelCard"`)
	if a < 0 {
		t.Fatalf("карточка modelCard не найдена")
	}
	next := strings.Index(indexHTML[a:], `<!-- Всплывающий график`)
	if next < 0 {
		next = strings.Index(indexHTML[a:], `</main>`)
	}
	segment := indexHTML[a : a+next]
	if strings.Count(segment, "<div") != strings.Count(segment, "</div>") {
		t.Fatalf("карточка modelCard: div не закрыт")
	}
}

func TestDashboardModelAnalyzerWithoutEngine(t *testing.T) {
	an, err := model.NewAnalyzer("")
	if err != nil {
		t.Fatal(err)
	}
	d := &dashboard{}
	if d.modelAnalyzer() != nil {
		t.Fatal("без модели и движка анализатор должен быть nil")
	}
	d.SetModel(an)
	if d.modelAnalyzer() != an {
		t.Fatal("SetModel должен быть доступен и без --trade")
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/api/model", nil)
	d.apiModelHandler(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("code=%d body=%s", w.Code, w.Body.String())
	}
	var got struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !got.Enabled {
		t.Fatalf("модель должна быть активна в web-only режиме, got %+v", got)
	}
}

func TestDashboardHandlerRoutes(t *testing.T) {
	h := (&dashboard{}).handler()
	cases := []struct {
		path string
		ct   string
		want string
	}{
		{"/", "text/html", `<!DOCTYPE`},
		{"/analytics", "text/html", `<!DOCTYPE`},
		{"/docs", "text/html", `<!DOCTYPE`},
		{"/assets/custom.css", "text/css", ""},
		{"/assets/candles.js", "text/javascript", "global.CandleChart"},
		{"/assets/price_history.js", "text/javascript", "window.TraderTipPrices"},
		{"/api/orders", "application/json", `"status"`},
		{"/api/market", "application/json", `"prep"`},
		{"/api/model", "application/json", `"enabled"`},
	}
	for _, c := range cases {
		req := httptest.NewRequest("GET", c.path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: ожидали 200, получили %d", c.path, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, c.ct) {
			t.Fatalf("%s: Content-Type = %q, ожидали содержащий %q", c.path, ct, c.ct)
		}
		if c.want != "" && !strings.Contains(rec.Body.String(), c.want) {
			t.Fatalf("%s: тело не содержит %q", c.path, c.want)
		}
		if c.ct == "text/javascript" && rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: браузер может использовать старую версию скрипта графика", c.path)
		}
	}
}

func TestHoldingsMarketValue(t *testing.T) {
	ps := []broker.Position{{Ticker: "SBER", Qty: 10}, {Ticker: "GAZP", Qty: 5}, {Ticker: "LKOH", Qty: 2}}
	prices := map[string]float64{"SBER": 100, "GAZP": 200} // LKOH — цены нет
	want := 10*100.0 + 5*200                               // 2000
	if got := holdingsMarketValue(ps, prices); got != want {
		t.Fatalf("получили %.2f, ожидали %.2f", got, want)
	}
}

// Маркеры сделок для графика: лонг даёт покупку на входе и продажу на выходе, шорт —
// наоборот; посторонний тикер и события вне окна [from, to) отбрасываются.
// TestHistMarkersForToday — на графике показываются только сделки ЗА СЕГОДНЯ (по МСК):
// вчерашние сделки не дают отметок, сегодняшняя даёт пару «вход/выход».
func TestHistMarkersForToday(t *testing.T) {
	now := time.Date(2026, 9, 3, 15, 0, 0, 0, risk.MSK)
	ts := time.RFC3339
	// Сегодняшняя сделка: вход и выход — в пределах текущего дня (не граничит с полночью).
	today := []trades.Trade{
		{Ticker: "NVTK",
			EntryTime: now.Add(-2 * time.Hour).Format(ts), EntryPrice: 100,
			ExitTime: now.Add(-time.Hour).Format(ts), ExitPrice: 99},
		// Вчерашняя — попадает в Range, но НЕ должна попасть в сегодняшние отметки.
		{Ticker: "NVTK",
			EntryTime: now.AddDate(0, 0, -1).Add(-2 * time.Hour).Format(ts), EntryPrice: 90,
			ExitTime: now.AddDate(0, 0, -1).Add(-time.Hour).Format(ts), ExitPrice: 91},
	}
	markers, n := histMarkersForTodayAt(today, "NVTK", now)
	if n != 1 {
		t.Fatalf("ожидали 1 сделку за сегодня, получили %d", n)
	}
	if len(markers) != 2 {
		t.Fatalf("ожидали 2 отметки (вход+выход) у сегодняшней сделки, получили %d: %+v", len(markers), markers)
	}
	// Чужой тикер — пусто.
	if m, c := histMarkersForTodayAt(today, "GAZP", now); c != 0 || len(m) != 0 {
		t.Fatalf("чужой тикер не должен давать сегодняшних сделок: %+v %d", m, c)
	}
}

func TestHistMarkersFor(t *testing.T) {
	in := time.Date(2026, 9, 3, 10, 0, 0, 0, time.UTC)
	out := in.Add(3 * time.Hour)
	ts := time.RFC3339
	tr := []trades.Trade{
		{Ticker: "SBER", EntryTime: in.Format(ts), EntryPrice: 100, ExitTime: out.Format(ts), ExitPrice: 105},                                                 // лонг: покупка→продажа
		{Ticker: "GAZP", EntryTime: in.Format(ts), EntryPrice: 200, ExitTime: out.Format(ts), ExitPrice: 190, IsShort: true},                                  // шорт: продажа→покупка
		{Ticker: "LKOH", EntryTime: in.Add(-10 * 24 * time.Hour).Format(ts), EntryPrice: 50, ExitTime: in.Add(-9 * 24 * time.Hour).Format(ts), ExitPrice: 53}, // вне окна — пропустить
	}
	from, to := in.Add(-24*time.Hour), in.Add(24*time.Hour)
	m := histMarkersFor(tr, "SBER", from, to)
	// Для SBER: вход-покупка и выход-продажа.
	wantL := []struct {
		side  string
		price float64
	}{{"покупка", 100}, {"продажа", 105}}
	if len(m) != 2 {
		t.Fatalf("SBER: ожидали 2 маркера, получили %d: %+v", len(m), m)
	}
	for i, w := range wantL {
		if m[i].Side != w.side || m[i].Price != w.price {
			t.Fatalf("SBER маркер %d: got %+v, ожидали side=%s price=%.0f", i, m[i], w.side, w.price)
		}
	}
	// Для GAZP (шорт): вход-продажа → выход-покупка.
	mG := histMarkersFor(tr, "GAZP", from, to)
	if len(mG) != 2 || mG[0].Side != "продажа" || mG[1].Side != "покупка" {
		t.Fatalf("GAZP шорт: ожидали продажа→покупка, получили %+v", mG)
	}
	if mG[0].Price != 200 || mG[1].Price != 190 {
		t.Fatalf("GAZP цены маркеров неверны: %+v", mG)
	}
	// LKOH вне окна — маркеров нет.
	if m := histMarkersFor(tr, "LKOH", from, to); len(m) != 0 {
		t.Fatalf("сделки вне окна не должны давать маркеры, получили %+v", m)
	}
	// Несуществующий тикер — пусто.
	if m := histMarkersFor(tr, "NLMK", from, to); len(m) != 0 {
		t.Fatalf("чужой тикер не должен давать маркеры, получили %+v", m)
	}
}

// TestAPIRiskExposesShortLimit проверяет, что отдельный лимит шортов виден в UI/API.
func TestAPIRiskExposesShortLimit(t *testing.T) {
	rk := risk.New(risk.Config{MaxPosShare: 0.04, MaxShortShare: 0.03})
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), rk, execution.CostModel{}, false)
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/api/risk", nil)
	(&dashboard{eng: eng}).apiRiskHandler(w, r)
	var got struct {
		MaxPosShare   float64 `json:"maxPosShare"`
		MaxShortShare float64 `json:"maxShortShare"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.MaxPosShare != 0.04 || got.MaxShortShare != 0.03 {
		t.Fatalf("лимиты риска неверны: %+v", got)
	}
}

// writeAIDay пишет сырой файл дня тикера (анализ-бары 5м) для фолбэк-теста графика блока рынка.
func writeAIDay(t *testing.T, root string, date time.Time, ticker string, closes []float64) {
	t.Helper()
	writeDeclaredAIForecastDay(t, root, date, ticker, closes)
}

func TestAITickerForecastComputeFallsBackToLastDay(t *testing.T) {
	// Когда «сегодня» ещё не имеет собранных баров (сбор не начался / рынок закрыт), график
	// блока рынка должен откатиться на ближайший прошлый день с данными и пометить DayShown.
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	ai := aistrat.NewAIStrategy(cfg, func(string) {})
	rawRoot, _ := cfg.Dir("raw")
	now := time.Now()
	for i := 6; i >= 1; i-- { // 6 прошедших дней с данными, сегодня — данные отсутствуют
		day := now.AddDate(0, 0, -i)
		closes := make([]float64, 60)
		for j := range closes {
			closes[j] = 100 + float64(i) + float64(j)*0.1
		}
		writeAIDay(t, rawRoot, day, "SBER", closes)
	}

	d := &dashboard{ai: ai}
	f := d.aiTickerForecastCompute(now, "SBER")
	if f.DayShown == "" {
		t.Fatal("при отсутствии данных за сегодня ожидали фолбэк на прошлый день (DayShown)")
	}
	if len(f.Bars) == 0 {
		t.Fatal("фолбэк должен дать бары из прошлого дня")
	}
	// Запрошенный день остаётся «сегодня» (для клиента), а DayShown — реальная дата данных.
	if f.Day != now.Format("2006-01-02") {
		t.Fatalf("Day должен быть запрошенным днём, получили %s", f.Day)
	}

	// Когда в запрошенный день данные ЕСТЬ — фолбэка нет (DayShown пуст), бары текущего дня.
	writeAIDay(t, rawRoot, now, "SBER", []float64{200, 201, 202, 203, 204})
	f2 := d.aiTickerForecastCompute(now, "SBER")
	if f2.DayShown != "" {
		t.Fatalf("при наличии данных в запрошенный день фолбэк не нужен, получили DayShown=%s", f2.DayShown)
	}
	if len(f2.Bars) != 5 {
		t.Fatalf("ожидали 5 баров текущего дня, получили %d", len(f2.Bars))
	}
}

// A module recommendation without a verified price point must not advertise
// an executable price forecast in the market view.
func TestAPIMarketAI2(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "predictions.json")
	published := time.Now().Add(-time.Minute).Truncate(time.Second)
	raw := map[string]any{
		"generated_at": published.Format(time.RFC3339),
		"timeframe":    "15min",
		"horizon":      10,
		"tickers": map[string]any{
			// BUY мета-модели без подтверждённого горизонта цены.
			"SBER": map[string]any{"direction": 1, "confidence": 0.8, "expected_return": 0.006,
				"risk_score": 0.3, "meta_pass": true},
			// SELL, но мета отсекла — и модуль, и прогноз молчат (HOLD/нет действия).
			"GAZP": map[string]any{"direction": -1, "confidence": 0.9, "expected_return": -0.005,
				"meta_pass": false},
			// Мета-модель допущена и выбрала HOLD.
			"LKOH": map[string]any{"direction": 0, "confidence": 0.5, "expected_return": 0.001,
				"meta_pass": true},
			"T": map[string]any{"direction": 1, "confidence": 0.9, "expected_return": 0.05,
				"meta_pass": true},
		},
	}
	for ticker, data := range raw["tickers"].(map[string]any) {
		rec := data.(map[string]any)
		at := published
		if ticker == "T" {
			at = at.Add(-time.Hour)
			rec["published_at"] = at.Format(time.RFC3339)
		}
		rec["schema_version"] = "causal-v2"
		rec["as_of"] = at.Add(-time.Minute).Format(time.RFC3339)
		rec["valid_until"] = at.Add(15 * time.Minute).Format(time.RFC3339)
		rec["validation_status"] = "complete"
		if ticker == "GAZP" {
			rec["validation_status"] = "unvalidated"
		}
	}
	b, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	d := &dashboard{quotes: []Quote{{Ticker: "SBER"}, {Ticker: "GAZP"}, {Ticker: "LKOH"}, {Ticker: "T"}},
		ai2: NewAI2(path, 0)}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/api/market", nil)
	d.apiMarketHandler(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("code=%d body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		AI2Enabled bool       `json:"ai2Enabled"`
		Prep       []prepResp `json:"prep"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.AI2Enabled || len(resp.Prep) != 4 {
		t.Fatalf("ожидали ai2Enabled=true и 4 prep-строки, got %+v", resp)
	}
	by := map[string]prepResp{}
	for _, p := range resp.Prep {
		by[p.Ticker] = p
	}
	s := by["SBER"]
	if !s.AI2On || s.AI2Action != "BUY" || !s.AI2MetaPass || s.AI2Confidence != 0.8 || s.AI2Risk != 0.3 {
		t.Fatalf("SBER «ИИ2-модуль»: %+v", s)
	}
	if s.AI2ProgAction != "" || s.AI2ProgReturnPct != nil || s.AI2ProgHorizon != 0 || s.AI2ProgIssue == "" {
		t.Fatalf("SBER «ИИ2-прогноз»: %+v", s)
	}
	g := by["GAZP"]
	if !g.AI2On || g.AI2Action != "HOLD" || g.AI2ProgAction != "" || g.AI2MetaPass || g.AI2ProgReturnPct != nil {
		t.Fatalf("GAZP: мета отсекла — HOLD без прогнозного действия: %+v", g)
	}
	l := by["LKOH"]
	if l.AI2Action != "HOLD" || l.AI2ProgAction != "" || l.AI2ProgReturnPct != nil {
		t.Fatalf("LKOH: слабый ER — HOLD: %+v", l)
	}
	if expired := by["T"]; expired.AI2On || expired.AI2Issue != "prediction_expired" || expired.AI2ProgReturnPct != nil {
		t.Fatalf("expired estimate presented as fresh: %+v", expired)
	}
}

// TestAPIMarketAI2Disabled — без predictions.json/ансамбля блок ИИ2 молчит:
// ai2Enabled=false, поля строк пусты (старое поведение не меняется).
func TestAPIMarketAI2Disabled(t *testing.T) {
	d := &dashboard{quotes: []Quote{{Ticker: "SBER"}}}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/api/market", nil)
	d.apiMarketHandler(w, r)
	var resp struct {
		AI2Enabled bool       `json:"ai2Enabled"`
		Prep       []prepResp `json:"prep"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.AI2Enabled {
		t.Fatal("без ИИ2 флаг ai2Enabled должен быть false")
	}
	for _, p := range resp.Prep {
		if p.AI2On || p.AI2Action != "" || p.AI2ProgAction != "" {
			t.Fatalf("без ИИ2 поля ИИ2 должны быть пусты: %+v", p)
		}
	}
}

// TestAIForecastAtAI2 — страница /ai-forecast получает розовый путь ИИ2 из
// /api/ai-strategy/forecast-at за ДЕНЬ ПРОГНОЗА; на исторический день точки не отдаются
// (они вне оси времени графика того дня).
func TestAIForecastAtAI2(t *testing.T) {
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	ai := aistrat.NewAIStrategy(cfg, func(string) {})
	rawRoot, _ := cfg.Dir("raw")
	now := time.Date(2026, 10, 2, 10, 20, 0, 0, risk.MSK)
	writeAIDay(t, rawRoot, now, "SBER", []float64{100, 101, 102, 103, 104})
	// Бары за вчера: исторический день должен пройти до блока ИИ2 (реплей на ползунке).
	writeAIDay(t, rawRoot, now.AddDate(0, 0, -1), "SBER", []float64{98, 99, 100, 101, 102})

	// predictions.json с прогнозными точками за сегодня (МСК).
	dir := t.TempDir()
	known := now.Truncate(15 * time.Minute)
	msk15 := func(i int) time.Time { return known.Add(time.Duration(15*i) * time.Minute) }
	raw := map[string]any{
		"generated_at": now.Add(20 * time.Minute).Format(time.RFC3339), "timeframe": "15min", "horizon": 3,
		"tickers": map[string]any{"SBER": map[string]any{
			"schema_version": "causal-v2", "source_bar": msk15(-1), "as_of": known, "valid_until": msk15(2),
			"published_at": now.Format(time.RFC3339),
			"direction":    1, "confidence": 0.7, "expected_return": 0.005, "meta_pass": true,
			"forecast_quality": ai2ForecastQualityFixture(1, 2, 3),
			"forecast": []AI2Point{
				{Time: msk15(1), Price: 105, Lo: 104, Hi: 107},
				{Time: msk15(2), Price: 105.5, Lo: 104, Hi: 107},
				{Time: msk15(3), Price: 106, Lo: 104, Hi: 107},
			},
		}},
	}
	b, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	pj := filepath.Join(dir, "predictions.json")
	if err := os.WriteFile(pj, b, 0o644); err != nil {
		t.Fatal(err)
	}

	d := &dashboard{ai: ai, ai2: NewAI2(pj, 0)}
	call := func(day, at string) (int, bool, string) {
		w := httptest.NewRecorder()
		q := url.Values{"ticker": {"SBER"}, "day": {day}}
		if at != "" {
			q.Set("t", at)
		}
		r := httptest.NewRequest(http.MethodGet, "/api/ai-strategy/forecast-at?"+q.Encode(), nil)
		d.apiAIForecastAtHandler(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("code=%d body=%s", w.Code, w.Body.String())
		}
		var resp struct {
			Forecast2 []AI2Point `json:"forecast2"`
			AI2       *AI2Rec    `json:"ai2"`
			Issue     string     `json:"ai2Issue"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		return len(resp.Forecast2), resp.AI2 != nil, resp.Issue
	}
	if n, module, issue := call(now.Format("2006-01-02"), ""); n != 3 || !module || issue != "" {
		t.Fatalf("за день прогноза ожидали 3 точки ИИ2, получили %d", n)
	}
	if n, module, issue := call(now.Format("2006-01-02"), "10:19"); n != 0 || module || issue != "prediction_after_selected_time" {
		t.Fatalf("ИИ2 доступен до публикации: модель=%t, точек=%d", module, n)
	}
	// Forecasts generated later must never appear on an earlier day.
	if n, module, _ := call(now.AddDate(0, 0, -1).Format("2006-01-02"), ""); n != 0 || module {
		t.Fatalf("forecast from the future shown in historical chart: %d", n)
	}

	old := raw["tickers"].(map[string]any)["SBER"].(map[string]any)
	delete(old, "forecast_quality")
	old["forecast"] = append(old["forecast"].([]AI2Point), AI2Point{Time: msk15(4), Price: 107, Lo: 106, Hi: 108})
	b, err = json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pj, b, 0o644); err != nil {
		t.Fatal(err)
	}
	d.ai2 = NewAI2(pj, 0)
	for name, handler := range map[string]http.HandlerFunc{
		"report": d.apiAIStrategyHandler,
		"slider": d.apiAIForecastAtHandler,
	} {
		t.Run(name, func(t *testing.T) {
			w := httptest.NewRecorder()
			handler(w, httptest.NewRequest(http.MethodGet, "/?ticker=SBER&day="+now.Format(time.DateOnly), nil))
			var result struct {
				Bars             []json.RawMessage
				AI2              *AI2Rec
				Forecast2        []AI2Point
				Forecast3        []AI2Point
				AI2ForecastIssue string
				Plan             *aistrat.ForecastTradePlan
			}
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if w.Code != http.StatusOK || len(result.Bars) != 5 || result.AI2 == nil || result.AI2.Direction != 1 ||
				len(result.AI2.Forecast)+len(result.Forecast2)+len(result.Forecast3) != 0 || result.AI2ForecastIssue != "forecast_evidence_missing" {
				t.Fatal("older forecast should retain observed prices and recommendation with explicit chart refusal", w.Body.String())
			}
			if result.Plan != nil && slices.ContainsFunc(result.Plan.Points, func(p aistrat.ForecastTradePoint) bool { return p.Source == "ai2" }) {
				t.Fatal("unverified forecast produced a trade plan", result.Plan)
			}
		})
	}
	w := httptest.NewRecorder()
	d.apiAIForecastsHandler(w, httptest.NewRequest(http.MethodGet, "/api/ai-strategy/forecasts?tickers=SBER&day="+now.Format(time.DateOnly), nil))
	var batch struct{ Forecasts map[string]aiTickerForecast }
	if err := json.Unmarshal(w.Body.Bytes(), &batch); w.Code != http.StatusOK || err != nil {
		t.Fatal("market forecast API", w.Code, err)
	}
	market := batch.Forecasts["SBER"]
	if len(market.Bars) != 5 || market.AI2Rec == nil || len(market.Forecast2)+len(market.AI2Rec.Forecast) != 0 || market.AI2ForecastIssue != "forecast_evidence_missing" {
		t.Fatal("market chart differs from report and slider", market)
	}
}

// The chart keeps original future points and the outcomes keep settled targets.
func TestAI2ForecastPreservesPricesCompute(t *testing.T) {
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	ai := aistrat.NewAIStrategy(cfg, func(string) {})
	rawRoot, _ := cfg.Dir("raw")
	now := time.Date(2026, 10, 2, 10, 20, 0, 0, risk.MSK)
	writeAIDay(t, rawRoot, now, "SBER", []float64{100, 101, 102, 103, 104, 105, 106})

	dir := t.TempDir()
	// Прогон питона с якорем УТРОМ (последний CSV-бар на момент запуска прогона).
	known := now.Truncate(15 * time.Minute)
	anchor := known.Add(15 * time.Minute)
	raw := map[string]any{
		"generated_at": known.Format(time.RFC3339), "timeframe": "15min", "horizon": 3,
		"tickers": map[string]any{"SBER": map[string]any{
			"schema_version": "causal-v2", "source_bar": known.Add(-15 * time.Minute), "as_of": known, "valid_until": known.Add(30 * time.Minute),
			"direction": 1, "confidence": 0.7, "expected_return": 0.005, "meta_pass": true,
			"forecast_quality": ai2ForecastQualityFixture(1, 2, 3),
			"forecast": []map[string]any{
				{"time": anchor.Format(time.RFC3339), "price": 104.0, "lo": 102.0, "hi": 106.0},
				{"time": anchor.Add(15 * time.Minute).Format(time.RFC3339), "price": 104.4, "lo": 102.2, "hi": 106.6},
				{"time": anchor.Add(30 * time.Minute).Format(time.RFC3339), "price": 104.8, "lo": 102.4, "hi": 107.2},
			},
		}},
	}
	b, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	pj := filepath.Join(dir, "predictions.json")
	if err := os.WriteFile(pj, b, 0o644); err != nil {
		t.Fatal(err)
	}
	d := &dashboard{ai: ai, ai2: NewAI2(pj, 0)}
	f := d.aiTickerForecastCached(now, "SBER")
	if len(f.Bars) != 7 || len(f.Forecast2) != 2 {
		t.Fatalf("expected seven observed bars and two future targets: %d, %+v", len(f.Bars), f.Forecast2)
	}
	if !f.Forecast2[0].Time.Equal(anchor.Add(15*time.Minute)) || f.Forecast2[0].Price != 104.4 ||
		!f.Forecast2[1].Time.Equal(anchor.Add(30*time.Minute)) || f.Forecast2[1].Price != 104.8 {
		t.Fatal("original forecast times or prices changed", f.Forecast2)
	}
	if f.AI2Rec == nil || len(f.AI2Rec.Outcomes) != 3 {
		t.Fatalf("missing forecast outcomes: %+v", f.AI2Rec)
	}
	settled := f.AI2Rec.Outcomes[0]
	if !settled.Time.Equal(anchor) || settled.Price != 104 || settled.Status != "observed" || settled.Actual != 105 {
		t.Fatalf("settled target lost its forecast or actual close: %+v", settled)
	}
}

// TestTuneGridAPI checks conflict while busy and retry after a terminal failure.
// No research declaration or market data is supplied: no experiment may run.
func TestTuneGridAPI(t *testing.T) {
	dir := t.TempDir()
	tmpCwd := t.TempDir()
	oldCwd, _ := os.Getwd()
	if err := os.Chdir(tmpCwd); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(oldCwd) }()
	d := &dashboard{tuneDataDir: dir}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/tune/grid", d.apiTuneGridStartHandler)
	mux.HandleFunc("/api/tune/grid/state", d.apiTuneGridStateHandler)
	mux.HandleFunc("/api/tune/grid/cancel", d.apiTuneGridCancelHandler)
	mux.HandleFunc("/api/tune/grid/apply", d.apiTuneGridApplyHandler)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	// A fixed active-job fixture makes the conflict test independent of how
	// quickly a separately launched, invalid research request fails.
	g := d.gridJobP()
	g.mu.Lock()
	g.running = true
	g.st = gridState{Running: true, Phase: "active fixture"}
	g.mu.Unlock()
	conflict, err := http.Post(srv.URL+"/api/tune/grid", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	conflict.Body.Close()
	if conflict.StatusCode != http.StatusConflict {
		t.Fatalf("active job: %d, expected 409", conflict.StatusCode)
	}
	g.mu.Lock()
	g.running = false
	g.st = gridState{}
	g.mu.Unlock()
	// Both attempts must be admitted, fail honestly, release their slot and
	// finish before the test restores CWD. A completed failure is not a busy job.
	for attempt := 0; attempt < 2; attempt++ {
		resp, err := http.Post(srv.URL+"/api/tune/grid", "application/json", strings.NewReader(`{"days":30,"top":20,"workers":2}`))
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"ok":true`) {
			t.Fatalf("attempt %d: %d %s %v", attempt, resp.StatusCode, body, err)
		}
		complete := false
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			r, err := http.Get(srv.URL + "/api/tune/grid/state")
			if err != nil {
				t.Fatal(err)
			}
			var st gridState
			err = json.NewDecoder(r.Body).Decode(&st)
			r.Body.Close()
			if err != nil {
				t.Fatal(err)
			}
			g.mu.Lock()
			active, hasCancel := g.running, g.cancel != nil
			g.mu.Unlock()
			if !active && !st.Running {
				if st.Phase != "ошибка" || st.Error == "" || hasCancel {
					t.Fatalf("invalid terminal failure: %+v cancel=%v", st, hasCancel)
				}
				complete = true
				break
			}
			time.Sleep(time.Millisecond)
		}
		if !complete {
			t.Fatal("background request did not release its slot before test teardown")
		}
	}
}

// TestTuneGridApplyWithoutRun — «закрепить» без завершённого перебора — честный 409.
func TestTuneGridApplyWithoutRun(t *testing.T) {
	dir := t.TempDir()
	d := &dashboard{tuneDataDir: dir}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/tune/grid/apply", d.apiTuneGridApplyHandler)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	resp, err := http.Post(srv.URL+"/api/tune/grid/apply", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("apply без прогона: %d, ожидался 409", resp.StatusCode)
	}
}
