// Файл engine_proactjournal.go — телеметрия срабатываний проактивных правил
// ведения (этап 3 ТЗ 13.10.2026, требование к paper-фазе): JSONL
// data/<аккаунт>/proactive/scale-outs.jsonl — одно срабатывание = одна строка:
// время, направление, цена частичного выхода (лимит заявки), запрошенный
// объём и остаток позиции, средняя входа, пик/откат/RVOL/импульс в момент
// срабатывания (все S2-условия). Исполненный объём восстанавливается из
// сделки с причиной «проактив S2» (заявленный может отличаться частичным
// исполнением лимитки). Без телеметрии через 3–5 дней не с чем сравнивать
// фактический результат с ожиданием — поэтому пишем ВСЕГДА при активном
// правиле, не только в paper.
package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"tradertip/internal/proactive"
)

// proactJournal — пакетный синглтон (decide — пакетная функция), порядок как у candJournal.
type proactJournalT struct {
	mu   sync.Mutex
	f    *os.File
	dir  string
	seen map[string]time.Time // (тикер|dir) → последнее срабатывание (защита от дублей в один тик)
}

var proactJournal = &proactJournalT{seen: map[string]time.Time{}}

// setProactJournalPath — включить телеметрию (каталог из statePath движка).
func setProactJournalPath(statePath string) {
	proactJournal.mu.Lock()
	defer proactJournal.mu.Unlock()
	if statePath == "" {
		proactJournal.dir = ""
	} else {
		proactJournal.dir = filepath.Join(filepath.Dir(statePath), "proactive")
	}
	proactJournal.seen = map[string]time.Time{}
	if proactJournal.f != nil {
		_ = proactJournal.f.Close()
		proactJournal.f = nil
	}
}

// proactEvent — запись срабатывания.
type proactEvent = proactive.S2Event

// proactJournalWrite — зафиксировать срабатывание правила частичного выхода.
func proactJournalWrite(ev proactive.S2Event) {
	proactJournal.mu.Lock()
	defer proactJournal.mu.Unlock()
	if proactJournal.dir == "" {
		return
	}
	key := ev.Ticker + "|" + ev.Dir
	if last, ok := proactJournal.seen[key]; ok && ev.T.Sub(last) < time.Second {
		return
	}
	proactJournal.seen[key] = ev.T
	if proactJournal.f == nil {
		d := proactJournal.dir
		if err := os.MkdirAll(d, 0o755); err != nil {
			return
		}
		f, err := os.OpenFile(filepath.Join(d, "scale-outs.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return
		}
		proactJournal.f = f
	}
	b, err := json.Marshal(ev)
	if err != nil {
		return
	}
	_, _ = proactJournal.f.Write(append(b, '\n'))
}
