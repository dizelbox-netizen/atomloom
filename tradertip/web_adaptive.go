package main

// Файл web_adaptive.go — блок «Адаптивная обратная связь»: текущее состояние
// контура самоанализа (серия убытков, масштаб входа, заблокированные бумаги и
// статистика по каждому тикеру) для дашборда (/api/adaptive).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"tradertip/internal/trades"
)

type adaptiveLongLimit struct {
	Scale       float64 `json:"scale"`
	EquityShare float64 `json:"equityShare"`
	MinimumRUB  float64 `json:"minimumRub"`
}

// adaptiveResp — ответ блока «Адаптивная обратная связь» для UI: общее состояние
// контура (status) плюс детальная статистика по каждому тикеру (table).
type adaptiveResp struct {
	Source              *adaptiveSourceRef       `json:"source,omitempty"`
	SourceIssue         string                   `json:"sourceIssue,omitempty"`
	NeedsRebuild        bool                     `json:"needsRebuild"`
	Admission           trades.LearningAdmission `json:"admission"`
	Enabled             bool                     `json:"enabled"`
	LossStreak          int                      `json:"lossStreak"`
	StreakMax           int                      `json:"streakMax"` // порог срабатывания масштабирования
	Scale               float64                  `json:"scale"`     // текущий множитель размера входа
	ReducedLong         *adaptiveLongLimit       `json:"reducedLong,omitempty"`
	NextCalendarResetAt *time.Time               `json:"nextCalendarResetAt,omitempty"`
	Wins                int                      `json:"wins"`
	Losses              int                      `json:"losses"`
	Blocked             []string                 `json:"blocked"` // тикеры, сейчас заблокированные
	Table               []adaptiveTickerStat     `json:"table,omitempty"`
	Note                string                   `json:"note,omitempty"`    // человекочитаемая сводка текущего положения
	Rejects             []RejLog                 `json:"rejects,omitempty"` // последние отклонения входов с причинами (05.10.2026)
}

// apiAdaptiveHandler — GET /api/adaptive: снимок контура адаптивной обратной связи.
// Выключен/недоступен — отдаёт пустой ответ с enabled=false (карточка показывает
// «выключено», а не ошибку).
func (d *dashboard) apiAdaptiveHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	noStore(w)
	resp := adaptiveResp{Scale: 1}
	ad := d.eng.adaptiveSource()
	if ad == nil {
		_ = json.NewEncoder(w).Encode(resp)
		return
	}
	ad.mu.Lock()
	resp.Source, _ = ad.sourceReferenceLocked()
	if resp.Source == nil {
		resp.SourceIssue = "original_transition_evidence_unavailable"
	}
	st := ad.statusLocked()
	reducedScale := ad.cfg.Scale
	if st.Enabled && !st.NeedsRebuild && st.Scale > 0 && st.Scale < 1 && !ad.day.IsZero() {
		reset := ad.day.AddDate(0, 0, 1)
		resp.NextCalendarResetAt = &reset
	}
	resp.Table = ad.tickerTableLocked()
	ad.mu.Unlock()
	resp.Enabled = st.Enabled
	resp.NeedsRebuild = st.NeedsRebuild
	resp.Admission = st.Admission
	resp.LossStreak = st.LossStreak
	resp.StreakMax = st.LossStreakMax
	resp.Scale = st.Scale
	if st.Enabled && !st.NeedsRebuild && st.LossStreakMax > 0 && reducedScale < 1 &&
		validFractionFlag(reducedScale, false) && d.eng.rk != nil {
		limit := entryCapitalFraction(d.eng.cfg.MaxShare, d.eng.rk.Config().MaxPosShare)
		minimum := d.eng.cfg.MinPositionValue
		if validFractionFlag(limit, false) && nonnegativeEntryAmount(minimum) {
			resp.ReducedLong = &adaptiveLongLimit{Scale: reducedScale, EquityShare: limit, MinimumRUB: minimum}
		}
	}
	resp.Wins = st.Wins
	resp.Losses = st.Losses
	resp.Blocked = st.Blocked
	resp.Note = adaptiveNote(st) + adaptiveAdmissionNote(st.Admission)
	if resp.Source != nil {
		resp.Note += fmt.Sprintf(" Зафиксировано переходов: %d; полное подтверждение истории ещё не завершено.", resp.Source.Records/2)
	} else {
		resp.Note += " Исходный журнал переходов не подтверждён."
	}
	resp.Rejects = d.eng.Rejections()
	_ = json.NewEncoder(w).Encode(resp)
}

