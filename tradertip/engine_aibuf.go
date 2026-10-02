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
// Буфер живёт только в автоторговле (--trade) при включённом ИИ и держится в памяти
// сессии: после рестарта рекомендации заново наполняют буфер в течение bufRefresh.

import (
	"encoding/json"
	"log"
	"os"
	"sort"
	"sync"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/risk"
)

// bufRefresh — как часто новые рекомендации «ИИ-прогноз» пополняют буферные заявки по
// одному и тому же тикеру (троттлинг): не чаще 15 минут от предыдущей рекомендации.
const bufRefresh = 15 * time.Minute

// aiBufEntryWindow — окно, в течение которого попавшая во «время входа по прогнозу»
// буферная заявка предлагается как 13-я стратегия набора (идёт через гейты). По истечении
// окна сетап считается устаревшим и больше не предлагается, пока буфер не пополнится новой
// рекомендацией (в течение bufRefresh) — иначе «протухший» прогноз-вход висел бы вечно.
const aiBufEntryWindow = 45 * time.Minute

// aiBufTask — одна буферная заявка ИИ-прогноза по тикеру: пара «вход по времени прогноза»
// и «выход по времени прогноза». Цена не хранится — только рекомендуемые моменты времени.
type aiBufTask struct {
	Ticker  string    // бумага
	Signal  string    // BUY | SELL — направление цепочки прогноза
	Score   float64   // сила сетапа (знак «за» направление) для 13-й стратегии набора
	EntryAt time.Time // рекомендованное ВРЕМЯ входа по прогнозу (цена не фиксируется)
	ExitAt  time.Time // рекомендованное время выхода по прогнозу (zero — выхода нет)
	Created time.Time // момент добавления рекомендации (для троттлинга bufRefresh)
	Reason  string    // человекочитаемое обоснование (показывается в заявке/логе)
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
	path     string                // файл персистентности буфера ("", если выключено)
}

func newForecastBuffer() *forecastBuffer {
	return &forecastBuffer{
		tasks:    make(map[string]*aiBufTask),
		lastFeed: make(map[string]time.Time),
		held:     make(map[string]int),
	}
}

// aiBufTaskP — персистентная форма буферной заявки (файл aibuf.json).
type aiBufTaskP struct {
	Ticker  string    `json:"ticker"`
	Signal  string    `json:"signal"`
	Score   float64   `json:"score,omitempty"`
	EntryAt time.Time `json:"entryAt"`
	ExitAt  time.Time `json:"exitAt,omitempty"`
	Created time.Time `json:"created"`
	Reason  string    `json:"reason,omitempty"`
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
// в конце каждого цикла вместе с сохранением состояния движка.
func (b *forecastBuffer) save() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.path == "" {
		return
	}
	st := forecastBufferJSON{
		SavedAt:  time.Now(),
		Tasks:    make(map[string]aiBufTaskP, len(b.tasks)),
		LastFeed: make(map[string]time.Time, len(b.lastFeed)),
	}
	for k, v := range b.lastFeed {
		st.LastFeed[k] = v
	}
	for t, task := range b.tasks {
		st.Tasks[t] = aiBufTaskP{
			Ticker: task.Ticker, Signal: task.Signal, Score: task.Score,
			EntryAt: task.EntryAt, ExitAt: task.ExitAt,
			Created: task.Created, Reason: task.Reason,
		}
	}
	if err := writeJSONAtomic(b.path, st); err != nil {
		log.Printf("[aibuf] сохранение буфера: %v", err)
	} else if len(st.Tasks) > 0 {
		debugf("[aibuf] буфер сохранён (%d задач), переживёт рестарт", len(st.Tasks))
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
	data, err := os.ReadFile(b.path)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("[aibuf] чтение буфера: %v", err)
		}
		return // нет файла — первый запуск буфера
	}
	var st forecastBufferJSON
	if err := json.Unmarshal(data, &st); err != nil {
		log.Printf("[aibuf] разбор буфера: %v", err)
		return
	}
	for k, v := range st.LastFeed {
		b.lastFeed[k] = v
	}
	for t, p := range st.Tasks {
		if p.Ticker == "" || p.Signal == "" || p.EntryAt.IsZero() {
			continue // повреждённая запись — пропускаем
		}
		b.tasks[t] = &aiBufTask{
			Ticker: p.Ticker, Signal: p.Signal, Score: p.Score,
			EntryAt: p.EntryAt, ExitAt: p.ExitAt,
			Created: p.Created, Reason: p.Reason,
		}
	}
	if len(b.tasks) > 0 {
		debugf("[aibuf] буфер восстановлен: %d задач пережили рестарт", len(b.tasks))
	}
}

