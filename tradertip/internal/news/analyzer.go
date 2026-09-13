// Анализатор новостного фона: собирает (фоновый цикл Refresh) и систематизирует
// новости, агрегирует тональность по тикерам/отраслям/рынку и добавляет смещение
// к рекомендациям движка. Эффективность своих рекомендаций оценивает нейросеть,
// которая дообучается на исходе закрытых сделок (самообучение).
package news

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"tradertip/internal/datacenter"
	"tradertip/internal/trades"
)

// recencyWindow — окно «свежих» новостей для текущего фона: старее не влияют.
// 2 недели — именно за этот срок нейросеть новостного фона обучается на данных
// новостей (набор для обучения формируется из окна recencyWindow).
const recencyWindow = 14 * 24 * time.Hour

// maxRecent — верхний порог числа держимых в памяти свежих новостей.
const maxRecent = 4000

// maxSeen — верхний порог памяти дедупликации (ключи «источник|заголовок»). При
// превышении — пересборка из текущего окна свежих новостей: старые заголовки из
// памяти отбрасываются, а индексатор не копит память неограниченно за время жизни
// процесса.
const maxSeen = 200000

const (
	newsLR           = 0.1 // темп обучения новостной сети (данных меньше → чуть выше)
	newsSaveEvery    = 10  // сохранять сеть каждые N самообучений
	minNewsNetTrades = 8   // до этой выборки сеть не вмешивается в Bias (шум инициализации)
)

// SourceStat — сколько и каких новостей дал агрегатор (для панели «Новостной фон»).
type SourceStat struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Region    string `json:"region"`
	Count     int    `json:"count"`
	LastError string `json:"lastError,omitempty"`
}

// MarketStat — общее настроение рынка (по всем новостям с весами регионов).
type MarketStat struct {
	Sentiment float64 `json:"sentiment"` // -1..1
	Count     int     `json:"count"`
}

// TickerStat — новостной фон по одной бумаге.
type TickerStat struct {
	Ticker    string  `json:"ticker"`
	Sector    string  `json:"sector,omitempty"`
	Sentiment float64 `json:"sentiment"`
	Count     int     `json:"count"`
}

// SectorStat — новостной фон по отрасли.
type SectorStat struct {
	Sector    string  `json:"sector"`
	Sentiment float64 `json:"sentiment"`
	Count     int     `json:"count"`
}

// Info — снимок состояния анализатора для панели UI.
type Info struct {
	Enabled     bool         `json:"enabled"`
	Sources     []SourceStat `json:"sources"`
	TotalNews   int          `json:"totalNews"`
	PeriodFrom  string       `json:"periodFrom,omitempty"` // YYYY-MM-DD
	PeriodTo    string       `json:"periodTo,omitempty"`
	Market      MarketStat   `json:"market"`
	ByTicker    []TickerStat `json:"byTicker"`
	BySector    []SectorStat `json:"bySector"`
	NetTrades   int          `json:"netTrades"`
	NetAccuracy float64      `json:"netAccuracy"`
	Recent      []Article    `json:"recent"` // последние свежие новости (лента в UI)
	LastRun     time.Time    `json:"lastRun"`
	LastError   string       `json:"lastError,omitempty"`
}

// NewsFeatures — признаковая карточка новостного фона на момент сделки (для сети).
type NewsFeatures struct {
	Sentiment    float64 // тональность по бумаге
	SectorSent   float64 // тональность по отрасли бумаги
	MarketSent   float64 // общее настроение рынка
	ArticleCount int     // сколько свежих новостей по бумаге
}

// Analyzer — потокобезопасный анализатор новостного фона.
type Analyzer struct {
	mu      sync.RWMutex
	on      bool
	mapper  *Mapper
	store   *Store
	cfg     Config
	net     *newsMLP
	netPath string
	nTr     int // сколько сделок «видела» новостная сеть

	totalNews int
	srcCounts map[string]int
	srcErr    map[string]string // id источника → последняя ошибка
	minT      time.Time
	maxT      time.Time
	recent    []Article // свежие новости в окне
	seen      map[string]bool
	lastRun   time.Time
	lastErr   string
}

