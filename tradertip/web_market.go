package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
	"tradertip/internal/strategy"
)

// Файл web_market.go — сводка рынка и рисков: карта/преп, риск-панель и метрики рынка.

// riskResp — состояние рискового движка для карточки «Риски» в UI.
type riskResp struct {
	Halted        bool    `json:"halted"` // робот остановлен до конца дня
	Reason        string  `json:"reason,omitempty"`
	ErrHalted     bool    `json:"errHalted"`           // есть бумаги с паузой входов из-за ошибок заявок
	ErrReason     string  `json:"errReason,omitempty"` // перечень бумаг на паузе
	DayPnL        float64 `json:"dayPnl"`              // дневная просадка/прибыль, доля
	MaxDailyLoss  float64 `json:"maxDailyLoss"`
	MaxPosShare   float64 `json:"maxPosShare"`
	MaxShortShare float64 `json:"maxShortShare"`
	ShortLeverage float64 `json:"shortLeverage"`
	PerTradeRisk  float64 `json:"perTradeRisk"`
	Intraday      bool    `json:"intraday"`               // включён внутридневной режим
	IntradayNote  string  `json:"intradayNote,omitempty"` // человекочитаемая строка режима

	// Signals — forward-метрики качества сигналов (точность/средний выигрыш/проигрыш).
	Signals SignalsMetrics `json:"signals,omitempty"`
}

func (d *dashboard) apiRiskHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if d.eng == nil {
		_ = json.NewEncoder(w).Encode(riskResp{})
		return
	}
	st := d.eng.RiskState()
	cfg := d.eng.RiskConfig()
	// Пауза входов из-за ошибок заявок — по-тикетерная: сводка перечисляет бумаги
	// на паузе (ошибка одной бумаги остальные не трогает).
	ht := d.eng.ErrHaltedTickers()
	errReason := ""
	if len(ht) > 0 {
		errReason = fmt.Sprintf("пауза новых входов по бумагам (%d): %s", len(ht), strings.Join(ht, ", "))
	}
	resp := riskResp{
		Halted:        st.Halted,
		Reason:        st.HaltReason,
		ErrHalted:     len(ht) > 0,
		ErrReason:     errReason,
		DayPnL:        st.DayPnL,
		MaxDailyLoss:  cfg.MaxDailyLoss,
		MaxPosShare:   cfg.MaxPosShare,
		MaxShortShare: cfg.MaxShortShare,
		ShortLeverage: cfg.ShortLeverage,
		PerTradeRisk:  cfg.PerTradeRisk,
	}
	if iday := d.eng.Intraday(); iday != nil && iday.Config().Enabled {
		resp.Intraday = true
		resp.IntradayNote = iday.Summary()
	}
	if tr := d.eng.SignalTracker(); tr != nil {
		resp.Signals = tr.Metrics()
	}
	_ = json.NewEncoder(w).Encode(resp)
}

type marketBreadth struct {
	Buy   int `json:"buy"`
	Sell  int `json:"sell"`
	Hold  int `json:"hold"`
	Total int `json:"total"`
}

type marketVol struct {
	Avg     float64 `json:"avg"`     // средняя реализованная волатильность по бумагам
	Max     float64 `json:"max"`     // максимальная
	MostVol string  `json:"mostVol"` // тикер с максимальной волатильностью
}

