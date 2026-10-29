package main

// Файл main_swing_profile_test.go — Фаза 8.4 аудита, шаг 2: аудит совместимости
// движка со свинг-профилем 1440м. Проверяются: пресет применяется через flag.Set
// (механизм --profile), дневная каузальность --day-close-entry оставляет только
// ЗАКРЫТЫЕ дневные бары (формирующаяся сегодняшняя свеча исключается из расчёта),
// и целостность profiles/swing.json — набор флагов шага 2 (внутридневные механики
// выключены, стоп 8% + цель 2R, без трейлинга/scale-out/контроля прибыли, горизонт
// 20 дней, обе стороны). Сеть не используется.

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/moex"
)

// TestClosedDayCandlesFiltersToday — --day-close-entry на дневном ТФ: из ряда свечей
// исключается формирующаяся дневная свеча (Begin = текущие сутки МСК). Вчерашние
// (и более старые) бары остаются. Формирующийся бар определяется по реальным
// «текущим» суткам — для проверки строим свечу «сегодня» и «вчера» относительно now.
func TestClosedDayCandlesFiltersToday(t *testing.T) {
	msk := time.FixedZone("MSK", 3*60*60)
	now := time.Now().In(msk)
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, msk)
	// Два прошедших дня и один «сегодня» (формирующийся, Begin сегодня в 00:00 МСК).
	y := func(daysAgo int, cls float64) moex.Candle {
		return moex.Candle{Begin: todayStart.AddDate(0, 0, -daysAgo), High: cls + 1, Low: cls - 1, Close: cls, Volume: 1000}
	}
	full := []moex.Candle{y(2, 100), y(1, 101), y(0, 102)}
	got := closedDayCandles(full)
	if len(got) != 2 {
		t.Fatalf("формирующаяся дневная свеча должна быть исключена: got %d из %d", len(got), len(full))
	}
	if got[0].Close != 100 || got[1].Close != 101 {
		t.Fatalf("закрытые бары должны остаться в хронологическом порядке: got %v", got)
	}
}

// TestSwingProfileAppliesMechanism — механизм applyProfile (--profile): пресет
// применяется через flag.Set поверх дефолтов, а флаг, заданный командной строкой,
// не перезаписывается. Регистрируем тестовые флаги и прогоняем временный пресет.
func TestSwingProfileAppliesMechanism(t *testing.T) {
	const fTestInterval = "swiptest-interval"
	const fTestShort = "swiptest-short"
	_ = flag.Int(fTestInterval, 60, "test")  // дефолт 60
	_ = flag.Bool(fTestShort, false, "test") // дефолт false

	dir := t.TempDir()
	path := filepath.Join(dir, "p.json")
	data, _ := json.Marshal(map[string]any{
		"name":        "t",
		"description": "t",
		"flags": map[string]string{
			fTestInterval: "1440",
			fTestShort:    "true",
		},
	})
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	// Применяем «как из командной строки»: верхний флаг уже установлен → профиль
	// не должен его менять; нижний применяет пресет.
	if err := flag.Set(fTestInterval, "480"); err != nil {
		t.Fatal(err)
	}
	if err := applyProfile(path); err != nil {
		t.Fatalf("applyProfile: %v", err)
	}
	if v := flag.Lookup(fTestInterval).Value.String(); v != "480" {
		t.Fatalf("явный флаг командной строки не должен перезаписываться пресетом: --%s=%s", fTestInterval, v)
	}
	if v := flag.Lookup(fTestShort).Value.String(); v != "true" {
		t.Fatalf("пресет должен применить флаг: --%s=%s", fTestShort, v)
	}
}

