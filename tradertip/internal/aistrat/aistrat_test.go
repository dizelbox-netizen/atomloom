package aistrat

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// mkBar строит сырой бар с заданной ценой закрытия.
func mkBar(t time.Time, close float64) BarRecord {
	return BarRecord{
		Ticker: "SBER",
		Bar:    Bar{Time: t, Open: close, High: close * 1.01, Low: close * 0.99, Close: close, Volume: 1000},
		Ind:    make([]float64, indicatorCount()),
	}
}

func TestEncodeDecodeLine(t *testing.T) {
	rec := mkBar(time.Date(2026, 9, 21, 10, 5, 0, 0, time.UTC), 250.50)
	rec.Ind = []float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14}
	rec.Strats = []StrategyOut{{Name: "моментум", Signal: "Buy", Score: 0.8, Fired: true}}

	line := encodeLine(rec)
	dec, ok := decodeLine("SBER", line)
	if !ok {
		t.Fatalf("не удалось декодировать: %q", line)
	}
	if dec.Ticker != "SBER" || dec.Bar.Close != 250.50 || dec.Bar.Volume != 1000 {
		t.Errorf("поле разошлось: %+v", dec.Bar)
	}
	if len(dec.Ind) != 14 || dec.Ind[13] != 14 {
		t.Errorf("индикаторы разошлись: %v", dec.Ind)
	}
	if len(dec.Strats) != 1 || dec.Strats[0].Name != "моментум" || !dec.Strats[0].Fired {
		t.Errorf("стратегии разошлись: %+v", dec.Strats)
	}
}

func TestResampleBarsToMin(t *testing.T) {
	// 1-минутные бары → 5-минутные: 6 баров дают 2 анализ-бара.
	base := time.Date(2026, 9, 21, 10, 0, 0, 0, time.UTC)
	var in []Bar
	for i := 0; i < 6; i++ {
		c := 100 + float64(i)
		in = append(in, Bar{Time: base.Add(time.Duration(i) * time.Minute),
			Open: c, High: c + 1, Low: c - 1, Close: c, Volume: 10})
	}
	out := resampleBarsToMin(in, 5)
	if len(out) != 2 {
		t.Fatalf("ожидал 2 анализ-бара из 6 1-м, получил %d", len(out))
	}
	// Первый 5-м бар: Open=первого (100), Close=последнего в группе (104), объём=сумма.
	if out[0].Open != 100 || out[0].Close != 104 {
		t.Errorf("5-м бар: Open=%.1f Close=%.1f (ожидал 100/104)", out[0].Open, out[0].Close)
	}
	if out[0].Volume != 50 {
		t.Errorf("сумма объёма: %.0f (ожидал 50)", out[0].Volume)
	}
	if out[0].High < 105 || out[0].Low > 99 {
		t.Errorf("High/Low группы: H=%.1f L=%.1f", out[0].High, out[0].Low)
	}
	if !out[0].Time.Equal(base) {
		t.Errorf("время анализ-бара должно быть началом группы, получено %v", out[0].Time)
	}
	// min=1 — без агрегации, тот же слайс баров (тот же указатель).
	if got := resampleBarsToMin(in, 1); &got[0] != &in[0] {
		t.Errorf("при min=1 бары должны вернуться как есть")
	}
}