// Stable, bounded descriptions let the owner distinguish unavailable future
// outcomes and duplicates from actual financial uncertainty without raw errors.
func adaptiveAdmissionNote(admission trades.LearningAdmission) string {
	if admission.InputRecords == 0 {
		return ""
	}
	note := fmt.Sprintf(" Для адаптации принято %d из %d записей выбранного счёта.", admission.Accepted, admission.InputRecords)
	if parts := learningExclusionSummary(admission.Excluded); len(parts) > 0 {
		note += " Не приняты: " + strings.Join(parts, "; ") + "."
	}
	return note
}

func learningExclusionSummary(excluded map[string]int) []string {
	labels := map[string]string{
		"accounting_issue":             "не сверены исполнения",
		"unconfirmed_commission":       "комиссия не подтверждена брокером",
		"unverified_lifecycle_cash":    "не сверены денежные потоки",
		"unattributed_execution":       "нет исходных исполнений",
		"execution_time_mismatch":      "не совпадает время исполнений",
		"invalid_entry_decision":       "не подтверждено исходное решение",
		"conflicting_identity":         "противоречивые записи одной сделки",
		"conflicting_execution_source": "исполнения повторно использованы в другой сделке",
		"missing_identity":             "не указана сделка или инструмент",
		"invalid_time":                 "некорректное время сделки",
		"invalid_outcome":              "некорректные суммы или результат",
		"invalid_record":               "повреждённая запись сделки",
		"outcome_not_available":        "результат ещё не наступил",
		"duplicate":                    "повторно полученная сделка",
		"rebuild_required":             "ожидает проверенной пересборки",
	}
	var keys []string
	for reason, count := range excluded {
		if count > 0 {
			keys = append(keys, reason)
		}
	}
	sort.Strings(keys)
	var parts []string
	for i, reason := range keys {
		if i == 6 {
			parts = append(parts, "есть другие причины")
			break
		}
		label := labels[reason]
		if label == "" {
			label = "непригодная запись"
		}
		parts = append(parts, fmt.Sprintf("%s — %d", label, excluded[reason]))
	}
	return parts
}

// apiAdaptiveUnblockHandler — POST /api/adaptive/unblock {"ticker":"ALRS"}:
// ручная разблокировка тикера адаптацией (кнопка в блоке «Адаптивная обратная
// связь»; 05.10.2026, ALRS). Статистика тикера сбрасывается, состояние — на диск.
func (d *dashboard) apiAdaptiveUnblockHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "ожидается POST", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Ticker string `json:"ticker"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Ticker == "" {
		http.Error(w, "укажите {\"ticker\":\"…\"}", http.StatusBadRequest)
		return
	}
	if d.eng == nil {
		http.Error(w, "движок не запущен", http.StatusConflict)
		return
	}
	msg, err := d.eng.unblockTicker(r.Context(), body.Ticker)
	if err != nil {
		status := http.StatusConflict
		if errors.Is(err, errAdaptiveResetUnavailable) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			status = http.StatusServiceUnavailable
		}
		http.Error(w, err.Error(), status)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "text": msg})
}

// adaptiveNote — краткая человекочитаемая строка «текущее положение дел» для шапки
// карточки: состояние серии убытков и масштаба входа.
func adaptiveNote(st adaptiveStatus) string {
	switch {
	case st.NeedsRebuild:
		return "История опыта требует проверенной пересборки. Новые входы остановлены; сброс тикера не снимает этот запрет."
	case !st.Enabled:
		return "Адаптивная обратная связь выключена (запустите с --adaptive или задайте --adv-streak / --adv-block-wr)."
	case st.Admission.Accepted == 0:
		return "По выбранному счёту ещё нет подтверждённых закрытий."
	case st.LossStreakMax > 0 && st.LossStreak >= st.LossStreakMax:
		return "Серия убытков активна — размер входа уменьшен до ×" + fmt.Sprintf("%g", st.Scale) + "."
	case len(st.Blocked) > 0:
		return "Серия убытков не активна, но есть заблокированные убыточные бумаги."
	default:
		return "Всё в норме: серия убытков не достигла порога, заблокированных бумаг нет."
	}
}
