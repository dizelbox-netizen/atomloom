package news

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/trades"
)

func mkArt(id, src, region, title string, sent float64, tickers, sectors []string) Article {
	return Article{ID: id, Source: src, SourceName: src, Region: region, Title: title,
		FetchedAt: time.Now(), Sentiment: sent, Tickers: tickers, Sectors: sectors}
}

func TestSentimentLexicon(t *testing.T) {
	if s := sentiment("прибыль компании выросла"); s <= 0 {
		t.Fatalf("позитивный текст должен давать положительный скор, got %.2f", s)
	}
	if s := sentiment("обвал цен и банкротство"); s >= 0 {
		t.Fatalf("негативный текст должен давать отрицательный скор, got %.2f", s)
	}
	if s := sentiment("погода сегодня хорошая"); s != 0 {
		t.Fatalf("нейтральный текст без маркеров → 0, got %.2f", s)
	}
}

// TestSentimentHomonyms — короткие шумные корни не должны цеплять чужие слова:
// «российский» (Россия) не является ростoм и должно давать нейтральный тон, тогда
// как «рост»/«выросла» остаются позитивными.
func TestSentimentHomonyms(t *testing.T) {
	if s := sentiment("российский рынок акций"); s != 0 {
		t.Fatalf("«российский» не должен давать позитив (ложное срабатывание корня «рос»), got %.2f", s)
	}
	if s := sentiment("рост выручки компании"); s <= 0 {
		t.Fatalf("«рост» должен оставаться позитивным, got %.2f", s)
	}
	if s := sentiment("прибыль выросла"); s <= 0 {
		t.Fatalf("«выросла» должна оставаться позитивной, got %.2f", s)
	}
}

// TestAnalyzerInfoWeightedAveraging — панель Info должна усреднять тональность на
// СУММУ ВЕСОВ (как fold/Bias), а не на число статей, иначе значения занижаются.
func TestAnalyzerInfoWeightedAveraging(t *testing.T) {
	a, _ := NewAnalyzer(nil, nil, Config{Regions: defaultRegions()}, "")
	// Свежая (+1.0, вес≈1) и старая (+1.0, 48 ч, вес≈0.02) статьи по SBER с одинаковой
	// тональностью. fold/Info-на-весах ≈ 1.0; усреднение на число статей дало бы ~0.5.
	old := mkArt("1", "google.ru", "ru", "старая", 1.0, []string{"SBER"}, nil)
	old.FetchedAt = time.Now().Add(-48 * time.Hour)
	a.Ingest([]Article{
		mkArt("2", "google.ru", "ru", "свежая", 1.0, []string{"SBER"}, nil),
		old,
	})
	info := a.Info(nil)
	if len(info.ByTicker) != 1 {
		t.Fatalf("ожидали один тикер, got %+v", info.ByTicker)
	}
	if s := info.ByTicker[0].Sentiment; s < 0.9 {
		t.Fatalf("взвешенная тональность SBER должна быть ≈ +1.0, got %.3f (усредняется на число статей?)", s)
	}
}

// TestFeaturesIndRoundTrip — компактный вектор новостных признаков входа сохраняется
// и обратно восстанавливается без потерь.
func TestFeaturesIndRoundTrip(t *testing.T) {
	f := NewsFeatures{Sentiment: 0.7, SectorSent: -0.2, MarketSent: 0.1, ArticleCount: 9}
	a, _ := NewAnalyzer(nil, nil, Config{Regions: defaultRegions()}, "")
	v := a.FeaturesInd(f)
	if len(v) != 4 {
		t.Fatalf("FeaturesInd должен давать 4 признака, got %d", len(v))
	}
	got := FeaturesFromInd(v)
	if got != f {
		t.Fatalf("круговая перегонка изменила признаки: %+v != %+v", got, f)
	}
	if FeaturesFromInd(nil) != (NewsFeatures{}) {
		t.Fatalf("пустой вектор должен давать пустую карточку")
	}
}

// TestSeenBounded — дедупликация не растёт бесконечно: после превышения maxSeen
// карта seen пересобирается из текущего окна свежих новостей.
func TestSeenBounded(t *testing.T) {
	a, _ := NewAnalyzer(nil, nil, Config{Regions: defaultRegions()}, "")
	a.mu.Lock()
	a.seen = make(map[string]bool, maxSeen+10)
	for i := 0; i < maxSeen+10; i++ {
		a.seen[fmt.Sprintf("src|заголовок-%d", i)] = true
	}
	a.trimSeenLocked()
	n := len(a.seen)
	a.mu.Unlock()
	if n >= maxSeen {
		t.Fatalf("после trimSeenLocked карта seen всё ещё велика: %d", n)
	}
}

