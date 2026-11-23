package aistrat

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/strategy"
)

// mkBar строит сырой бар с заданной ценой закрытия.
func mkBar(t time.Time, close float64) BarRecord {
	return BarRecord{
		Observation: ObservationContext{Schema: DenseFeatureSchema, IntervalMinutes: 1},
		Ticker:      "SBER",
		Bar:         Bar{DurationMinutes: 1, Time: t, Open: close, High: close * 1.01, Low: close * 0.99, Close: close, Volume: 1000},
		Ind:         make([]float64, indicatorCount()),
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
	// Из 6 минутных баров завершена одна пятиминутная свеча; хвост исключён.
	base := time.Date(2026, 9, 21, 10, 0, 0, 0, time.UTC)
	var in []Bar
	for i := 0; i < 6; i++ {
		c := 100 + float64(i)
		in = append(in, Bar{Time: base.Add(time.Duration(i) * time.Minute),
			Open: c, High: c + 1, Low: c - 1, Close: c, Volume: 10})
	}
	out := resampleBarsToMin(in, 5)
	if len(out) != 1 {
		t.Fatalf("ожидал 1 полный анализ-бар из 6 минутных, получил %d", len(out))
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
	// The source observations remain unchanged; returned duration is explicit.
	if got := resampleBarsToMin(in, 1); len(got) != len(in) || got[0].DurationMinutes != 1 || in[0].DurationMinutes != 0 {
		t.Fatal("source interval or ownership was lost")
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

// TestRecorderRestartSeedFromDisk — рестарт рекордера в течение торгового дня НЕ должен
// дописывать уже сохранённые бары окна заново: startRecording проставляет r.last по
// последнему бару файла дня (сид с диска), и recordBar отбрасывает всё не новее него.
// Раньше сид стирался строкой обнуления r.last, и каждый рестарт раздувал файлы дня
// дублями ~10× (см. raw_compact). Использован РЕАЛЬНЫЙ сегодняшний день МСК, чтобы
// путь дня в папке raw совпал с тем, что ищет startRecording.
func TestRecorderRestartSeedFromDisk(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	now := time.Now().In(mskZone)
	base := time.Date(now.Year(), now.Month(), now.Day(), 10, 0, 0, 0, mskZone) // 10:00 МСК сегодня

	// Первый «день»: записали три бара.
	r1 := NewDataRecorder(cfg, nil)
	if err := r1.startRecording(); err != nil {
		t.Fatalf("первый start: %v", err)
	}
	r1.recordBar(mkBar(base, 100))
	r1.recordBar(mkBar(base.Add(5*time.Minute), 101))
	r1.recordBar(mkBar(base.Add(10*time.Minute), 102))
	r1.endRecording()

	// «Рестарт» в течение того же дня: новое окно свечей приходит заново (как в live-цикле).
	r2 := NewDataRecorder(cfg, nil)
	if err := r2.startRecording(); err != nil {
		t.Fatalf("второй start: %v", err)
	}
	r2.recordBar(mkBar(base, 100))
	r2.recordBar(mkBar(base.Add(5*time.Minute), 101))
	r2.recordBar(mkBar(base.Add(10*time.Minute), 102))
	r2.recordBar(mkBar(base.Add(15*time.Minute), 103)) // единственный реально новый бар
	r2.endRecording()

	path := r2.dayPath(base, "SBER")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("файл дня не найден: %v", err)
	}
	lines := strings.Count(strings.TrimSpace(string(b)), "\n") + 1
	if lines != 4 {
		t.Errorf("на диске %d строк, ожидали 4 (3 исходных + 1 новый; повтор окна после рестарта должен отбрасываться сидом)\n%s",
			lines, string(b))
	}
	// Чтение дня возвращает те же 4 уникальных бара.
	if got, _ := r2.getDayData(time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, mskZone)); len(got) != 4 {
		t.Errorf("getDayData: %d баров, ожидали 4", len(got))
	}
}

// TestRecorderReopenNewDaySeedFromPrevDay — переоткрытие записи на НОВЫЙ день в
// долгоживущем процессе (ReopenDay после CloseDay в 23:10): сегодняшний каталог raw ещё
// ПУСТ, а скользящее окно цикла сбора содержит хвост ВЧЕРАШНЕЙ сессии (~31.5 ч).
// Сид r.last должен собираться не только с сегодняшних файлов (их нет), но и с
// предыдущих дней — иначе хвост вчерашней сессии задублился бы в вчерашних файлах.
func TestRecorderReopenNewDaySeedFromPrevDay(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	now := time.Now().In(mskZone)
	today := time.Date(now.Year(), now.Month(), now.Day(), 10, 0, 0, 0, mskZone)
	yesterday := today.AddDate(0, 0, -1)

	r := NewDataRecorder(cfg, nil)
	if err := r.startRecording(); err != nil {
		t.Fatalf("start: %v", err)
	}
	// Вчерашняя сессия: три бара, запись закрывается (как CloseDay после 23:10).
	r.recordBar(mkBar(yesterday, 100))
	r.recordBar(mkBar(yesterday.Add(5*time.Minute), 101))
	r.recordBar(mkBar(yesterday.Add(10*time.Minute), 102))
	r.endRecording()

	// Переоткрытие на новый день (после полуночи): окно цикла приходит ЦЕЛИКОМ —
	// повтор вчерашней сессии + один реально новый бар сегодняшнего дня.
	if err := r.startRecording(); err != nil {
		t.Fatalf("переоткрытие: %v", err)
	}
	r.recordBar(mkBar(yesterday, 100))
	r.recordBar(mkBar(yesterday.Add(5*time.Minute), 101))
	r.recordBar(mkBar(yesterday.Add(10*time.Minute), 102))
	r.recordBar(mkBar(today, 200)) // первый бар нового дня
	r.endRecording()

	for _, tc := range []struct {
		day  time.Time
		want int
	}{{yesterday, 3}, {today, 1}} {
		b, err := os.ReadFile(r.dayPath(tc.day, "SBER"))
		if err != nil {
			t.Fatalf("файл дня %s не найден: %v", tc.day.Format("2006-01-02"), err)
		}
		lines := strings.Count(strings.TrimSpace(string(b)), "\n") + 1
		if lines != tc.want {
			t.Errorf("день %s: %d строк, ожидалось %d (хвост вчерашней сессии не должен дублироваться при переоткрытии дня)\n%s",
				tc.day.Format("2006-01-02"), lines, tc.want, string(b))
		}
	}
}

// TestTrimWindowByCalendarDate — trimWindow режет окно по КАЛЕНДАРНОЙ дате, а не по
// числу месяца: старый бар с тем же «числом», что у сегодня (напр. «8-е» числа прошлых
// месяцев при today=8 октября), не должен удерживаться сверх окна.
func TestTrimWindowByCalendarDate(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Model.RetrainWindowDays = 30
	s := &AIStrategy{cfg: cfg}
	today := time.Date(2026, 10, 8, 0, 0, 0, 0, mskZone) // cutoff = 2026-09-08
	mk := func(tt time.Time) LabeledBar {
		return LabeledBar{BarRecord: mkBar(tt, 100), Target: TargetBuy}
	}
	ds := []LabeledBar{
		mk(time.Date(2026, 8, 8, 10, 0, 0, 0, mskZone)),  // «8 число» прошлого месяца — ВНЕ окна
		mk(time.Date(2026, 9, 10, 10, 0, 0, 0, mskZone)), // внутри окна
		mk(time.Date(2026, 10, 8, 10, 0, 0, 0, mskZone)), // сегодня — внутри
	}
	got := s.trimWindow(ds, today)
	if len(got) != 2 {
		t.Fatalf("после trimWindow %d баров, ожидали 2 (старый «8-е число» должен выпасть)", len(got))
	}
	for _, lb := range got {
		if lb.Bar.Time.YearDay() == time.Date(2026, 8, 8, 0, 0, 0, 0, mskZone).YearDay() {
			t.Fatalf("старый бар 08-08 удержан сверх окна: %v", lb.Bar.Time)
		}
	}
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
	view, err := readTrainingSnapshot(cfg)
	if err != nil {
		t.Fatal(err)
	}
	b, err := view.file("2026/09/21/GAZP.txt")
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

	// Oracle labels do not establish executable entry/exit returns, even if
	// the classifier has memorized the label. Costs cannot fix missing fills.
	for _, costs := range []float64{0, 2.5} {
		ne := mdl.EvaluateNet(data, costs)
		if ne.Available || ne.Scope != "label_diagnostic_only" || ne.Reason != "execution_outcomes_missing" || ne.BuyN != len(data) {
			t.Fatalf("unavailable execution study: %+v", ne)
		}
		raw, err := json.Marshal(ne)
		if err != nil {
			t.Fatal(err)
		}
		var view map[string]any
		if json.Unmarshal(raw, &view) != nil || view["available"] != false {
			t.Fatal("invalid diagnostic response", string(raw))
		}
		for _, field := range []string{"buy_net_pct", "sell_net_pct", "buy_hit_net", "sell_hit_net"} {
			if value, ok := view[field]; !ok || value != nil {
				t.Fatal("missing execution returns became numbers", string(raw))
			}
		}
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

// TestKnifeLowsFeature — признак «падающего ножа»: BuildFeatures кладёт
// record.KnifeLows перед блоками «где сейчас цена» (4) и «вектор развития» (10),
// а FeatureDim учитывает всё (+1+4+10). Модель учится отличать вход «на первом
// падении» (1) от входа после трёх минимумов (3).
func TestKnifeLowsFeature(t *testing.T) {
	cfg := DefaultConfig()
	cfg.StrategyNames = []string{"композит"}
	dim := FeatureDim(cfg)
	indN := indicatorCount()
	if dim != indN+len(cfg.StrategyNames)+6+3+1+4+10 {
		t.Fatalf("FeatureDim = %d, не совпадает с составом признаков", dim)
	}
	base := time.Date(2026, 9, 24, 12, 0, 0, 0, time.FixedZone("MSK", 3*60*60))
	rec := mkBar(base, 100)
	rec.KnifeLows = 3
	x := BuildFeatures(cfg, rec, nil)
	if len(x) != dim {
		t.Fatalf("len(features) = %d, ожидали %d", len(x), dim)
	}
	if v := x[len(x)-15]; v != 3 {
		t.Fatalf("признак (KnifeLows) = %v, ожидали 3", v)
	}
	// Ноль минимумов (флэт/начало) тоже корректно доезжает.
	rec.KnifeLows = 0
	if v := BuildFeatures(cfg, rec, nil)[len(x)-15]; v != 0 {
		t.Fatalf("KnifeLows=0: признак = %v, ожидали 0", v)
	}
	// Блок «где сейчас цена» (4) и «вектор развития» (10) — хвост вектора.
	rec.RangePos, rec.MinDistPct, rec.MaxDistPct, rec.BarsFromMin = 0.25, 0.4, 1.2, 3
	rec.CtxRets = [6]float64{0.1, 0.2, 0.3, 0.4, 0.5, 0.6}
	rec.GapPct, rec.RetDayPct, rec.RetWeekPct, rec.PosDay = 0.5, 1.1, 2.2, 0.7
	y := BuildFeatures(cfg, rec, nil)
	tail := y[len(y)-14:]
	if tail[0] != 0.25 || tail[1] != 0.4 || tail[2] != 1.2 || tail[3] != 3 {
		t.Fatalf("признаки положения цены разошлись: %v", tail[:4])
	}
	for i := 0; i < 6; i++ {
		if math.Abs(tail[4+i]-(0.1+0.1*float64(i))) > 1e-9 {
			t.Fatalf("CtxRets[%d] разошёлся: %v", i, tail[4+i])
		}
	}
	if tail[10] != 0.5 || tail[11] != 1.1 || tail[12] != 2.2 || math.Abs(tail[13]-0.7) > 1e-9 {
		t.Fatalf("междневной контекст разошёлся: %v", tail[10:])
	}
}

// TestWindowRangePos — математика признаков «где сейчас цена»: у дна окна RangePos=0
// и MinDistPct≈0, у вершины RangePos=1 и MaxDistPct≈0; BarsFromMin считает бары до
// минимума; вырожденный диапазон (флэт) — нейтральная середина.
func TestWindowRangePos(t *testing.T) {
	mk := func(low, high, close float64) strategy.Candle {
		return strategy.Candle{High: high, Low: low, Close: close}
	}
	// Окно из трёх баров: минимум на первом, максимум на втором, закрытие на третьем.
	win := []strategy.Candle{mk(100, 101, 100.5), mk(101.5, 103, 102), mk(102, 102.5, 102.5)}
	pos, mn, mx, from := windowRangePos(win, 12)
	if math.Abs(pos-(102.5-100)/(103-100)) > 1e-9 {
		t.Fatalf("RangePos = %v, ожидали %v", pos, (102.5-100)/3)
	}
	if math.Abs(mn-(102.5/100-1)*100) > 1e-9 {
		t.Fatalf("MinDistPct = %v", mn)
	}
	if math.Abs(mx-(103/102.5-1)*100) > 1e-9 {
		t.Fatalf("MaxDistPct = %v", mx)
	}
	if from != 2 {
		t.Fatalf("BarsFromMin = %d, ожидали 2", from)
	}
	// Окно длиннее лимита: учитываются только последние n баров.
	long := []strategy.Candle{mk(50, 51, 50.5)}
	long = append(long, win...)
	pos2, _, _, _ := windowRangePos(long, 3)
	if math.Abs(pos2-pos) > 1e-9 {
		t.Fatalf("окно не обрезалось до n: RangePos=%v (ожидали %v)", pos2, pos)
	}
	// Флэт (hi==lo): нейтральная середина, нулевые дистанции; минимум — на 1 бар назад.
	flat := []strategy.Candle{mk(100, 100, 100), mk(100, 100, 100)}
	p3, mn3, mx3, f3 := windowRangePos(flat, 12)
	if p3 != 0.5 || mn3 != 0 || mx3 != 0 || f3 != 1 {
		t.Fatalf("флэт: pos=%v min=%v max=%v bars=%d", p3, mn3, mx3, f3)
	}
}

// TestMinGateVetoesBounceBuy — гейт «покупка только у минимума»: модель дала BUY,
// но цена ушла от минимума окна дальше допуска (кейс CHMF 12.10.2026: вход 12:26
// при минимуме 11:56) — рекомендация гасится в HOLD; у самого минимума BUY проходит;
// зеркально для SELL у максимума (при SellMirror) и без зеркала.
func TestMinGateVetoesBounceBuy(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MinGate = MinGateCfg{Enabled: true, WindowBars: 12, MaxAboveMinPct: 0.3, MaxRangePos: 0.5, SellMirror: true}
	s := NewAIStrategy(cfg, nil)
	base := time.Date(2026, 10, 12, 12, 25, 0, 0, time.FixedZone("MSK", 3*60*60))
	mkRec := func(rangePos, minDist, maxDist float64, barsFromMin int) BarRecord {
		rec := mkBar(base, 691.4)
		rec.RangePos, rec.MinDistPct, rec.MaxDistPct, rec.BarsFromMin = rangePos, minDist, maxDist, barsFromMin
		return rec
	}
	buy := Prediction{Action: "BUY", ActionProb: 0.9, Probs: Prob{Buy: 0.9, Hold: 0.1}}
	// CHMF 12:26: закрытие +0.32% от минимума окна, верхняя половина диапазона — вето.
	if got, why := s.applyMinGate(mkRec(0.61, 0.32, 0.2, 30), buy); got.Action != "HOLD" || why == "" {
		t.Fatalf("BUY вдали от минимума не погашен: %+v (причина %q)", got, why)
	}
	// У минимума (11:56): +0.03% от дна, нижняя половина диапазона — BUY проходит.
	if got, _ := s.applyMinGate(mkRec(0.1, 0.03, 1.5, 0), buy); got.Action != "BUY" {
		t.Fatalf("BUY у минимума погашен ошибочно: %+v", got)
	}
	// Расстояние в допуске, но верхняя половина диапазона — вето по RangePos.
	if got, _ := s.applyMinGate(mkRec(0.8, 0.1, 0.4, 1), buy); got.Action != "HOLD" {
		t.Fatalf("BUY в верхней половине диапазона не погашен: %+v", got)
	}
	// Данные отсутствуют (старая строка датасета) — гейт молчит.
	if got, _ := s.applyMinGate(mkRec(-1, -1, -1, 0), buy); got.Action != "BUY" {
		t.Fatalf("BUY без данных положения погашен ошибочно: %+v", got)
	}
	// Зеркало SELL: у вершины проходит, вдали от вершины гасится.
	sell := Prediction{Action: "SELL", ActionProb: 0.9, Probs: Prob{Sell: 0.9, Hold: 0.1}}
	if got, _ := s.applyMinGate(mkRec(0.9, 1.5, 0.03, 0), sell); got.Action != "SELL" {
		t.Fatalf("SELL у максимума погашен ошибочно: %+v", got)
	}
	if got, _ := s.applyMinGate(mkRec(0.2, 0.2, 0.5, 1), sell); got.Action != "HOLD" {
		t.Fatalf("SELL вдали от максимума не погашен: %+v", got)
	}
	// Зеркало выключено — SELL не гасится.
	cfg.MinGate.SellMirror = false
	s2 := NewAIStrategy(cfg, nil)
	if got, _ := s2.applyMinGate(mkRec(0.2, 0.2, 0.5, 1), sell); got.Action != "SELL" {
		t.Fatalf("SELL без зеркала не должен гаситься: %+v", got)
	}
}

// TestEncodeDecodeRangeColumns — новые колонки «где сейчас цена» переживают round-trip,
// а старые строки (без колонок) декодируются в сентинел −1.
func TestEncodeDecodeRangeColumns(t *testing.T) {
	rec := mkBar(time.Date(2026, 10, 12, 12, 25, 0, 0, time.UTC), 691.4)
	rec.RangePos, rec.MinDistPct, rec.MaxDistPct, rec.BarsFromMin = 0.61, 0.32, 0.2, 30
	dec, ok := decodeLine("SBER", encodeLine(rec))
	if !ok {
		t.Fatal("не удалось декодировать новую строку")
	}
	if dec.RangePos != 0.61 || dec.MinDistPct != 0.32 || dec.MaxDistPct != 0.2 || dec.BarsFromMin != 30 {
		t.Fatalf("признаки положения разошлись: %+v", dec)
	}
	// Старый формат: 9 колонок (без RangePos/Min/Max/Bars) → сентинел −1.
	old := "2026-09-21T10:05:00Z\t250.5\t252\t249\t250.5\t1000\t1,2,3,4,5,6,7,8,9,10,11,12,13,14\t"
	dec2, ok := decodeLine("SBER", old+"\t0")
	if !ok {
		t.Fatal("не удалось декодировать старую строку")
	}
	if dec2.RangePos != -1 || dec2.MinDistPct != -1 || dec2.MaxDistPct != -1 || dec2.BarsFromMin != 0 {
		t.Fatalf("старая строка должна давать сентинел −1: %+v", dec2)
	}
}

// Обучение дня подменяет модель ЦЕЛИКОМ вне блокировки s.mu: читатели (Predict под
// RLock) не должны видеть полуобученную модель, а s.mu не должен держаться минуты
// fitBoost — иначе торговый цикл зависает и watchdog убивает процесс (инцидент 01.10:
// ночной CloseDay держал s.mu минутами — стеки-цикла-20261001-234619).
func TestEnabledModulesModelSaveFailurePreservesInstalledModel(t *testing.T) {
	for _, method := range []string{"eod", "disk", "backfill", "backfill_net"} {
		t.Run(method, func(t *testing.T) {
			cfg := DefaultConfig()
			cfg.Storage.Path = t.TempDir()
			cfg.Model.Trees, cfg.Model.Depth = 4, 2
			faulted := false
			s := NewAIStrategy(cfg, func(line string) {
				if !faulted && strings.Contains(line, "кандидат обучен; публикация модели") {
					faulted = true
					head := filepath.Join(trainingRoot(cfg), "current.json")
					if err := os.Rename(head, head+".saved"); err != nil {
						t.Fatal(err)
					}
					if err := os.Mkdir(head, 0700); err != nil {
						t.Fatal(err)
					}
				}
			})
			base := time.Date(2026, 9, 1, 10, 0, 0, 0, mskZone)
			var ds []LabeledBar
			for _, day := range []time.Time{base, base.AddDate(0, 0, cfg.Model.ValDays+1)} {
				for i := 0; i < 40; i++ {
					rec := mkBar(day.Add(time.Duration(i)*5*time.Minute), 100)
					rec.Ind = make([]float64, indicatorCount())
					ds = append(ds, LabeledBar{BarRecord: rec, Target: TargetBuy, LabelKnownAt: rec.Bar.Time.Add(time.Hour)})
				}
			}
			if err := s.anl.AppendToDataset(ds); err != nil {
				t.Fatal(err)
			}
			s.dataset = ds
			previous := s.mdl
			switch method {
			case "eod":
				s.trainAndValidate(latestLabelObservation(ds), ds)
			case "disk":
				if n, _, _ := s.RetrainFromDiskOffLock(time.Time{}); n != 0 {
					t.Fatal("reported unsaved training", n)
				}
			case "backfill":
				if n, _, _ := s.TrainBackfill(); n != 0 {
					t.Fatal("reported unsaved training", n)
				}
			case "backfill_net":
				if n, _, _, _ := s.TrainBackfillNet(.3); n != 0 {
					t.Fatal("reported unsaved training", n)
				}
			}
			if s.mdl != previous || s.Trained() {
				t.Fatal("unsaved model published")
			}
			if !faulted {
				t.Fatal("save fault did not execute after fitting")
			}
			if _, n, ok := s.TickerAccuracy("SBER"); ok || n != 0 {
				t.Fatal("unsaved candidate changed accuracy", n, ok)
			}
		})
	}
}

func TestEnabledModulesStaleTrainingCannotOverwriteNewerModel(t *testing.T) {
	for _, change := range []string{"replacement", "generation"} {
		t.Run(change, func(t *testing.T) {
			cfg := DefaultConfig()
			cfg.Storage.Path = t.TempDir()
			s := NewAIStrategy(cfg, nil)
			previous, generation, _ := s.modelBaseline()
			candidate := previous.detached()
			if change == "replacement" {
				if err := s.publishModel(previous, generation, previous.detached(), nil); err != nil {
					t.Fatal(err)
				}
			} else {
				previous.SetStrategyNames([]string{"new schema"})
				if err := s.SaveModel(); err != nil {
					t.Fatal(err)
				}
			}
			installed := s.mdl
			before, err := os.ReadFile(s.modelPath())
			if err != nil {
				t.Fatal(err)
			}
			if err := s.publishModel(previous, generation, candidate, []LabeledBar{{}}); err == nil {
				t.Fatal("stale fit accepted")
			}
			after, err := os.ReadFile(s.modelPath())
			if err != nil || string(before) != string(after) || s.mdl != installed || len(s.dataset) != 0 {
				t.Fatal("stale fit changed installed state", err)
			}
		})
	}
}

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
		ds = append(ds, LabeledBar{BarRecord: rec, Target: TargetBuy, GainPct: 2.0, LabelKnownAt: rec.Bar.Time.Add(time.Hour)})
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
		lines = append(lines, encodeDatasetLine(LabeledBar{BarRecord: rec, Target: TargetBuy, LabelKnownAt: rec.Bar.Time.Add(time.Hour)}))
	}
	valDay := base.AddDate(0, 0, cfg.Model.ValDays+1)
	for i := 0; i < 8; i++ {
		rec := mkBar(valDay.Add(time.Duration(i)*5*time.Minute), 100)
		rec.Ticker = "GAZP"
		rec.Ind = make([]float64, indicatorCount())
		rec.Ind[0] = -15
		lines = append(lines, encodeDatasetLine(LabeledBar{BarRecord: rec, Target: TargetSell, LabelKnownAt: rec.Bar.Time.Add(time.Hour)}))
	}
	labDir := filepath.Join(cfg.Storage.Path, "labeled")
	if err := os.MkdirAll(labDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(labDir, "GAZP.txt"), []byte(strings.Join(lines, "\n")), 0o644); err != nil {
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
	if got := r.getTickerDayData(day, "SBER"); len(got) != 0 {
		t.Fatalf("полная повреждённая строка должна блокировать весь файл: %d", len(got))
	}
	var repaired strings.Builder
	for i := 0; i < 4; i++ {
		repaired.WriteString(encodeLine(mkBar(base.Add(time.Duration(i)*time.Minute), 100+float64(i))))
	}
	if err := os.WriteFile(path, []byte(repaired.String()), 0600); err != nil {
		t.Fatal(err)
	}
	if got := r.getTickerDayData(day, "SBER"); len(got) != 4 || got[3].Bar.Close != 103 {
		t.Fatal("кэш не восстановился после явного исправления файла")
	}
	// Чужой тикер не наследует кэш SBER.
	if got := r.getTickerDayData(day, "GAZP"); len(got) != 0 {
		t.Fatalf("чужой тикер: %d баров, ожидал 0", len(got))
	}
	r.endRecording()
}
