package ai

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Service — потокобезопасный фасад модуля: сбор, разметка, обучение, рекомендации.
type Service struct {
	mu        sync.RWMutex
	cfg       Config
	store     *Store
	recs      *RecStore
	model     *LSTMModel
	modelPath string
	rings     map[string][]Snapshot
	lastTrain TrainMetrics
	lastError string
	training  bool
	trainMu   sync.Mutex

	// Кэш статуса нужен, потому что Count/tickerStatus читают все дневные файлы.
	// UI опрашивает статус каждые 5 секунд; без кэша это становится лишним IO-штормом.
	statusMu       sync.Mutex
	statusCache    *Status
	statusCacheAt  time.Time
	statusBuilding bool
}

// NewService создаёт модуль и загружает модель, если она уже обучалась.
func NewService(root, configPath string, override Config) (*Service, error) {
	cfg, err := LoadConfig(configPath)
	if err != nil {
		return nil, err
	}
	if len(override.Tickers) > 0 {
		cfg.Tickers = override.Tickers
	}
	if override.CandleInterval > 0 {
		cfg.CandleInterval = override.CandleInterval
	}
	if override.FeatureWindow > 0 {
		cfg.FeatureWindow = override.FeatureWindow
	}
	if override.FutureWindow > 0 {
		cfg.FutureWindow = override.FutureWindow
	}
	if override.ProfitThreshold > 0 {
		cfg.ProfitThreshold = override.ProfitThreshold
	}
	if override.ConfidenceThreshold > 0 {
		cfg.ConfidenceThreshold = override.ConfidenceThreshold
	}
	if override.TrainingLookbackDays > 0 {
		cfg.TrainingLookbackDays = override.TrainingLookbackDays
	}
	if override.CommissionPerTrade > 0 {
		cfg.CommissionPerTrade = override.CommissionPerTrade
	}
	cfg.normalize()
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	st, err := NewStore(root)
	if err != nil {
		return nil, err
	}
	rs, err := NewRecStore(filepath.Join(root, "recommendations"))
	if err != nil {
		return nil, err
	}
	s := &Service{
		cfg:       cfg,
		store:     st,
		recs:      rs,
		modelPath: filepath.Join(root, "model_weights.json"),
		rings:     map[string][]Snapshot{},
	}
	if m, err := LoadLSTMModel(s.modelPath); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			log.Printf("[ai] загрузка обученной модели %s: %v", s.modelPath, err)
			s.lastError = fmt.Sprintf("модель не загружена: %v", err)
		}
	} else if m.InputSize == NumFeatures() && m.FeatureSchema == FeatureSchemaVersion() && m.HiddenSize == cfg.HiddenSize && m.DenseSize == cfg.DenseSize {
		s.model = m
	} else {
		msg := fmt.Sprintf("обученная модель несовместима: input=%d/%d schema=%q/%q hidden=%d/%d dense=%d/%d",
			m.InputSize, NumFeatures(), m.FeatureSchema, FeatureSchemaVersion(),
			m.HiddenSize, cfg.HiddenSize, m.DenseSize, cfg.DenseSize)
		log.Printf("[ai] %s", msg)
		s.lastError = msg
	}
	if s.model == nil {
		s.model = NewLSTMModel(NumFeatures(), cfg.HiddenSize, cfg.DenseSize, 20260912)
	}
	if err := SaveConfig(configPath, cfg); err != nil {
		log.Printf("[ai] сохранение конфига: %v", err)
	}
	return s, nil
}

// Config возвращает копию текущей конфигурации.
func (s *Service) Config() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

// restoreHistoryDays подбирает число последних дней, которые полезно читать из
// stockdata при рестарте. Дневные свечи требуют больше календарных дней из-за
// выходных и праздников; внутридневные считаются по торговому окну.
func restoreHistoryDays(cfg Config) int {
	if cfg.FeatureWindow <= 0 {
		cfg.FeatureWindow = 60
	}
	need := cfg.FeatureWindow
	if cfg.CandleInterval < 1440 {
		minutes := cfg.FeatureWindow * cfg.CandleInterval
		need = (minutes + 12*60 - 1) / (12 * 60)
	} else {
		need += need / 5 * 2
	}
	days := need + 2
	if days < 3 {
		return 3
	}
	return days
}