// setHeld запоминает позиции цикла — чтобы не предлагать вход по буферной заявке, если
// позиция по тикеру уже открыта (вход тогда превратился бы в двойной).
func (b *forecastBuffer) setHeld(pos map[string]int) {
	b.mu.Lock()
	b.held = pos
	b.mu.Unlock()
}

// offerEntry — сигнал 13-й стратегии «ИИ-прогноз» для набора: возвращает BUY/SELL с силой,
// если по тикеру есть буферная заявка, чьё ВРЕМЯ ВХОДА ПО ПРОГНОЗУ уже наступило (и окно
// aiBufEntryWindow не истекло), а позиции ещё нет. Провайдер 13-й стратегии кладёт этот
// результат в quote.StratsMap → decide() гонит его через все обычные гейты входа.
// ok=false — буфер молчит (провайдер берёт обычный живой прогноз).
func (b *forecastBuffer) offerEntry(ticker string, now time.Time) (sig string, score float64, detail string, ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	t := b.tasks[ticker]
	if t == nil || t.Signal == "" || t.Signal == "HOLD" || t.EntryAt.IsZero() {
		return "", 0, "", false
	}
	if b.held[ticker] != 0 {
		return "", 0, "", false // позиция уже есть — вход не предлагаем
	}
	if now.Before(t.EntryAt) || now.After(t.EntryAt.Add(aiBufEntryWindow)) {
		return "", 0, "", false // время входа ещё не наступило либо сетап устарел
	}
	return t.Signal, t.Score,
		"ИИ-прогноз: буферная заявка — вход по времени прогноза " + t.EntryAt.In(risk.MSK).Format("15:04") +
			" (" + t.Reason + ")", true
}

// refresh — пополняет буфер по тикеру из текущей рекомендации «ИИ-прогноз», но не чаще
// bufRefresh от предыдущей по тому же тикеру. Находит будущий вход по прогнозу
// (ForecastTradePlanAt + selectPlanNear отдаёт пару, ближайшую к now) и создаёт/обновляет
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
	// Расчёт плана — ВНЕ цикла движка: ForecastTradePlanAt читает и разбирает сырые бары
	// под замком рекордера, и на раздутых файлах дня занимал минуты, ставя Cycle в очередь
	// за сотней горутин (стеки-цикла-20261001). Буфер совещательный: план подтянется
	// асинхронно, к следующему циклу; панека/зависание расчёта не трогают торговлю.
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("[aibuf] паника расчёта прогноза %s: %v", ticker, r)
			}
		}()
		plan := ai.ForecastTradePlanAt(day, ticker, now)
		b.feedPlan(ticker, plan, now)
	}()
}

