package main

// Майнинг прибыльных ячеек контекста (07.10.2026) — CLI и web-задание.
//
// Ответ на запрос пользователя «перестроить алгоритмы подбора: должна найтись
// конфигурация, приносящая максимальную прибыль; нужна динамическая
// конфигурация по каждой акции/времени/режиму». Слоёный оптимизатор ищет ОДНУ
// глобальную конфигурацию и при крае ≈ 0 сходится к «минимуму сделок» — это
// видно по его вердикту (фитнес −6123, expectancy −527 ₽/сделку, PF 0.69).
// Майнер ищет прибыль в ДИНАМИКЕ: ячейки бумага × час × RVOL × воля × обороты ×
// широта × VWAP × балл × нож/пик на всех кандидатах входа с сырым форвардом
// NET издержек, с walk-forward-устойчивостью (≥2 из 3 окон).
//
// Результаты: data/tune/mining-report.json (переживает рестарт). Правила ячеек
// выразимы в live: оси «тикер X»/«NNч режим» контура 1 (min-score), пороговые
// флаги, запрет ячейки. Запуск: --tune-mine=30 [--tune-mine-top=12] или кнопка
// «Майнинг ячеек» на /auto-tune.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/backtest"
	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

// fmtWinExp — строка walk-forward окон ячейки (аналог internal/backtest.fmtWinExp).
func fmtWinExp(w []float64) string {
	parts := make([]string, len(w))
	for i, e := range w {
		parts[i] = fmt.Sprintf("%+.2f", e)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// miningTextReport — человекочитаемый текст отчёта (для UI и консоли).
func miningTextReport(rep *backtest.MiningReport, hasAI bool) string {
	var b strings.Builder
	fmt.Fprintln(&b, "════════ ИССЛЕДОВАНИЕ ЯЧЕЕК СИГНАЛОВ (диагностика) ════════")
	fmt.Fprintf(&b, "кандидатов %d, дней %d (%s … %s), издержки круга %.2f%%, глобальное ожидание %+.3f%% (ИИ %v)\n",
		rep.Signals, rep.Days, rep.From, rep.To, rep.CostPct, rep.RawExpect, hasAI)
	fmt.Fprintf(&b, "правил-ячеек всего %d; с положительной оценкой %d, с отрицательной оценкой %d; n≥%d\n",
		len(rep.Cells), len(rep.Positive), len(rep.Negative), rep.NMin)
	fmt.Fprintf(&b, "ансамбль «только разрешённые ячейки»: %d кандидатов (%.0f%%), ожидание %+.3f%% против %+.3f%% у всех\n\n",
		rep.Ensemble.AllowedN, rep.Ensemble.Coverage*100, rep.Ensemble.AllowedExpect, rep.RawExpect)
	if len(rep.Positive) > 0 {
		fmt.Fprintln(&b, "── ЯЧЕЙКИ С ПОЛОЖИТЕЛЬНОЙ ДИАГНОСТИЧЕСКОЙ ОЦЕНКОЙ ──")
		for _, c := range rep.Positive {
			fmt.Fprintf(&b, "  + %s\n", mineRuleLine(c))
		}
		fmt.Fprintln(&b)
	}
	if len(rep.Negative) > 0 {
		fmt.Fprintln(&b, "── ЯЧЕЙКИ С ОТРИЦАТЕЛЬНОЙ ДИАГНОСТИЧЕСКОЙ ОЦЕНКОЙ ──")
		for _, c := range rep.Negative {
			fmt.Fprintf(&b, "  − %s [устойчиво]\n", mineRuleLine(c))
		}
		fmt.Fprintln(&b)
	}
	if len(rep.Rules.Tickers) > 0 {
		fmt.Fprintln(&b, "── Бумаги (1D-срез) ──")
		for _, c := range rep.Rules.Tickers {
			fmt.Fprintf(&b, "  %-5s n=%-5d ожидание %+6.3f%%  окна %s  %s\n",
				c.Bucket, c.N, c.Expect, fmtWinExp(c.WinExp), mineVerdict(c))
		}
		fmt.Fprintln(&b)
	}
	if len(rep.Rules.Hours) > 0 {
		fmt.Fprintln(&b, "── Часы дня (1D-срез) ──")
		for _, c := range rep.Rules.Hours {
			fmt.Fprintf(&b, "  %s:00 n=%-5d ожидание %+6.3f%%  окна %s  %s\n",
				c.Bucket, c.N, c.Expect, fmtWinExp(c.WinExp), mineVerdict(c))
		}
		fmt.Fprintln(&b)
	}
	fmt.Fprintln(&b, "Это форвард-изменения цен после модельных расходов, без исполнения и общего капитала.")
	fmt.Fprintln(&b, "Правила остаются гипотезами; нужны отдельные испытания исполнения и независимая проверка.")
	for _, w := range rep.Warn {
		fmt.Fprintf(&b, "⚠ %s\n", w)
	}
	return b.String()
}

func mineRuleLine(c backtest.MineCell) string {
	dim := c.Dim
	cell := c.Bucket
	if c.Dim2 != "" {
		dim = c.Dim + "×" + c.Dim2
		cell = c.Bucket + " × " + c.Bucket2
	}
	return fmt.Sprintf("%s «%s»: n=%d, %+.3f%%, t=%.1f, окна %s [%s]",
		dim, cell, c.N, c.Expect, c.T, fmtWinExp(c.WinExp), mineVerdict(c))
}

func mineVerdict(c backtest.MineCell) string {
	if c.Stable {
		return "устойчиво"
	}
	return "не устойчиво"
}

// runTuneMineCLI — синхронный прогон майнинга из консоли (--tune-mine=N).
func runTuneMineCLI(days, top, horizon int, ai *aistrat.AIStrategy) {
	if e := requireBasketResearchDeclaration(); e != nil {
		fmt.Println(e.Error())
		return
	}

	cb, _ := os.ReadFile("config.json")
	var stocks []struct {
		Ticker string `json:"ticker"`
	}
	if err := json.Unmarshal(cb, &stocks); err != nil || len(stocks) == 0 {
		log.Fatalf("[tune-mine] config.json не читается или пуст: %v", err)
	}
	lots := map[string]int{}
	if b, err := os.ReadFile(filepath.Join("data", "fa5065a8-9abe-466c-95a0-4eed6043bc44", "figi_cache.json")); err == nil {
		var lm map[string]struct {
			Lot int `json:"lot"`
		}
		_ = json.Unmarshal(b, &lm)
		for tk, m := range lm {
			lots[tk] = m.Lot
		}
	}
	type loaded struct {
		ticker  string
		lot     int
		candles []moex.Candle
		minutes []aistrat.Bar
		volume  float64
	}
	var uni []loaded
	for _, s := range stocks {
		minutes := parseRawMinutes(s.Ticker, days+3)
		candles := aggregate5mBars(minutes)
		if len(candles) < 500 {
			continue
		}
		vol := 0.0
		for _, c := range candles {
			// Оборот в РУБЛЯХ (не число акций) — см. optLoadData.
			vol += float64(c.Volume) * c.Close
		}
		uni = append(uni, loaded{s.Ticker, lots[s.Ticker], candles, minutes, vol})
	}
	if len(uni) == 0 {
		log.Fatalf("[tune-mine] нет данных raw за %d дней (ai_strategy_data/raw)", days)
	}
	sort.Slice(uni, func(i, j int) bool { return uni[i].volume > uni[j].volume })
	if len(uni) > top {
		uni = uni[:top]
	}
	bsp := make([]backtest.BasketStock, 0, len(uni))
	for _, u := range uni {
		st := backtest.BasketStock{Ticker: u.ticker, Lot: u.lot, Candles: u.candles, IntervalMinutes: 5, WarmupBars: 240}
		if ai != nil {
			st.AI = aiSignalsFromMinutes(ai, u.ticker, u.minutes, u.candles)
		}
		bsp = append(bsp, st)
	}
	if horizon <= 0 {
		horizon = 30
	}
	ind := strategy.NewSet(strategy.SetConfig{Enabled: nil})
	base := gridParamsOf(gridBaseCombo())
	diag, pts := diagnoseFullBasketResearch(ind, bsp, base, horizon)
	if diag.InputError != "" {
		fmt.Println(diag.InputError)
		return
	}
	if len(pts) == 0 {
		log.Fatalf("[tune-mine] кандидатов входа нет — майнинг невозможен")
	}
	costPct := 2 * (base.Cost.CommissionPct + base.Cost.SpreadPct + base.Cost.SlippagePct) * 100
	rep := backtest.MineCells(pts, 30, 1.0, costPct)
	text := miningTextReport(rep, ai != nil)
	fmt.Println(text)
	saveMiningReport("data", rep, text)
	log.Printf("[tune-mine] отчёт сохранён: %s", miningReportPath("data"))
}

// ─── Web-задание «Майнинг ячеек» ─────────────────────────────────────────────

// mineState — состояние фонового майнинга.
type mineState struct {
	Running bool                   `json:"running"`
	Phase   string                 `json:"phase"`
	Note    string                 `json:"note,omitempty"`
	Days    int                    `json:"days"`
	Top     int                    `json:"top"`
	Error   string                 `json:"error,omitempty"`
	Text    string                 `json:"text,omitempty"`
	Report  *backtest.MiningReport `json:"report,omitempty"`
	BuiltAt string                 `json:"builtAt,omitempty"`
}

// mineJob — фоновое задание на дашборде (одно, как grid/opt/check).
type mineJob struct {
	mu     sync.Mutex
	st     mineState
	cancel context.CancelFunc
}

func (d *dashboard) mineJobP() *mineJob {
	if d.mine == nil {
		d.mine = &mineJob{}
	}
	return d.mine
}

func (j *mineJob) snapshot() mineState {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.st
}

func (j *mineJob) setPhase(phase, note string) {
	j.mu.Lock()
	j.st.Phase, j.st.Note = phase, note
	j.mu.Unlock()
}

func (j *mineJob) fail(msg string) {
	j.mu.Lock()
	j.st.Running, j.st.Phase, j.st.Error = false, "ошибка", msg
	j.mu.Unlock()
	log.Printf("[mine] ошибка: %s", msg)
}

// startMine — запуск фонового майнинга.
func (d *dashboard) startMine(days, top, horizon int) error {
	j := d.mineJobP()
	j.mu.Lock()
	if j.st.Running {
		j.mu.Unlock()
		return fmt.Errorf("майнинг уже запущен")
	}
	ctx, cancel := context.WithCancel(context.Background())
	j.cancel = cancel
	j.st = mineState{Running: true, Phase: "загрузка данных", Days: days, Top: top}
	j.mu.Unlock()
	go j.run(ctx, d, days, top, horizon)
	return nil
}

func (j *mineJob) run(ctx context.Context, d *dashboard, days, top, horizon int) {
	if e := requireBasketResearchDeclaration(); e != nil {
		j.fail(e.Error())
		return
	}
	defer func() {
		if r := recover(); r != nil {
			j.fail(fmt.Sprintf("паника майнинга: %v", r))
		}
	}()
	started := time.Now()
	ai := d.ai
	if ai == nil && d.eng != nil {
		ai = d.eng.ai
	}
	j.setPhase("загрузка данных", fmt.Sprintf("%d дней, топ %d", days, top))
	uni, warn := optLoadData(ctx, d, days, ai, func(note string) { j.setPhase("нейросеть: реплей", note) })
	if ctx.Err() != nil {
		j.mu.Lock()
		j.st.Running, j.st.Phase, j.st.Error = false, "отменено", "отменено"
		j.mu.Unlock()
		return
	}
	if len(uni) == 0 {
		j.fail(strings.Join(warn, "; ") + " — нет данных raw за окно")
		return
	}
	bsp := make([]backtest.BasketStock, 0, len(uni))
	for _, u := range uni {
		bsp = append(bsp, backtest.BasketStock{Ticker: u.ticker, Lot: u.lot, Candles: u.candles, IntervalMinutes: 5, AI: u.aiArr, WarmupBars: 240})
	}
	if horizon <= 0 {
		horizon = 30
	}
	j.setPhase("сбор кандидатов входа", fmt.Sprintf("%d бумаг, горизонт %d баров", len(bsp), horizon))
	ind := strategy.NewSet(strategy.SetConfig{Enabled: nil})
	base := gridParamsOf(gridBaseCombo())
	diag, pts := diagnoseFullBasketResearch(ind, bsp, base, horizon)
	if diag.InputError != "" {
		j.fail(diag.InputError)
		return
	}
	if len(pts) == 0 {
		j.fail("кандидатов входа нет — майнинг невозможен (проверьте данные/набор стратегий)")
		return
	}
	j.setPhase("майнинг ячеек", fmt.Sprintf("кандидатов %d", len(pts)))
	jobBase := gridParamsOf(gridBaseCombo())
	costPct := 2 * (jobBase.Cost.CommissionPct + jobBase.Cost.SpreadPct + jobBase.Cost.SlippagePct) * 100
	rep := backtest.MineCells(pts, 30, 1.0, costPct)
	text := miningTextReport(rep, ai != nil)
	log.Printf("[mine] готово за %.0f с: прибыльных ячеек %d, убыточных %d", time.Since(started).Seconds(), len(rep.Positive), len(rep.Negative))
	j.mu.Lock()
	j.st.Running, j.st.Phase, j.st.Note = false, "готово", ""
	j.st.Text, j.st.Error, j.st.BuiltAt = text, "", time.Now().Format("02.01.2006 15:04")
	j.mu.Unlock()
	saveMiningReport(d.tuneDataDir, rep, text)
}

// ─── HTTP-хендлеры (маршруты в web.go) ───────────────────────────────────────

// apiTuneMineStartHandler — POST /api/tune/mine {"days":30,"top":12,"horizon":30}.
func (d *dashboard) apiTuneMineStartHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "ожидается POST", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Days    int `json:"days"`
		Top     int `json:"top"`
		Horizon int `json:"horizon"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if body.Days <= 0 {
		body.Days = 30
	}
	if body.Top <= 0 {
		body.Top = 12
	}
	if err := d.startMine(body.Days, body.Top, body.Horizon); err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
}

// apiTuneMineStateHandler — GET /api/tune/mine/state: прогресс и последний
// отчёт (после рестарта — с диска).
func (d *dashboard) apiTuneMineStateHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	st := d.mineJobP().snapshot()
	if !st.Running && st.Text == "" {
		if last := loadMiningReport(d.tuneDataDir); last != nil {
			st = *last
		}
	}
	_ = json.NewEncoder(w).Encode(st)
}

// apiTuneMineCancelHandler — POST /api/tune/mine/cancel.
func (d *dashboard) apiTuneMineCancelHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "ожидается POST", http.StatusMethodNotAllowed)
		return
	}
	j := d.mineJobP()
	j.mu.Lock()
	cancel := j.cancel
	running := j.st.Running
	j.mu.Unlock()
	if !running || cancel == nil {
		http.Error(w, "активного майнинга нет", http.StatusConflict)
		return
	}
	cancel()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write([]byte(`{"ok":true}`))
}

// miningReportPath — файл отчёта (переживает рестарт).
func miningReportPath(dataDir string) string {
	return filepath.Join(dataDir, "tune", "mining-report.json")
}

func saveMiningReport(dataDir string, rep *backtest.MiningReport, text string) {
	if dataDir == "" || rep == nil {
		return
	}
	os.MkdirAll(filepath.Join(dataDir, "tune"), 0o755)
	b, _ := json.MarshalIndent(map[string]any{
		"builtAt": time.Now().Format("02.01.2006 15:04"),
		"report":  rep,
		"text":    text,
	}, "", " ")
	tmp := miningReportPath(dataDir) + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		_ = os.Rename(tmp, miningReportPath(dataDir))
	}
}

// loadMiningReport — последний отчёт с диска (после рестарта страницы).
func loadMiningReport(dataDir string) *mineState {
	if dataDir == "" {
		return nil
	}
	b, err := os.ReadFile(miningReportPath(dataDir))
	if err != nil {
		return nil
	}
	var file struct {
		BuiltAt string                 `json:"builtAt"`
		Report  *backtest.MiningReport `json:"report"`
		Text    string                 `json:"text"`
	}
	if json.Unmarshal(b, &file) != nil || file.Report == nil {
		return nil
	}
	return &mineState{Phase: "готово", Text: file.Text, BuiltAt: file.BuiltAt}
}
