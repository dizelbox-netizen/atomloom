package main

// Файл engine_aibuf.go — «буфер заявок ИИ-прогноза»: отложенные заявки по рекомендациям
// стратегии «ИИ-прогноз» (aistrat.ForecastTradePlanAt). Рекомендация прогноза с БУДУЩИМ
// временем входа превращается в буферную заявку, которая «висит» и ПРИВЯЗАНА К
// РЕКОМЕНДОВАННОМУ ВРЕМЕНИ ПРОГНОЗА, а не к цене (цена в таком входе не фиксируется —
// движок берёт живую рыночную цену на момент исполнения).
//
// Механика:
//   - когда наступает время входа по прогнозу — сигнал транслируется в 13-ю стратегию
//     набора (через провайдера aiProg → quote.StratsMap), и движок гонит его через ВСЕ
//     обычные гейты входа (композит-гейт, bias модели, min-score, кворум, vetо) и «слой
//     наблюдения» (--exec-confirm/--exec-hold), исполняя по живой цене после подтверждения;
//   - продажа (выход в точку Exit прогноза) создаётся такой же ОТЛОЖЕННОЙ заявкой: когда
//     время выхода по прогнозу наступает и позиция есть — добавляется сигнальный выход,
//     который так же попадает под наблюдение слоя исполнения и закрывается по живой цене;
//   - новые рассчитанные рекомендации «ИИ-прогноз» добавляются в буфер под дальнейшее
//     наблюдение, но НЕ ЧАЩЕ bufRefresh (15 мин) от предыдущей по тому же тикеру.
//
// Буфер живёт в автоторговле (--trade) при включённом ИИ. Сохранённые задачи
// восстанавливаются с исходным расчётом; transient authority ИИ2 после рестарта
// требует новой независимой проверки.

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"sort"
	"sync"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/forecastbuffer"
	"tradertip/internal/risk"
	"tradertip/internal/strictjson"
)

// bufRefresh — как часто новые рекомендации «ИИ-прогноз» пополняют буферные заявки по
// одному и тому же тикеру (троттлинг): не чаще 15 минут от предыдущей рекомендации.
const bufRefresh = forecastbuffer.Refresh

// aiBufEntryWindow — окно, в течение которого попавшая во «время входа по прогнозу»
// буферная заявка предлагается как 13-я стратегия набора (идёт через гейты). По истечении
// окна сетап считается устаревшим и больше не предлагается, пока буфер не пополнится новой
// рекомендацией (в течение bufRefresh) — иначе «протухший» прогноз-вход висел бы вечно.
const aiBufEntryWindow = forecastbuffer.EntryWindow

// aiBufTask — одна буферная заявка ИИ-прогноза по тикеру: пара «вход по времени прогноза»
// и «выход по времени прогноза». Цена не хранится — только рекомендуемые моменты времени.
type aiBufTask struct {
	forecastOrigin         *aistrat.ForecastOrigin // immutable original calculation
	forecastOriginRejected string                  // preserve a damaged receipt for diagnosis; entry refuses
	AvailableAt            time.Time               // completed calculation receipt; never offered earlier
	// Transient independent authority. Persisted source labels/time windows are
	// never sufficient to re-enable an AI2 entry after restart.
	ai2Authority func(time.Time) bool
	ai2ReleaseID string
	ValidUntil   time.Time // original AI2 expiry, never extended by buffer refresh
	Ticker       string    // бумага
	Signal       string    // BUY | SELL — направление цепочки прогноза
	Score        float64   // сила сетапа (знак «за» направление) для 13-й стратегии набора
	EntryAt      time.Time // рекомендованное ВРЕМЯ входа по прогнозу (цена не фиксируется)
	ExitAt       time.Time // рекомендованное время выхода по прогнозу (zero — выхода нет)
	Created      time.Time // момент добавления рекомендации (для троттлинга bufRefresh)
	Reason       string    // человекочитаемое обоснование (показывается в заявке/логе)
	// Source — источник рекомендации: "ai" (жёлтая «ИИ-прогноз») | "ai2" (python-
	// ансамбль). По тикеру живёт ОДНА заявка — источник с более сильным сетапом
	// (score) вытесняет слабого; свой источник обновляет свою заявку безусловно.
	Source string
}