// NewAnalyzer создаёт анализатор. store/mapper могут быть nil (только сеть без хранилища).
// При наличии netPath загружаются веса сети; если есть хранилище — восстанавливаются
// счётчики источников, период и дедупликация (seen) по сохранённым новостям.
func NewAnalyzer(store *Store, mapper *Mapper, cfg Config, netPath string) (*Analyzer, error) {
	a := &Analyzer{
		on:        true,
		mapper:    mapper,
		store:     store,
		cfg:       cfg,
		net:       newNewsMLP(),
		netPath:   netPath,
		srcCounts: map[string]int{},
		srcErr:    map[string]string{},
		seen:      map[string]bool{},
	}
	if netPath != "" {
		if data, err := os.ReadFile(netPath); err == nil {
			// Старая или поврежденная сеть не должна запрещать старт: этот канал
			// восстанавливается из фактических сделок. Сбрасываем к новой схеме и логируем.
			if lerr := a.net.unmarshal(data); lerr != nil {
				log.Printf("[news] сброс несовместимой сети %s: %v", netPath, lerr)
				a.net = newNewsMLP()
			}
		}
	}
	if a.store != nil && a.store.Enabled() {
		all, err := a.store.All()
		if err != nil {
			return nil, fmt.Errorf("news: чтение хранилища: %w", err)
		}
		a.backfillLocked(all)
	}
	return a, nil
}

// Enabled — включён ли анализатор.
func (a *Analyzer) Enabled() bool {
	if a == nil {
		return false
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.on
}

// SetEnabled включает/выключает анализатор.
func (a *Analyzer) SetEnabled(on bool) {
	a.mu.Lock()
	a.on = on
	a.mu.Unlock()
}

// backfillLocked восстанавливает из хранилища счётчики, период и дедуп (при блокировке).
func (a *Analyzer) backfillLocked(all []Article) {
	now := time.Now()
	for _, art := range all {
		a.seen[a.seenKey(art)] = true
		a.srcCounts[art.Source]++
		a.totalNews++
		a.expandPeriod(art.FetchedAt)
		if art.FetchedAt.After(now.Add(-recencyWindow)) {
			a.recent = append(a.recent, art)
		}
	}
	if len(a.recent) > maxRecent {
		a.recent = a.recent[len(a.recent)-maxRecent:]
	}
	a.trimSeenLocked()
}

// trimSeenLocked ограничивает размер дедупликации (при блокировке): если ключей
// стало больше maxSeen, оставляет только те, что соответствуют свежим новостям
// текущего окна (пересборка с нуля).
func (a *Analyzer) trimSeenLocked() {
	if len(a.seen) <= maxSeen {
		return
	}
	prune := make(map[string]bool, len(a.recent))
	for _, art := range a.recent {
		prune[a.seenKey(art)] = true
	}
	a.seen = prune
}

// expandPeriod расширяет диапазон дат анализа.
func (a *Analyzer) expandPeriod(t time.Time) {
	if t.IsZero() {
		return
	}
	if a.minT.IsZero() || t.Before(a.minT) {
		a.minT = t
	}
	if t.After(a.maxT) {
		a.maxT = t
	}
}

// seenKey — ключ дедупликации статьи (источник + заголовок).
func (a *Analyzer) seenKey(art Article) string {
	return strings.ToLower(art.Source + "|" + art.Title)
}

// Refresh — один цикл фоновой выборки: опрашивает все источники параллельно с
// таймаутом и ретраями, классифицирует свежие новости и складывает их в хранилище
// и агрегаты. Ошибка отдельного источника не останавливает остальные.
func (a *Analyzer) Refresh(ctx context.Context, client *http.Client) {
	if !a.Enabled() {
		return
	}
	type res struct {
		id   string
		arts []Article
		err  error
	}
	results := make(chan res, len(a.cfg.Sources))
	// Ограничиваем число одновременных выборок: 36 источников разом — лишняя
	// нагрузка и россыпь таймаутов; 8 параллельно достаточно для окна 5 минут.
	const maxConcurrent = 8
	sem := make(chan struct{}, maxConcurrent)
	var wg sync.WaitGroup
	for _, s := range a.cfg.Sources {
		s := s
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			arts, err := a.fetchSource(ctx, client, s)
			<-sem
			results <- res{id: s.ID, arts: arts, err: err}
		}()
	}
	wg.Wait()
	close(results)

	a.mu.Lock()
	var firstErr string
	for r := range results {
		if r.err != nil {
			a.srcErr[r.id] = r.err.Error()
			if firstErr == "" {
				firstErr = r.err.Error()
			}
			continue
		}
		a.srcErr[r.id] = ""
		a.ingestLocked(r.arts)
	}
	a.lastRun = time.Now()
	if firstErr == "" {
		a.lastErr = ""
	} else {
		a.lastErr = firstErr
	}
	a.saveNetLocked()
	a.mu.Unlock()
}