func TestRecorderWritesToDisk(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	r := NewDataRecorder(cfg, nil)
	if err := r.startRecording(); err != nil {
		t.Fatalf("start: %v", err)
	}
	t1 := time.Date(2026, 9, 21, 10, 5, 0, 0, time.UTC)
	rec1 := mkBar(t1, 100)
	rec2 := mkBar(t1.Add(5*time.Minute), 101)
	rec3 := mkBar(t1.Add(10*time.Minute), 102)

	// Один проход цикла: все бары скользящего окна в порядке времени.
	r.recordBar(rec1)
	r.recordBar(rec2)
	r.recordBar(rec3)

	// Повторный проход с ТЕМИ ЖЕ барами окна (как в цикле, где каждый опрос приходит всё
	// скользящее окно заново): бары старее/равные последнему не должны задвоить запись.
	r.recordBar(rec1)
	r.recordBar(rec2)
	r.recordBar(rec3)
	// Одинаковое время записи (как в цикле — последний бар) тоже отбрасывается.
	r.recordBar(mkBar(t1.Add(10*time.Minute), 102.5))

	path := r.dayPath(t1, "SBER")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("файл дня не записан на диск в реальном времени: %v", err)
	}
	lines := strings.Count(strings.TrimSpace(string(b)), "\n") + 1
	if lines != 3 {
		t.Errorf("ожидал 3 уникальных баров на диске (повтор окна отброшен), получил %d\n%s", lines, string(b))
	}
	// Чтение дня тоже возвращает по одному бару на время даже при остаточных дублях на диске.
	if got, _ := r.getDayData(t1); len(got) != 3 {
		t.Errorf("getDayData: получил %d баров, ожидал 3 (дедупликация чтения)", len(got))
	}
	r.endRecording()
}

func TestAppendToDatasetIdempotent(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	a := NewDayAnalyzer(cfg, nil, nil)

	ga := func(tt time.Time, c float64) BarRecord { r := mkBar(tt, c); r.Ticker = "GAZP"; return r }
	t1 := time.Date(2026, 9, 21, 10, 5, 0, 0, time.UTC)
	lbs := []LabeledBar{
		{BarRecord: ga(t1, 100), Target: TargetBuy},
		{BarRecord: ga(t1.Add(5*time.Minute), 101), Target: TargetHold},
	}
	// Первая разметка дня пишет обе точки.
	if err := a.AppendToDataset(lbs); err != nil {
		t.Fatalf("append: %v", err)
	}
	// Повторная разметка ТОГО ЖЕ дня (CloseDay после рестарта) не должна задвоить файл.
	if err := a.AppendToDataset(lbs); err != nil {
		t.Fatalf("append 2: %v", err)
	}
	p := filepath.Join(cfg.Storage.Path, "labeled", "2026", "09", "21", "GAZP.txt")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("файл размеченных точек не создан: %v", err)
	}
	lines := strings.Count(strings.TrimSpace(string(b)), "\n") + 1
	if lines != 2 {
		t.Errorf("ожидал 2 размеченных баров на диске (повтор дня отброшен), получил %d\n%s", lines, string(b))
	}
}

func TestPivotLabelSlowBreakout(t *testing.T) {
	base := time.Date(2026, 9, 21, 10, 0, 0, 0, time.UTC)
	// Бар 0 — свежий минимум (close=100). Цена >12 баров (1ч) стоит на месте, затем
	// (к ~20-му бару) растёт на ≥MinProfitPct. Старый 1-часовой горизонт (12 баров)
	// такую покупку отверг бы; новый горизонт «до конца дня» обязан засчитать.
	bars := []BarRecord{mkBar(base, 100)}
	for i := 1; i <= 19; i++ {
		b := mkBar(base.Add(time.Duration(i)*5*time.Minute), 100)
		b.Bar.Low = 99.5
		b.Bar.High = 100.3
		if i >= 15 {
			b.Bar.Close, b.Bar.High = 100+float64(i-14)*0.3, 100+float64(i-14)*0.5
		}
		bars = append(bars, b)
	}
	trg, _ := pivotLabel(bars, 0, 0.5, len(bars), 2)
	if trg != TargetBuy {
		t.Fatalf("ожидался TargetBuy за «медленный, но большой» разворот, получен %d", trg)
	}
	// Заодно: прежний 1-часовой горизонт (12 баров) такой вход НЕ засчитывает.
	if old, _ := pivotLabel(bars, 0, 0.5, 12, 2); old == TargetBuy {
		t.Fatal("с 1-часовым горизонтом медленный разворот не должен быть покупкой (контроль)")
	}
}