// forecastBuffer — очереди отложенных заявок ИИ-прогноза (per ticker) и состояние для
// их обслуживания. Защищён собственным мьютексом: читает провайдер из горутин fetchAllQuotes
// (baseQuote → Evaluate), обновляет движок в Cycle.
//
// Персистентность: задачи (time-заявки «вход/выход по прогнозу») и время последнего
// пополнения сохраняются в JSON на диск (path) каждый цикл движка и восстанавливаются
// при старте — так буферные заявки переживают рестарт, а не испаряются и не требуют
// повторного накопления в течение bufRefresh. `held` не сохраняется: он пере-выставляется
// движком из восстановленного ledgер в первый же Cycle.
type forecastBuffer struct {
	mu       sync.Mutex
	tasks    map[string]*aiBufTask // тикер → буферная заявка
	lastFeed map[string]time.Time  // тикер → момент последнего пополнения (троттлинг)
	held     map[string]int        // тикер → текущая позиция (обновляет движок каждый цикл)
	// lastFeed2 — троттлинг пополнения от ИИ2 (отдельный слот на тикер, чтобы планы
	// жёлтой «ИИ-прогноз» и розового ИИ2 пополнялись независимо). Не персистится:
	// после рестарта первый же цикл обновит ИИ2-заявку.
	lastFeed2 map[string]time.Time
	path      string // файл персистентности буфера ("", если выключено)
	// writeCache — байты последней записи состояния (пропуск записи без изменений:
	// save зовётся каждый цикл движка, а буфер меняется редко).
	writeCache []byte
}

func newForecastBuffer() *forecastBuffer {
	return &forecastBuffer{
		tasks:     make(map[string]*aiBufTask),
		lastFeed:  make(map[string]time.Time),
		lastFeed2: make(map[string]time.Time),
		held:      make(map[string]int),
	}
}

// aiBufTaskP — персистентная форма буферной заявки (файл aibuf.json).
type aiBufTaskP struct {
	Origin      string    `json:"origin,omitempty"`
	AvailableAt time.Time `json:"availableAt,omitempty"`
	ValidUntil  time.Time `json:"validUntil,omitempty"`
	Ticker      string    `json:"ticker"`
	Signal      string    `json:"signal"`
	Score       float64   `json:"score,omitempty"`
	EntryAt     time.Time `json:"entryAt"`
	ExitAt      time.Time `json:"exitAt,omitempty"`
	Created     time.Time `json:"created"`
	Reason      string    `json:"reason,omitempty"`
	Source      string    `json:"source,omitempty"` // "" = "ai" (старые файлы без поля)
}

// forecastBufferJSON — состояние буфера для сохранения/восстановления между запусками.
type forecastBufferJSON struct {
	SavedAt  time.Time             `json:"savedAt"`
	Tasks    map[string]aiBufTaskP `json:"tasks,omitempty"`    // тикер → задача «вход/выход по прогнозу»
	LastFeed map[string]time.Time  `json:"lastFeed,omitempty"` // тикер → момент последнего пополнения
}

// SetStatePath задаёт файл, куда буфер сохраняет своё состояние ("", если выключено).
func (b *forecastBuffer) SetStatePath(path string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.path = path
}

