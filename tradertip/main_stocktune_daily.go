package main

// Daily stock research refresh: results are saved as proposals only.
// It cannot remove bans, change active thresholds, or authorize a release.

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
func loadStockTuneAI(aiCfgPath string) (*aistrat.AIStrategy, error) {
	aiCfg, err := aistrat.Load(aiCfgPath)
	if err != nil {
		return nil, err
	}
	ai := aistrat.NewAIStrategy(aiCfg, func(s string) { log.Printf("[ai-strategy] %s", s) })
	if err := ai.LoadModelOnly(); err != nil {
		log.Printf("[stock-tune-daily] модель нейросети не загружена (%v) — калибровка по технабору", err)
		return nil, nil
	}
	return ai, nil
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
	ai, configErr := loadStockTuneAI(aiCfgPath)
	if configErr != nil {
		log.Printf("[stock-tune-daily] конфигурация ИИ требует проверки; исследование не запущено")
		return
	}
	rules, _, nCand, err := stockTuneBuild(days, top, horizon, ai, dataDir)
	if err != nil {
		log.Printf("[stock-tune-daily] пересчёт не состоялся: %v", err)
		return
	}
	sort.Slice(rules, func(i, j int) bool { return rules[i].Ticker < rules[j].Ticker })
	log.Printf("[stock-tune-daily] данных %d дней, кандидатов %d → правил %d", days, nCand, len(rules))
	var forb []string
	for _, r := range rules {
		log.Printf("[stock-tune-daily]   %-6s [%s] ступени: min-score %+.2f, rvol %+.2f, композит-гейт −%.2f | %s%s",
			r.Ticker, r.Character, float64(r.MinScoreSteps)*0.05, float64(r.RVOLSteps)*0.10,
			float64(r.CompGateSteps)*0.05, stockRuleDiagnosticText(r),
			map[bool]string{true: " — ЗАПРЕТ входов", false: ""}[r.Forbid])
		if r.Forbid {
			forb = append(forb, r.Ticker)
		}
	}
	if err := tune.SaveStockTune(dataDir, rules); err != nil {
		log.Printf("[stock-tune-daily] сохранение: %v", err)
		return
	}
	proposal, err := p.ProposeStockTune(rules, time.Now())
	if err != nil {
		log.Printf("[stock-tune-daily] кандидат не сохранён: %v", err)
		return
	}
	tail := fmt.Sprintf("кандидаты запрета: %s", strings.Join(forb, ", "))
	if len(forb) == 0 {
		tail = "кандидатов запрета нет"
	}
	log.Printf("[stock-tune-daily] исследовательский кандидат %s (%s); %s; торговый профиль не изменён", proposal.ID, filepath.Join(dataDir, "tune", "stock-tune.json"), tail)
}