func TestLabelBar(t *testing.T) {
	base := time.Date(2026, 9, 21, 10, 0, 0, 0, time.UTC)
	// Рост: закрытие 100, через lookahead бары High ≥ 101 (X=1%) без падения >0.5%.
	bars := []BarRecord{mkBar(base, 100)}
	for i := 1; i <= 12; i++ {
		b := mkBar(base.Add(time.Duration(i)*5*time.Minute), 100+float64(i)*0.2)
		b.Bar.High = b.Bar.Close + 0.5
		b.Bar.Low = b.Bar.Close - 0.1
		bars = append(bars, b)
	}
	trg, gain := labelBar(bars, 0, 1.0, 0.5, 12)
	if trg != TargetBuy {
		t.Errorf("ожидался TargetBuy, получен %d (gain=%.2f)", trg, gain)
	}

	// Падение: закрытие 100, вперёд Low ≤ 99 (X=1%) без роста >0.5%.
	bars2 := []BarRecord{mkBar(base, 100)}
	for i := 1; i <= 12; i++ {
		b := mkBar(base.Add(time.Duration(i)*5*time.Minute), 100-float64(i)*0.2)
		b.Bar.High = b.Bar.Close + 0.1
		b.Bar.Low = b.Bar.Close - 0.5
		bars2 = append(bars2, b)
	}
	trg2, _ := labelBar(bars2, 0, 1.0, 0.5, 12)
	if trg2 != TargetSell {
		t.Errorf("ожидался TargetSell, получен %d", trg2)
	}
}

func TestEvaluateNet(t *testing.T) {
	cfg := DefaultConfig()
	mdl := NewTradingModel(cfg.Model, FeatureDim(cfg))
	mdl.SetStrategyNames(cfg.StrategyNames)

	// Простой набор: только BUY-точки с высоким 1-м признаком и заметным GainPct.
	var data []LabeledBar
	base := time.Date(2026, 9, 21, 10, 0, 0, 0, time.UTC)
	for i := 0; i < 40; i++ {
		rec := mkBar(base.Add(time.Duration(i)*5*time.Minute), 100)
		rec.Ind = make([]float64, indicatorCount())
		data = append(data, LabeledBar{BarRecord: rec, Target: TargetBuy, GainPct: 2.0}) // второй экземпляр с правильными Ind — см. ниже пересборку

	}
	// Выставляем индикаторы так, чтобы модель уверенно предсказывала BUY.
	for i := range data {
		data[i].Ind[0] = 15
	}
	if err := mdl.train(data, true); err != nil {
		t.Fatalf("train: %v", err)
	}

	// Ноль издержек: BUY с GainPct 2% → средний чистый возврат ~2%, хит 100%.
	ne0 := mdl.EvaluateNet(data, 0)
	if ne0.BuyN != len(data) {
		t.Errorf("ожидал BUY-сигналов %d, получил %d", len(data), ne0.BuyN)
	}
	if math.Abs(ne0.BuyNetPct-2.0) > 0.3 {
		t.Errorf("при нулевых издержках BuyNetPct≈2.0, получен %.3f", ne0.BuyNetPct)
	}
	if math.Abs(ne0.BuyHitNet-1) > 1e-9 {
		t.Errorf("при нулевых издержках BuyHitNet≈1, получен %.3f", ne0.BuyHitNet)
	}
	// Издержка 2.5% (больше GainPct 2%): сигнал больше не перекрывает издержки → хит 0,
	// средний возврат ≈ −0.5% (2.0−2.5).
	ne1 := mdl.EvaluateNet(data, 2.5)
	if ne1.BuyHitNet != 0 {
		t.Errorf("при издержке 2.5%%>GainPct хит должен быть 0, получен %.3f", ne1.BuyHitNet)
	}
	if math.Abs(ne1.BuyNetPct-(-0.5)) > 0.3 {
		t.Errorf("ожидал BuyNetPct≈−0.5, получен %.3f", ne1.BuyNetPct)
	}
}

