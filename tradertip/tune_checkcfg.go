package main

// Проверка текущей применённой конфигурации на эмуляцию торгов (запрос
// пользователя): кнопка на /auto-tune прогоняет ТЕКУЩУЮ конфигурацию — флаги
// запуска (базы) + применённая самонастройка (глобальная линия контура) — через
// корзинную эмуляцию на накопленных live-данных и показывает отчёт в стиле
// «Аналитики»: P/L NET, PF, сделки, win rate, ожидание, просадка, кривая по дням,
// сравнение с лучшим отчётом грида. Отчёт переживает рестарт
// (data/tune/checkcfg-report.json).

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/strategy"
	"tradertip/internal/tune"
)

// checkCfgReport — отчёт прогона текущей конфигурации.
type checkCfgReport struct {
	MeasurementScope string                       `json:"measurementScope"`
	Measurement      *gridWindowResult            `json:"measurement,omitempty"`
	ClosedPnL        float64                      `json:"closedPnl"`
	OpenMarkedPnL    float64                      `json:"openMarkedPnl"`
	PFState          string                       `json:"pfState,omitempty"`
	Research         *backtest.BasketResearchInfo `json:"research,omitempty"`
	ResearchArtifact json.RawMessage              `json:"researchArtifact,omitempty"`
	BuiltAt          string                       `json:"builtAt"`
	CfgDesc          string                       `json:"cfgDesc"`
	Cfg              gridCombo                    `json:"cfg"`
	AIEnabled        bool                         `json:"aiEnabled"`
	Days             int                          `json:"days"`
	Top              int                          `json:"top"`
	// Метрики (как в карточках «Лучший результат» грида).
	PnL          float64  `json:"pnl"` // NET P/L, ₽
	PF           float64  `json:"pf"`
	Trades       int      `json:"trades"`
	WinPct       float64  `json:"winPct"`
	Expect       float64  `json:"expect"`  // ₽/сделку
	MaxDD        float64  `json:"maxDD"`   // ₽
	BuyHold      *float64 `json:"buyHold"` // Equal-weight price change, before costs; not portfolio return.
	BuyHoldScope string   `json:"buyHoldScope"`
	AITrade      int      `json:"aiTrades"`
	// Кривая P/L по дням.
	DailyDays []string  `json:"dailyDays,omitempty"`
	Daily     []float64 `json:"dailyPnl,omitempty"`
	// Сравнение с лучшим отчётом грида (если он есть).
	GridBest *gridComboRes `json:"gridBest,omitempty"`
	// Предупреждения (мало дней, нет нейросети и т.п.).
	Warn []string `json:"warn,omitempty"`
}

// checkCfgState — состояние фонового задания проверки.
type checkCfgState struct {
	Running   bool            `json:"running"`
	Phase     string          `json:"phase"`
	PhaseNote string          `json:"phaseNote,omitempty"`
	Days      int             `json:"days"`
	Top       int             `json:"top"`
	Elapsed   float64         `json:"elapsed"`
	Error     string          `json:"error,omitempty"`
	Report    *checkCfgReport `json:"report,omitempty"`
}

// checkCfgJob — фоновое задание на дашборде (одно).
type checkCfgJob struct {
	mu     sync.Mutex
	st     checkCfgState
	cancel context.CancelFunc
}

// checkJobP — ленивое задание на дашборде (как gridJobP/optJobP).
func (d *dashboard) checkJobP() *checkCfgJob {
	if d.check == nil {
		d.check = &checkCfgJob{}
	}
	return d.check
}

func (j *checkCfgJob) snapshot() checkCfgState {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.st
}

func (j *checkCfgJob) setPhase(phase, note string) {
	j.mu.Lock()
	j.st.Phase, j.st.PhaseNote = phase, note
	j.mu.Unlock()
}

func (j *checkCfgJob) fail(msg string) {
	j.mu.Lock()
	j.st.Running, j.st.Phase, j.st.Error = false, "ошибка", msg
	j.mu.Unlock()
	log.Printf("[check-cfg] ошибка: %s", msg)
}

// currentTuneCombo — ТЕКУЩАЯ применённая конфигурация в терминах осей грида:
// флаговые дефолты (база) + применённые «Закрепить» базы провайдера + глобальная
// линия самонастройки (добавки контура 2). Пер-тикерные/пер-ячеечные пороги в
// эмуляцию не переносятся (корзина глобальна) — они перечислены в подсказке.
func (d *dashboard) currentTuneCombo() (gridCombo, []string) {
	c := gridBaseCombo()
	var warn []string
	bases := d.tuneBases
	if d.tune != nil {
		if b := d.tune.Bases(); b.MinScore > 0 || b.RVOLMin > 0 {
			bases = b
		}
	}
	if bases.MinScore > c.MinScore {
		c.MinScore = bases.MinScore
	}
	if bases.RVOLMin > c.RVOLMin {
		c.RVOLMin = bases.RVOLMin
	}
	if bases.MinTurnover > c.MinTurnover {
		c.MinTurnover = bases.MinTurnover
	}
	if d.tune != nil {
		if tbl := d.tune.SnapshotTable(); tbl != nil && tbl.Global != nil {
			g := tbl.Global
			has := g.Forbidden || g.MinScoreSteps > 0 || g.RVOLSteps > 0 || g.TurnSteps > 0
			if has {
				if g.MinScoreSteps > 0 {
					c.MinScore += float64(g.MinScoreSteps) * tune.StepMinScore
				}
				if g.RVOLSteps > 0 {
					c.RVOLMin += float64(g.RVOLSteps) * tune.StepRVOL
				}
				if g.TurnSteps > 0 {
					mult := 1.0
					for i := 0; i < g.TurnSteps; i++ {
						mult *= tune.StepTurnMult
					}
					c.MinTurnover *= mult
				}
				warn = append(warn, "учтена глобальная линия самонастройки (ступени контура)")
			}
		}
	}
	return c, warn
}

