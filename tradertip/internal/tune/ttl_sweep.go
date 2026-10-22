package tune

// Файл ttl_sweep.go — автоматическая переоценка запретов ячеек по «времени
// жизни» (TTL), независимая от потока сделок.
//
// Мотив (19.10.2026): запрет ячейки контекста («час 10 × режим волатильность»)
// резал входы SBER целый день. TTL запрета — 1 день (RelaxForbiddenAfterDays),
// но ослабление по TTL живёт в maybeAct, который вызывается ТОЛЬКО из Observe —
// на закрытых сделках ячейки. Запрещённая ячейка сделок не порождает вовсе,
// значит её TTL не проверяется никогда — запрет-«вампир» держит часы закрытыми
// до ручного PurgeStale (аналогичный класс для осей тикера закрыл ежедневный
// stock-tune, 19.10). Sweep в фоновом тикере flusher закрывает дыру: запрет,
// чей TTL истёк, снимается сам — без сделки и без рестарта. Цена снятия
// ограничена: бандит вернёт запрет по свежей статистике, если ячейка и правда
// убыточна (та же логика, что у purgeMinN); цена НЕснятия — заблокированная
// прибыль целых торговых часов.

import (
	"fmt"
	"time"
)

// ttlSweepInterval — как часто фоновый тикер проверяет истёкшие TTL запретов.
const ttlSweepInterval = 10 * time.Minute

// relaxExpiredForbidden снимает запреты ячеек/осей, чей срок жизни
// (RelaxForbiddenAfterDays с последнего ужесточения) истёк. В apply —
// применяет (снапшот до первой мутации, журнал с источником «ttl»), в observe —
// только предложение в журнал (анти-спам через LastProposed), в off — ничего.
// Запрет с неизвестным возрастом (пустой LastTighten — унаследован от bootstrap)
// не трогается: его возраст неизвестен, это работа ручной чистки PurgeStale.
// Вызывается из flusher под мьютексом; на поток сделок не завязан.
func (p *LiveProvider) relaxExpiredForbidden(nowT time.Time) {
	if p.mode == ModeOff {
		return
	}
	ttl := time.Duration(RelaxForbiddenAfterDays) * 24 * time.Hour
	snap := false // снапшот — один раз, перед первой мутацией
	for _, m := range []map[string]*CellState{p.tbl.Cells, p.tbl.Axes} {
		for key, st := range m {
			if st == nil || !st.Forbidden || st.LastTighten == "" {
				continue
			}
			lt := parseOr(st.LastTighten, time.Time{})
			if lt.IsZero() || nowT.Sub(lt) <= ttl {
				continue
			}
			ts := nowT.Format(time.RFC3339)
			reason := fmt.Sprintf("TTL запрета %d дн. истёк (последнее ужесточение %s) — снятие без сделки («запрет-вампир»); бандит вернёт запрет по свежей статистике, если ячейка убыточна", RelaxForbiddenAfterDays, st.LastTighten)
			if p.mode == ModeApply {
				if !snap {
					p.snapshotLocked("перед TTL-снятием запретов")
					snap = true
				}
				st.Forbidden = false
				st.LastChange = ts
				st.SinceChange = 0
				p.tbl.Version++
				p.tbl.Updated = ts
				p.dirty = true
				p.jrnl.log(JournalEntry{Ts: ts, Param: "запрет входа (TTL)", Old: 1, New: 0, Cell: key,
					Reason: reason, Source: "ttl", Version: p.tbl.Version, Status: "applied"})
			} else if st.LastProposed == "" || nowT.Sub(parseOr(st.LastProposed, time.Time{})) >= ObsWindow {
				st.LastProposed = ts
				p.jrnl.log(JournalEntry{Ts: ts, Param: "запрет входа (TTL)", Old: 1, New: 0, Cell: key,
					Reason: reason, Source: "ttl", Version: p.tbl.Version, Status: "proposed"})
			}
		}
	}
}
