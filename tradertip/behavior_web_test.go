package main

// behavior_web_test.go — тесты фонового задания исследования поведения:
// raw-агрегатор дневных баров, API start/state/cancel.

import (
	"encoding/json"
	"math"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"tradertip/internal/behavior"
	"tradertip/internal/risk"
)

// TestRawDailyBars — агрегация дневных баров из RAW-поминуток: O/H/L/C/V по
// дню, сегодняшний (неполный) день исключается, пустые/битые строки пропускаются.
func TestRawDailyBars(t *testing.T) {
	root := t.TempDir()
	write := func(dir string, lines []string) {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "TEST.txt"), []byte(strings.Join(lines, "\n")), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, "2026", "09", "01"), []string{
		"2026-09-01T10:00:00+03:00\t100.0\t101.0\t99.5\t100.5\t1000.0",
		"2026-09-01T10:01:00+03:00\t100.5\t102.0\t100.4\t101.9\t2000.0",
		"битая строка",
	})
	write(filepath.Join(root, "2026", "09", "02"), []string{
		"2026-09-02T10:00:00+03:00\t101.9\t102.0\t101.0\t101.5\t1500.0",
	})
	// Сегодняшний (неполный) день — должен быть исключён.
	write(filepath.Join(root, time.Now().In(risk.MSK).Format("2006"), time.Now().In(risk.MSK).Format("01"), time.Now().In(risk.MSK).Format("02")), []string{
		time.Now().In(risk.MSK).Format("2006-01-02T15:04:00+03:00") + "\t105.0\t106.0\t104.0\t105.5\t100.0",
	})
	bars := rawDailyBars(root, "TEST")
	if len(bars) != 2 {
		t.Fatalf("ожидались 2 полных дня (сегодня исключён), получено %d", len(bars))
	}
	b1 := bars[0]
	if b1.Open != 100.0 || b1.Close != 101.9 || b1.High != 102.0 || b1.Low != 99.5 || b1.Volume != 3000 {
		t.Fatalf("агрегация дня 1 неверна: %+v", b1)
	}
	if b1.Date.Format("2006-01-02") != "2026-09-01" {
		t.Fatalf("дата дня 1: %v", b1.Date)
	}
}

// TestBehaviorStudyFromRaw — исследование целиком из RAW: результат, файл правил.
func TestBehaviorStudyFromRaw(t *testing.T) {
	// runBehaviorStudy writes relative report/rule paths. Keep this sequential
	// test outside the project directory so fixtures cannot overwrite live rules.
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(cwd); err != nil {
			t.Error(err)
		}
	})
	// Кэш отсутствует — дневные собираются из RAW (синтетика: 400 дней с сериями).
	root := t.TempDir()
	p := 100.0
	day := time.Date(2016, 10, 3, 10, 0, 0, 0, risk.MSK)
	for i := 0; i < 140; i++ {
		var r float64 = 0.01
		if i%6 == 5 {
			r = -0.01
		}
		np := p * (1 + r)
		line := day.Format("2006-01-02T10:00:00+03:00") +
			"\t" + f2(p) + "\t" + f2(math.Max(p, np)*1.001) + "\t" + f2(math.Min(p, np)*0.999) + "\t" + f2(np) + "\t1000.000000"
		dir := filepath.Join(root, day.Format("2006"), day.Format("01"), day.Format("02"))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "TEST.txt"), []byte(line), 0o644); err != nil {
			t.Fatal(err)
		}
		p = np
		day = day.AddDate(0, 0, 1)
	}
	// RAW даёт дневные бары (по одному файлу на день).
	bars := rawDailyBars(root, "TEST")
	if len(bars) < 100 {
		t.Fatalf("из RAW должно собраться ≥100 дневных баров, получено %d", len(bars))
	}
	if err := os.MkdirAll(behaviorCacheDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := saveBehaviorCache("TESTB", bars); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(filepath.Join(behaviorCacheDir(), "TESTB.json"))
	res, err := runBehaviorStudy([]Stock{{Ticker: "TESTB", Name: "тест"}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Studied != 1 || res.FromRaw != 0 || res.Rules == 0 {
		t.Fatalf("итог исследования неожиданен: %+v", res)
	}
	if _, err := os.Stat(behaviorRulesPath()); !os.IsNotExist(err) {
		t.Fatal("research published active rules")
	}
	if res.Status != "RESEARCH_ONLY" || res.Draft == nil {
		t.Fatal("research receipt missing")
	}
	if _, err := behavior.InspectStudyDraft("data", res.Draft.ID); err != nil {
		t.Fatal(err)
	}

}

// TestAPIBehaviorState — GET /api/behavior/state: пусто без прогона и файлов.
func TestAPIBehaviorState(t *testing.T) {
	d := &dashboard{}
	w := httptest.NewRecorder()
	d.apiBehaviorStateHandler(w, httptest.NewRequest("GET", "/api/behavior/state", nil))
	if w.Code != 200 {
		t.Fatalf("код %d", w.Code)
	}
	var st behaviorState
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
}

// TestAPIBehaviorStartConflict — повторный запуск при идущем задании отклоняется.
func TestAPIBehaviorStartConflict(t *testing.T) {
	d := &dashboard{stocks: []Stock{{Ticker: "X"}}}
	d.behaviorJobP().mu.Lock()
	d.behaviorJobP().running = true
	d.behaviorJobP().st = behaviorState{Running: true}
	d.behaviorJobP().mu.Unlock()
	defer func() {
		d.behaviorJobP().mu.Lock()
		d.behaviorJobP().running = false
		d.behaviorJobP().mu.Unlock()
	}()
	w := httptest.NewRecorder()
	d.apiBehaviorStartHandler(w, httptest.NewRequest("POST", "/api/behavior/study", nil))
	if w.Code != 409 {
		t.Fatalf("ожидался 409 при повторном запуске, получен %d", w.Code)
	}
}

// TestAPIBehaviorCancelTwice — двойная отмена (или отмена после финиша) не
// паникует (regress: close of closed channel / unlock of unlocked mutex).
func TestAPIBehaviorCancelTwice(t *testing.T) {
	d := &dashboard{stocks: []Stock{{Ticker: "X"}}}
	d.behaviorJobP().mu.Lock()
	d.behaviorJobP().running = true
	d.behaviorJobP().cancel = make(chan struct{})
	d.behaviorJobP().st = behaviorState{Running: true}
	d.behaviorJobP().mu.Unlock()
	d.apiBehaviorCancelHandler(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/behavior/cancel", nil))
	d.apiBehaviorCancelHandler(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/behavior/cancel", nil))
	// Повторный старт после отмены: канал отмены пересоздаётся, closed сбрасывается.
	d.behaviorJobP().mu.Lock()
	d.behaviorJobP().running = false
	d.behaviorJobP().mu.Unlock()
	if err := d.startBehaviorStudy(); err != nil {
		t.Fatalf("повторный старт после отмены должен работать: %v", err)
	}
	// Отмена только что запущенного задания — тоже без паники.
	d.apiBehaviorCancelHandler(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/behavior/cancel", nil))
}

// f2 — цена с двумя знаками.
func f2(v float64) string {
	return strings.Replace(strings.TrimRight(strings.TrimRight(
		strconv.FormatFloat(v, 'f', 2, 64), "0"), "."), ",", ".", 1)
}
