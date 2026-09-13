package main

import (
	"encoding/json"
	"net/http"
)

func writeJSONOK(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func (d *dashboard) apiAIHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	if d.aiSvc == nil {
		writeJSONOK(w, map[string]any{"enabled": false})
		return
	}
	writeJSONOK(w, d.aiSvc.Status())
}

// apiAITrainHandler запускает фоновое обучение. Обучение может занимать десятки секунд,
// поэтому ответ не блокируем: UI получает статус и продолжает опрашивать /api/ai.
func (d *dashboard) apiAITrainHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if d.aiSvc == nil {
		http.Error(w, "ИИ-модуль выключен (запустите с --ai)", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"accepted": true,
		"training": true,
		"status":   d.aiSvc.Status(),
	})
	d.aiSvc.StartTraining()
}