// save пишет текущие задачи и троттлинг на диск (no-op без пути). Вызывается движком
// в конце каждого цикла вместе с сохранением состояния движка. Запись только при
// изменении содержимого (writeCache) — в спокойные часы буфер идентичен прошлому.
func (b *forecastBuffer) save() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.path == "" {
		return
	}
	build := func(stamp bool) interface{} {
		st := forecastBufferJSON{
			Tasks:    make(map[string]aiBufTaskP, len(b.tasks)),
			LastFeed: make(map[string]time.Time, len(b.lastFeed)),
		}
		if stamp {
			st.SavedAt = time.Now()
		}
		for k, v := range b.lastFeed {
			st.LastFeed[k] = v
		}
		for t, task := range b.tasks {
			if task == nil {
				continue
			}
			src := task.Source
			if src == "" {
				src = "ai"
			}
			st.Tasks[t] = aiBufTaskP{
				Origin:      forecastTaskOriginRaw(task),
				ValidUntil:  task.ValidUntil,
				AvailableAt: task.AvailableAt,
				Ticker:      task.Ticker, Signal: task.Signal, Score: task.Score,
				EntryAt: task.EntryAt, ExitAt: task.ExitAt,
				Created: task.Created, Reason: task.Reason, Source: src,
			}
		}
		return st
	}
	if _, err := writeJSONIfChanged(b.path, build, &b.writeCache); err != nil {
		log.Printf("[aibuf] сохранение буфера: %v", err)
	} else if len(b.tasks) > 0 && debugEnabled {
		debugf("[aibuf] буфер сохранён (%d задач), переживёт рестарт", len(b.tasks))
	}
}

// restore восстанавливает сохранённые буферные заявки после рестарта. Устаревшие сетапы
// НЕ выбрасываем принудительно: offerEntry/exitActions отфильтруют их по окну входа, а при
// троттлинге (долгом простое lastFeed протухает) первый же refresh пересчитает план и
// обновит/очистит задачу. Пропущенное время выхода за время простоя закроется первым
// exitActions по восстановленной позиции — как того и хотелось («буфер пережил рестарт»).
func (b *forecastBuffer) restore() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.path == "" {
		return
	}
	f, err := os.Open(b.path)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("[aibuf] чтение буфера: %v", err)
		}
		return // нет файла — первый запуск буфера
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, forecastBufferDiskMaxBytes+1))
	if err != nil || len(data) > forecastBufferDiskMaxBytes {
		log.Printf("[aibuf] buffer_state_read_or_budget")
		return
	}
	var st forecastBufferJSON
	if strictjson.Check(data) != nil || json.Unmarshal(data, &st) != nil {
		log.Printf("[aibuf] buffer_state_json_invalid")
		return
	}
	for k, v := range st.LastFeed {
		b.lastFeed[k] = v
	}
	originBytes := 0
	for _, p := range st.Tasks {
		originBytes += len(p.Origin)
	}
	for t, p := range st.Tasks {
		if p.Ticker == "" || p.Ticker != t || p.Signal == "" || p.EntryAt.IsZero() {
			continue // повреждённая запись — пропускаем
		}
		src := p.Source
		if src == "" {
			src = "ai" // старые файлы без поля — жёлтая «ИИ-прогноз»
		}
		task := &aiBufTask{
			ValidUntil:  p.ValidUntil,
			AvailableAt: p.AvailableAt,
			Ticker:      p.Ticker, Signal: p.Signal, Score: p.Score,
			EntryAt: p.EntryAt, ExitAt: p.ExitAt,
			Created: p.Created, Reason: p.Reason, Source: src,
		}
		if p.Origin != "" {
			projection := bufferTaskView(task)
			task.forecastOriginRejected = p.Origin
			if originBytes <= forecastBufferOriginMaxBytes {
				origin, err := aistrat.ParseForecastOrigin([]byte(p.Origin))
				if err == nil && checkForecastTaskOrigin(projection, origin) == nil {
					task.forecastOrigin = origin
					task.forecastOriginRejected = ""
				}
			}
		}
		b.tasks[t] = task
	}
	if len(b.tasks) > 0 {
		debugf("[aibuf] буфер восстановлен: %d задач пережили рестарт", len(b.tasks))
	}
}

// setHeld запоминает позиции цикла — чтобы не предлагать вход по буферной заявке, если
// позиция по тикеру уже открыта (вход тогда превратился бы в двойной).
func (b *forecastBuffer) setHeld(pos map[string]int) {
	b.mu.Lock()
	b.held = make(map[string]int, len(pos))
	for ticker, qty := range pos {
		b.held[ticker] = qty
	}
	b.mu.Unlock()
}