// fetchSource забирает и разбирает одну ленту (сеть + ретраи) в готовые статьи.
func (a *Analyzer) fetchSource(ctx context.Context, client *http.Client, s Source) ([]Article, error) {
	var body []byte
	rerr := datacenter.Retry(ctx, datacenter.DefaultRetry(), func() error {
		var err error
		body, err = fetchFeed(ctx, client, s)
		return err
	})
	if rerr != nil {
		return nil, rerr
	}
	items, err := parseFeed(body)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	arts := make([]Article, 0, len(items))
	for _, it := range items {
		title := strings.TrimSpace(it.Title)
		if title == "" {
			continue
		}
		var tickers, sectors []string
		if a.mapper != nil {
			tickers, sectors = a.mapper.Classify(title, "")
		}
		arts = append(arts, Article{
			ID:         shortID(s.ID + "|" + title),
			Source:     s.ID,
			SourceName: s.Name,
			Region:     s.Region,
			Title:      title,
			URL:        it.Link,
			Published:  parsePubDate(it.Pub, now),
			FetchedAt:  now,
			Sentiment:  sentiment(title),
			Sectors:    sectors,
			Tickers:    tickers,
		})
	}
	return arts, nil
}

// Ingest добавляет готовые статьи (для тестов и внешних источников).
func (a *Analyzer) Ingest(arts []Article) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ingestLocked(arts)
}

// ingestLocked добавляет статьи в хранилище и агрегаты (при блокировке).
func (a *Analyzer) ingestLocked(arts []Article) {
	a.ingestLockedTo(arts, true)
}

// ingestLockedTo добавляет статьи в агрегаты; при persist=true также пишет их в
// хранилище (использует сборщик-индексатор), при false — только в память (использует
// перечитывающий анализатор, чтобы не дублировать файлы дней на диске).
func (a *Analyzer) ingestLockedTo(arts []Article, persist bool) {
	now := time.Now()
	for i := range arts {
		art := arts[i]
		if art.FetchedAt.IsZero() {
			art.FetchedAt = now
		}
		if a.seen[a.seenKey(art)] {
			continue // уже видели эту новость — не дублируем
		}
		a.seen[a.seenKey(art)] = true
		if persist && a.store != nil && a.store.Enabled() {
			_ = a.store.Add(art)
		}
		a.totalNews++
		a.srcCounts[art.Source]++
		a.expandPeriod(art.FetchedAt)
		a.recent = append(a.recent, art)
	}
	// Обрезаем и по времени, и по объёму.
	cut := time.Now().Add(-recencyWindow)
	kept := a.recent[:0]
	for _, art := range a.recent {
		if art.FetchedAt.After(cut) {
			kept = append(kept, art)
		}
	}
	a.recent = kept
	if len(a.recent) > maxRecent {
		a.recent = a.recent[len(a.recent)-maxRecent:]
	}
	a.trimSeenLocked()
}

