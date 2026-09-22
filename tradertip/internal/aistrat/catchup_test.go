package aistrat

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// catchup_test.go — тесты фоновой стартовой сверки недоученности нейросетей: поиск
// сырых дней без разметки, «догоняющее» размечание+дообучение и исключение уже
// обработанных дней (маркер .covered).

// vsDay строит закрытия дня с явной V-формой: плавный спад, локальный минимум в середине
// окна, затем рост ≥2% за горизонт разметки — гарантирует нахождение точек BUY/SELL
// (индикаторному прогреву нужно ~60 баров, поэтому день делаем длинным — 160 баров).
func vsDay(open float64) []float64 {
	lo := open * 0.985
	c := make([]float64, 160)
	for i := 0; i < 160; i++ {
		switch {
		case i < 100: // плавный спад к минимуму (~ −0.015% /бар → −1.5% к бару 100)
			c[i] = open * (1 - 0.00015*float64(i))
		case i < 120: // резкий отскок +2% за 20 баров от минимума
			c[i] = lo * (1 + 0.001*float64(i-100))
		default: // боковик после отскока
			c[i] = lo * 1.02
		}
	}
	return c
}

func TestUnlearnedRawDays(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	s := NewAIStrategy(cfg, func(string) {})
	rawRoot, _ := cfg.Dir("raw")
	today := time.Now()
	old := today.AddDate(0, 0, -5)
	yday := today.AddDate(0, 0, -1)
	writeWSDay(t, rawRoot, old, "SBER", vsDay(100))
	writeWSDay(t, rawRoot, yday, "SBER", vsDay(100))
	writeWSDay(t, rawRoot, today, "SBER", vsDay(100)) // сегодня — исключается

	days := s.unlearnedRawDays()
	got := map[string]bool{}
	for _, d := range days {
		got[d.Format("2006-01-02")] = true
	}
	if got[today.Format("2006-01-02")] {
		t.Error("текущий (незакрытый) день не должен считаться недоученным")
	}
	if !got[old.Format("2006-01-02")] || !got[yday.Format("2006-01-02")] {
		t.Errorf("дни без разметки должны попадать в недоученные, получил %v", got)
	}
	if len(days) != 2 {
		t.Errorf("ожидал 2 недоученных дня, получил %d", len(days))
	}
}

func TestCatchUpRetrain(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	s := NewAIStrategy(cfg, func(string) {})
	rawRoot, _ := cfg.Dir("raw")
	labRoot, _ := cfg.Dir("labeled")
	today := time.Now()
	for i := 1; i <= 3; i++ { // 3 незакрытых дня назад, 2 тикера в каждом
		date := today.AddDate(0, 0, -i)
		writeWSDay(t, rawRoot, date, "SBER", vsDay(100+float64(i)))
		writeWSDay(t, rawRoot, date, "GAZP", vsDay(150+float64(i)))
	}
	// Как в живом запуске: Open() → startRecording задаёт r.dir, по которому
	// getDayData читает сырые дни (CatchUpRetrain размечает через этот путь).
	if err := s.rec.startRecording(); err != nil {
		t.Fatalf("startRecording: %v", err)
	}

	rep := s.CatchUpRetrain()
	if !rep.CatchUpDone {
		t.Fatal("должны были найтись недоученные дни")
	}
	if rep.Days != 3 {
		t.Errorf("ожидал 3 недоученных дня, получил %d", rep.Days)
	}
	if rep.Labeled == 0 {
		t.Error("V-форма должна дать размеченные точки")
	}
	if !rep.ModelTrained {
		t.Error("модель рекомендаций должна была переобучиться")
	}
	// Маркеры .covered поставлены, в labeled появились файлы дней.
	for i := 1; i <= 3; i++ {
		date := today.AddDate(0, 0, -i)
		m := filepath.Join(labRoot, date.Format("2006"), date.Format("01"), date.Format("02"), ".covered")
		if _, err := os.Stat(m); err != nil {
			t.Errorf("маркер .covered не записан для дня %s: %v", date.Format("2006-01-02"), err)
		}
	}
	// Повторная сверка — недоученных дней уже нет (дни помечены обработанными).
	rep2 := s.CatchUpRetrain()
	if rep2.CatchUpDone {
		t.Errorf("повторная сверка не должна находить дни: %d", rep2.Days)
	}
}