func TestModelTrainPredictSaveLoad(t *testing.T) {
	cfg := DefaultConfig()
	mdl := NewTradingModel(cfg.Model, FeatureDim(cfg))
	mdl.SetStrategyNames(cfg.StrategyNames)

	// Синтетический датасет: BUY-точки с высоким 1-м признаком, SELL — с низким.
	data := make([]LabeledBar, 0, 60)
	base := time.Date(2026, 9, 21, 10, 0, 0, 0, time.UTC)
	for i := 0; i < 60; i++ {
		rec := mkBar(base.Add(time.Duration(i)*5*time.Minute), 100)
		rec.Ind = make([]float64, indicatorCount())
		lb := LabeledBar{BarRecord: rec}
		if i%3 == 0 {
			lb.Target = TargetBuy
			lb.Ind[0] = 15 // высокий SMA-признак
		} else if i%3 == 1 {
			lb.Target = TargetSell
			lb.Ind[0] = -15
		} else {
			lb.Target = TargetHold
		}
		data = append(data, lb)
	}
	if err := mdl.train(data, true); err != nil {
		t.Fatalf("train: %v", err)
	}
	if !mdl.Trained() {
		t.Fatal("модель не помечена обученной")
	}

	// Предсказание должно быть валидным: вероятности в [0,1], сумма ≈ 1.
	for _, seed := range []float64{15, 0, -15} {
		x := BuildFeatures(cfg, mkBar(base, 100), nil)
		if seed != 0 {
			x[0] = seed
		}
		p := mdl.Predict(x)
		if p.Probs.Buy < 0 || p.Probs.Sell < 0 || p.Probs.Hold < 0 {
			t.Errorf("отрицательная вероятность: %+v", p)
		}
		tot := p.Probs.Buy + p.Probs.Sell + p.Probs.Hold
		if math.Abs(tot-1) > 1e-6 {
			t.Errorf("сумма вероятностей != 1: %f", tot)
		}
	}

	// Сохранение/загрузка: после загрузки предсказание идентично.
	mPath := t.TempDir() + "/m.json"
	if err := mdl.SaveModel(mPath); err != nil {
		t.Fatalf("save: %v", err)
	}
	mdl2 := NewTradingModel(cfg.Model, FeatureDim(cfg))
	if err := mdl2.LoadModel(mPath); err != nil {
		t.Fatalf("load: %v", err)
	}
	if !mdl2.Trained() {
		t.Fatal("после загрузки модель не обучена")
	}
	for _, seed := range []float64{15, 0, -15} {
		x := BuildFeatures(cfg, mkBar(base, 100), nil)
		if seed != 0 {
			x[0] = seed
		}
		a, b := mdl.Predict(x), mdl2.Predict(x)
		if a.Action != b.Action || math.Abs(a.ActionProb-b.ActionProb) > 1e-9 {
			t.Errorf("предсказание после round-trip изменилось: %+v vs %+v", a, b)
		}
	}
}

// TestKnifeLowsFeature — новый признак «падающего ножа»: BuildFeatures кладёт
// record.KnifeLows ПОСЛЕДНИМ компонентом, а FeatureDim учитывает его (+1). Модель
// учится отличать вход «на первом падении» (1) от входа после трёх минимумов (3).
func TestKnifeLowsFeature(t *testing.T) {
	cfg := DefaultConfig()
	cfg.StrategyNames = []string{"композит"}
	dim := FeatureDim(cfg)
	indN := indicatorCount()
	if dim != indN+len(cfg.StrategyNames)+6+3+1 {
		t.Fatalf("FeatureDim = %d, не совпадает с составом признаков", dim)
	}
	base := time.Date(2026, 9, 24, 12, 0, 0, 0, time.FixedZone("MSK", 3*60*60))
	rec := mkBar(base, 100)
	rec.KnifeLows = 3
	x := BuildFeatures(cfg, rec, nil)
	if len(x) != dim {
		t.Fatalf("len(features) = %d, ожидали %d", len(x), dim)
	}
	if last := x[len(x)-1]; last != 3 {
		t.Fatalf("последний признак (KnifeLows) = %v, ожидали 3", last)
	}
	// Ноль минимумов (флэт/начало) тоже корректно доезжает.
	rec.KnifeLows = 0
	if last := BuildFeatures(cfg, rec, nil)[len(x)-1]; last != 0 {
		t.Fatalf("KnifeLows=0: последний признак = %v, ожидали 0", last)
	}
}