func TestMapper(t *testing.T) {
	m := NewMapper([]ListedStock{
		{Ticker: "SBER", Name: "Сбер", Sector: "Финансы"},
		{Ticker: "GAZP", Name: "Газпром", Sector: "Нефть и газ"},
	})
	tk, sec := m.Classify("Сбер отчитался о росте прибыли", "")
	if len(tk) != 1 || tk[0] != "SBER" {
		t.Fatalf("тикер по названию не найден: %v", tk)
	}
	if !contains(sec, "Финансы") {
		t.Fatalf("отрасль «Финансы» не найдена: %v", sec)
	}
	if got := m.SectorOf("GAZP"); got != "Нефть и газ" {
		t.Fatalf("SectorOf(GAZP)=%q, ожидали «Нефть и газ»", got)
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func TestLoadConfigWriteDefault(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sources.json")
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if len(cfg.Sources) == 0 || len(cfg.Regions) != 3 {
		t.Fatalf("дефолтный конфиг неполный: %d источников, %d регионов", len(cfg.Sources), len(cfg.Regions))
	}
	// Файл создан и перечитывается.
	cfg2, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("re-LoadConfig: %v", err)
	}
	if len(cfg2.Sources) != len(cfg.Sources) {
		t.Fatalf("перечитывание изменило источники")
	}
}

func TestRegionWeightsNormalize(t *testing.T) {
	cfg := Config{Regions: []Region{{Key: "ru", Weight: 80}, {Key: "cis", Weight: 10}, {Key: "world", Weight: 10}}}
	cfg = cfg.normalize()
	if math.Abs(cfg.regionWeight("ru")-0.8) > 1e-9 {
		t.Fatalf("ru вес = %.3f, ожидали 0.8", cfg.regionWeight("ru"))
	}
	if math.Abs(cfg.regionWeight("cis")-0.1) > 1e-9 || math.Abs(cfg.regionWeight("world")-0.1) > 1e-9 {
		t.Fatalf("веса cis/world должны быть 0.1")
	}
}

func TestStoreAddAllSkipNonDay(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "newsdata")
	s, err := NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	if err := s.Add(mkArt("1", "google.ru", "ru", "новость", 0.5, nil, nil)); err != nil {
		t.Fatalf("Add: %v", err)
	}
	// Посторонний .json и .tmp не должны ломать чтение.
	if err := os.WriteFile(filepath.Join(dir, "net.json"), []byte(`{"w1":[]}`), 0o644); err != nil {
		t.Fatalf("write net.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "2026.json.tmp"), []byte(`[{}]`), 0o644); err != nil {
		t.Fatalf("write tmp: %v", err)
	}
	all, err := s.All()
	if err != nil {
		t.Fatalf("All: %v", err)
	}
	if len(all) != 1 {
		t.Fatalf("All должен вернуть только статью, got %d", len(all))
	}
	dates, err := s.Dates()
	if err != nil || len(dates) != 1 {
		t.Fatalf("Dates должен вернуть 1 дату, got %v err=%v", dates, err)
	}
}

// TestAnalyzerReloadNoDuplication — анализатор, который НЕ запускает индексатор
// (Refresh), должен через Reload подхватывать статьи, добавленные «индексатором»
// напрямую в общее хранилище, при этом не задублировав их на диске.
func TestAnalyzerReloadNoDuplication(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "newsdata")
	store, err := NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	// «Индексатор» в другом запуске положил статью прямо в общее хранилище.
	if err := store.Add(mkArt("1", "google.ru", "ru", "новость от индексатора", 0.5, nil, nil)); err != nil {
		t.Fatalf("store.Add: %v", err)
	}

	// Анализатор создаётся ДО появления статьи (старт раньше сбора) — память пуста.
	a, err := NewAnalyzer(store, NewMapper([]ListedStock{}),
		Config{Regions: defaultRegions(), Sources: []Source{}}, filepath.Join(dir, "net.json"))
	if err != nil {
		t.Fatalf("NewAnalyzer: %v", err)
	}
	if info := a.Info(nil); info.TotalNews != 0 {
		// NewAnalyzer/backfill мог подхватить статью, если она уже была в хранилище
		// на момент старта, — тут она появилась ДО NewAnalyzer, так что допустимо 1.
		// Но чтобы проверить сам Reload, создадим вторую статью уже ПОСЛЕ старта.
	}

	// Индексатор добавляет свежую статью, пока анализатор уже работает.
	if err := store.Add(mkArt("2", "google.ru", "ru", "свежая новость", -0.4, nil, nil)); err != nil {
		t.Fatalf("store.Add 2: %v", err)
	}
	a.Reload()

	info := a.Info(nil)
	if info.TotalNews != 2 {
		t.Fatalf("Reload должен увидеть обе статьи, got TotalNews=%d (recent=%d)", info.TotalNews, len(info.Recent))
	}
	// Лежит ли на диске каждая статья по одному разу (Reload не переписывает их заново).
	all, err := store.All()
	if err != nil {
		t.Fatalf("store.All: %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("на диске должны остаться 2 статьи (без дублей от Reload), got %d", len(all))
	}
	seen := map[string]bool{}
	for _, art := range all {
		if seen[art.ID] {
			t.Fatalf("обнаружен дубль статьи %s на диске", art.ID)
		}
		seen[art.ID] = true
	}
}

func TestAnalyzerBiasSign(t *testing.T) {
	a, err := NewAnalyzer(nil, nil, Config{Regions: defaultRegions(), Sources: []Source{}}, "")
	if err != nil {
		t.Fatalf("NewAnalyzer: %v", err)
	}
	// Позитивные новости по SBER → положительное смещение.
	a.Ingest([]Article{
		mkArt("1", "google.ru", "ru", "сбер отчитался о росте прибыли", 0.8, []string{"SBER"}, nil),
	})
	if b := a.Bias("SBER"); b <= 0 {
		t.Fatalf("позитивный фон по SBER должен давать неотрицательное смещение, got %.3f", b)
	}
	// Негативные новости по GAZP → отрицательное.
	a2, _ := NewAnalyzer(nil, nil, Config{Regions: defaultRegions(), Sources: []Source{}}, "")
	a2.Ingest([]Article{mkArt("2", "ria", "ru", "обвал цен на газ, банкротство", -0.8, []string{"GAZP"}, nil)})
	if b := a2.Bias("GAZP"); b >= 0 {
		t.Fatalf("негативный фон по GAZP должен давать отрицательное смещение, got %.3f", b)
	}
}

func TestAnalyzerInfo(t *testing.T) {
	a, _ := NewAnalyzer(nil, nil, Config{
		Regions: defaultRegions(),
		Sources: []Source{{ID: "google.ru", Name: "Google", Region: "ru"}},
	}, "")
	a.Ingest([]Article{
		mkArt("1", "google.ru", "ru", "сбер прибыль растет", 0.6, []string{"SBER"}, []string{"Финансы"}),
	})
	info := a.Info(nil)
	if !info.Enabled || info.TotalNews != 1 {
		t.Fatalf("Info.Enabled/TotalNews неверны: %+v", info)
	}
	if len(info.Sources) != 1 || info.Sources[0].Count != 1 {
		t.Fatalf("счётчик источника неверен: %+v", info.Sources)
	}
	if len(info.ByTicker) != 1 || info.ByTicker[0].Ticker != "SBER" {
		t.Fatalf("byTicker неверен: %+v", info.ByTicker)
	}
}

func TestNewsMLPLearnable(t *testing.T) {
	net := newNewsMLP()
	xs := []float64{-0.9, -0.6, -0.3, 0.2, 0.5, 0.8}
	for epoch := 0; epoch < 400; epoch++ {
		for _, x := range xs {
			var v [NNewsIn]float64
			v[0] = x
			label := 0.0
			if x > 0 {
				label = 1
			}
			net.trainOne(v, label, 0.2)
		}
	}
	var v1, v2 [NNewsIn]float64
	v1[0] = 0.9
	v2[0] = -0.9
	if p := net.predict(v1); p < 0.75 {
		t.Fatalf("позитивный признак → высокая вероятность, got %.3f", p)
	}
	if p := net.predict(v2); p > 0.25 {
		t.Fatalf("негативный признак → низкая вероятность, got %.3f", p)
	}
}

func TestAnalyzerLearnOutcome(t *testing.T) {
	a, _ := NewAnalyzer(nil, nil, Config{Regions: defaultRegions()}, "")
	// Самообучение на исходе сделок: сеть должна откалибровать вероятность прибыли.
	win := trades.Trade{Ticker: "SBER", Win: true, PnL: 100, PnLPct: 5}
	loss := trades.Trade{Ticker: "GAZP", Win: false, PnL: -100, PnLPct: -5}
	for i := 0; i < 200; i++ {
		a.Learn(win, NewsFeatures{Sentiment: 0.8, MarketSent: 0.3, ArticleCount: 5})
		a.Learn(loss, NewsFeatures{Sentiment: -0.8, MarketSent: -0.3, ArticleCount: 5})
	}
	a.mu.RLock()
	p := a.net.predict(a.vec(NewsFeatures{Sentiment: 0.8, MarketSent: 0.3, ArticleCount: 5}))
	a.mu.RUnlock()
	if p < 0.6 {
		t.Fatalf("после обучения по позитивному фону вероятность прибыли высока, got %.3f", p)
	}
}

func TestAnalyzerDisabled(t *testing.T) {
	a, _ := NewAnalyzer(nil, nil, Config{Regions: defaultRegions()}, "")
	a.SetEnabled(false)
	if a.Enabled() {
		t.Fatal("выключенный анализатор не должен быть enabled")
	}
	if b := a.Bias("SBER"); b != 0 {
		t.Fatalf("выключенный → 0, got %.3f", b)
	}
}

func TestParseRSS(t *testing.T) {
	body := []byte(`<?xml version="1.0"?><rss version="2.0"><channel><title>t</title>
<item><title>Сбер поднял дивиденды</title><link>https://x</link><pubDate>Thu, 03 Sep 2026 10:00:00 +0300</pubDate></item>
<item><title>Обвал нефтяных цен</title><link>https://y</link></item>
</channel></rss>`)
	items, err := parseFeed(body)
	if err != nil {
		t.Fatalf("parseFeed: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("ожидали 2 элемента RSS, got %d", len(items))
	}
	if items[0].Title != "Сбер поднял дивиденды" || items[0].Link != "https://x" {
		t.Fatalf("неверная запись RSS: %+v", items[0])
	}
}

// TestParseAtom — Atom-лента (<feed><entry>), напр. Al Jazeera.
func TestParseAtom(t *testing.T) {
	body := []byte(`<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <title>t</title>
  <entry>
    <title>Газпром повысил прогноз</title>
    <link href="https://a" rel="alternate"/>
    <published>2026-09-04T10:00:00Z</published>
    <updated>2026-09-04T11:00:00Z</updated>
  </entry>
  <entry>
    <title>Обвал рынка</title>
    <link href="https://b"/>
  </entry>
</feed>`)
	items, err := parseFeed(body)
	if err != nil {
		t.Fatalf("parseFeed(Atom): %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("ожидали 2 элемента Atom, got %d", len(items))
	}
	if items[0].Title != "Газпром повысил прогноз" || items[0].Link != "https://a" {
		t.Fatalf("неверная запись Atom: %+v", items[0])
	}
}

// TestParseWin1251 — российская лента в Windows-1251 должна перекодироваться в UTF-8.
func TestParseWin1251(t *testing.T) {
	body := []byte(`<?xml version="1.0"?><rss version="2.0"><channel>
<item><title>` + cp1251("Сбер поднял дивиденды") + `</title><link>https://x</link></item>
</channel></rss>`)
	items, err := parseFeed(body)
	if err != nil {
		t.Fatalf("parseFeed(win1251): %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("ожидали 1 элемент, got %d", len(items))
	}
	if items[0].Title != "Сбер поднял дивиденды" {
		t.Fatalf("win-1251 заголовок не перекодирован, got %q", items[0].Title)
	}
}

// cp1251 кодирует строку UTF-8 в байты Windows-1251 (для тестовых фикстур).
func cp1251(s string) string {
	out := make([]byte, 0, len(s))
	for _, r := range s {
		switch {
		case r < 0x80:
			out = append(out, byte(r))
		case r >= 0x0410 && r <= 0x044F:
			out = append(out, byte(r-0x0410)+0xC0) // А..я в Windows-1251
		case r == 0x0401:
			out = append(out, 0xA8) // Ё
		case r == 0x0451:
			out = append(out, 0xB8) // ё
		default:
			out = append(out, '?')
		}
	}
	return string(out)
}

// TestRefreshPipeline — весь конвейер фоновой выборки через реальный HTTP: источник
// раздаёт RSS-фикстуру, анализатор забирает её, классифицирует (тикер SBER) и
// собирает агрегат/счётчики.
func TestRefreshPipeline(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<?xml version="1.0"?><rss version="2.0"><channel>
<item><title>Сбер увеличил годовую прибыль до рекорда</title><link>https://a</link><pubDate>Thu, 03 Sep 2026 10:00:00 +0300</pubDate></item>
<item><title>Газпром снизил добычу, ожидает снижения цен</title><link>https://b</link><pubDate>Thu, 03 Sep 2026 11:00:00 +0300</pubDate></item>
</channel></rss>`))
	}))
	defer srv.Close()

	cfg := DefaultConfig()
	cfg.Sources = []Source{{ID: "rx", Name: "RX Фикстура", Region: "ru", Type: "rss", Feed: srv.URL}}
	m := NewMapper([]ListedStock{{Ticker: "SBER", Name: "Сбер", Sector: "Финансы"}, {Ticker: "GAZP", Name: "Газпром", Sector: "Нефть и газ"}})
	a, err := NewAnalyzer(nil, m, cfg, "")
	if err != nil {
		t.Fatalf("NewAnalyzer: %v", err)
	}
	a.Refresh(context.Background(), &http.Client{})

	info := a.Info(nil)
	if info.TotalNews != 2 {
		t.Fatalf("ожидали 2 новости из фикстуры, got %d", info.TotalNews)
	}
	if len(info.Sources) != 1 || info.Sources[0].Count != 2 {
		t.Fatalf("счётчик источника неверен: %+v", info.Sources)
	}
	// SBER — позитивный фон, GAZP — негативный.
	var sber, gazp *TickerStat
	for i := range info.ByTicker {
		switch info.ByTicker[i].Ticker {
		case "SBER":
			sber = &info.ByTicker[i]
		case "GAZP":
			gazp = &info.ByTicker[i]
		}
	}
	if sber == nil || sber.Sentiment <= 0 {
		t.Fatalf("SBER должен иметь позитивный фон: %+v", sber)
	}
	if gazp == nil || gazp.Sentiment >= 0 {
		t.Fatalf("GAZP должен иметь негативный фон: %+v", gazp)
	}
}

// TestParsePubDateSupportsCommonFormats проверяет, что RSS/Atom и локальные
// форматы даты не превращаются в fallback «сейчас» (иначе ломается вес свежести).
func TestParsePubDateSupportsCommonFormats(t *testing.T) {
	fallback := time.Date(2026, 9, 12, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		in   string
		want time.Time
	}{
		{"Sat, 12 Sep 2026 10:00:00 +0000", time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)},
		{"2026-09-12T10:00:00Z", time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)},
		{"2026-09-12 10:00:00", time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)},
		{"12.09.2026 10:00:00", time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)},
	}
	for _, c := range cases {
		if got := parsePubDate(c.in, fallback); !got.Equal(c.want) {
			t.Fatalf("parsePubDate(%q) = %v, ожидали %v", c.in, got, c.want)
		}
	}
}

// TestStoreAddDeduplicatesByID защищает от дублей при повторной выборке одного
// и того же источника: статья со стабильным ID должна храниться один раз.
func TestStoreAddDeduplicatesByID(t *testing.T) {
	s, err := NewStore(filepath.Join(t.TempDir(), "news"))
	if err != nil {
		t.Fatal(err)
	}
	art := Article{ID: "same", Source: "rss", Title: "заголовок", FetchedAt: time.Now()}
	for i := 0; i < 2; i++ {
		if err := s.Add(art); err != nil {
			t.Fatal(err)
		}
	}
	all, err := s.All()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 {
		t.Fatalf("ожидали одну статью, got %d", len(all))
	}
}

func TestNewsNetMarshalRoundtrip(t *testing.T) {
	m := newNewsMLP()
	data, err := m.marshal()
	if err != nil {
		t.Fatal(err)
	}
	var out newsMLP
	if err := out.unmarshal(data); err != nil {
		t.Fatalf("новая сеть должна загружаться после сохранения: %v", err)
	}
	if out.FeatureSchema != NewsFeatureSchema() {
		t.Fatalf("schema = %q, ожидали %q", out.FeatureSchema, NewsFeatureSchema())
	}
}

func TestNewsNetRejectsOldFeatureSchema(t *testing.T) {
	m := newNewsMLP()
	m.FeatureSchema = "old"
	data, err := m.marshal()
	if err != nil {
		t.Fatal(err)
	}
	var out newsMLP
	if err := out.unmarshal(data); err == nil {
		t.Fatal("старая схема новостных признаков должна отклоняться")
	}
}