type prepResp struct {
	Ticker      string  `json:"ticker"`
	Name        string  `json:"name"`
	Action      string  `json:"action"` // купить | продать | держать
	Stage       string  `json:"stage"`  // готова / набюдение / причина пропуска
	Ready       bool    `json:"ready"`  // готова ли заявка к исполнению сейчас
	Score       float64 `json:"score"`  // композитный балл силы [-1,1]
	Signal      string  `json:"signal"` // ПОКУПАТЬ | ПРОДАВАТЬ | НЕ ТОРГОВАТЬ
	Regime      string  `json:"regime,omitempty"`
	Vol         float64 `json:"vol,omitempty"` // волатильность, %
	BuyLimit    float64 `json:"buyLimit,omitempty"`
	SellLimit   float64 `json:"sellLimit,omitempty"`
	StopLoss    float64 `json:"stopLoss,omitempty"`
	TakeProfit  float64 `json:"takeProfit,omitempty"`
	BuyBudget   float64 `json:"buyBudget,omitempty"`
	ShortBudget float64 `json:"shortBudget,omitempty"`
	Reason      string  `json:"reason,omitempty"`

	// Подробности расчётов (для разворачиваемой строки «подготовки заявок»).
	StratsMap map[string]float64 `json:"stratsMap,omitempty"` // сила каждой стратегии набора
	Strategy  string             `json:"strategy,omitempty"`  // имя сильнейшей сработавшей
	ModelOn   bool               `json:"modelOn,omitempty"`   // включён ли анализатор сделок
	ModelBias float64            `json:"modelBias,omitempty"` // смещение нейросети сделок по сетапу
	ModelEdge float64            `json:"modelEdge,omitempty"` // «чистая» оценка сети сетапа [-1,1]

	// Рекомендация ИИ-модуля (Блок 5): справочный сигнал, считаемый независимым фоном.
	// Заполняется в apiMarketHandler из d.ai — не управляет заявками, только отображается.
	AIOn         bool    `json:"aiOn,omitempty"`         // включён ли ИИ-модуль онлайн
	AIAction     string  `json:"aiAction,omitempty"`     // BUY / SELL / HOLD
	AIConfidence float64 `json:"aiConfidence,omitempty"` // уверенность модели в действии (0..1)
	AITrained    bool    `json:"aiTrained,omitempty"`    // модель уже обучена (или «сбор данных»)
	AIPrice      float64 `json:"aiPrice,omitempty"`      // цена последнего бара в оценке модуля

	// Стратегия «ИИ-прогноз» (13-я в наборе): точки входа/выхода по прогнозной кривой
	// остатка дня (aistrat.ForecastTradePlan). Заполняется в apiMarketHandler из d.ai.
	AIProgOn        bool    `json:"aiProgOn,omitempty"`        // есть прибыльный сетап на прогнозе
	AIProgAction    string  `json:"aiProgAction,omitempty"`    // BUY / SELL / HOLD
	AIProgReturnPct float64 `json:"aiProgReturnPct,omitempty"` // ожидаемая доходность сетапа, %
	AIProgReason    string  `json:"aiProgReason,omitempty"`    // человекочитаемое обоснование
	AIProgEntry     string  `json:"aiProgEntry,omitempty"`     // HH:MM точки входа
	AIProgExit      string  `json:"aiProgExit,omitempty"`      // HH:MM точки выхода

	// Прогнозы python-ансамбля ИИ2 (predictions.json, main_ai2.go): «ИИ2-модуль» —
	// направление мета-модели, «ИИ2-прогноз» — ожидаемая доходность за горизонт.
	// Заполняется в apiMarketHandler из d.ai2 — справочно, заявки не создаёт.
	AI2On            bool    `json:"ai2On"`                      // есть прогноз ИИ2 по тикеру
	AI2Action        string  `json:"ai2Action,omitempty"`        // BUY / SELL / HOLD («ИИ2-модуль»)
	AI2Confidence    float64 `json:"ai2Confidence,omitempty"`    // уверенность мета-модели (0..1)
	AI2MetaPass      bool    `json:"ai2MetaPass"`                // мета-модель пропустила сигнал
	AI2Risk          float64 `json:"ai2Risk,omitempty"`          // risk_score (0..1)
	AI2ProgAction    string  `json:"ai2ProgAction,omitempty"`    // BUY / SELL / HOLD («ИИ2-прогноз»)
	AI2ProgReturnPct float64 `json:"ai2ProgReturnPct,omitempty"` // ожидаемая доходность за горизонт, %
	AI2ProgHorizon   int     `json:"ai2ProgHorizon,omitempty"`   // горизонт прогноза, баров M15

	// Применилась бы стратегия на самом деле (создалась бы заявка): EnterOK=true, если
	// все гейты нового входа в decide()/Cycle пройдены; Gates — не пройденные проверки
	// (пусто при EnterOK), каждая с коротким именем и пояснением. Это и есть ответ на
	// «почему при рекомендации «покупать» заявка не создаётся».
	EnterOK bool       `json:"enterOk"`
	Gates   []prepGate `json:"gates,omitempty"`
}