// TestSwingProfileSpec — целостность profiles/swing.json: профиль обязан настраивать
// ровно выключение ВНУТРИДНЕВНЫХ механик и свинг-параметры шага 2 (стоп 8%, цель 2R,
// горизонт 20 ТД, без трейлинга/scale-out/контроля прибыли, паник- и time-stop = 0)
// и торговать ОБЕ стороны (шаг 3-4: лонги по методике 8.3 убыточны).
func TestSwingProfileSpec(t *testing.T) {
	data, err := os.ReadFile("profiles/swing.json")
	if err != nil {
		t.Fatalf("профиль не найден: %v", err)
	}
	var spec profileSpec
	if err := json.Unmarshal(data, &spec); err != nil {
		t.Fatalf("невалидный JSON: %v", err)
	}
	want := map[string]string{
		"interval":          "1440",
		"history":           "750",
		"intraday":          "false",
		"trade-on-gap":      "true",
		"trail":             "false",
		"take-anchor":       "true",
		"day-close-entry":   "true",
		"min-stop-pct":      "0.08",
		"risk-stop-pct":     "0.08",
		"risk-take-pct":     "0.16",
		"risk-per-trade":    "0.01",
		"max-positions":     "3",
		"scale-out":         "false",
		"manage-winners":    "false",
		"profit-lock-after": "0",
		"panic-stop":        "0",
		"time-stop":         "0s",
		"short":             "true",
		"max-shorts":        "3",
		"max-hold-days":     "20",
		"swing-intrabar":    "true",
		"strategy":          "моментум,отскок-тренд,композит",
	}
	for k, v := range want {
		if got, ok := spec.Flags[k]; !ok || got != v {
			t.Fatalf("профиль swing: флаг --%s должен быть %q, got %q", k, v, spec.Flags[k])
		}
	}
	// Отрицательные требования шага 2: нет entry-гейтов сверх базовых, ребаланс
	// выключен, momentsum/h1/htf/ai-гейты не участвуют (свинг-профиль только база).
	for _, k := range []string{"rebalance", "ai-strategy", "ai2", "momentum-gate", "mtf-breakout", "h1-filter", "htf-filter", "exec-confirm"} {
		if v := spec.Flags[k]; v != "false" && v != "0" {
			t.Fatalf("профиль swing: флаг --%s обязан быть выключен (штатно внутридневной/входной гейт), got %q", k, v)
		}
	}
	// Гейты и механизмы, которых НЕТ в корзинном бэктесте 8.3/8.4 (живые-only
	// слои на минутных котировках), на дневном ТФ обязаны быть выключены в
	// свинг-профиле: иначе live-свинг отклоняет каждый вход, а бэктест о них не
	// знает — live и бэктест расходятся. Сюда входят контур самонастройки
	// auto-tune (ячейки «час МСК»/«обороты ₽/мин» и ужесточение min-score/пика),
	// «покупка вершины» по 30-мин верху, пилоты слабых сигналов, квота пилотных
	// проб запрещённых ячеек и breadth-ослабление композит-гейта. Дневные гейты,
	// которые ЕСТЬ в бэктесте (min-turnover/rvol/knife/peak/regime/боковик), не
	// трогаются — они калиброваны на дневных барах и дают эдж PF 1.33.
	for _, k := range []string{
		"auto-tune", "weak-rvol", "hot-rvol",
		"near-peak-pct", "near-peak-run",
		"composite-gate-breadth", "composite-breadth-min",
		"trend-pilot-size", "trend-pilot-nano-floor", "trend-pilot-soft-floor",
		"side-pilot-size", "cell-pilot-quota", "ai-pilot-confirm-size", "short-pilot-size",
	} {
		if v, ok := spec.Flags[k]; !ok {
			t.Fatalf("профиль swing: флаг --%s обязан быть явно выключен (live-only гейт без аналога в бэктесте), но отсутствует", k)
		} else if v != "false" && v != "0" && v != "off" {
			t.Fatalf("профиль swing: флаг --%s обязан быть выключен (live-only гейт без аналога в бэктесте), got %q", k, v)
		}
	}
	if len(spec.Flags) < 40 {
		t.Fatalf("профиль должен нести полный свинг-набор флагов, got %d", len(spec.Flags))
	}
}