// Обучение дня подменяет модель ЦЕЛИКОМ вне блокировки s.mu: читатели (Predict под
// RLock) не должны видеть полуобученную модель, а s.mu не должен держаться минуты
// fitBoost — иначе торговый цикл зависает и watchdog убивает процесс (инцидент 01.10:
// ночной CloseDay держал s.mu минутами — стеки-цикла-20261001-234619).
func TestTrainAndValidateSwapsModelOffLock(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	s := NewAIStrategy(cfg, nil)
	oldMdl := s.mdl

	// Синтетический датасет за день СТАРШЕ окна валидации: всё уйдёт в train.
	base := time.Date(2026, 9, 1, 10, 0, 0, 0, time.UTC)
	var ds []LabeledBar
	for i := 0; i < 40; i++ {
		rec := mkBar(base.Add(time.Duration(i)*5*time.Minute), 100)
		rec.Ind = make([]float64, indicatorCount())
		rec.Ind[0] = 15
		ds = append(ds, LabeledBar{BarRecord: rec, Target: TargetBuy, GainPct: 2.0})
	}
	today := base.AddDate(0, 0, cfg.Model.ValDays+1)
	s.trainAndValidate(today, ds)

	if !s.mdl.Trained() {
		t.Fatal("после обучения дня модель должна быть обучена")
	}
	if s.mdl == oldMdl {
		t.Fatal("модель должна быть ПОДМЕНЕНА новой, а не переобучена на месте")
	}
	if len(s.mdl.names) != len(cfg.StrategyNames) {
		t.Fatalf("порядок стратегий должен сохраниться: %v", s.mdl.names)
	}
}

// TestRetrainFromDiskOffLockSwapsModel — стартовая сверка (CatchUpRetrain) обучает модель
// ВНЕ s.mu: fitBoost на полном датасете занимает минуты, и под замком он блокировал
// RecommendationByTicker/recommendFrom — торговый цикл зависал, watchdog убивал процесс
// (02.10.2026 00:06, стеки-цикла-20261003-000610.txt). Проверяем: модель подменяется
// КОПИЕЙ, датасет обновляется, оценка валидации возвращается.
func TestRetrainFromDiskOffLockSwapsModel(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	s := NewAIStrategy(cfg, nil)
	oldMdl := s.mdl

	// Размеченный датасет на диске: train-день (старше окна валидации) + val-день.
	base := time.Date(2026, 9, 1, 10, 0, 0, 0, time.UTC)
	var lines []string
	for i := 0; i < 40; i++ {
		rec := mkBar(base.Add(time.Duration(i)*5*time.Minute), 100)
		rec.Ticker = "GAZP"
		rec.Ind = make([]float64, indicatorCount())
		rec.Ind[0] = 15
		lines = append(lines, encodeLine(rec)+"\t1")
	}
	valDay := base.AddDate(0, 0, cfg.Model.ValDays+1)
	for i := 0; i < 8; i++ {
		rec := mkBar(valDay.Add(time.Duration(i)*5*time.Minute), 100)
		rec.Ticker = "GAZP"
		rec.Ind = make([]float64, indicatorCount())
		rec.Ind[0] = -15
		lines = append(lines, encodeLine(rec)+"\t-1")
	}
	labDir := filepath.Join(cfg.Storage.Path, "labeled")
	if err := os.MkdirAll(labDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(labDir, "dataset.tsv"), []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}

	nTr, nVal, eval := s.RetrainFromDiskOffLock(time.Time{})
	if nTr == 0 || nVal == 0 {
		t.Fatalf("обучение должно состояться: train=%d val=%d", nTr, nVal)
	}
	if eval == nil {
		t.Fatal("оценка валидации должна вернуться")
	}
	if s.mdl == oldMdl {
		t.Fatal("модель должна быть ПОДМЕНЕНА копией, а не переобучена на месте")
	}
	if !s.mdl.Trained() {
		t.Fatal("подменённая модель должна быть обучена")
	}
	s.mu.RLock()
	n := len(s.dataset)
	s.mu.RUnlock()
	if n == 0 {
		t.Fatal("датасет должен быть обновлён из размеченного")
	}
}