// prepGate — одна не пройденная проверка нового входа (для таблицы в блоке
// «подготовка заявок»): Name — короткий заголовок строки, Detail — пояснение.
type prepGate struct {
	Name   string `json:"name"`
	Detail string `json:"detail"`
}

// marketResp — сводка рынка: настроение (бычий/медвежий), волатильность,
// режимы и подготовка заявок по всему списку.
type marketResp struct {
	Updated   time.Time      `json:"updated"`
	Mood      string         `json:"mood"`      // бычий | медвежий | нейтральный | нет данных
	MoodScore float64        `json:"moodScore"` // взвешенный балл рынка в [-1,1]
	Breadth   marketBreadth  `json:"breadth"`
	Vol       marketVol      `json:"vol"`
	Regimes   map[string]int `json:"regimes"` // тренд/боковик/волатильность
	TopBuy    string         `json:"topBuy,omitempty"`
	TopSell   string         `json:"topSell,omitempty"`
	Prep      []prepResp     `json:"prep"`
	// Observed — рекомендации «слоя наблюдения» (trade execution layer): движок ведёт их,
	// но заявки ещё НЕ созданы — ждут подтверждения (--exec-confirm циклов + --exec-hold).
	Observed []obsInfo `json:"observed,omitempty"`
	// AIProgBuffer — буферные заявки ИИ-прогноза (engine_aibuf.go): отложенные вход/выход
	// по времени прогноза, которые «висят» до наступления времени. Цена не показывается —
	// она не фиксируется, только время.
	AIProgBuffer []aiBufInfo `json:"aiProgBuffer,omitempty"`
	// AI2Enabled — включён ли python-ансамбль ИИ2 (predictions.json): UI показывает
	// блоки «ИИ2-модуль»/«ИИ2-прогноз» в столбцах ИИ только при включённом ансамбле.
	AI2Enabled bool `json:"ai2Enabled,omitempty"`
}