// Reload перечитывает хранилище и подхватывает статьи, появившиеся в нём с момента
// запуска, — БЕЗ обращения к сети. Нужен процессам-анализаторам, которые не запускают
// индексатор (Refresh): они должны видеть свежие новости, собранные индексатором в
// другом запуске. Дедупликация по seen не даёт задвоить статьи, а persist=false —
// перезаписать файлы дней.
func (a *Analyzer) Reload() {
	if a == nil || !a.Enabled() || a.store == nil || !a.store.Enabled() {
		return
	}
	all, err := a.store.All()
	if err != nil {
		return
	}
	a.mu.Lock()
	a.ingestLockedTo(all, false)
	a.mu.Unlock()
}

// recencyWeight — убывающий вес свежести: чем новее новость, тем сильнее влияние.
func recencyWeight(age time.Duration) float64 {
	h := age.Hours()
	if h <= 0 {
		return 1
	}
	return 1 / (1 + h)
}

// fold matches статьи, суммируя тональность с весами региона и свежести; возвращает
// взвешенное среднее в [-1,1] и число учтённых новостей. match==nil — рынок целиком.
func (a *Analyzer) fold(match func(Article) bool) (float64, int) {
	now := time.Now()
	num, den, cnt := 0.0, 0.0, 0
	for _, art := range a.recent {
		if match != nil && !match(art) {
			continue
		}
		w := a.cfg.regionWeight(art.Region) * recencyWeight(now.Sub(art.FetchedAt))
		if w <= 0 {
			continue
		}
		num += w * art.Sentiment
		den += w
		cnt++
	}
	if den <= 0 {
		return 0, 0
	}
	return clamp(num/den, -1, 1), cnt
}

// Bias возвращает итоговое новостное смещение для бумаги в [-1, 1]: взвешенная
// сумма новостной тональности по бумаге и оценки нейросети (если сеть что-то видела).
// Отрасль и рынок используются как признаки для нейросети.
func (a *Analyzer) Bias(ticker string) float64 {
	if !a.Enabled() {
		return 0
	}
	a.mu.RLock()
	sent, cnt := a.fold(func(art Article) bool { return articleHasTicker(art, ticker) })
	sector := ""
	if a.mapper != nil {
		sector = a.mapper.SectorOf(ticker)
	}
	secSent, _ := a.fold(func(art Article) bool { return articleHasSector(art, sector) })
	mkt, _ := a.fold(nil)
	f := NewsFeatures{Sentiment: sent, SectorSent: secSent, MarketSent: mkt, ArticleCount: cnt}
	var nb float64
	if a.nTr >= minNewsNetTrades {
		nb = (a.net.predict(a.vec(f)) - 0.5) * 2
	}
	a.mu.RUnlock()
	// Новостная тональность по бумаге — «быстрая», сеть — «медленная» калибровка.
	return 0.7*sent + 0.3*nb
}

// Features возвращает текущий признаковый новостной фон бумаги (тональность по ней,
// по её отрасли, рынку и число свежих новостей) — для самообучения сети на исходе
// закрытой сделки.
func (a *Analyzer) Features(ticker string) NewsFeatures {
	if !a.Enabled() {
		return NewsFeatures{}
	}
	a.mu.RLock()
	sent, cnt := a.fold(func(art Article) bool { return articleHasTicker(art, ticker) })
	sector := ""
	if a.mapper != nil {
		sector = a.mapper.SectorOf(ticker)
	}
	secSent, _ := a.fold(func(art Article) bool { return articleHasSector(art, sector) })
	mkt, _ := a.fold(nil)
	a.mu.RUnlock()
	return NewsFeatures{Sentiment: sent, SectorSent: secSent, MarketSent: mkt, ArticleCount: cnt}
}

// FeaturesInd возвращает плоский вектор признаков фона [тональность по бумаге,
// по отрасли, по рынку, число статей] — компактная форма для фиксации в сделке
// на момент ВХОДА в позицию. Порядок соответствует индексам 0..3 в vec().
func (a *Analyzer) FeaturesInd(f NewsFeatures) []float64 {
	return []float64{
		clamp(f.Sentiment, -1, 1),
		clamp(f.SectorSent, -1, 1),
		clamp(f.MarketSent, -1, 1),
		float64(f.ArticleCount),
	}
}