// offerEntry — сигнал 13-й стратегии «ИИ-прогноз» для набора: возвращает BUY/SELL с силой,
// если по тикеру есть буферная заявка, чьё ВРЕМЯ ВХОДА ПО ПРОГНОЗУ уже наступило (и окно
// aiBufEntryWindow не истекло), а позиции ещё нет. Провайдер 13-й стратегии кладёт этот
// результат в quote.StratsMap → decide() гонит его через все обычные гейты входа.
// ok=false — буфер молчит (провайдер берёт обычный живой прогноз).
func (b *forecastBuffer) offerEntry(ticker string, now time.Time) (string, float64, string, bool) {
	result, _, _ := b.offerEntryObserved(ticker, now, false)
	return result.Signal, result.Score, result.Detail, result.Offered
}
func (b *forecastBuffer) offerEntryObserved(ticker string, now time.Time, capture bool) (forecastbuffer.Entry, *bufferEntryObservation, error) {
	b.mu.Lock()
	selected := b.tasks[ticker]
	var verify func(time.Time) bool
	var releaseID string
	ai2 := selected != nil && selected.Source == "ai2"
	if ai2 {
		verify = selected.ai2Authority
		releaseID = selected.ai2ReleaseID
	}
	b.mu.Unlock()
	var authority *bool
	if ai2 {
		allowed := verify != nil && verify(now)
		authority = &allowed
	}
	b.mu.Lock()
	t := b.tasks[ticker]
	result := forecastbuffer.EntryFor(bufferTaskView(t), b.held[ticker], now, authority)
	if t != selected {
		result = forecastbuffer.Entry{Issue: "buffer_changed_during_check"}
	}
	var state forecastbuffer.State
	var origin *aistrat.ForecastOrigin
	if capture {
		state = b.captureStateLocked()
		if t == selected && t != nil && t.forecastOrigin != nil {
			origin = t.forecastOrigin
		}
	}
	b.mu.Unlock()
	if !capture {
		return result, nil, nil
	}
	view, err := forecastbuffer.Capture(state)
	if err != nil {
		return result, nil, err
	}
	observation := &bufferEntryObservation{State: string(view.Artifact()), At: now, Ticker: ticker, AuthorityObserved: authority, Result: result, Stable: t == selected}
	if ai2 && result.Offered {
		observation.AI2ReleaseID = releaseID
	}
	if origin != nil {
		observation.Origin = string(origin.Artifact())
	}
	return result, observation, nil
}

// refresh — пополняет буфер по тикеру из текущей рекомендации «ИИ-прогноз», но не чаще
// bufRefresh от предыдущей по тому же тикеру. Находит будущий вход по прогнозу
// (ForecastOriginAt + selectPlanNear отдаёт пару, ближайшую к now) и создаёт/обновляет
// буферную заявку «вход по времени прогноза → выход по времени прогноза». Прибыльного
// будущего сетапа нет (HOLD / вход уже прошёл) — буферная заявка по тикеру очищается.
func (b *forecastBuffer) refresh(ai *aistrat.AIStrategy, ticker string, day, now time.Time) {
	b.mu.Lock()
	throttled := !b.lastFeed[ticker].IsZero() && now.Sub(b.lastFeed[ticker]) < bufRefresh
	if !throttled {
		b.lastFeed[ticker] = now // занимаем слот сразу: расчёт идёт асинхронно
	}
	b.mu.Unlock()
	if throttled {
		return // троттлинг: новые рекомендации — не чаще 15 минут по тикеру
	}
	// Расчёт плана — ВНЕ цикла движка: ForecastOriginAt читает и разбирает сырые бары
	// под замком рекордера, и на раздутых файлах дня занимал минуты, ставя Cycle в очередь
	// за сотней горутин (стеки-цикла-20261001). Буфер совещательный: план подтянется
	// асинхронно, к следующему циклу; панека/зависание расчёта не трогают торговлю.
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("[aibuf] паника расчёта прогноза %s: %v", ticker, r)
			}
		}()
		origin, err := ai.ForecastOriginAt(day, ticker, now)
		if err != nil {
			b.feedPlanSrcReceived(ticker, &aistrat.ForecastTradePlan{Signal: "HOLD", Issue: "forecast_origin_unavailable"}, now, time.Now(), "ai")
			if errors.Is(err, aistrat.ErrParametersBusy) {
				b.releaseForecastRefreshSlot(ticker, now)
			}
			return
		}
		b.feedForecastOrigin(origin)
	}()
}