// RestoreRings восстанавливает ring buffer из последних сохраненных снимков.
// После рестарта программа не должна заново качать историю и ждать сеть: если
// модель уже обучена, рекомендации могут быть рассчитаны сразу из файлов stockdata.
func (s *Service) RestoreRings(ctx context.Context) {
	cfg := s.Config()
	tickers := cfg.Tickers
	if len(tickers) == 0 {
		stored, err := s.store.Tickers()
		if err != nil {
			log.Printf("[ai] восстановление снимков: %v", err)
			return
		}
		tickers = stored
	}
	limit := cfg.FeatureWindow * 2
	if limit < cfg.FeatureWindow+1 {
		limit = cfg.FeatureWindow + 1
	}
	for _, ticker := range tickers {
		select {
		case <-ctx.Done():
			return
		default:
		}
		from := time.Now().UTC().AddDate(0, 0, -restoreHistoryDays(cfg))
		to := time.Now().UTC().AddDate(0, 0, 1)
		items, err := s.store.Range(ticker, from, to)
		if err != nil {
			log.Printf("[ai] восстановление снимков %s: %v", ticker, err)
			continue
		}
		if len(items) > limit {
			items = items[len(items)-limit:]
		}
		if len(items) == 0 {
			continue
		}
		s.mu.Lock()
		ring := appendUniqueSnapshots(s.rings[ticker], items)
		limit := cfg.FeatureWindow * 4
		if limit < cfg.FeatureWindow+1 {
			limit = cfg.FeatureWindow + 1
		}
		if len(ring) > limit {
			ring = ring[len(ring)-limit:]
		}
		s.rings[ticker] = ring
		s.mu.Unlock()
	}
}

// TrainedAt возвращает время последнего обучения модели (zero, если модели нет).
func (s *Service) TrainedAt() time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.model == nil {
		return time.Time{}
	}
	return s.model.TrainedAt
}

// SetTickers заменяет рабочий список бумаг.
func (s *Service) SetTickers(tickers []string) {
	s.mu.Lock()
	s.cfg.Tickers = append([]string(nil), tickers...)
	s.mu.Unlock()
	s.invalidateStatus()
}

// invalidateStatus сбрасывает тяжёлый кэш /api/ai.
func (s *Service) invalidateStatus() {
	s.statusMu.Lock()
	s.statusCache = nil
	s.statusCacheAt = time.Time{}
	s.statusMu.Unlock()
}

// Observe сохраняет новый снимок, обновляет ring buffer и возвращает рекомендацию.
func (s *Service) Observe(snap Snapshot, now time.Time) (Recommendation, error) {
	if snap.Ticker == "" || snap.Timestamp.IsZero() || len(snap.Features) != NumFeatures() || snap.Price <= 0 {
		return Recommendation{}, errors.New("ai: некорректный снимок")
	}
	s.mu.Lock()
	ring := appendUniqueSnapshots(s.rings[snap.Ticker], []Snapshot{snap})
	limit := s.cfg.FeatureWindow * 4
	if limit < s.cfg.FeatureWindow+1 {
		limit = s.cfg.FeatureWindow + 1
	}
	if len(ring) > limit {
		ring = ring[len(ring)-limit:]
	}
	s.rings[snap.Ticker] = ring
	model := s.model
	cfg := s.cfg
	s.mu.Unlock()

	if err := s.store.Append(snap); err != nil {
		return Recommendation{}, err
	}
	rec := s.recommendFromRing(snap.Ticker, ring, model, cfg, now)
	if rec.ID == "" {
		return rec, nil
	}
	if err := s.recs.Append(rec); err != nil {
		return rec, err
	}
	return rec, nil
}