// FeaturesFromInd восстанавливает признаковую карточку из плоского вектора
// FeaturesInd (для сделок, где фоновые признаки зафиксированы на входе). Короткий
// или пустой вектор (признаки входа не фиксировались) → пустая карточка.
func FeaturesFromInd(v []float64) NewsFeatures {
	if len(v) < 4 {
		return NewsFeatures{}
	}
	return NewsFeatures{
		Sentiment:    v[0],
		SectorSent:   v[1],
		MarketSent:   v[2],
		ArticleCount: int(v[3]),
	}
}

// articleHasTicker — относится ли статья к бумаге.
func articleHasTicker(art Article, ticker string) bool {
	for _, t := range art.Tickers {
		if t == ticker {
			return true
		}
	}
	return false
}

// articleHasSector — относится ли статья к отрасли.
func articleHasSector(art Article, sector string) bool {
	if sector == "" {
		return false
	}
	for _, s := range art.Sectors {
		if s == sector {
			return true
		}
	}
	return false
}

// vec строит признаковый вектор новостного фона для сети.
func (a *Analyzer) vec(f NewsFeatures) [NNewsIn]float64 {
	var x [NNewsIn]float64
	x[0] = clamp(f.Sentiment, -1, 1)
	x[1] = clamp(f.SectorSent, -1, 1)
	x[2] = clamp(f.MarketSent, -1, 1)
	x[3] = clamp(float64(f.ArticleCount)/50, 0, 1)
	return x
}