// TestGetTickerDayDataIncrementalCache — кэш getTickerDayData: повторные вызовы не
// перечитывают файл, приписанные бары подхватываются дочитыванием хвоста, частичная
// (недописанная) строка ждёт завершения, а возвращаемая копия независима от кэша.
func TestGetTickerDayDataIncrementalCache(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	r := NewDataRecorder(cfg, nil)
	if err := r.startRecording(); err != nil {
		t.Fatalf("start: %v", err)
	}
	base := time.Date(2026, 9, 21, 7, 0, 0, 0, time.UTC) // 10:00 МСК
	for i := 0; i < 2; i++ {
		r.recordBar(mkBar(base.Add(time.Duration(i)*time.Minute), 100+float64(i)))
	}
	day := time.Date(2026, 9, 21, 0, 0, 0, 0, mskZone)
	got := r.getTickerDayData(day, "SBER")
	if len(got) != 2 {
		t.Fatalf("холодное чтение: %d баров, ожидал 2", len(got))
	}
	// Повторное чтение — из кэша: тот же результат.
	if got := r.getTickerDayData(day, "SBER"); len(got) != 2 || got[1].Bar.Close != 101 {
		t.Fatalf("кэш: %d баров, close=%v", len(got), got[1].Bar.Close)
	}
	// Дописался новый бар → дочитывание хвоста подхватывает его без полного перечитывания.
	r.recordBar(mkBar(base.Add(2*time.Minute), 102))
	got = r.getTickerDayData(day, "SBER")
	if len(got) != 3 || got[2].Bar.Close != 102 {
		t.Fatalf("после дописи: %d баров, close=%v (ожидал 3/102)", len(got), got[2].Bar.Close)
	}
	for i := 1; i < len(got); i++ {
		if got[i].Bar.Time.Before(got[i-1].Bar.Time) {
			t.Fatalf("ряд не отсортирован на %d", i)
		}
	}
	// Вызывающие могут переиспользовать буфер среза (bars[:0]) — кэш не должен испортиться.
	for i := range got {
		got[i].Bar.Close = -1
	}
	if again := r.getTickerDayData(day, "SBER"); again[0].Bar.Close != 100 {
		t.Fatalf("кэш испорчен мутацией копии: close=%v", again[0].Bar.Close)
	}
	// Недописанная строка (torn write) не ломает чтение и не порождает фантомный бар:
	// строка без '\n' игнорируется, а после её завершения бар появляется ровно один раз.
	path := r.dayPath(base, "SBER")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(encodeLine(mkBar(base.Add(3*time.Minute), 103))[:40]); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if got := r.getTickerDayData(day, "SBER"); len(got) != 3 {
		t.Fatalf("после недописанной строки: %d баров (ожидал 3 — строка ещё не полная)", len(got))
	}
	// Завершаем строку: хвост «обрывок+\n+бар» — фантомной строки быть не должно.
	f, err = os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("\n" + encodeLine(mkBar(base.Add(3*time.Minute), 103))); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if got := r.getTickerDayData(day, "SBER"); len(got) != 4 || got[3].Bar.Close != 103 {
		t.Fatalf("после завершения строки: %d баров, close=%v (ожидал 4/103)", len(got), got[3].Bar.Close)
	}
	// Чужой тикер не наследует кэш SBER.
	if got := r.getTickerDayData(day, "GAZP"); len(got) != 0 {
		t.Fatalf("чужой тикер: %d баров, ожидал 0", len(got))
	}
	r.endRecording()
}