// appendUniqueSnapshots добавляет только новые по времени снимки. Повторный опрос
// той же свечи не должен ни дублировать ring buffer, ни «отматывать» его назад:
// иначе окно становится шумным и recommendation блокируется нулевым интервалом.
func appendUniqueSnapshots(ring []Snapshot, snaps []Snapshot) []Snapshot {
	for _, snap := range snaps {
		if len(ring) > 0 && !snap.Timestamp.After(ring[len(ring)-1].Timestamp) {
			continue
		}
		ring = append(ring, snap)
	}
	return ring
}

// recommendFromRing строит окно и делает прямой проход модели. Сигнал выдаётся только
// при уверенности выше порога, иначе HOLD.
func (s *Service) recommendFromRing(ticker string, ring []Snapshot, model *LSTMModel, cfg Config, now time.Time) Recommendation {
	// Непроинициализированная сеть не должна торговать: случайные веса — не сигнал.
	if model == nil || model.TrainedAt.IsZero() || len(ring) < cfg.FeatureWindow {
		return Recommendation{}
	}
	window := ring[len(ring)-cfg.FeatureWindow:]
	if len(window) < cfg.FeatureWindow {
		return Recommendation{}
	}
	// Рекомендация возможна только по непрерывному окну одного дня. Иначе модель
	// получает смешанный ряд через ночь/пропуск данных и сигнал становится шумом.
	gapMultiplier := 2
	intraday := cfg.CandleInterval < 1440
	if !intraday {
		// Дневные окна закономерно пересекают выходные и праздники.
		gapMultiplier = 5
	}
	maxGap := time.Duration(gapMultiplier*cfg.CandleInterval) * time.Minute
	day := window[0].Timestamp.UTC().Format("2006-01-02")
	for j := 1; j < len(window); j++ {
		gap := window[j].Timestamp.Sub(window[j-1].Timestamp)
		if gap <= 0 || gap > maxGap {
			return Recommendation{}
		}
		if intraday && window[j].Timestamp.UTC().Format("2006-01-02") != day {
			return Recommendation{}
		}
	}
	X := make([][]float64, 0, len(window))
	for _, sn := range window {
		X = append(X, sn.Features)
	}
	probs := model.Predict(X)
	action := "HOLD"
	conf := probs[LabelHold]
	if pBuy, pSell := probs[LabelBuy], probs[LabelSell]; pBuy > cfg.ConfidenceThreshold && pBuy > pSell {
		action, conf = "BUY", pBuy
	} else if pSell > cfg.ConfidenceThreshold {
		action, conf = "SELL", pSell
	}
	last := window[len(window)-1]
	// HOLD — транзакции нет, поэтому expected profit не показываем.
	expected := 0.0
	switch action {
	case "BUY":
		expected = model.AvgProfit[LabelBuy] * conf
	case "SELL":
		expected = model.AvgProfit[LabelSell] * conf
	}
	rec := Recommendation{
		ID:             ticker + "-" + strconv.FormatInt(last.Timestamp.UnixNano(), 10),
		Ticker:         ticker,
		Timestamp:      last.Timestamp.UTC(),
		WindowStart:    window[0].Timestamp,
		WindowEnd:      last.Timestamp,
		Action:         action,
		Confidence:     conf,
		Probabilities:  probs,
		ExpectedProfit: expected,
		SignalPrice:    last.Price,
		EvaluateAt:     last.Timestamp.Add(time.Duration(cfg.FutureWindow*cfg.CandleInterval) * time.Minute),
	}
	return rec
}

// Recommend возвращает рекомендацию по текущему ring buffer без добавления нового снимка.
func (s *Service) Recommend(ticker string, now time.Time) Recommendation {
	s.mu.RLock()
	ring := s.rings[ticker]
	model, cfg := s.model, s.cfg
	s.mu.RUnlock()
	return s.recommendFromRing(ticker, ring, model, cfg, now)
}

