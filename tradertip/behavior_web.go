package main

// behavior_web.go — фоновое задание «Поведение бумаг» для страницы
// /proactive (15.10.2026): кнопка запускает исследование 10-летнего поведения
// (behavior_study.go — кэш дневных или агрегация из RAW-поминуток), страница
// показывает фазу, прогресс и итог. Отчёт-сводка персистентна
// (data/behavior/last-study.json) — переживает рестарт дашборда.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"

	"bytes"
	"sync"
	"time"
	"tradertip/internal/behavior"
	"tradertip/internal/durablefile"
	"tradertip/internal/strictjson"
)

// behaviorLastPath — файл сводки последнего завершённого исследования.
func behaviorLastPath() string { return defaultBehaviorPaths().lastPath() }

// behState — публичное состояние задания (для UI/API).
type behaviorState struct {
	Running   bool         `json:"running"`
	Phase     string       `json:"phase"`
	Note      string       `json:"note,omitempty"`
	Done      int          `json:"done"`
	Total     int          `json:"total"`
	Pct       float64      `json:"pct"`
	Started   string       `json:"started,omitempty"`
	Elapsed   float64      `json:"elapsed"`
	Error     string       `json:"error,omitempty"`
	Cancelled bool         `json:"cancelled,omitempty"`
	Result    *studyResult `json:"result,omitempty"`
	BuiltAt   string       `json:"builtAt,omitempty"`
}

// behaviorJob — фоновое задание исследования (одно на дашборд).
type behaviorJob struct {
	mu      sync.Mutex
	running bool
	cancel  chan struct{} // закрывается один раз (guard cancelClosed)
	closed  bool          // канал отмены уже закрыт
	st      behaviorState
}

func (j *behaviorJob) snapshot() behaviorState {
	j.mu.Lock()
	defer j.mu.Unlock()
	st := j.st
	return st
}

func (j *behaviorJob) setPhase(phase, note string) {
	j.mu.Lock()
	j.st.Phase = phase
	if note != "" {
		j.st.Note = note
	}
	j.mu.Unlock()
}

func (j *behaviorJob) setProgress(done, total int, note string) {
	j.mu.Lock()
	j.st.Done, j.st.Total = done, total
	j.st.Pct = 0
	if total > 0 {
		j.st.Pct = 100 * float64(done) / float64(total)
	}
	j.st.Note = note
	j.st.Elapsed = time.Since(j.started()).Seconds()
	j.mu.Unlock()
}

func (j *behaviorJob) started() time.Time {
	t, _ := time.Parse(time.RFC3339, j.st.Started)
	return t
}

func (d *dashboard) behaviorJobP() *behaviorJob {
	d.behJobMu.Lock()
	defer d.behJobMu.Unlock()
	if d.behJob == nil {
		d.behJob = &behaviorJob{}
	}
	return d.behJob
}