// Learn — самообучение сети на исходе закрытой сделки. Новостной фон берется на
// момент ВХОДА (NewsInd), когда он был доступен для рекомендации, а не на закрытии.
func (a *Analyzer) Learn(t trades.Trade, f NewsFeatures) {
	if !a.Enabled() {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	label := 0.0
	if t.Win {
		label = 1.0
	}
	a.net.trainOne(a.vec(f), label, newsLR)
	a.nTr++
	if a.netPath != "" && a.nTr%newsSaveEvery == 0 {
		_ = a.saveNetLocked()
	}
}

// Accuracy — точность новостных рекомендаций на списке закрытых сделок: доля сделок,
// где знак новостной тональности бумаги совпал с фактическим исходом. Для сделок,
// где на входе фиксировался новостной фон (NewsInd), берётся тональность ВХОДА
// (момент рекомендации); для старых сделок без фиксации — текущая тональность.
func (a *Analyzer) Accuracy(all []trades.Trade) float64 {
	if !a.Enabled() || len(all) == 0 {
		return 0
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	match, tot := 0, 0
	for _, t := range all {
		var sent float64
		if len(t.NewsInd) >= 4 {
			sent = FeaturesFromInd(t.NewsInd).Sentiment
		} else {
			sent, _ = a.fold(func(art Article) bool { return articleHasTicker(art, t.Ticker) })
		}
		if sent == 0 {
			continue
		}
		tot++
		if (sent > 0) == t.Win {
			match++
		}
	}
	if tot == 0 {
		return 0
	}
	return float64(match) / float64(tot)
}

// Info собирает снимок состояния анализатора для панели UI. all — список закрытых
// сделок (для оценки эффективности новостных рекомендаций).
func (a *Analyzer) Info(all []trades.Trade) Info {
	if a == nil {
		return Info{}
	}
	// Accuracy берет свою read-блокировку. Не вызываем ее под уже удержанным RLock:
	// если в этот момент придет writer, рекурсивный RLock может deadlock'нуться.
	netAccuracy := a.Accuracy(all)
	a.mu.RLock()
	info := Info{
		Enabled:     a.on,
		TotalNews:   a.totalNews,
		NetTrades:   a.nTr,
		LastRun:     a.lastRun,
		LastError:   a.lastErr,
		NetAccuracy: netAccuracy,
	}
	for _, s := range a.cfg.Sources {
		st := SourceStat{ID: s.ID, Name: s.Name, Region: s.Region, Count: a.srcCounts[s.ID]}
		if e := a.srcErr[s.ID]; e != "" {
			st.LastError = e
		}
		info.Sources = append(info.Sources, st)
	}
	if !a.minT.IsZero() {
		info.PeriodFrom = a.minT.Format("2006-01-02")
		info.PeriodTo = a.maxT.Format("2006-01-02")
	}
	info.Market.Sentiment, info.Market.Count = a.fold(nil)

	// Поток свежих новостей — по тикерам и отраслям. Усреднение — на СУММУ ВЕСОВ
	// региона и свежести (как в fold), а не на число статей, чтобы панель UI не
	// занижала тональность относительно фактического взвешенного смещения Bias.
	tickerSent := map[string]*TickerStat{}
	sectorSent := map[string]*SectorStat{}
	tickerDen := map[string]float64{}
	sectorDen := map[string]float64{}
	now := time.Now()
	for _, art := range a.recent {
		w := a.cfg.regionWeight(art.Region) * recencyWeight(now.Sub(art.FetchedAt))
		if w <= 0 {
			continue // статья не участвует во взвешенном фоне (как в fold)
		}
		for _, t := range art.Tickers {
			ts, ok := tickerSent[t]
			if !ok {
				ts = &TickerStat{Ticker: t}
				if a.mapper != nil {
					ts.Sector = a.mapper.SectorOf(t)
				}
				tickerSent[t] = ts
			}
			ts.Count++
			ts.Sentiment += w * art.Sentiment
			tickerDen[t] += w
		}
		for _, sc := range art.Sectors {
			ss, ok := sectorSent[sc]
			if !ok {
				ss = &SectorStat{Sector: sc}
				sectorSent[sc] = ss
			}
			ss.Count++
			ss.Sentiment += w * art.Sentiment
			sectorDen[sc] += w
		}
	}
	for _, ts := range tickerSent {
		if d := tickerDen[ts.Ticker]; d > 0 {
			ts.Sentiment = clamp(ts.Sentiment/d, -1, 1)
			info.ByTicker = append(info.ByTicker, *ts)
		}
	}
	for _, ss := range sectorSent {
		if d := sectorDen[ss.Sector]; d > 0 {
			ss.Sentiment = clamp(ss.Sentiment/d, -1, 1)
			info.BySector = append(info.BySector, *ss)
		}
	}
	// Лента последних свежих новостей (самые новые — первыми).
	const maxShown = 12
	if n := len(a.recent); n > 0 {
		start := 0
		if n > maxShown {
			start = n - maxShown
		}
		for i := n - 1; i >= start; i-- {
			info.Recent = append(info.Recent, a.recent[i])
		}
	}
	a.mu.RUnlock()

	sort.SliceStable(info.ByTicker, func(i, j int) bool { return info.ByTicker[i].Count > info.ByTicker[j].Count })
	sort.SliceStable(info.BySector, func(i, j int) bool { return info.BySector[i].Count > info.BySector[j].Count })
	if len(info.ByTicker) > 25 {
		info.ByTicker = info.ByTicker[:25]
	}
	return info
}

// ------------------------- сохранение сети -------------------------

// saveNetLocked сохраняет веса сети в netPath (при блокировке).
func (a *Analyzer) saveNetLocked() error {
	if a.netPath == "" {
		return nil
	}
	data, err := a.net.marshal()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(a.netPath), 0o755); err != nil {
		return err
	}
	tmp := a.netPath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, a.netPath)
}

// shortID — короткий стабильный id из строки (простой FNV-1a).
func shortID(s string) string {
	const prime uint32 = 16777619
	h := uint32(2166136261)
	for i := 0; i < len(s); i++ {
		h ^= uint32(s[i])
		h *= prime
	}
	return fmt.Sprintf("%08x", h)
}

// parsePubDate разбирает дату публикации RSS; при неудаче — fallback.
func parsePubDate(s string, fallback time.Time) time.Time {
	if s == "" {
		return fallback
	}
	for _, layout := range []string{
		time.RFC1123Z, time.RFC1123, time.RFC822Z,
		"Mon, 02 Jan 2006 15:04:05 -0700",
		"2006-01-02T15:04:05Z07:00",
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
		"02.01.2006 15:04:05",
		"02.01.2006",
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return fallback
}