// feedPlan — чистая логика добавления рекомендации «ИИ-прогноз» в буфер (выделена для
// тестируемости без нейросети). Ставит время последнего пополнения (троттлинг bufRefresh)
// и создаёт/обновляет буферную заявку по плану: вход «по времени прогноза» в будущем →
// пара entry/exit; HOLD или уже прошедший вход → буферная заявка по тикеру очищается.
func (b *forecastBuffer) feedPlan(ticker string, plan *aistrat.ForecastTradePlan, now time.Time) {
	b.feedPlanSrc(ticker, plan, now, "ai")
}

// feedPlanSrc — пополнение буфера планом от источника src ("ai" — жёлтая «ИИ-прогноз»,
// "ai2" — python-ансамбль). Заявка на тикер одна: свой источник обновляет свою задачу
// безусловно (свежая рекомендация), ЧУЖОЙ вытесняет только более сильным сетапом
// (score). HOLD/просроченный вход снимает задачу только СВОЕГО источника — иначе
// «нет сетапа у одной модели» стирало бы живую заявку другой.
func (b *forecastBuffer) feedPlanSrc(ticker string, plan *aistrat.ForecastTradePlan, now time.Time, src string) *aiBufTask {
	return b.feedPlanSrcReceived(ticker, plan, now, now, src)
}
func (b *forecastBuffer) feedPlanSrcReceived(ticker string, plan *aistrat.ForecastTradePlan, request, received time.Time, src string) *aiBufTask {
	return b.feedPlanOriginReceived(ticker, plan, request, received, src, nil)
}
func (b *forecastBuffer) feedPlanOriginReceived(ticker string, plan *aistrat.ForecastTradePlan, request, received time.Time, src string, origin *aistrat.ForecastOrigin) *aiBufTask {
	b.mu.Lock()
	defer b.mu.Unlock()
	if src == "" {
		src = "ai"
	}
	var p *forecastbuffer.Plan
	if plan != nil {
		p = &forecastbuffer.Plan{Issue: plan.Issue, Signal: plan.Signal, Score: plan.Score, Entry: plan.Entry.Time, Exit: plan.Exit.Time, Reason: plan.Reason}
	}
	last := b.lastFeed[ticker]
	if src == "ai2" {
		last = b.lastFeed2[ticker]
	}
	step := forecastbuffer.DecideFeed(ticker, bufferTaskView(b.tasks[ticker]), last, p, request, received, src)
	if step.TouchFeed {
		if src == "ai2" {
			b.lastFeed2[ticker] = request
		} else {
			b.lastFeed[ticker] = request
		}
	}
	switch step.Disposition {
	case "DELETE":
		delete(b.tasks, ticker)
	case "REPLACE":
		t := step.Task
		native := &aiBufTask{Ticker: t.Ticker, Signal: t.Signal, Score: t.Score, EntryAt: t.EntryAt, ExitAt: t.ExitAt, Created: t.Created, AvailableAt: t.AvailableAt, ValidUntil: t.ValidUntil, Reason: t.Reason, Source: t.Source}
		if origin != nil {
			if checkForecastTaskOrigin(t, origin) != nil || !b.forecastOriginFitsLocked(ticker, origin) {
				if old := b.tasks[ticker]; old != nil && (old.Source == "ai" || old.Source == "") {
					delete(b.tasks, ticker)
				}
				return nil
			}
			native.forecastOrigin = origin
		}
		b.tasks[ticker] = native
		return native
	}
	return nil
}