func (d *dashboard) apiMarketHandler(w http.ResponseWriter, r *http.Request) {
	d.mu.RLock()
	quotes := d.quotes
	free := d.freeCapital
	d.mu.RUnlock()
	resp := marketSummary(quotes, free, d.eng)
	// Прогнозы python-ансамбля ИИ2: «ИИ2-модуль» (направление мета-модели) и «ИИ2-прогноз»
	// (ожидаемая доходность за горизонт) — справочно, как и ИИ-модуль выше. Логика срабатывания
	// — зеркало провайдеров стратегий (main_ai2.go): meta_pass обязателен, порог |ER| ≥ 0.25%.
	if d.ai2 != nil {
		resp.AI2Enabled = true
		for i := range resp.Prep {
			rec := d.ai2.RecommendationByTicker(resp.Prep[i].Ticker)
			if rec == nil {
				continue
			}
			resp.Prep[i].AI2On = true
			resp.Prep[i].AI2MetaPass = rec.MetaPass
			resp.Prep[i].AI2Confidence = rec.Confidence
			resp.Prep[i].AI2Risk = rec.RiskScore
			switch {
			case rec.MetaPass && rec.Direction > 0:
				resp.Prep[i].AI2Action = "BUY"
			case rec.MetaPass && rec.Direction < 0:
				resp.Prep[i].AI2Action = "SELL"
			default:
				resp.Prep[i].AI2Action = "HOLD"
			}
			switch {
			case rec.MetaPass && rec.ExpectedReturn >= 0.0025:
				resp.Prep[i].AI2ProgAction = "BUY"
			case rec.MetaPass && rec.ExpectedReturn <= -0.0025:
				resp.Prep[i].AI2ProgAction = "SELL"
			}
			resp.Prep[i].AI2ProgReturnPct = rec.ExpectedReturn * 100
			resp.Prep[i].AI2ProgHorizon = d.ai2.Horizon()
		}
	}
	// Справочная рекомендация ИИ-модуля в блоке «подготовка заявок»: модуль считает
	// сигнал независимым фоном, поэтому подмешиваем его в prep по тикеру после сводки.
	if d.ai != nil {
		for i := range resp.Prep {
			if r := d.ai.RecommendationByTicker(resp.Prep[i].Ticker); r != nil {
				resp.Prep[i].AIOn = true
				resp.Prep[i].AIAction = r.Action
				resp.Prep[i].AIConfidence = r.Confidence
				resp.Prep[i].AITrained = r.Trained
				resp.Prep[i].AIPrice = r.Price
			}
			// Стратегия «ИИ-прогноз» по прогнозной кривой остатка дня.
			if plan := d.ai.ForecastTradePlan(time.Now(), resp.Prep[i].Ticker); plan != nil {
				resp.Prep[i].AIProgOn = plan.Signal != "HOLD"
				resp.Prep[i].AIProgAction = plan.Signal
				resp.Prep[i].AIProgReturnPct = plan.ReturnPct
				resp.Prep[i].AIProgReason = plan.Reason
				if len(plan.Entry.Time) > 16 {
					resp.Prep[i].AIProgEntry = plan.Entry.Time[11:16]
				}
				if len(plan.Exit.Time) > 16 {
					resp.Prep[i].AIProgExit = plan.Exit.Time[11:16]
				}
			}
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(resp)
}

func marketSummary(quotes []Quote, free float64, eng *Engine) marketResp {
	resp := marketResp{Updated: time.Now(), Regimes: map[string]int{}}
	var valid, volN int
	var moodSum, volSum, volMax, topBuyScore, topSellScore float64
	topBuyScore, topSellScore = -2, 2
	for i := range quotes {
		q := &quotes[i]
		if q.Error != "" || q.Price <= 0 {
			continue
		}
		valid++
		resp.Breadth.Total++
		switch q.Signal {
		case strategy.Buy:
			resp.Breadth.Buy++
			moodSum += q.Score
			if q.Score > topBuyScore {
				topBuyScore = q.Score
				resp.TopBuy = q.Ticker
			}
		case strategy.Sell:
			resp.Breadth.Sell++
			moodSum += q.Score
			if q.Score < topSellScore {
				topSellScore = q.Score
				resp.TopSell = q.Ticker
			}
		default:
			resp.Breadth.Hold++
		}
		resp.Regimes[q.Regime]++
		if q.Volatility > 0 {
			volN++
			volSum += q.Volatility
			if q.Volatility > volMax {
				volMax = q.Volatility
				resp.Vol.MostVol = q.Ticker
			}
		}
	}
	if valid > 0 {
		resp.MoodScore = moodSum / float64(valid)
		if volN > 0 {
			resp.Vol.Avg = volSum / float64(volN)
		}
		resp.Vol.Max = volMax
		switch {
		case resp.MoodScore >= 0.15:
			resp.Mood = "бычий"
		case resp.MoodScore <= -0.15:
			resp.Mood = "медвежий"
		default:
			resp.Mood = "нейтральный"
		}
	}
	resp.Prep = prepList(quotes, free, eng, time.Now())
	// Рекомендации «слоя наблюдения»: заявки по ним ещё не созданы — движок ведёт их
	// и исполнит после подтверждения. Показываем, чтобы было видно, что «в работе».
	if eng != nil {
		resp.Observed = eng.observedSnapshot(time.Now())
		// Буферные заявки ИИ-прогноза: отложенные вход/выход по времени прогноза, которые
		// «висят» до наступления времени. Показываем, чтобы было видно запланированное.
		if eng.forecastBuf != nil {
			resp.AIProgBuffer = eng.forecastBuf.snapshot(time.Now())
		}
	}
	return resp
}

// prepList строит «подготовку заявок» по каждой бумаге: действие, текущую стадию
// (готова к исполнению либо причина ожидания/пропуска) и — главное — прошла бы заявка
// через ВСЕ гейты нового входа (см. prepEntryReason) или какая проверка её бы заблокировала.
// now — текущий момент (передаётся явно, чтобы тесты были детерминированы, а не зависели
// от времени суток).
func prepList(quotes []Quote, free float64, eng *Engine, now time.Time) []prepResp {
	// Дедлайн новых входов (--last-entry) и рыночная широта (--breadth-min) считаются один
	// раз за цикл — те же гейты, что в decide() (engine_decide.go).
	allowEntries := true
	var marketUp bool = true
	if eng != nil {
		cfg := eng.cfg
		if cfg.LastEntryMinute > 0 {
			msk := now.In(time.FixedZone("MSK", 3*60*60))
			if msk.Hour()*60+msk.Minute() >= cfg.LastEntryMinute {
				allowEntries = false
			}
		}
		if cfg.BreadthMin > 0 {
			var upCnt, totCnt int
			for i := range quotes {
				q := &quotes[i]
				if len(q.Indicators) == 0 {
					continue // нет данных по бумаге — не считаем в широту
				}
				totCnt++
				if q.TrendOK && !q.TrendDown {
					upCnt++
				}
			}
			if totCnt > 0 {
				marketUp = float64(upCnt)/float64(totCnt) >= cfg.BreadthMin
			}
		}
	}

	// Копия времени последних сделок — для торгового cooldown (--cooldown). Копируем одну
	// карту на весь цикл, а не на каждую бумагу.
	lastTrade := map[string]time.Time{}
	if eng != nil {
		eng.mu.Lock()
		for k, v := range eng.lastTrade {
			lastTrade[k] = v
		}
		eng.mu.Unlock()
	}

	out := make([]prepResp, 0, len(quotes))
	for i := range quotes {
		q := &quotes[i]
		p := prepResp{Ticker: q.Ticker, Name: q.Name, Score: q.Score, Signal: string(q.Signal),
			Regime: q.Regime, Vol: q.Volatility, BuyLimit: q.BuyLimit, SellLimit: q.SellLimit,
			StopLoss: q.StopLoss, TakeProfit: q.TakeProfit,
			BuyBudget: q.BuyBudget, ShortBudget: q.ShortBudget, Reason: q.Reason,
			StratsMap: q.StratsMap, Strategy: q.Strategy}
		// Рекомендация нейросети сделок по текущему сетапу (заполнены в Cycle перед
		// решительным вызовом decide), с флагом «включен ли блок».
		if eng != nil && eng.model != nil && eng.model.Enabled() {
			p.ModelOn, p.ModelBias, p.ModelEdge = true, q.traceModel, q.traceEdge
		}
		if q.Error != "" || q.Price <= 0 {
			p.Action, p.Stage = "—", "нет данных"
			out = append(out, p)
			continue
		}
		switch q.Signal {
		case strategy.Buy:
			p.Action = "купить"
			if q.Held > 0 {
				// Позиция по тикеру уже открыта — сигнал «купить» означает ДОКУПКУ
				// (наращивание) в рамках лимита капитала на бумагу, а не игнор. Показываем
				// те же гейты входа, что и для нового лонга, чтобы было видно, пройдёт ли
				// докупка. Выход по уже открытой позиции обрабатывается отдельно.
				ok, gates := prepEntryReason(q, quotes, free, eng, now, marketUp, allowEntries, lastTrade)
				p.EnterOK, p.Gates = ok, gates
				switch {
				case ok:
					p.Stage, p.Ready = "докупка готова", true
				case len(gates) > 0:
					p.Stage = "докупка: " + firstGate(gates)
				default:
					p.Stage = "докупка (позиция уже открыта)"
				}
			} else {
				// Новый длинный вход: показываем, какие гейты его пропускают или блокируют.
				ok, gates := prepEntryReason(q, quotes, free, eng, now, marketUp, allowEntries, lastTrade)
				p.EnterOK, p.Gates = ok, gates
				if ok {
					p.Stage, p.Ready = "готова", true
				} else {
					p.Stage = firstGate(gates)
				}
			}
		case strategy.Sell:
			p.Action = "продать"
			if q.Held == 0 {
				// Сигнал Sell без позиции — это шорт-кандидат: шорт-гейты движка решают,
				// открылась бы короткая позиция.
				ok, gates := prepEntryReason(q, quotes, free, eng, now, marketUp, allowEntries, lastTrade)
				p.EnterOK, p.Gates = ok, gates
				if ok {
					p.Stage, p.Ready = "готова", true
				} else {
					p.Stage = firstGate(gates)
				}
			} else {
				p.Stage, p.Ready = "готова", true // выход по позиции — входа не гейтит
			}
		default:
			p.Action, p.Stage = "держать", "наблюдение"
		}
		out = append(out, p)
	}
	return out
}

// firstGate возвращает пояснение первой блокирующей проверки (или «—», если причин нет) —
// для ячейки «Стадия» в основной строке таблицы.
func firstGate(gates []prepGate) string {
	if len(gates) == 0 {
		return "—"
	}
	return gates[0].Detail
}

// prepEntryReason — «пройдёт ли эта бумага МИМО ЗАЯВКИ»: зеркало гейтов НОВОГО входа из
// decide() (engine_decide.go, buy/short-ветки) + ключевые гейты Cycle (engine_cycle.go). Это
// НЕ дублирует торговую логику как исполнитель — только показывает в web-блоке, применилась
// бы стратегия или какая проверка/ограничение её бы остановило. Возвращает ok = заявка
// создалась бы, и список не пройденных проверок (пуст при ok). каждая проверка — {Name, Detail}.
func prepEntryReason(q *Quote, quotes []Quote, free float64, eng *Engine, now time.Time, marketUp, allowEntries bool, lastTrade map[string]time.Time) (ok bool, gates []prepGate) {
	if eng == nil {
		// Движок автоторговли не создан (нет --trade): рекомендации считаются, а заявки
		// не выставляются в принципе — это первая и частая причина «рекомендация есть, ордеров
		// нет». Отмечаем её явно, а не показываем обманчивую «готова».
		return false, []prepGate{{Name: "движок", Detail: "движок автоторговли не запущен (нет --trade) — заявки не создаются"}}
	}
	cfg := eng.cfg
	if q.Error != "" || q.Price <= 0 {
		return false, []prepGate{{Name: "данные", Detail: "нет данных по бумаге"}}
	}
	// Каждая не пройденная проверка — строка таблицы {Имя, Пояснение}.
	block := func(name, detail string) { gates = append(gates, prepGate{Name: name, Detail: detail}) }

	// Гейты Cycle, общие для любых новых входов.
	if st := eng.RiskState(); st.Halted {
		block("риск-стоп", "пауза по риску: "+st.HaltReason)
	}
	if h, why := eng.ErrHalted(q.Ticker); h {
		block("ошибки заявок", "пауза входов по бумаге: "+why)
	}
	if iday := eng.Intraday(); iday != nil {
		if o, w := iday.EntryAllowed(now); !o {
			block("внутридневной режим", "вход закрыт: "+w)
		}
	}
	if !allowEntries {
		block("дедлайн", fmt.Sprintf("входы закрыты после %.2d:%.2d МСК (--last-entry)", cfg.LastEntryMinute/60, cfg.LastEntryMinute%60))
	}
	if lost, ago := eng.lostRecently(q.Ticker, now); lost {
		block("пауза после убытка", fmt.Sprintf("недавний стоп-лосс (%v назад) — повторный вход запрещён на %v", ago.Round(time.Second), cfg.AfterLossCooldown))
	}
	if lt, ok := lastTrade[q.Ticker]; ok && cfg.Cooldown > 0 && now.Sub(lt) < cfg.Cooldown {
		block("cooldown", fmt.Sprintf("с прошлой сделки прошло %v < %v (--cooldown)", now.Sub(lt).Round(time.Second), cfg.Cooldown))
	}

	// Дальше — только для кандидатов (нового) входа или ДОКУПКИ: покупка при нулевой
	// позиции ИЛИ при уже открытом лонге (наращивание), шорт при сигнале продажи без
	// позиции. Шорт через открытый лонг и прочие не-входы здесь не проходят — их входа
	// нет, возвращаем только общие гейты.
	isBuy := q.Signal == strategy.Buy && q.Held >= 0
	isShort := q.Signal == strategy.Sell && q.Held == 0
	if !isBuy && !isShort {
		return len(gates) == 0, gates
	}

	if isBuy {
		// Зеркало «раннего входа по ИИ» (decide, AIEarlyEntry): какие гейты снимаются
		// сильным BUY ИИ-модуля (уверенность ≥0.9), чтобы таблица не обещала блокировку,
		// которую движок на самом деле пропустит.
		aiEarly := cfg.AIEarlyEntry > 0 && q.Strategy == strategy.AIStrategyName && q.AIStrongBuy
		// Зеркало гейта пер-тикерной точности ИИ ([T320] пункт 5): таблица гейтов
		// не должна обещать ai-early проход, который движок отсечёт по истории.
		if cfg.AIEarlyMinAcc > 0 && aiEarly && q.AIAcc > 0 {
			minN := cfg.AIAccMinSamples
			if minN <= 0 {
				minN = 10
			}
			if q.AIAccN >= minN && q.AIAcc < cfg.AIEarlyMinAcc {
				block("ai-точность", fmt.Sprintf("историческая точность ИИ по тикеру %.0f%% (%d прогнозов) < порога %.0f%% — байпас запрещён", q.AIAcc*100, q.AIAccN, cfg.AIEarlyMinAcc*100))
			}
		}
		if q.Score <= 0 {
			block("сила сигнала", fmt.Sprintf("балл композита %.2f ≤ 0 — рекомендация без силы входа", q.Score))
		}
		if cfg.AvoidSideways && q.Regime == "боковик" && !aiEarly {
			block("боковик", "рынок в боковике — направленности нет (--avoid-sideways)")
		}
		if cfg.RangeGuard && q.Regime == "боковик" && cfg.RangeMinScore > 0 && q.Score < cfg.RangeMinScore && !aiEarly {
			block("боковик", fmt.Sprintf("балл %.2f ниже повышенного порога %.2f (--range-min-score)", q.Score, cfg.RangeMinScore))
		}
		if cfg.SidewaysTrendVeto && q.Regime == "боковик" && trendingStrategies[q.Strategy] {
			block("боковик-тренд", fmt.Sprintf("трендовая стратегия «%s» во флэте", q.Strategy))
		}
		if cfg.MinEntryScore > 0 && q.Score < cfg.MinEntryScore {
			block("min-score", fmt.Sprintf("балл %.2f < порога входа %.2f (--min-score)", q.Score, cfg.MinEntryScore))
		}
		if cfg.ContradictThr > 0 && !aiEarly {
			if opp := strongestOpposite(q, true); opp >= cfg.ContradictThr {
				block("конфликт", fmt.Sprintf("стратегии набора дают противоположный сигнал |балл| %.2f ≥ %.2f (--conflict-thr)", opp, cfg.ContradictThr))
			}
		}
		if cfg.BlockedTickers[q.Ticker] || (eng.ad != nil && eng.ad.blocked(q.Ticker)) {
			block("блокировка тикера", "тикер заблокирован как устойчиво убыточный")
		}
		if cfg.TrendBars > 0 && !q.TrendOK && !aiEarly {
			block("тренд-фильтр", fmt.Sprintf("цена ниже SMA(%d) — «падающий нож» (--trend-filter)", cfg.TrendBars))
		}
		if cfg.HTFBars > 0 && !q.HTFOK && !aiEarly {
			block("HTF", "старший таймфрейм не восходящий (--htf-filter)")
		}
		if cfg.MomentumGate && !q.MomUp && q.Strategy != "моментум" && !aiEarly {
			block("моментум-гейт", "бычья структура не подтверждена")
		}
		if cfg.BreadthMin > 0 && !marketUp {
			block("широта", fmt.Sprintf("рыночная широта %.0f%% < %.0f%% — risk-off (--breadth-min)", marketBreadthUP(quotes), cfg.BreadthMin*100))
		}
		if cfg.RVOLMin > 0 && q.RVOL < cfg.RVOLMin && !aiEarly {
			block("RVOL", fmt.Sprintf("RVOL %.2f ниже порога %.2f (--rvol)", q.RVOL, cfg.RVOLMin))
		}
		if cfg.KnifePct > 0 && q.DropPct <= -cfg.KnifePct {
			block("падающий нож", fmt.Sprintf("имнульс %.1f%% за 10 свечей (--knife-pct)", q.DropPct))
		}
		if cfg.PeakPct > 0 && q.DropPct >= cfg.PeakPct {
			block("пик", fmt.Sprintf("имнульс +%.1f%% за 10 свечей — покупка вершины (--peak-pct)", q.DropPct))
		}
		if cfg.MaxVol > 0 && q.Volatility > cfg.MaxVol*100 {
			block("кап-vol", fmt.Sprintf("волатильность %.1f%% выше порога %.0f%% (--max-vol)", q.Volatility, cfg.MaxVol*100))
		}
	} else {
		// Шорт: продажа без позиции при включённой марже.
		if !cfg.Short {
			block("маржа", "шорты выключены (нужен --short)")
		}
		if q.Score >= 0 {
			block("сила сигнала", fmt.Sprintf("балл %.2f ≥ 0 — нет довода для шорта (нужен отрицательный)", q.Score))
		}
		if q.ShortBudget <= 0 {
			block("маржа", "шорт недоступен — нет свободной маржи")
		}
		if cfg.AvoidSideways && q.Regime == "боковик" {
			block("боковик", "рынок в боковике — направленности нет (--avoid-sideways)")
		}
		if cfg.RangeGuard && q.Regime == "боковик" && cfg.RangeMinScore > 0 && -q.Score < cfg.RangeMinScore {
			block("боковик", fmt.Sprintf("|балл| %.2f ниже повышенного порога %.2f (-range-min-score)", -q.Score, cfg.RangeMinScore))
		}
		if cfg.SidewaysTrendVeto && q.Regime == "боковик" && trendingStrategies[q.Strategy] {
			block("боковик-тренд", fmt.Sprintf("трендовая стратегия «%s» во флэте", q.Strategy))
		}
		if cfg.MinEntryScore > 0 && -q.Score < cfg.MinEntryScore {
			block("min-score", fmt.Sprintf("|балл| %.2f < порога входа %.2f (--min-score)", -q.Score, cfg.MinEntryScore))
		}
		if cfg.ContradictThr > 0 {
			if opp := strongestOpposite(q, false); opp >= cfg.ContradictThr {
				block("конфликт", fmt.Sprintf("стратегии набора дают противоположный сигнал |балл| %.2f ≥ %.2f (--conflict-thr)", opp, cfg.ContradictThr))
			}
		}
		if cfg.BlockedTickers[q.Ticker] || (eng.ad != nil && eng.ad.blocked(q.Ticker)) {
			block("блокировка тикера", "тикер заблокирован как устойчиво убыточный")
		}
		if cfg.TrendBars > 0 && !q.TrendDown {
			block("тренд-фильтр", fmt.Sprintf("тренд не нисходящий (цена выше SMA(%d)) — (--trend-filter)", cfg.TrendBars))
		}
		if cfg.HTFBars > 0 && !q.HTFDown {
			block("HTF", "старший таймфрейм не нисходящий (--htf-filter)")
		}
		if cfg.RVOLMin > 0 && q.RVOL < cfg.RVOLMin {
			block("RVOL", fmt.Sprintf("RVOL %.2f ниже порога %.2f (--rvol)", q.RVOL, cfg.RVOLMin))
		}
		if cfg.KnifePct > 0 && q.DropPct >= cfg.KnifePct {
			block("восходящий нож", fmt.Sprintf("имнульс +%.1f%% за 10 свечей (--knife-pct)", q.DropPct))
		}
		if cfg.MaxVol > 0 && q.Volatility > cfg.MaxVol*100 {
			block("кап-vol", fmt.Sprintf("волатильность %.1f%% выше порога %.0f%% (--max-vol)", q.Volatility, cfg.MaxVol*100))
		}
	}

	// Капитал/размер: бюджета и кратности лоту должно хватить на хоть один лот.
	lot := 1
	if eng.br != nil {
		if l := eng.br.Lot(q.Ticker); l > 0 {
			lot = l
		}
	}
	budget := free
	if isBuy && q.BuyBudget > 0 && q.BuyBudget < budget {
		budget = q.BuyBudget
	} else if isShort && q.ShortBudget > 0 && q.ShortBudget < budget {
		budget = q.ShortBudget
	}
	if budget <= 0 {
		block("капитал", "нет свободного капитала")
	} else if shares := int(budget/q.Price/float64(lot)) * lot; shares <= 0 {
		block("капитал", fmt.Sprintf("бюджета %.0f ₽ меньше лота при цене %.2f — заявка не влезает", budget, q.Price))
	}

	return len(gates) == 0, gates
}

// marketBreadthUP — доля бумаг выше своего тренда (для подсказки в гейте «широта»).
func marketBreadthUP(quotes []Quote) float64 {
	var up, tot int
	for i := range quotes {
		q := &quotes[i]
		if len(q.Indicators) == 0 {
			continue
		}
		tot++
		if q.TrendOK && !q.TrendDown {
			up++
		}
	}
	if tot == 0 {
		return 0
	}
	return float64(up) / float64(tot) * 100
}
