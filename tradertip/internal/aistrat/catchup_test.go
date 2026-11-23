package aistrat

import (
	"testing"
	"time"
)

// catchup_test.go — тесты фоновой стартовой сверки недоученности нейросетей: поиск
// сырых дней без разметки, «догоняющее» размечание+дообучение и исключение уже
// обработанных дней (маркер .covered).

// vsDay строит закрытия дня, гарантирующие появление точек разметки «покупка→продажа» под
// текущими правилами: ТРИ нисходящих минимума падающего ножа (99.4 → 98.7 → 98.0), между
// ними короткие отскоки (вершины = точки продажи), затем уверенный рост ≥2% к концу дня.
// Такая структура проходит правило трёх минимумов (knifeBuyOK) — в отличие от простой
// V-формы с одним дном, где покупка — это «первое падение» и она законно отсекается.
// Индикаторному прогреву нужно ~60 баров, поэтому день делаем длинным — 160 баров.
func vsDay(open float64) []float64 {
	type seg struct {
		from, to int
		f0, f1   float64
	} // линейная интерполяция доли open [f0..f1]
	segs := []seg{
		{0, 40, 1.000, 0.994},    // 1-й спад → впадина 99.4
		{40, 66, 0.994, 1.000},   // отскок → вершина 100.0
		{66, 92, 1.000, 0.987},   // 2-й спад → впадина 98.7
		{92, 112, 0.987, 0.995},  // отскок → вершина 99.5
		{112, 132, 0.995, 0.980}, // 3-й спад → впадина 98.0 (дно)
		{132, 156, 0.980, 1.020}, // рост +4% → сюда приходится точка продажи
	}
	c := make([]float64, 160)
	for _, s := range segs {
		span := s.to - s.from
		for i := s.from; i < s.to && i < len(c); i++ {
			t := 0.0
			if span > 0 {
				t = float64(i-s.from) / float64(span)
			}
			c[i] = open * (s.f0 + (s.f1-s.f0)*t)
		}
	}
	for i := 156; i < len(c); i++ { // хвост — боковик после отскока
		c[i] = open * 1.02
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
	cfg.Model.ValDays = 1 // keep both train and validation in this positive fixture
	s := NewAIStrategy(cfg, func(string) {})
	rawRoot, _ := cfg.Dir("raw")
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
	view, err := readTrainingSnapshot(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 3; i++ {
		date := today.AddDate(0, 0, -i)
		key := date.In(mskZone).Format("2006/01/02/") + ".covered"
		if _, ok := view.Files[key]; !ok {
			t.Errorf("маркер .covered не записан для дня %s", date.Format("2006-01-02"))
		}
	}
	// Повторная сверка — недоученных дней уже нет (дни помечены обработанными).
	rep2 := s.CatchUpRetrain()
	if rep2.CatchUpDone {
		t.Errorf("повторная сверка не должна находить дни: %d", rep2.Days)
	}
}