// refreshAI2 uses only original forecast prices and timestamps. A forecast is
// never moved forward in time to manufacture a new entry opportunity.
func (b *forecastBuffer) refreshAI2(a *AI2, ticker string, price float64, now time.Time) {
	var r *AI2Rec
	if a != nil {
		r = a.RecommendationByTickerAt(ticker, now)
	}
	// Separately checked horizons estimate prices at isolated times. A swing
	// plan requires evidence about the intervening path as well.
	if !r.entryEligible(now) || r.NoBuy || a.uncertain(r) || r.ForecastQuality != nil || len(r.Forecast) < 4 || price <= 0 {
		b.mu.Lock()
		if task := b.tasks[ticker]; task != nil && task.Source == "ai2" {
			delete(b.tasks, ticker)
		}
		b.mu.Unlock()
		return
	}
	if b.throttled2(ticker, now) {
		return
	}
	var fc []AI2Point
	for _, p := range r.Forecast {
		if p.Time.After(now) {
			fc = append(fc, p)
		}
	}
	if len(fc) < 4 {
		return
	}
	pts := make([]aistrat.ForecastPoint, len(fc))
	for i, p := range fc {
		pts[i] = aistrat.ForecastPoint{Time: p.Time.Format(time.RFC3339), Price: p.Price}
	}
	selected := b.feedPlanSrc(ticker, aistrat.ForecastTradePlanFromAI2(pts), now, "ai2")
	b.mu.Lock()
	if task := b.tasks[ticker]; task != nil && task == selected && task.Source == "ai2" {
		releaseID := r.ExecutionReleaseID
		task.ai2ReleaseID = releaseID
		task.ai2Authority = func(at time.Time) bool {
			current := a.RecommendationByTickerAt(ticker, at)
			return current.entryEligible(at) && !current.NoBuy && !a.uncertain(current) && current.ForecastQuality == nil && current.ExecutionReleaseID == releaseID
		}
		task.ValidUntil = r.ValidUntil
		if bound := r.AsOf.Add(30 * time.Minute); bound.Before(task.ValidUntil) {
			task.ValidUntil = bound
		}
	}
	b.mu.Unlock()
}

// throttled2 — троттлинг ИИ2-пополнения (bufRefresh на тикер, отдельный от жёлтого).
func (b *forecastBuffer) throttled2(ticker string, now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.lastFeed2[ticker].IsZero() && now.Sub(b.lastFeed2[ticker]) < bufRefresh {
		return true
	}
	b.lastFeed2[ticker] = now
	return false
}

// exitActions — сигнальные ВЫХОДЫ из буферных заявок, чьё ВРЕМЯ ВЫХОДА по прогнозу наступило
// и по тикеру есть позиция в соответствующем направлении. Идут под наблюдение слоя
// исполнения как обычные сигнальные выходы (obsKind exitLong/exitShort → --exec-confirm) и
// исполняются по живой цене после подтверждения. Продажа — тоже отложенная заявка, поэтому
// она не исполняется немедленно, а «зависает» и берётся под наблюдение, как и вход.
//
// Выход по расписанию прогноза — РЕКОМЕНДАЦИЯ, а не призыв к действию: из позиции в УБЫТКЕ
// по прогнозному времени не выходим (02.10: LSNG/VKCO — буферные выходы 17:05/17:10
// зафиксировали по −0.3% в плоском дне). Убыточную позицию ведёт обычная механика —
// стоп/контроль прибыли/жёсткий рез 18:30. Задача буфера не снимается: если цена вернётся
// лучше средней входа, выход исполнится — уже в прибыль. prices — живые цены цикла,
// avgs — средние цены входа (позиций); без цены/средней поведение прежнее.
func (b *forecastBuffer) exitActions(now time.Time, prices, avgs map[string]float64) []Action {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []Action
	for ticker, t := range b.tasks {
		if exit := forecastbuffer.ExitFor(ticker, bufferTaskView(t), b.held[ticker], now, prices[ticker], avgs[ticker]); exit != nil {
			out = append(out, Action{Ticker: exit.Ticker, IsBuy: exit.Buy, Short: exit.Short, Shares: exit.Shares, Price: 0, Reason: exit.Reason})
		}
	}
	return out
}

// srcName — человекочитаемое имя источника буферной заявки (для причин/логов).
func srcName(src string) string {
	if src == "ai2" {
		return "ИИ2-прогноз"
	}
	return "ИИ-прогноз"
}