// LabelDay выполняет post-market hindsight-разметку всех сохранённых снимков дня.
func (s *Service) LabelDay(day time.Time) (int, error) {
	tickers, err := s.store.Tickers()
	if err != nil {
		return 0, err
	}
	labeled := 0
	for _, t := range tickers {
		items, err := s.store.Day(day, t)
		if err != nil {
			return labeled, err
		}
		if len(items) == 0 {
			continue
		}
		marked := LabelSnapshots(items, s.Config(), time.Now().UTC())
		if err := s.store.SaveDay(day, t, marked); err != nil {
			return labeled, err
		}
		for _, it := range marked {
			if it.Labeled {
				labeled++
			}
		}
	}
	s.invalidateStatus()
	return labeled, nil
}

// LabelAll размечает все сохранённые дни (обычно после исторической загрузки).
func (s *Service) LabelAll(ctx context.Context) (int, error) {
	days, err := s.store.Days()
	if err != nil {
		return 0, err
	}
	total := 0
	for _, d := range days {
		select {
		case <-ctx.Done():
			return total, ctx.Err()
		default:
		}
		n, err := s.LabelDay(d)
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

// Train выполняет post-market обучение: разметка -> выборка -> BiLSTM -> сохранение.
func (s *Service) Train(ctx context.Context) (TrainMetrics, error) {
	// Обучение — тяжёлая операция; API и daily-цикл не должны запускать её параллельно.
	s.trainMu.Lock()
	defer s.trainMu.Unlock()

	samples, err := s.LoadTrainingSamples(ctx)
	if err != nil {
		s.setError(err)
		return TrainMetrics{}, err
	}
	if len(samples) < 20 {
		err = fmt.Errorf("ai: недостаточно данных для обучения (%d примеров)", len(samples))
		s.setError(err)
		return TrainMetrics{}, err
	}
	s.mu.RLock()
	cfg := s.cfg
	model := s.model
	s.mu.RUnlock()
	if model == nil || model.InputSize != NumFeatures() || model.FeatureSchema != FeatureSchemaVersion() ||
		model.HiddenSize != cfg.HiddenSize || model.DenseSize != cfg.DenseSize {
		model = NewLSTMModel(NumFeatures(), cfg.HiddenSize, cfg.DenseSize, 20260912)
	} else {
		model = model.clone()
	}
	// AvgProfit рассчитывается внутри Train только по train-выборке, чтобы
	// валидационные исходы не попадали в metadata рекомендаций.
	metrics := model.Train(samples, cfg, 20260912)
	if metrics.Epoch == 0 || metrics.TrainSamples == 0 {
		err := fmt.Errorf("ai: после embargo недостаточно train-данных (samples=%d)", len(samples))
		s.setError(err)
		return metrics, err
	}
	metrics.FinishedAt = time.Now().UTC()
	if err := model.Save(s.modelPath); err != nil {
		s.setError(err)
		return metrics, err
	}
	if err := appendTrainingLog(filepath.Join(filepath.Dir(s.modelPath), "training_log.csv"), metrics); err != nil {
		log.Printf("[ai] журнал обучения: %v", err)
	}
	s.mu.Lock()
	s.model = model
	s.lastTrain = metrics
	s.lastError = ""
	s.mu.Unlock()
	// Инвалидируем только после атомарной подмены модели, иначе параллельный Status
	// может закэшировать старую модель вместе с новыми счётчиками.
	s.invalidateStatus()
	return metrics, nil
}

// appendTrainingLog дописывает строку в журнал обучения. Формат заголовка-зависимый:
// существующий файл со старой 10-колоночной шапкой дополняем 10-колоночными строками,
// иначе пишем 13-колоночные (с составом классов). Это сохраняет совместимость с уже
// созданным журналом и не ломает разбор ни старых, ни новых строк.
func appendTrainingLog(path string, m TrainMetrics) error {
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	// Новый файл создаём сразу в 13-колоночном формате; у существующего смотрим шапку.
	withClasses := true
	if data, err := os.ReadFile(path); err == nil {
		head := string(data)
		if i := strings.IndexByte(head, '\n'); i >= 0 {
			head = head[:i]
		}
		withClasses = strings.Contains(head, "class_buy")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	info, statErr := f.Stat()
	if statErr == nil && info.Size() == 0 {
		if withClasses {
			_, _ = f.WriteString("finished_at,epoch,train_loss,train_accuracy,val_loss,val_accuracy,val_f1_buy,val_f1_sell,val_f1_hold,samples,class_buy,class_sell,class_hold\n")
		} else {
			_, _ = f.WriteString("finished_at,epoch,train_loss,train_accuracy,val_loss,val_accuracy,val_f1_buy,val_f1_sell,val_f1_hold,samples\n")
		}
	}
	if withClasses {
		_, err = fmt.Fprintf(f, "%s,%d,%.8f,%.4f,%.8f,%.4f,%.4f,%.4f,%.4f,%d,%d,%d,%d\n",
			m.FinishedAt.Format(time.RFC3339), m.Epoch, m.TrainLoss, m.TrainAccuracy,
			m.ValidLoss, m.ValidAccuracy, m.ValidF1[0], m.ValidF1[1], m.ValidF1[2], m.Samples,
			m.ClassBuy, m.ClassSell, m.ClassHold)
	} else {
		_, err = fmt.Fprintf(f, "%s,%d,%.8f,%.4f,%.8f,%.4f,%.4f,%.4f,%.4f,%d\n",
			m.FinishedAt.Format(time.RFC3339), m.Epoch, m.TrainLoss, m.TrainAccuracy,
			m.ValidLoss, m.ValidAccuracy, m.ValidF1[0], m.ValidF1[1], m.ValidF1[2], m.Samples)
	}
	return err
}

// readTrainingLog возвращает последние n прогонов обучения из training_log.csv.
// Разбор ведётся по заголовку: отсутствующие в старом файле колонки (class_*,
// train_samples) дают нули, а не ошибки, поэтому история всегда читается.
func readTrainingLog(path string, n int) []TrainMetrics {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	records, err := csv.NewReader(f).ReadAll()
	if err != nil || len(records) < 2 {
		return nil
	}
	colIdx := make(map[string]int, len(records[0]))
	for i, h := range records[0] {
		colIdx[strings.TrimSpace(h)] = i
	}
	get := func(row []string, name string) float64 {
		i, ok := colIdx[name]
		if !ok || i >= len(row) {
			return 0
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(row[i]), 64)
		if err != nil {
			return 0
		}
		return v
	}
	getInt := func(row []string, name string) int { return int(get(row, name)) }
	getTime := func(row []string, name string) time.Time {
		i, ok := colIdx[name]
		if !ok || i >= len(row) {
			return time.Time{}
		}
		t, err := time.Parse(time.RFC3339, strings.TrimSpace(row[i]))
		if err != nil {
			return time.Time{}
		}
		return t
	}
	rows := records[1:]
	if n > 0 && len(rows) > n {
		rows = rows[len(rows)-n:]
	}
	out := make([]TrainMetrics, 0, len(rows))
	for _, row := range rows {
		var m TrainMetrics
		m.FinishedAt = getTime(row, "finished_at")
		m.Epoch = getInt(row, "epoch")
		m.TrainLoss = get(row, "train_loss")
		m.TrainAccuracy = get(row, "train_accuracy")
		m.ValidLoss = get(row, "val_loss")
		m.ValidAccuracy = get(row, "val_accuracy")
		m.ValidF1[0] = get(row, "val_f1_buy")
		m.ValidF1[1] = get(row, "val_f1_sell")
		m.ValidF1[2] = get(row, "val_f1_hold")
		m.Samples = getInt(row, "samples")
		m.TrainSamples = getInt(row, "train_samples")
		m.ValidSamples = getInt(row, "val_samples")
		m.ClassBuy = getInt(row, "class_buy")
		m.ClassSell = getInt(row, "class_sell")
		m.ClassHold = getInt(row, "class_hold")
		out = append(out, m)
	}
	return out
}

// readTrainingHistory возвращает последние n прогонов обучения из журнала на диске.
// Чтение маленького CSV дёшево, поэтому безопасно вызывать и в быстром статусе.
func (s *Service) readTrainingHistory(n int) []TrainMetrics {
	return readTrainingLog(filepath.Join(filepath.Dir(s.modelPath), "training_log.csv"), n)
}

// UpdateFeedback ищет рекомендации с наступившим горизонтом и записывает фактический P/L.
func (s *Service) UpdateFeedback(now time.Time) (Metrics, error) {
	cfg := s.Config()
	// Горизонт оценки привязан к моменту сигнала: для дневных свечей future window
	// может длиться много суток, поэтому фиксированные 2 дня теряли рекомендации.
	horizon := time.Duration(cfg.FutureWindow*cfg.CandleInterval) * time.Minute
	lookback := 7 * 24 * time.Hour
	if horizon+2*24*time.Hour > lookback {
		lookback = horizon + 2*24*time.Hour
	}
	recs, err := s.recs.Range(now.Add(-lookback), now)
	if err != nil {
		return Metrics{}, err
	}
	changed := false
	for i := range recs {
		r := &recs[i]
		// Для HOLD не ищем рыночный исход: сделки нет, а нулевой P/L искажал бы
		// win rate/Sharpe-like в статистике обратной связи.
		if r.Evaluated || (r.Action != "BUY" && r.Action != "SELL") || now.Before(r.EvaluateAt) {
			continue
		}
		out, err := s.findOutcome(r.Ticker, r.WindowEnd, r.EvaluateAt)
		if err != nil {
			return feedbackMetrics(recs), err
		}
		if out == nil {
			continue
		}
		pnl := 0.0
		if r.SignalPrice > 0 {
			switch r.Action {
			case "BUY":
				pnl = out.Price/r.SignalPrice - 1 - 2*cfg.CommissionPerTrade
			case "SELL":
				pnl = r.SignalPrice/out.Price - 1 - 2*cfg.CommissionPerTrade
			}
		}
		r.RealizedPnL = &pnl
		r.OutcomeAt = &out.At
		r.OutcomePrice = &out.Price
		r.Evaluated = true
		r.FeedbackAddedAt = now.UTC().Format(time.RFC3339)
		changed = true
		if err := s.recs.Append(*r); err != nil {
			return feedbackMetrics(recs), err
		}
	}
	if changed {
		log.Printf("[ai] обратная связь обновлена: %d оценённых рекомендаций", feedbackMetrics(recs).Samples)
	}
	return feedbackMetrics(recs), nil
}

type outcome struct {
	Price float64
	At    time.Time
}

// findOutcome ищет цену на горизонте N баров. Сначала проверяется ring buffer,
// при необходимости — дневной файл (полезно сразу после рестарта).
func (s *Service) findOutcome(ticker string, signalAt, target time.Time) (*outcome, error) {
	s.mu.RLock()
	ring := append([]Snapshot(nil), s.rings[ticker]...)
	s.mu.RUnlock()
	for _, sn := range ring {
		if !sn.Timestamp.Before(signalAt) && !sn.Timestamp.Before(target) {
			return &outcome{Price: sn.Price, At: sn.Timestamp}, nil
		}
	}
	// Ищем по диапазону: сигнал и оценка могут оказаться в разных дневных файлах.
	items, err := s.store.Range(ticker, signalAt, target)
	if err != nil {
		return nil, err
	}
	for _, sn := range items {
		if !sn.Timestamp.Before(signalAt) && !sn.Timestamp.Before(target) {
			return &outcome{Price: sn.Price, At: sn.Timestamp}, nil
		}
	}
	return nil, nil
}

// StartTraining запускает обучение в фоне. Повторный запрос не создает вторую задачу.
func (s *Service) StartTraining() bool {
	s.trainMu.Lock()
	if s.training {
		s.trainMu.Unlock()
		return false
	}
	s.training = true
	s.trainMu.Unlock()
	s.invalidateStatus()
	go func() {
		defer func() {
			s.trainMu.Lock()
			s.training = false
			s.trainMu.Unlock()
			s.invalidateStatus()
		}()
		if _, err := s.Train(context.Background()); err != nil {
			log.Printf("[ai] фоновое обучение: %v", err)
		}
	}()
	return true
}

// TrainingActive сообщает, запущено ли фоновое обучение.
func (s *Service) TrainingActive() bool {
	s.trainMu.Lock()
	defer s.trainMu.Unlock()
	return s.training
}

// Status возвращает снимок состояния для UI/REST. Тяжелые счётчики кэшируются:
// панель опрашивается часто, но файлы stockdata менять на каждый запрос не нужно.
// Status возвращает снимок состояния для UI/REST. Тяжелые счетчики и обратная
// связь пересчитываются в фоне; GET /api/ai не блокирует дашборд даже на
// большой stockdata (тысячи дневных файлов).
func (s *Service) Status() Status {
	s.statusMu.Lock()
	if s.statusCache != nil {
		if time.Since(s.statusCacheAt) < 10*time.Second {
			out := *s.statusCache
			s.statusMu.Unlock()
			return out
		}
		out := *s.statusCache
		if !s.statusBuilding {
			s.statusBuilding = true
			s.statusMu.Unlock()
			go s.buildStatus()
		} else {
			s.statusMu.Unlock()
		}
		return out
	}
	if s.statusBuilding {
		out := s.minimalStatus()
		s.statusMu.Unlock()
		return out
	}
	s.statusBuilding = true
	s.statusMu.Unlock()
	go s.buildStatus()
	return s.minimalStatus()
}

// buildStatus пересчитывает тяжелые счетчики и обновляет кеш.
func (s *Service) buildStatus() {
	defer func() {
		s.statusMu.Lock()
		s.statusBuilding = false
		s.statusMu.Unlock()
	}()

	s.mu.RLock()
	cfg := s.cfg
	model := s.model
	last := s.lastTrain
	lastErr := s.lastError
	s.mu.RUnlock()

	summary, summaryErr := s.store.Summary()
	fb, feedbackErr := s.UpdateFeedback(time.Now())
	allRecs, recsErr := s.Recommendations(time.Now().AddDate(0, 0, -1), time.Now())
	if summaryErr != nil {
		lastErr = joinAIErrors(lastErr, summaryErr)
	}
	if feedbackErr != nil {
		lastErr = joinAIErrors(lastErr, feedbackErr)
	}
	if recsErr != nil {
		lastErr = joinAIErrors(lastErr, recsErr)
	}
	// Показываем последнюю рекомендацию по КАЖДОЙ бумаге (весь список), а не только
	// последние 24 записи хронологического журнала. Recommendations() возвращает журнал
	// от старых к новым — по тикеру их может быть несколько за циклы/дни; для карточки
	// оставляем самую свежую и сортируем по тикеру для стабильного порядка.
	latestByTicker := make(map[string]Recommendation, len(allRecs))
	for _, r := range allRecs {
		if r.Ticker == "" {
			continue
		}
		latestByTicker[r.Ticker] = r // идём от старых к новым — последняя побеждает
	}
	allRecs = allRecs[:0]
	for _, r := range latestByTicker {
		allRecs = append(allRecs, r)
	}
	sort.Slice(allRecs, func(i, j int) bool { return allRecs[i].Ticker < allRecs[j].Ticker })
	status := Status{
		Enabled:      true,
		Training:     s.TrainingActive(),
		Config:       cfg,
		ModelExists:  model != nil,
		Snapshots:    summary.Total,
		Labeled:      summary.Labeled,
		Recommend:    allRecs,
		Feedback:     fb,
		FeatureNames: FeatureNames(),
		LastError:    lastErr,
		LastTrain:    last,
	}
	if model != nil && !model.TrainedAt.IsZero() {
		status.TrainedAt = model.TrainedAt.Format(time.RFC3339)
	}
	status.ByTicker = summary.ByTicker
	status.History = s.readTrainingHistory(10)
	status.LastSnapshotAt = lastSnapshotAt(summary.ByTicker)

	s.statusMu.Lock()
	cacheCopy := status
	s.statusCache = &cacheCopy
	s.statusCacheAt = time.Now()
	s.statusMu.Unlock()
}

// lastSnapshotAt возвращает время самого свежего снимка по всем тикерам хранилища.
func lastSnapshotAt(byTicker map[string]TickerStatus) string {
	var last time.Time
	for _, ts := range byTicker {
		if ts.Last == "" {
			continue
		}
		if t, err := time.Parse(time.RFC3339, ts.Last); err == nil && (last.IsZero() || t.After(last)) {
			last = t
		}
	}
	if last.IsZero() {
		return ""
	}
	return last.Format(time.RFC3339)
}

// minimalStatus — быстрый ответ до первого пересчета. Он не блокирует сеть/IO
// и сразу показывает, активен ли модуль и загружена ли модель.
func (s *Service) minimalStatus() Status {
	s.mu.RLock()
	cfg := s.cfg
	model := s.model
	last := s.lastTrain
	lastErr := s.lastError
	s.mu.RUnlock()
	out := Status{
		Enabled:      true,
		Training:     s.TrainingActive(),
		Config:       cfg,
		ModelExists:  model != nil,
		Recommend:    []Recommendation{},
		FeatureNames: FeatureNames(),
		LastError:    lastErr,
		LastTrain:    last,
		History:      s.readTrainingHistory(10),
	}
	if model != nil && !model.TrainedAt.IsZero() {
		out.TrainedAt = model.TrainedAt.Format(time.RFC3339)
	}
	return out
}

// Recommendations возвращает сохранённые рекомендации.
func (s *Service) Recommendations(from, to time.Time) ([]Recommendation, error) {
	return s.recs.Range(from, to)
}

func joinAIErrors(current string, err error) string {
	if err == nil {
		return current
	}
	msg := err.Error()
	if msg == "" {
		return current
	}
	if current == "" {
		return msg
	}
	return current + " | " + msg
}

func (s *Service) setError(err error) {
	s.mu.Lock()
	if err != nil {
		s.lastError = err.Error()
	}
	s.mu.Unlock()
}

// ObserveBatch сохраняет пачку исторических/свежих снимков и возвращает рекомендацию
// только для последнего снимка. Это позволяет при старте заполнить ring buffer
// и не создавать отдельную рекомендацию на каждый исторический бар.
func (s *Service) ObserveBatch(snaps []Snapshot, now time.Time) (Recommendation, error) {
	if len(snaps) == 0 {
		return Recommendation{}, nil
	}
	s.mu.Lock()
	cfg := s.cfg
	limit := cfg.FeatureWindow * 4
	if limit < cfg.FeatureWindow+1 {
		limit = cfg.FeatureWindow + 1
	}
	for _, snap := range snaps {
		if snap.Ticker == "" || snap.Timestamp.IsZero() || len(snap.Features) != NumFeatures() || snap.Price <= 0 {
			continue
		}
		ring := appendUniqueSnapshots(s.rings[snap.Ticker], []Snapshot{snap})
		if len(ring) > limit {
			ring = ring[len(ring)-limit:]
		}
		s.rings[snap.Ticker] = ring
	}
	model := s.model
	s.mu.Unlock()
	ticker := snaps[len(snaps)-1].Ticker
	if err := s.store.Append(snaps...); err != nil {
		return Recommendation{}, err
	}
	s.mu.RLock()
	ring := append([]Snapshot(nil), s.rings[ticker]...)
	s.mu.RUnlock()
	rec := s.recommendFromRing(ticker, ring, model, cfg, now)
	if rec.ID == "" {
		return rec, nil
	}
	if err := s.recs.Append(rec); err != nil {
		return rec, err
	}
	return rec, nil
}
