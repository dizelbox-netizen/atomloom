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