// startCheck — запуск фоновой проверки.
func (d *dashboard) startCheck(days, top int) error {
	j := d.checkJobP()
	j.mu.Lock()
	if j.st.Running {
		j.mu.Unlock()
		return fmt.Errorf("проверка уже запущена")
	}
	ctx, cancel := context.WithCancel(context.Background())
	j.cancel = cancel
	j.st = checkCfgState{Running: true, Phase: "загрузка данных", Days: days, Top: top}
	j.mu.Unlock() // без defer: горутина сама берёт замок на фазах
	go j.run(ctx, d, days, top)
	return nil
}

func (j *checkCfgJob) run(ctx context.Context, d *dashboard, days, top int) {
	if err := requireBasketResearchDeclaration(); err != nil {
		j.fail(err.Error())
		return
	}
	defer func() {
		if r := recover(); r != nil {
			j.fail(fmt.Sprintf("паника проверки: %v", r))
		}
	}()
	started := time.Now()
	ai := d.ai
	if ai == nil && d.eng != nil {
		ai = d.eng.ai
	}
	cfg, cfgWarn := d.currentTuneCombo()
	j.setPhase("загрузка данных", fmt.Sprintf("%d дней, топ %d", days, top))
	uni, loadWarn := optLoadData(ctx, d, days, ai, func(note string) { j.setPhase("нейросеть: реплей", note) })
	warn := append(cfgWarn, loadWarn...)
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
	dayList, _ := optTimeline(bsp)
	if len(dayList) < 3 {
		j.fail(fmt.Sprintf("торговых дней %d — слишком мало для эмуляции", len(dayList)))
		return
	}
	if len(dayList) < 15 {
		warn = append(warn, fmt.Sprintf("торговых дней всего %d — выборка нерепрезентативна", len(dayList)))
	}
	j.setPhase("эмуляция торговли", fmt.Sprintf("%d бумаг, %d дней", len(bsp), len(dayList)))
	ind := strategy.NewSet(strategy.SetConfig{Enabled: nil})
	p := gridParamsOf(cfg)
	p.Signals = precomputeBasketResearchSignals(ind, bsp, p)
	r := runBasketExperiment(ind, bsp, p)
	if r.Full.InputError != "" {
		j.fail(r.Full.InputError)
		return
	}

	rep := checkCfgReport{
		Research: r.Full.Research, ResearchArtifact: r.Full.ResearchArtifact,
		BuiltAt:   time.Now().Format("02.01 15:04"),
		CfgDesc:   describeCfg(cfg),
		Cfg:       cfg,
		AIEnabled: ai != nil,
		Days:      days,
		Top:       top,
		DailyDays: dayList,
	}
	measured := measureGridWindow(bsp, p, r)
	if measured.Error != "" {
		j.fail(measured.Error)
		return
	}
	attachCheckCfgMeasurement(&rep, measured)
	rep.BuyHold, rep.BuyHoldScope = gridPriceBenchmark(bsp)
	// Сравнение с лучшим отчётом грида (если на диске).
	if g := d.gridJobP().snapshot(); g.Best != nil {
		if comparableGridDiagnostic(measured, g.Best) {
			rep.GridBest = g.Best
		} else {
			warn = append(warn, "grid result has a different data/capital window; comparison omitted")
		}
	} else if last := loadGridLiveReport(d.tuneDataDir); last != nil {
		if comparableGridDiagnostic(measured, last.Best) {
			rep.GridBest = last.Best
		} else {
			warn = append(warn, "saved grid result has a different data/capital window; comparison omitted")
		}
	}
	rep.Warn = warn

	j.mu.Lock()
	j.st.Running, j.st.Phase, j.st.PhaseNote, j.st.Elapsed = false, "готово", "", time.Since(started).Seconds()
	j.st.Report = &rep
	j.mu.Unlock()
	saveCheckCfgReport(d.tuneDataDir, &rep)
	log.Printf("[check-cfg] готово: P/L %+.0f ₽, сделок %d, PF %.2f", rep.PnL, rep.Trades, rep.PF)
}

// saveCheckCfgReport / loadCheckCfgReport — отчёт переживает рестарт.
func checkCfgReportPath(dataDir string) string {
	return filepath.Join(dataDir, "tune", "checkcfg-report.json")
}

func saveCheckCfgReport(dataDir string, rep *checkCfgReport) {
	if dataDir == "" || rep == nil {
		return
	}
	os.MkdirAll(filepath.Join(dataDir, "tune"), 0o755)
	b, _ := json.MarshalIndent(rep, "", " ")
	tmp := checkCfgReportPath(dataDir) + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		_ = os.Rename(tmp, checkCfgReportPath(dataDir))
	}
}

func loadCheckCfgReport(dataDir string) *checkCfgReport {
	if dataDir == "" {
		return nil
	}
	b, err := os.ReadFile(checkCfgReportPath(dataDir))
	if err != nil {
		return nil
	}
	var rep checkCfgReport
	if json.Unmarshal(b, &rep) != nil {
		return nil
	}
	return &rep
}
