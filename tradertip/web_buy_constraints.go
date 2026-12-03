package main

import (
	"net/http"
	"strings"
	"time"

	"tradertip/internal/broker"
)

// Only reference data and the existing configured minimum. This is not an
// account precheck: it never reads balances/positions or authorizes submission.
func (d *dashboard) apiBuyConstraintsHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "ожидается GET", http.StatusMethodNotAllowed)
		return
	}
	ticker := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("ticker")))
	known := false
	for _, s := range d.stocks {
		if s.Ticker == ticker {
			known = true
			break
		}
	}
	if !known {
		http.Error(w, "выберите бумагу из рабочего списка", http.StatusBadRequest)
		return
	}
	started := time.Now()
	lot := 0
	if d.br != nil && r.Context().Err() == nil {
		lot = d.br.Lot(ticker)
	}
	if lot < 0 {
		lot = 0
	}
	var minimum *float64
	if d.eng != nil {
		minimum, _ = d.eng.agentEntryMinimumPreview(Action{}, false)
	}
	writeJSON(w, map[string]any{
		"readOnly": true, "executionAuthorized": false, "ticker": ticker,
		"engineAvailable": d.eng != nil, "lot": lot, "maxShares": maxSharesPerOrder,
		"entryMinimumValueRUB": minimum, "retrievedAt": started,
		"validUntil": started.Add(broker.AccountSnapshotTTL),
	})
}
