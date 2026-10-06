package main

// Файл web_adaptive.go — блок «Адаптивная обратная связь»: текущее состояние
// контура самоанализа (серия убытков, масштаб входа, заблокированные бумаги и
// статистика по каждому тикеру) для дашборда (/api/adaptive).

import (
	"encoding/json"
	"fmt"
	"net/http"
)

// adaptiveResp — ответ блока «Адаптивная обратная связь» для UI: общее состояние
// контура (status) плюс детальная статистика по каждому тикеру (table).
type adaptiveResp struct {
	Enabled    bool                 `json:"enabled"`
	LossStreak int                  `json:"lossStreak"`
	StreakMax  int                  `json:"streakMax"` // порог срабатывания масштабирования
	Scale      float64              `json:"scale"`     // текущий множитель размера входа
	Wins       int                  `json:"wins"`
	Losses     int                  `json:"losses"`
	Blocked    []string             `json:"blocked"` // тикеры, сейчас заблокированные
	Table      []adaptiveTickerStat `json:"table,omitempty"`
	Note       string               `json:"note,omitempty"`    // человекочитаемая сводка текущего положения
	Rejects    []RejLog             `json:"rejects,omitempty"` // последние отклонения входов с причинами (05.10.2026)
}

// apiAdaptiveHandler — GET /api/adaptive: снимок контура адаптивной обратной связи.
// Выключен/недоступен — отдаёт пустой ответ с enabled=false (карточка показывает
// «выключено», а не ошибку).
func (d *dashboard) apiAdaptiveHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	resp := adaptiveResp{Scale: 1}
	if d.eng == nil || d.eng.ad == nil {
		_ = json.NewEncoder(w).Encode(resp)
		return
	}
	st := d.eng.ad.status()
	resp.Enabled = st.Enabled
	resp.LossStreak = st.LossStreak
	resp.StreakMax = st.LossStreakMax
	resp.Scale = st.Scale
	resp.Wins = st.Wins
	resp.Losses = st.Losses
	resp.Blocked = st.Blocked
	resp.Table = d.eng.ad.tickerTable()
	resp.Note = adaptiveNote(st)
	resp.Rejects = d.eng.Rejections()
	_ = json.NewEncoder(w).Encode(resp)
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
	msg, err := d.eng.UnblockTicker(body.Ticker)
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "text": msg})
}

// adaptiveNote — краткая человекочитаемая строка «текущее положение дел» для шапки
// карточки: состояние серии убытков и масштаба входа.
func adaptiveNote(st adaptiveStatus) string {
	switch {
	case !st.Enabled:
		return "Адаптивная обратная связь выключена (запустите с --adaptive или задайте --adv-streak / --adv-block-wr)."
	case st.LossStreak >= st.LossStreakMax:
		return "Серия убытков активна — размер входа уменьшен до ×" + fmt.Sprintf("%g", st.Scale) + "."
	case len(st.Blocked) > 0:
		return "Серия убытков не активна, но есть заблокированные убыточные бумаги."
	default:
		return "Всё в норме: серия убытков не достигла порога, заблокированных бумаг нет."
	}
}