// startBehaviorStudy — запуск фонового исследования (ошибка, если уже идёт).
func (d *dashboard) startBehaviorStudy() error {
	j := d.behaviorJobP()
	j.mu.Lock()
	if j.running {
		j.mu.Unlock()
		return fmt.Errorf("исследование уже идёт")
	}
	j.running = true
	j.cancel = make(chan struct{})
	j.closed = false
	j.st = behaviorState{Running: true, Phase: "подготовка", Started: time.Now().Format(time.RFC3339)}
	j.mu.Unlock()
	cancelled := func() bool {
		j.mu.Lock()
		defer j.mu.Unlock()
		if j.closed {
			return true
		}
		select {
		case <-j.cancel:
			return true
		default:
			return false
		}
	}
	stocks := append([]Stock(nil), d.stocks...) // рабочий список дашборда (те же 112)
	paths := d.behaviorPaths()
	go func() {
		start := time.Now()
		j.setPhase("данные", "сбор дневных баров из кэша и RAW-поминуток")
		res, err := runBehaviorStudyAt(paths, stocks, func(done, total int, note string) {
			j.setProgress(done, total, note)
		}, cancelled)
		// Финал БЕЗ вызова cancelled() под мьютексом (он сам берёт j.mu —
		// иначе самодедлок): флаг отмены читаем отдельным select'ом.
		wasCancelled := cancelled()
		if !wasCancelled && err == nil {
			raw, encodeErr := json.Marshal(res)
			if encodeErr != nil {
				err = fmt.Errorf("research draft saved; summary encoding failed")
			} else if durablefile.Write(paths.lastPath(), raw, 0600) != nil {
				err = fmt.Errorf("research draft saved; summary persistence failed")
			}
		}
		j.mu.Lock()
		j.running = false
		j.st.Running = false
		j.st.Elapsed = time.Since(start).Seconds()
		switch {
		case wasCancelled:
			j.st.Phase = "отменено"
			j.st.Cancelled = true
		case err != nil:
			j.st.Phase = "ошибка"
			j.st.Error = err.Error()
		default:
			j.st.Phase = "готово"
			j.st.Done, j.st.Total, j.st.Pct = res.Studied, len(stocks), 100
			j.st.Result = res
			j.st.BuiltAt = res.BuiltAt

		}
		j.mu.Unlock()
	}()
	return nil
}

// apiBehaviorStartHandler — POST /api/behavior/study: запуск исследования.
func (d *dashboard) apiBehaviorStartHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "ожидается POST", http.StatusMethodNotAllowed)
		return
	}
	if err := d.startBehaviorStudy(); err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
}

// apiBehaviorCancelHandler — POST /api/behavior/cancel: отмена задания.
func (d *dashboard) apiBehaviorCancelHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "ожидается POST", http.StatusMethodNotAllowed)
		return
	}
	j := d.behaviorJobP()
	j.mu.Lock()
	if j.running && !j.closed {
		close(j.cancel)
		j.closed = true
	}
	j.mu.Unlock()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
}

// apiBehaviorStateHandler — GET /api/behavior/state: состояние + последняя сводка.
func (d *dashboard) apiBehaviorStateHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	if r.Method != http.MethodGet {
		http.Error(w, "ожидается GET", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	st := d.behaviorJobP().snapshot()
	if st.Result == nil && !st.Running && st.Error == "" && !st.Cancelled {
		raw, err := behavior.ReadStudyMember(d.behaviorPaths().lastPath(), 2<<20)
		if err != nil && !os.IsNotExist(err) {
			st.Error = "Сохранённый результат исследования недоступен"
			w.WriteHeader(http.StatusServiceUnavailable)
		} else if err == nil {
			var last studyResult
			decoder := json.NewDecoder(bytes.NewReader(raw))
			decoder.DisallowUnknownFields()
			if strictjson.Check(raw) != nil || decoder.Decode(&last) != nil || last.Studied <= 0 {
				st.Error = "Сохранённый результат исследования повреждён"
				w.WriteHeader(http.StatusServiceUnavailable)
			} else if last.Draft == nil && last.Status == "" {
				last.Status = "LEGACY_UNVERIFIED"
				st.Result = &last
				st.BuiltAt = last.BuiltAt
			} else if last.Draft != nil && last.Status == "RESEARCH_ONLY" {
				checked, e := behavior.InspectStudyDraft(d.behaviorPaths().Data, last.Draft.ID)
				if e != nil || checked != *last.Draft || checked.Tickers != last.Studied || checked.SummarySHA256 != behaviorSummaryID(last) {
					st.Error = "Архив исследования не подтверждён"
					w.WriteHeader(http.StatusServiceUnavailable)
				} else {
					st.Result = &last
					st.BuiltAt = last.BuiltAt
				}
			} else {
				st.Error = "Статус исследования не подтверждён"
				w.WriteHeader(http.StatusServiceUnavailable)
			}
		}
	}
	_ = json.NewEncoder(w).Encode(st)
}
