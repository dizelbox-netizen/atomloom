// Файл candidate.go — журнал кандидатов входа, отклонённых фильтрами decide()
// (ЭТАП 0 ТЗ проактивного модуля 13.10.2026). Для аудита фильтров (ЭТАП 2а)
// нужен вектор признаков каждого «кандидата, не ставшего сделкой» с ПРИЧИНОЙ
// отказа — раньше никуда не писался. Журнал — JSONL
// data/<аккаунт>/candidates/ГГГГ/ММ/ДД.jsonl: одна строка на отклонение с
// троттлингом 10 минут на (тикер, направление, причина) — иначе каждый цикл
// (~5 с) дублировал бы одни и те же отказы десятками строк.
//
// Без lookahead: все признаки читаются из Quote на момент решения, запись —
// в момент решения. Путь журнала наследуется от statePath движка; тесты и
// офлайн-запуски (путь не задан) журнал не пишут.
package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"tradertip/internal/proactive"
)

// candJournalThrottle — окно троттлинга одинаковых отказов.
const candJournalThrottle = 10 * time.Minute

// candJournal — потокобезопасный журнал кандидатов (пакетный синглтон: decide —
// пакетная функция без доступа к Engine, порядок как у debugLog).
type candJournalT struct {
	mu   sync.Mutex
	f    *os.File
	day  string
	dir  string
	seen map[string]time.Time
}

var candJournal = &candJournalT{seen: map[string]time.Time{}}

// tuneRejCounter — дневной (МСК) счётчик ПОРОГОВЫХ отклонений входа — гейтов,
// которые контур ослабления простоя умеет смягчать (IdleRelax, tune/relax.go,
// 24.10.2026). Пакетный, как candJournal (decide — пакетная функция без
// доступа к Engine); инкремент в candJournalWrite ДО троттлинга — счёт точный,
// каждый цикл каждый отказ. Читается движком в tuneIdleObserve (engine_cycle.go).
var tuneRejCounter struct {
	mu    sync.Mutex
	day   string
	count int
}

// tuneRejTags — теги причин, считающиеся «пороговыми»: гейты, которые контур
// ослабления простоя умеет смягчать (min-score, RVOL, ai-min-*, композит-гейт,
// слабый вход) + «auto-tune» (запрет ячейки/оси самонастройкой, T285 27.10.2026).
// Запрет ячейки — тоже порог (лестница ужесточения provider.go кончается
// запретом, а ослабление простоя обязано видеть, что день был ПОЛНОСТЬЮ
// забанен: без «auto-tune» счётчик за день 27.10 показал «0 отклонений» при
// 2392 запретах — контур простоя решил, что рынок пуст, и ослаблять нечего).
// Структурные (нож/пик/вола/дедлайн/…) контур не трогает — их отклонения в
// триггере не участвуют.
func tuneRejTag(tag string) bool {
	switch tag {
	case "min-score", "RVOL", "rvol-композит", "композит-гейт",
		"ai-min-композит", "ai-min-rvol", "слабый-вход", "auto-tune":
		return true
	}
	return false
}

// tuneRejSnapshot — (день, счёт) пороговых отклонений текущего дня.
func tuneRejSnapshot() (string, int) {
	tuneRejCounter.mu.Lock()
	defer tuneRejCounter.mu.Unlock()
	return tuneRejCounter.day, tuneRejCounter.count
}

// setCandJournalPath — включить журнал: каталог data/<аккаунт>/candidates.
// Вызывается из SetStatePath движка (путь состояния знает аккаунт).
func setCandJournalPath(statePath string) {
	candJournal.mu.Lock()
	defer candJournal.mu.Unlock()
	candJournal.dir = filepath.Join(filepath.Dir(statePath), "candidates")
	candJournal.seen = map[string]time.Time{}
	if candJournal.f != nil {
		_ = candJournal.f.Close()
		candJournal.f = nil
	}
}

// candRecord — вектор признаков кандидата на момент отказа.
type candRecord = proactive.Candidate

// candJournalWrite — записать отклонённого кандидата (вызывается из decide()).
func candJournalWrite(q *Quote, dirn, tag string, now time.Time) {
	// Счётчик пороговых отклонений (IdleRelax) — до всяких ранних выходов:
	// инкремент точный (троттлинг журнала его не режет).
	if tuneRejTag(tag) {
		d := now.In(time.FixedZone("MSK", 3*60*60)).Format("2006-01-02")
		tuneRejCounter.mu.Lock()
		if d != tuneRejCounter.day {
			tuneRejCounter.day = d
			tuneRejCounter.count = 0
		}
		tuneRejCounter.count++
		tuneRejCounter.mu.Unlock()
	}
	candJournal.mu.Lock()
	defer candJournal.mu.Unlock()
	if candJournal.dir == "" || q == nil {
		return
	}
	key := q.Ticker + "|" + dirn + "|" + tag
	if last, ok := candJournal.seen[key]; ok && now.Sub(last) < candJournalThrottle {
		return
	}
	candJournal.seen[key] = now
	day := now.Format("2006-01-02")
	if candJournal.f == nil || candJournal.day != day {
		if candJournal.f != nil {
			_ = candJournal.f.Close()
		}
		d := filepath.Join(candJournal.dir, now.Format("2006/01"))
		if err := os.MkdirAll(d, 0o755); err != nil {
			return
		}
		f, err := os.OpenFile(filepath.Join(d, day+".jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return
		}
		candJournal.f = f
		candJournal.day = day
	}
	msk := now.In(time.FixedZone("MSK", 3*60*60))
	rec := proactive.Candidate{
		TS: now.Format(time.RFC3339), Ticker: q.Ticker, Dir: dirn, Reason: tag,
		Price: q.Price, Score: q.Score, Rvol: q.RVOL, TurnoverPM: q.TurnoverPM,
		Volatility: q.Volatility, Vwap: q.Vwap, VwapPct: q.VwapPct,
		DropPct: q.DropPct, GrindDrop: q.GrindDrop, Regime: q.Regime,
		Strategy: q.Strategy, Strats: q.StratsMap,
		HTFUp: q.HTFOK, HTFDown: q.HTFDown,
		Hour: msk.Hour(), Minute: msk.Minute(), Weekday: int(msk.Weekday()),
	}
	b, err := json.Marshal(rec)
	if err != nil {
		return
	}
	_, _ = candJournal.f.Write(append(b, '\n'))
}