// aiBufInfo — одна буферная заявка ИИ-прогноза для веб-блока «Подготовка заявок»:
// тикер, направление и время входа/выхода по прогнозу + текущая стадия. Цена не показывается
// (она не фиксируется — только время).
type aiBufInfo struct {
	EntryIssue string `json:"entryIssue,omitempty"` // checked local refusal; no callback or grant
	Ticker     string `json:"ticker"`
	Signal     string `json:"signal"`           // BUY | SELL — направление цепочки прогноза
	EntryTime  string `json:"entryTime"`        // HH:MM времени входа по прогнозу
	ExitTime   string `json:"exitTime"`         // HH:MM времени выхода по прогнозу ("" — выхода нет)
	Status     string `json:"status"`           // текущая стадия буферной заявки
	Source     string `json:"source,omitempty"` // "ai2" — план python-ансамбля
	// Observing — заявка уже «в наблюдении» (время входа наступило и она идёт через
	// гейты/слой исполнения, либо активен выход по прогнозу). Такие показываем первыми.
	Observing bool `json:"observing,omitempty"`
	// Deferred — отложенная заявка, «висящая» до наступления времени входа по прогнозу
	// (время ещё впереди). В интерфейсе её подсвечиваем зелёным.
	Deferred bool `json:"deferred,omitempty"`
}

// snapshot — список буферных заявок ИИ-прогноза на данный момент (для отображения, что
// «висит» до наступления времени прогноза). Вызывается из веб-обработчика под RLock
// безопасно относительно записи в Cycle (буфер обслуживает свой мутекс).
func (b *forecastBuffer) snapshot(now time.Time) []aiBufInfo {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.tasks) == 0 {
		return nil
	}
	out := make([]aiBufInfo, 0, len(b.tasks))
	for t, task := range b.tasks {
		if task == nil {
			out = append(out, aiBufInfo{Ticker: t, Status: "NO_TRADE: недоступное состояние заявки", EntryIssue: "buffer_task_missing"})
			continue
		}
		info := aiBufInfo{Ticker: t, Signal: task.Signal, Source: task.Source}
		if !task.EntryAt.IsZero() {
			info.EntryTime = task.EntryAt.In(risk.MSK).Format("15:04")
		}
		if !task.ExitAt.IsZero() {
			info.ExitTime = task.ExitAt.In(risk.MSK).Format("15:04")
		}
		held := b.held[t]
		switch {
		case held != 0 && !task.ExitAt.IsZero() && !now.Before(task.ExitAt):
			info.Status = "выход по прогнозу активен — в наблюдении"
			info.Observing = true
		case held != 0:
			info.Status = "в позиции — ожидание выхода по прогнозу"
		case forecastbuffer.TaskIssue(bufferTaskView(task), now) != "":
			info.EntryIssue = forecastbuffer.TaskIssue(bufferTaskView(task), now)
			info.Status = "NO_TRADE: состояние или время доступности заявки не подтверждено"
		case task.Source == "ai2" && (task.ValidUntil.IsZero() || !now.Before(task.ValidUntil)):
			info.EntryIssue = "buffer_original_forecast_expired"
			info.Status = "NO_TRADE: истёк срок прогноза ИИ2"
		case task.Source == "ai2" && task.ai2Authority == nil:
			info.EntryIssue = "buffer_ai2_authority_absent"
			info.Status = "NO_TRADE: допуск прогноза ИИ2 не подтверждён"
		case task.EntryAt.IsZero() || now.Before(task.EntryAt):
			info.Status = "ожидает времени входа «ИИ-прогноза»"
			info.Deferred = true
		case now.After(task.EntryAt.Add(aiBufEntryWindow)):
			info.EntryIssue = "buffer_entry_window_expired"
			info.Status = "сетап устарел (окно входа истекло)"
		default:
			info.Status = "время входа наступило — в наблюдении/гейтах"
			info.Observing = true
		}
		out = append(out, info)
	}
	// Заявки, уже находящиеся в наблюдении (время входа наступило / активен выход), —
	// в НАЧАЛЕ; отложенные и прочие стадии — позже. Внутри каждой группы — по алфавиту.
	sort.Slice(out, func(i, j int) bool {
		if out[i].Observing != out[j].Observing {
			return out[i].Observing
		}
		return out[i].Ticker < out[j].Ticker
	})
	return out
}
