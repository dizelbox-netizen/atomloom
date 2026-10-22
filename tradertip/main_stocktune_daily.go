package main

// Ежедневное перестроение индивидуальной самонастройки бумаг (19.10.2026) —
// флаг --stock-tune-daily (по умолчанию включён).
//
// Ответ на запрос «перестроение должно происходить каждый день и быть
// корректным»: правила stock-tune строились вручную (CLI --stock-tune при
// остановленном движке) и без пересчёта протухали — запрет бумаги, найденный
// на одной эпохе рынка, оставался навсегда, потому что у запрещённой бумаги
// нет сделок и живой статистики для purge контура 1 (кейс 19.10: SBER/VTBR
// под запретом с 14.10, в утреннее окно 10:00–10:30 движок недополучил
// ~15–20k₽ на пяти голубых фишках).
//
// Механика: в 00:30 МСК (рынок закрыт, сырьё за день целиком в raw) движок
// строит правила заново ТЕМ ЖЕ кодом, что CLI (stockTuneBuild), пишет
// data/tune/stock-tune.json и ГОРЯЧО применяет к живому провайдеру
// (LiveProvider.ApplyStockTune — семантика замены: запреты, потерявшие
// OOS-оправдание, снимаются без рестарта). Догоняющий прогон при старте,
// если правила старше суток и сейчас вне торговой сессии.

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/tune"
)

// stockTuneDailyAt — время еженощного пересчёта, МСК (рынок закрыт,
// вечерняя сессия закончилась в 23:50, сырьё за день записано целиком).
const (
	stockTuneDailyHour = 0
	stockTuneDailyMin  = 30
)

// stockTuneMSK — фиксированный пояс МСК (MOEX без перехода на летнее время).
var stockTuneMSK = time.FixedZone("MSK", 3*60*60)

// nextStockTuneRun — ближайшие 00:30 МСК строго позже now (+2 минуты запаса,
// чтобы повторный запуск в 00:30–00:32 не ушёл на «сегодня уже прошло»).
func nextStockTuneRun(now time.Time) time.Time {
	n := now.In(stockTuneMSK)
	next := time.Date(n.Year(), n.Month(), n.Day(), stockTuneDailyHour, stockTuneDailyMin, 0, 0, stockTuneMSK)
	if !next.After(n.Add(2 * time.Minute)) {
		next = next.AddDate(0, 0, 1)
	}
	return next
}

// stockTuneOutsideSession — вне активной торговли МСК (основная сессия
// 10:00–18:50, вечерняя до 23:50): догоняющий прогон в рабочее время не
// запускаем, чтобы не отвлекать CPU живого движка посреди дня.
func stockTuneOutsideSession(t time.Time) bool {
	h := t.In(stockTuneMSK).Hour()
	return h < 10 || h >= 20
}

// stockTuneStale — правила старше суток (или файл не читается) — нужен
// догоняющий пересчёт при старте.
func stockTuneStale(dataDir string) bool {
	b, err := os.ReadFile(filepath.Join(dataDir, "tune", "stock-tune.json"))
	if err != nil {
		return true
	}
	var doc struct {
		BuiltAt string `json:"builtAt"`
	}
	if json.Unmarshal(b, &doc) != nil || doc.BuiltAt == "" {
		return true
	}
	t, perr := time.Parse(time.RFC3339, doc.BuiltAt)
	if perr != nil {
		return true
	}
	return time.Since(t) > 26*time.Hour
}

// loadStockTuneAI — изолированный экземпляр ИИ-модуля для реплея сигналов
// (зеркало CLI-ветки в main.go: LoadModelOnly без фоновых горутин, живое
// состояние движка не трогается). nil — калибровка по технабору.
func loadStockTuneAI(aiCfgPath string) *aistrat.AIStrategy {
	aiCfg, err := aistrat.Load(aiCfgPath)
	if err != nil {
		return nil
	}
	ai := aistrat.NewAIStrategy(aiCfg, func(s string) { log.Printf("[ai-strategy] %s", s) })
	if err := ai.LoadModelOnly(); err != nil {
		log.Printf("[stock-tune-daily] модель нейросети не загружена (%v) — калибровка по технабору", err)
		return nil
	}
	return ai
}

// stockTuneDailyLoop — ночной цикл: догоняющий прогон при старте (правила
// старше суток и вне сессии), далее — пересчёт каждые 00:30 МСК.
func stockTuneDailyLoop(dataDir, aiCfgPath string, days, top, horizon int, p *tune.LiveProvider) {
	if p == nil {
		return
	}
	if stockTuneStale(dataDir) && stockTuneOutsideSession(time.Now()) {
		log.Printf("[stock-tune-daily] правила старше суток — догоняющий пересчёт при старте")
		stockTuneDailyOnce(dataDir, aiCfgPath, days, top, horizon, p)
	}
	for {
		time.Sleep(time.Until(nextStockTuneRun(time.Now())))
		stockTuneDailyOnce(dataDir, aiCfgPath, days, top, horizon, p)
	}
}

// stockTuneDailyOnce — один пересчёт: сборка → сохранение файла → горячее
// применение к живому провайдеру. Ошибка не фатальна: следующая попытка —
// завтра в 00:30 (живой движок продолжает работать на прежних правилах).
func stockTuneDailyOnce(dataDir, aiCfgPath string, days, top, horizon int, p *tune.LiveProvider) {
	ai := loadStockTuneAI(aiCfgPath)
	rules, _, nCand, err := stockTuneBuild(days, top, horizon, ai)
	if err != nil {
		log.Printf("[stock-tune-daily] пересчёт не состоялся: %v", err)
		return
	}
	sort.Slice(rules, func(i, j int) bool { return rules[i].Ticker < rules[j].Ticker })
	log.Printf("[stock-tune-daily] данных %d дней, кандидатов %d → правил %d", days, nCand, len(rules))
	var forb []string
	for _, r := range rules {
		log.Printf("[stock-tune-daily]   %-6s [%s] ступени: min-score %+.2f, rvol %+.2f, композит-гейт −%.2f | OOS %+.2f%% → %+.2f%% (n=%d)%s",
			r.Ticker, r.Character, float64(r.MinScoreSteps)*0.05, float64(r.RVOLSteps)*0.10,
			float64(r.CompGateSteps)*0.05, r.BaseExp, r.TunedExp, r.TestN,
			map[bool]string{true: " — ЗАПРЕТ входов", false: ""}[r.Forbid])
		if r.Forbid {
			forb = append(forb, r.Ticker)
		}
	}
	if err := tune.SaveStockTune(dataDir, rules); err != nil {
		log.Printf("[stock-tune-daily] сохранение: %v", err)
		return
	}
	n := p.ApplyStockTune(rules, time.Now())
	tail := fmt.Sprintf("запрещены: %s", strings.Join(forb, ", "))
	if len(forb) == 0 {
		tail = "запретов нет"
	}
	log.Printf("[stock-tune-daily] применено осей: %d (%s); %s", n, filepath.Join(dataDir, "tune", "stock-tune.json"), tail)
}