// feedPlan — чистая логика добавления рекомендации «ИИ-прогноз» в буфер (выделена для
// тестируемости без нейросети). Ставит время последнего пополнения (троттлинг bufRefresh)
// и создаёт/обновляет буферную заявку по плану: вход «по времени прогноза» в будущем →
// пара entry/exit; HOLD или уже прошедший вход → буферная заявка по тикеру очищается.
func (b *forecastBuffer) feedPlan(ticker string, plan *aistrat.ForecastTradePlan, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.lastFeed[ticker] = now
	// plan == nil — модель ИИ ещё не дала ответа (прогрев после рестарта, нет баров).
	// Восстановленную задачу НЕ трогаем: иначе первый же цикл сотрёт «пережившие рестарт»
	// заявки, а через пару минут модель вернёт планы заново (буфер выглядит пустым в стартовом
	// окне). Удаляем только когда модель ГОТОВА и уверенно говорит, что прибыльного сетапа нет.
	if plan == nil {
		return
	}
	if plan.Signal == "" || plan.Signal == "HOLD" {
		delete(b.tasks, ticker) // прибыльного будущего сетапа нет — снимаем старую заявку
		return
	}
	entryT, err := time.Parse(time.RFC3339, plan.Entry.Time)
	if err != nil {
		return
	}
	// Заявку создаём, только если вход ещё в БУДУЩЕМ: прошедшие входы «буферить» незачем —
	// их движок уже занёс бы живым прогнозом (наступившее время — уже окно offerEntry).
	if !entryT.After(now) {
		delete(b.tasks, ticker)
		return
	}
	exitT := time.Time{}
	if plan.Exit.Time != "" {
		if e2, err2 := time.Parse(time.RFC3339, plan.Exit.Time); err2 == nil {
			exitT = e2
		}
	}
	b.tasks[ticker] = &aiBufTask{
		Ticker: ticker, Signal: plan.Signal, Score: plan.Score,
		EntryAt: entryT, ExitAt: exitT, Created: now, Reason: plan.Reason,
	}
}

// exitActions — сигнальные ВЫХОДЫ из буферных заявок, чьё ВРЕМЯ ВЫХОДА по прогнозу наступило
// и по тикеру есть позиция в соответствующем направлении. Идут под наблюдение слоя
// исполнения как обычные сигнальные выходы (obsKind exitLong/exitShort → --exec-confirm) и
// исполняются по живой цене после подтверждения. Продажа — тоже отложенная заявка, поэтому
// она не исполняется немедленно, а «зависает» и берётся под наблюдение, как и вход.
func (b *forecastBuffer) exitActions(now time.Time) []Action {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []Action
	for ticker, t := range b.tasks {
		if t.ExitAt.IsZero() || now.Before(t.ExitAt) {
			continue // время выхода по прогнозу ещё не наступило
		}
		held := b.held[ticker]
		ht := t.ExitAt.In(risk.MSK).Format("15:04")
		if t.Signal == "SELL" {
			// цепочка на шорт: выход = покрытие шорта покупкой
			if held < 0 {
				out = append(out, Action{Ticker: ticker, IsBuy: true, Short: true, Shares: -held,
					Price: 0, Reason: "закрытие шорта по сигналу покупки — ИИ-прогноз: буферное покрытие в " + ht})
			}
			continue
		}
		// цепочка на лонг: выход = продажа длинной позиции
		if held > 0 {
			out = append(out, Action{Ticker: ticker, IsBuy: false, Shares: held,
				Price: 0, Reason: "сигнал продажи — ИИ-прогноз: буферный выход из лонга в " + ht})
		}
	}
	return out
}

// aiBufInfo — одна буферная заявка ИИ-прогноза для веб-блока «Подготовка заявок»:
// тикер, направление и время входа/выхода по прогнозу + текущая стадия. Цена не показывается
// (она не фиксируется — только время).
type aiBufInfo struct {
	Ticker    string `json:"ticker"`
	Signal    string `json:"signal"`    // BUY | SELL — направление цепочки прогноза
	EntryTime string `json:"entryTime"` // HH:MM времени входа по прогнозу
	ExitTime  string `json:"exitTime"`  // HH:MM времени выхода по прогнозу ("" — выхода нет)
	Status    string `json:"status"`    // текущая стадия буферной заявки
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
		info := aiBufInfo{Ticker: t, Signal: task.Signal}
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
		case task.EntryAt.IsZero() || now.Before(task.EntryAt):
			info.Status = "ожидает времени входа «ИИ-прогноза»"
			info.Deferred = true
		case now.After(task.EntryAt.Add(aiBufEntryWindow)):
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
