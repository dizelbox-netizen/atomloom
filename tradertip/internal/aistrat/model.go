package aistrat

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/rand"
	"os"
	"slices"
	"sort"
	"sync"

	"tradertip/internal/durablefile"
	"tradertip/internal/strictjson"
)

// TradingModel — Блок 3. Модель машинного обучения (табличная, чистый Go).
//
// Выбор алгоритма: ТЗ допускает либо табличный бустинг (LightGBM/XGBoost), либо
// нейросеть. Проект на Go, а LightGBM/XGBoost требуют cgo и внешних shared-библиотек
// (плохо для офлайн-деплоя и сборки). Поэтому реализуем собственный компактный
// ГРАДИЕНТНЫЙ БУСТИНГ регрессионных деревьев (логистическая цель) — это то же
// семейство алгоритмов, что LightGBM, в чистом Go без внешних зависимостей.
//
// Модель прогнозирует вероятности трёх классов (buy/sell/hold):
//   - два бинарных бустера: P(buy) и P(sell);
//   - hold = 1 − P(buy) − P(sell) (нормируем);
//   - решение по порогу DecisionThreshold (по умолчанию 0.5, см. config.go).
//
// Борьба с дисбалансом (класс hold превалирует): undersampling hold-точек на входе
// + авто-взвешивание классов в целевой функции (class_weights="auto").
//
// Обучение инкрементальное: после анализа дня Train() дообучает на скользящем окне
// (retrain_window_days) с отложенной валидацией (val_days).
type TradingModel struct {
	buyTrees      []*gbNode // бустер класса BUY
	sellTrees     []*gbNode // бустер класса SELL
	buyBase       float64   // базовый перехват logit(mean) бустера BUY
	sellBase      float64   // базовый перехват logit(mean) бустера SELL
	cfg           ModelCfg
	nFeatures     int
	featureSchema string
	fit           *FitLineage
	// Trees are immutable after publication. One lock covers weights, names,
	// calibration and diagnostics; fitting and file I/O happen on detached views.
	mu                     sync.RWMutex
	generation             uint64
	recommendationSnapshot *recommendationModelCache // diagnostic-only immutable core, keyed by generation
	names                  []string
	trained                bool

	// Храним последнюю оценку качества для UI.
	LastEval *EvalResult

	// calibT — температура калибровки вероятностей (T>1 смягчает «уверенные»
	// logits переобученных бустеров, T<1 обостряет недоуверенные). Подбирается
	// на отложенной выборке минимизацией NLL (Calibrate), сохраняется в модель.
	calibT float64
}

// SetStrategyNames фиксирует порядок стратегий для построения признаков. Должен
// вызываться до обучения (один и тот же порядок — и в обучении, и в прогнозе).
func (m *TradingModel) SetStrategyNames(names []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !slices.Equal(m.names, names) {
		m.names = append([]string(nil), names...)
		m.trained = false
		m.LastEval = nil
		m.fit = nil
		m.generation++
	}
}

func (m *TradingModel) strategyNames() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]string(nil), m.names...)
}

// Prob — вероятности трёх классов.
type Prob struct {
	Buy, Sell, Hold float64
}

// Prediction — результат predict() для одного бара/стратегии.
type Prediction struct {
	Probs      Prob
	Action     string // BUY / SELL / HOLD
	ActionProb float64
}

// EvalResult — метрики на отложенной выборке (Блок 3).
type EvalResult struct {
	ModelID          string `json:"model_id,omitempty"`
	Scope            string `json:"scope,omitempty"`
	ValidationSHA256 string `json:"validation_sha256,omitempty"`
	N                int
	PrecisionBuy     float64
	RecallBuy        float64
	F1Buy            float64
	PrecisionSell    float64
	RecallSell       float64
	F1Sell           float64
	Confusion        [3][3]int // строки: покупка/продажа/hold
	// PerTicker — пер-тикерная точность направленных прогнозов на этой же
	// отложенной выборке ([T320] пункт 5): прогноз BUY/SELL vs разметка.
	// Копится AIStrategy в models/ticker_accuracy.json и весит размер байпасов.
	PerTicker       map[string]TickerAccStat `json:"-"`
	validationBound bool
	replayedSamples *replayedClassifierSamples
}

// NetEval retains the legacy diagnostic interface. Sparse class labels do not
// establish execution returns; monetary fields are unavailable and JSON null.
type NetEval struct {
	Available  bool    `json:"available"`
	Scope      string  `json:"scope"`
	Reason     string  `json:"reason"`
	BuyN       int     `json:"buy_n"`       // сколько раз модель дала BUY на валидации
	BuyNetPct  float64 `json:"buy_net_pct"` // средний чистый возврат за BUY-сигнал, % (минус издержки)
	BuyHitNet  float64 `json:"buy_hit_net"` // доля BUY-сигналов с чистым возвратом > 0 (0..1)
	SellN      int     `json:"sell_n"`
	SellNetPct float64 `json:"sell_net_pct"`
	SellHitNet float64 `json:"sell_hit_net"`
}

// Legacy Go fields remain readable for interface compatibility, but an absent
// execution study is serialized as null rather than a numeric trading return.
func (n NetEval) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Available bool     `json:"available"`
		Scope     string   `json:"scope"`
		Reason    string   `json:"reason"`
		BuyN      int      `json:"buy_n"`
		SellN     int      `json:"sell_n"`
		BuyNet    *float64 `json:"buy_net_pct"`
		SellNet   *float64 `json:"sell_net_pct"`
		BuyHit    *float64 `json:"buy_hit_net"`
		SellHit   *float64 `json:"sell_hit_net"`
	}{Available: false, Scope: n.Scope, Reason: n.Reason, BuyN: n.BuyN, SellN: n.SellN})
}

// NewTradingModel создаёт модель под заданную конфигурацию и размер признаков.
func NewTradingModel(cfg ModelCfg, nFeatures int) *TradingModel {
	return &TradingModel{cfg: cfg, nFeatures: nFeatures, calibT: 1, featureSchema: DenseFeatureSchema}
}

// Trained сообщает, обучена ли модель (для режима «только сбор данных»).
func (m *TradingModel) Trained() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.trained
}

// ---- Признаки ----

// BuildFeatures (build_features) строит числовой вектор признаков из сырого бара
// (и, при необходимости, предыдущего бара для производных).
// Состав: 14 индикаторов + силы всех стратегий (stable order) + базовые OHLCV
// (нормированные) + производные (возврат бара, размах, относительный объём).
func BuildFeatures(cfg Config, rec BarRecord, prev *BarRecord) []float64 {
	if rec.Observation.Schema == DenseFeatureSchema {
		prev = rec.Observation.previous(rec.Ticker)
	}
	nStr := len(cfg.StrategyNames)
	dim := indicatorCount() + nStr + 6 + 3 + 1
	x := make([]float64, 0, dim)
	x = append(x, rec.Ind...) // 14
	// силы стратегий в порядке конфига
	score := map[string]float64{}
	for _, s := range rec.Strats {
		score[s.Name] = s.Score
	}
	for _, name := range cfg.StrategyNames {
		x = append(x, score[name])
	}
	b := rec.Bar
	volumeFeature := b.Volume // historical schema used the unnormalised volume
	if rec.Observation.Schema == DenseFeatureSchema {
		volumeFeature = relativeVolume(b, prev)
	}
	x = append(x, b.Open/b.Close, b.High/b.Close, b.Low/b.Close, b.Close,
		volumeFeature,
		(b.High-b.Low)/maxF(1e-9, b.Low))
	if prev != nil && prev.Bar.Close > 0 {
		x = append(x, (b.Close-prev.Bar.Close)/prev.Bar.Close,
			(b.Open-prev.Bar.Close)/prev.Bar.Close,
			b.ReturnVolume(prev))
	} else {
		x = append(x, 0, 0, 0)
	}
	// Признак «падающего ножа»: число нисходящих минимумов в окне (KnifeLows). Позволяет
	// GBM отличать вход «на первом падении» (нначение 1) от входа после трёх минимумов
	// (3) — модель сама учится НЕ ловить первую впадину.
	x = append(x, float64(rec.KnifeLows))
	// Признаки «где сейчас цена» относительно недавнего минимума/максимума окна
	// (см. MinGateCfg): положение в диапазоне [0..1], удаление от минимума/максимума
	// в % и возраст минимума в барах. Модель учится рекомендовать покупку ТОЛЬКО у
	// минимума (и продажу только у максимума) — CHMF 12.10.2026: вход 12:26 вдали от
	// минимума 11:56 был ошибкой разметки/прогноза, которую признаки делают видимой.
	x = append(x, rec.RangePos, rec.MinDistPct, rec.MaxDistPct, float64(rec.BarsFromMin))
	// «Вектор развития» — много-масштабный контекст момента: возвраты на горизонтах
	// {1,2,6,12,24,48} анализ-баров (5м/10м/30м/1ч/2ч/4ч — «ситуация 5-10-60-240 минут
	// назад») и междневной контекст (гэп, ход от закрытий предыдущей сессии и 5 сессий
	// назад — «день/неделю назад», положение в диапазоне сессии). Сентинел −1 старых
	// строк («нет данных») деревья изолируют; переразметка из raw восстанавливает
	// значения (makeRecordsWith пересчитывает признаки из OHLCV много-сессионного ряда).
	for _, v := range rec.CtxRets {
		x = append(x, v)
	}
	x = append(x, rec.GapPct, rec.RetDayPct, rec.RetWeekPct, rec.PosDay)
	_ = dim
	return x
}

func relativeVolume(bar Bar, previous *BarRecord) float64 {
	if previous == nil || previous.Bar.Volume <= 0 {
		return 0
	}
	return bar.Volume / previous.Bar.Volume
}

// ReturnVolume — относительное изменение объёма к предыдущему бару.
func (b Bar) ReturnVolume(prev *BarRecord) float64 {
	if prev == nil || prev.Bar.Volume <= 0 {
		return 0
	}
	return (b.Volume - prev.Bar.Volume) / prev.Bar.Volume
}

func maxF(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

// sample — обучающий пример для бинарного бустера.
type sample struct {
	x []float64
	y float64 // 0 / 1
	w float64 // вес класса
}

// ---- Градиентный бустинг (регрессионные деревья, логистическая цель) ----

type gbNode struct {
	Feat  int
	Thr   float64
	Leaf  float64
	Left  *gbNode
	Right *gbNode
}

func sigmoid(z float64) float64 { return 1 / (1 + math.Exp(-z)) }

// boostLogit — суммарная лог-оценка бустера (до сигмоиды). Бустеры обучены как
// бинарные one-vs-rest классификаторы; для честной трёхклассовой вероятности
// (buy/sell/hold) их лог-оценки агрегируем софтмаксом, а не нормировкой отдельно
// насыщенных сигмоид (см. Predict). При больших |F| (переобученные бустеры без
// ретрайна) сигмоида схлопывается к 1.0 у обоих классов — нормировка даёт
// вырожденное 0.5/0.5/0 и «монеточное» действие, см. историю с уверенностью 0.5.
func boostLogit(trees []*gbNode, x []float64) float64 {
	var F float64
	for _, tr := range trees {
		F += predictTree(tr, x)
	}
	return F
}

// softmax3 — устойчивый софтмакс по трём классам (вычитает максимум, чтобы не
// переполнить exp). Гарантирует вероятности ∈[0,1] с суммой 1.
func softmax3(a, b, c float64) (float64, float64, float64) {
	m := math.Max(a, math.Max(b, c))
	ea, eb, ec := math.Exp(a-m), math.Exp(b-m), math.Exp(c-m)
	s := ea + eb + ec
	if s <= 0 {
		return 0, 0, 0
	}
	return ea / s, eb / s, ec / s
}

// fitBoost строит бустер из trees деревьев по градиенту логистической потери.
// depth — глубина деревьев, lr — learning rate, subsample — доля фич/данных.
// Возвращает деревья и БАЗОВЫЙ перехват base = logit(mean(y)): деревья обучаются на
// псевдо-остатках вокруг этого перехвата, поэтому в прогнозе его надо прибавлять обратно
// (иначе вероятность теряет зависимость от базовой доли класса и насыщается).
func fitBoost(samples []sample, trees int, depth int, lr, subsample float64, rng *rand.Rand) ([]*gbNode, float64) {
	out, base, _ := fitBoostContext(context.Background(), samples, trees, depth, lr, subsample, rng)
	return out, base
}

func fitBoostContext(ctx context.Context, samples []sample, trees int, depth int, lr, subsample float64, rng *rand.Rand) ([]*gbNode, float64, error) {
	fit, err := newBoostFit(ctx, samples, trees, depth)
	if err != nil {
		return nil, 0, err
	}
	if err := fit.advance(ctx, trees, depth, lr, subsample, rng); err != nil {
		return nil, 0, err
	}
	return fit.trees, fit.base, nil
}

type boostFit struct {
	samples []sample
	logits  []float64
	trees   []*gbNode
	base    float64
	orders  *boostOrderCache

	// The pending tree keeps its original sample and feature selection across
	// an interrupted build, so continuing never advances the RNG twice.
	selected []int
	features []bool
}

func newBoostFit(ctx context.Context, samples []sample, trees, depth int) (*boostFit, error) {
	if err := workCheck(ctx); err != nil {
		return nil, err
	}
	// The intercept minimizes the same weighted logistic loss as the trees.
	mean, totalWeight := 0.0, 0.0
	for _, s := range samples {
		mean += s.y * s.w
		totalWeight += s.w
	}
	if totalWeight > 0 {
		mean /= totalWeight
	}
	mean = clampF(mean, 0.01, 0.99)
	base := math.Log(mean / (1 - mean))
	fit := &boostFit{samples: samples, logits: make([]float64, len(samples)), trees: make([]*gbNode, 0, trees), base: base}
	for i := range fit.logits {
		fit.logits[i] = base
	}
	orders, err := newBoostOrderCache(ctx, samples, depth)
	if err != nil {
		return nil, err
	}
	fit.orders = orders
	return fit, nil
}

func (fit *boostFit) advance(ctx context.Context, trees, depth int, lr, subsample float64, rng *rand.Rand) error {
	samples := fit.samples
	nFeat := 0
	if len(samples) > 0 {
		nFeat = len(samples[0].x)
	}
	var scratch boostTreeScratch
	for len(fit.trees) < trees {
		if err := workCheck(ctx); err != nil {
			return err
		}
		if fit.selected == nil {
			idx := make([]int, len(samples))
			for i := range idx {
				idx[i] = i
			}
			if subsample < 1 {
				rng.Shuffle(len(idx), func(i, j int) { idx[i], idx[j] = idx[j], idx[i] })
				idx = idx[:min(len(idx), maxI(2, int(float64(len(idx))*subsample)))]
			}
			fit.selected = idx
			fit.features = make([]bool, nFeat)
			perm := rng.Perm(nFeat)
			nUse := maxI(1, int(float64(nFeat)*subsample))
			for i := 0; i < nUse && i < len(perm); i++ {
				fit.features[perm[i]] = true
			}
		}
		subS := make([]sample, len(fit.selected))
		for k, i := range fit.selected {
			subS[k] = samples[i]
			// The tree applies weights in its loss. Here it receives only the
			// unweighted negative gradient at the current logits.
			subS[k].y -= sigmoid(fit.logits[i])
		}
		orders, err := fit.orders.subset(ctx, fit.selected, fit.features)
		if err != nil {
			return err
		}
		tree, err := buildTreeOrderedContext(ctx, subS, depth, fit.features, orders, &scratch)
		if err != nil {
			return err
		}
		scaleTreeLeaves(tree, lr)
		for i := range fit.logits {
			fit.logits[i] += predictTree(tree, samples[i].x)
		}
		fit.trees = append(fit.trees, tree)
		fit.selected, fit.features = nil, nil
	}
	return workCheck(ctx)
}

func clampF(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func maxI(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// buildTree построение дерева регрессии глубины depth по остаткам.
//
// Поиск лучшего сплита ведётся эффективно: для каждой фичи один раз сортируем индексы
// O(n log n), затем перебираем пороги с накоплением префиксных сумм (Σw, Σyw, Σy²w),
// чтобы SSE каждой половины считалось за O(1). Это даёт O(n log n) на фичу вместо
// O(n²) при наивном пересчёте на каждый порог (см. weightedSSE).
func buildTree(s []sample, depth int, featMask []bool) *gbNode {
	node, _ := buildTreeContext(context.Background(), s, depth, featMask)
	return node
}

func buildTreeContext(ctx context.Context, s []sample, depth int, featMask []bool) (*gbNode, error) {
	return buildTreeOrderedContext(ctx, s, depth, featMask, nil, &boostTreeScratch{})
}

type boostTreeScratch struct {
	order  []int
	values []float64
}

func buildTreeOrderedContext(ctx context.Context, s []sample, depth int, featMask []bool, orders [][]int, scratch *boostTreeScratch) (*gbNode, error) {
	if err := workCheck(ctx); err != nil {
		return nil, err
	}
	if len(s) == 0 {
		return &gbNode{Leaf: 0}, nil
	}
	if depth <= 0 || len(s) < 2 {
		return &gbNode{Leaf: meanResid(s)}, nil
	}
	nFeat := len(s[0].x)
	// Совокупные суммы для правой половины после каждого префикса.
	var totW, totSum, totY2 float64
	for _, e := range s {
		totW += e.w
		totSum += e.y * e.w
		totY2 += e.y * e.y * e.w
	}
	node := &gbNode{}
	if totW != 0 {
		node.Leaf = totSum / totW
	}
	bestFeat, bestThr := -1, 0.0
	bestLoss := totY2 - totSum*totSum/totW // = sse(s)
	if cap(scratch.order) < len(s) {
		scratch.order = make([]int, len(s))
		scratch.values = make([]float64, len(s))
	}
	ord := scratch.order[:len(s)]
	values := scratch.values[:len(s)]
	for i := range ord {
		ord[i] = i
	}
	for f := 0; f < nFeat; f++ {
		if err := workCheck(ctx); err != nil {
			return nil, err
		}
		if !featMask[f] {
			continue
		}
		for i, row := range s {
			values[i] = row.x[f]
		}
		if orders != nil && orders[f] != nil {
			copy(ord, orders[f])
		} else {
			sort.Slice(ord, func(a, b int) bool { return values[ord[a]] < values[ord[b]] })
		}
		var lW, lSum, lY2 float64
		for i := 0; i < len(ord)-1; i++ {
			if i%1024 == 0 {
				if err := workCheck(ctx); err != nil {
					return nil, err
				}
			}
			e := s[ord[i]]
			lW += e.w
			lSum += e.y * e.w
			lY2 += e.y * e.y * e.w
			lower, upper := values[ord[i]], values[ord[i+1]]
			if lower == upper {
				continue
			}
			rW := totW - lW
			if lW <= 0 || rW <= 0 {
				continue
			}
			left := lY2 - lSum*lSum/lW
			right := (totY2 - lY2) - (totSum-lSum)*(totSum-lSum)/rW
			if loss := left + right; loss < bestLoss {
				bestLoss = loss
				bestFeat = f
				bestThr = (lower + upper) / 2
			}
		}
	}
	if bestFeat < 0 {
		return node, workCheck(ctx)
	}
	l, r := splitBy(s, bestFeat, bestThr)
	var leftOrders, rightOrders [][]int
	var err error
	if depth > 1 {
		leftOrders, rightOrders, err = partitionBoostOrders(ctx, s, bestFeat, bestThr, orders)
		if err != nil {
			return nil, err
		}
	}
	node.Feat, node.Thr = bestFeat, bestThr
	// The split has consumed the parent order. Both children can reuse the
	// scratch space while keeping their own sample order and feature caches.
	node.Left, err = buildTreeOrderedContext(ctx, l, depth-1, featMask, leftOrders, scratch)
	if err != nil {
		return nil, err
	}
	node.Right, err = buildTreeOrderedContext(ctx, r, depth-1, featMask, rightOrders, scratch)
	if err != nil {
		return nil, err
	}
	return node, nil
}

func meanResid(s []sample) float64 {
	var m, w float64
	for _, e := range s {
		m += e.y * e.w
		w += e.w
	}
	if w == 0 {
		return 0
	}
	return m / w
}

func sse(s []sample) float64 {
	mu := meanResid(s)
	var acc float64
	for _, e := range s {
		d := e.y - mu
		acc += d * d * e.w
	}
	return acc
}

func splitBy(s []sample, f int, thr float64) ([]sample, []sample) {
	leftCount := 0
	for _, e := range s {
		if e.x[f] <= thr {
			leftCount++
		}
	}
	partition := make([]sample, len(s))
	l, r := partition[:0:leftCount], partition[leftCount:leftCount]
	for _, e := range s {
		if e.x[f] <= thr {
			l = append(l, e)
		} else {
			r = append(r, e)
		}
	}
	return l, r
}

// scaleTreeLeaves умножает leaf-значения дерева на lr (масштаб learning rate).
func scaleTreeLeaves(n *gbNode, lr float64) {
	if n == nil {
		return
	}
	n.Leaf *= lr
	scaleTreeLeaves(n.Left, lr)
	scaleTreeLeaves(n.Right, lr)
}

func predictTree(n *gbNode, x []float64) float64 {
	for n != nil {
		if n.Left == nil && n.Right == nil {
			return n.Leaf
		}
		if x[n.Feat] <= n.Thr {
			n = n.Left
		} else {
			n = n.Right
		}
	}
	return 0
}

// ---- Рабочие методы модели ----

// Train (train) — обучение/дообучение. samples — признаки с метками 0 (не класс),
// 1 (класс). Обучение идёт на скользящем окне (окно формирует вызывающий из датасета);
// здесь обучаются два бустера: buy и sell. retrain=true — строим с нуля.
func (m *TradingModel) train(data []LabeledBar, retrain bool) error {
	return m.trainContext(context.Background(), data, retrain)
}

func (m *TradingModel) trainContext(ctx context.Context, data []LabeledBar, retrain bool) error {
	if err := workCheck(ctx); err != nil {
		return err
	}
	work := m.detached()
	if err := work.fitDetachedContext(ctx, data, retrain); err != nil {
		return err
	}
	lineage, err := fitLineage(ctx, data)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := workCheck(ctx); err != nil {
		return err
	}
	if m.generation != work.generation {
		return fmt.Errorf("aistrat: model changed during fit; candidate not published")
	}
	m.buyTrees, m.sellTrees, m.buyBase, m.sellBase = work.buyTrees, work.sellTrees, work.buyBase, work.sellBase
	m.trained, m.calibT, m.LastEval = true, 1, nil
	m.featureSchema = DenseFeatureSchema
	m.fit = lineage
	m.generation++
	return nil
}

func (m *TradingModel) fitDetached(data []LabeledBar, retrain bool) error {
	return m.fitDetachedContext(context.Background(), data, retrain)
}

func (m *TradingModel) fitDetachedContext(ctx context.Context, data []LabeledBar, retrain bool) error {
	fit, err := m.newClassifierFit(ctx, data)
	if err != nil {
		return err
	}
	return fit.advance(ctx, m)
}

type classifierFit struct {
	samples  [2][]sample
	boosters [2]*boostFit
	rng      *rand.Rand
}

func (m *TradingModel) newClassifierFit(ctx context.Context, data []LabeledBar) (*classifierFit, error) {
	if err := workCheck(ctx); err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("aistrat: нет размеченных данных для обучения")
	}
	if err := checkLabeledFeatures(data, m.strategyNames()); err != nil {
		return nil, fmt.Errorf("aistrat: %w", err)
	}
	buy, sell := m.samplesFor(data)
	// Fixed sampling makes fitting the same data/configuration reproducible.
	return &classifierFit{samples: [2][]sample{buy, sell}, rng: rand.New(rand.NewSource(20261104))}, workCheck(ctx)
}

func (fit *classifierFit) advance(ctx context.Context, m *TradingModel) error {
	for i := range fit.boosters {
		if fit.boosters[i] == nil {
			booster, err := newBoostFit(ctx, fit.samples[i], m.cfg.Trees, m.cfg.Depth)
			if err != nil {
				return err
			}
			fit.boosters[i] = booster
		}
		if err := fit.boosters[i].advance(ctx, m.cfg.Trees, m.cfg.Depth, m.cfg.LearnRate, m.subsample(), fit.rng); err != nil {
			return err
		}
		fit.samples[i] = nil
		fit.boosters[i].samples, fit.boosters[i].logits, fit.boosters[i].orders = nil, nil, nil
	}
	m.buyTrees, m.buyBase = fit.boosters[0].trees, fit.boosters[0].base
	m.sellTrees, m.sellBase = fit.boosters[1].trees, fit.boosters[1].base
	m.trained = true
	return nil
}

func (fit *classifierFit) treeCount() int {
	count := 0
	for _, booster := range fit.boosters {
		if booster != nil {
			count += len(booster.trees)
		}
	}
	return count
}

func (m *TradingModel) subsample() float64 {
	s := m.cfg.Subsample
	if s <= 0 || s > 1 {
		return 0.9
	}
	return s
}

// forEachWithPrev sorts deterministically but obtains prior values from each
// observation itself. Removing or adding other labels cannot change features.
func forEachWithPrev(data []LabeledBar, fn func(lb *LabeledBar, prev *BarRecord)) {
	sorted := append([]LabeledBar(nil), data...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Ticker != sorted[j].Ticker {
			return sorted[i].Ticker < sorted[j].Ticker
		}
		return sorted[i].Bar.Time.Before(sorted[j].Bar.Time)
	})
	for i := range sorted {
		fn(&sorted[i], sorted[i].Observation.previous(sorted[i].Ticker))
	}
}

func (m *TradingModel) samplesFor(data []LabeledBar) (buy, sell []sample) {
	var buyPos, buyNeg, sellPos, sellNeg int
	// Первый проход: подсчёт весов классов из target.
	for _, lb := range data {
		switch lb.Target {
		case TargetBuy:
			buyPos++
			sellNeg++
		case TargetSell:
			buyNeg++
			sellPos++
		default:
			buyNeg++
			sellNeg++
		}
	}
	wBuyPos := weightFor(buyPos, len(data))
	wBuyNeg := weightFor(buyNeg, len(data))
	wSellPos := weightFor(sellPos, len(data))
	wSellNeg := weightFor(sellNeg, len(data))
	// Dense predecessor values are attached before label selection.
	forEachWithPrev(data, func(lb *LabeledBar, prev *BarRecord) {
		x := BuildFeatures(Config{StrategyNames: m.strategyNames()}, lb.BarRecord, prev)
		if m.nFeatures > 0 && len(x) > m.nFeatures {
			x = x[:m.nFeatures]
		}
		isBuy := 0.0
		if lb.Target == TargetBuy {
			isBuy = 1
		}
		buy = append(buy, sample{x: x, y: isBuy, w: pickW(isBuy, wBuyPos, wBuyNeg)})
		isSell := 0.0
		if lb.Target == TargetSell {
			isSell = 1
		}
		sell = append(sell, sample{x: x, y: isSell, w: pickW(isSell, wSellPos, wSellNeg)})
	})
	return buy, sell
}

func pickW(y, posW, negW float64) float64 {
	if y == 1 {
		return posW
	}
	return negW
}

func weightFor(pos, total int) float64 {
	posF := max(int(pos), 1)
	return float64(total) / float64(posF) / 2 // N/(2·n_pos) — авто-балансировка
}

// Predict (predict) — предсказание вероятностей и действие для одного бара.
func (m *TradingModel) Predict(x []float64) Prediction {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.predictLocked(x)
}

func (m *TradingModel) predictLocked(x []float64) Prediction {
	if !m.trained || len(x) == 0 || len(x) < m.nFeatures {
		return Prediction{Action: "HOLD"}
	}
	if m.nFeatures > 0 && len(x) > m.nFeatures {
		x = x[:m.nFeatures]
	}
	for _, value := range x {
		if !coreFinite(value) {
			return Prediction{Action: "HOLD"}
		}
	}
	// Трёхклассовая вероятность: софтмакс по лог-оценкам двух бустеров (buy/sell)
	// и нейтрального hold-базиса 0. Прибавляем базовый перехват каждого бустера
	// (см. fitBoost), чтобы общая доля класса (редкие buy/sell) честно учитывалась.
	//
	// Калибровка (пересмотр 29.10.2026, задача T320 — «рекомендации однозначные
	// либо 1, либо 0»): сырые logits переобученных бустеров насыщаются — софтмакс
	// даёт 0.99–1.00 «уверенности», не несущей информации. Поэтому:
	//   1) logits делятся на температуру calibT, подобранную на отложенной выборке
	//      минимизацией NLL (Calibrate) — вероятности становятся гибкими и честными;
	//   2) итоговые вероятности смешиваются с базовым приоритетом классов
	//      (0.25/0.25/0.5) с весом mixPrior — гарантированно нет 0/1 и «монеты»,
	//      нейтральный класс не вытесняется;
	//   3) действие даётся только при превосходстве над hold не меньше
	//      DecisionMargin — «на волосок уверенный» сигнал гасится в HOLD, а не
	//      тянется к порогу 0.5.
	fb := boostLogit(m.buyTrees, x) + m.buyBase
	fs := boostLogit(m.sellTrees, x) + m.sellBase
	t := m.temperatureLocked()
	pb, ps, ph := softmax3(fb/t, fs/t, 0)
	pb, ps, ph = mixPrior3(pb, ps, ph)
	p := Prob{Buy: pb, Sell: ps, Hold: ph}
	margin := m.cfg.DecisionMargin
	act, ap := "HOLD", ph
	if pb >= ps && pb-ph >= margin && pb >= m.cfg.DecisionThreshold {
		act, ap = "BUY", pb
	} else if ps > pb && ps-ph >= margin && ps >= m.cfg.DecisionThreshold {
		act, ap = "SELL", ps
	}
	return Prediction{Probs: p, Action: act, ActionProb: ap}
}

// temperature — эффективная температура калибровки (0/не задана = 1).
func (m *TradingModel) temperature() float64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.temperatureLocked()
}
func (m *TradingModel) temperatureLocked() float64 {
	if m.calibT > 0.05 {
		return m.calibT
	}
	return 1
}

// decisionMargin — минимальный отрыв ведущего класса от hold (в п.п. вероятности).
// 0 — только порог DecisionThreshold (прежнее поведение).
func (m *TradingModel) decisionMargin() float64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cfg.DecisionMargin
}

// mixPrior — вес смешивания софтмакса с базовым приоритетом классов (0.25/0.25/0.5):
// защита от вырожденных 0/1 и «монеты» после калибровки, честный нейтральный базис.
const mixPrior = 0.10

func mixPrior3(pb, ps, ph float64) (float64, float64, float64) {
	const pb0, ps0, ph0 = 0.25, 0.25, 0.5
	pb = (1-mixPrior)*pb + mixPrior*pb0
	ps = (1-mixPrior)*ps + mixPrior*ps0
	ph = (1-mixPrior)*ph + mixPrior*ph0
	return pb, ps, ph
}

// Calibrate — подбор температуры вероятностей на отложенной выборке (T320):
// перебираем T в [0.25..10] и берём ту, что минимизирует NLL размеченных классов.
// Классы buy/sell/hold считаются по сырым logits (до температуры) — это стандартная
// temperature scaling. Пустая/маловатая выборка (<30 точек) — не трогаем (T=1):
// калибровка на паре баров даст шум. Результат сохраняется в модель и в файл.
func (m *TradingModel) Calibrate(val []LabeledBar) float64 {
	if len(val) < 30 {
		return m.temperature()
	}
	work := m.detached()
	if work.featureSchema != DenseFeatureSchema || checkLabeledFeatures(val, work.names) != nil {
		return work.temperature()
	}
	type lg struct {
		fb, fs float64
		y      int
	}
	rows := make([]lg, 0, len(val))
	forEachWithPrev(val, func(lb *LabeledBar, prev *BarRecord) {
		x := BuildFeatures(Config{StrategyNames: work.strategyNames()}, lb.BarRecord, prev)
		if work.nFeatures > 0 && len(x) > work.nFeatures {
			x = x[:work.nFeatures]
		}
		if !work.trained || len(x) == 0 {
			return
		}
		y := 2
		switch lb.Target {
		case TargetBuy:
			y = 0
		case TargetSell:
			y = 1
		}
		rows = append(rows, lg{
			fb: boostLogit(work.buyTrees, x) + work.buyBase,
			fs: boostLogit(work.sellTrees, x) + work.sellBase,
			y:  y,
		})
	})
	if len(rows) < 30 {
		return m.temperature()
	}
	nll := func(t float64) float64 {
		s := 0.0
		for _, r := range rows {
			pb, ps, ph := softmax3(r.fb/t, r.fs/t, 0)
			pb, ps, ph = mixPrior3(pb, ps, ph)
			switch r.y {
			case 0:
				s -= math.Log(pb)
			case 1:
				s -= math.Log(ps)
			default:
				s -= math.Log(ph)
			}
		}
		return s
	}
	// Двухступенчатый поиск: грубая сетка 0.5..10 шагом 0.5, затем доводка
	// ±0.5 шагом 0.05 (калибровка не должна стать узким местом EOD-обучения).
	bestT, bestN := 1.0, nll(1.0)
	for t := 0.5; t <= 10.0+1e-9; t += 0.5 {
		if v := nll(t); v < bestN {
			bestT, bestN = t, v
		}
	}
	lo, hi := math.Max(0.5, bestT-0.5), bestT+0.5
	for t := lo; t <= hi+1e-9; t += 0.05 {
		if v := nll(t); v < bestN {
			bestT, bestN = t, v
		}
	}
	calibrationID, calibrationThrough, calibrationKnown := knownLabelDataset(val)
	lineage := cloneFit(work.fit)
	if lineage != nil && calibrationKnown {
		lineage.CalibrationSHA256 = calibrationID
		lineage.CalibrationThrough = calibrationThrough
		lineage.CalibrationObservations = len(val)
		lineage.Validation = nil
	} else {
		lineage = nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.generation != work.generation {
		return m.temperatureLocked()
	}
	m.calibT, m.LastEval = bestT, nil
	m.fit = lineage
	m.generation++
	return bestT
}

// Evaluate (evaluate) — оценка на отложенной выборке: precision/recall/F1 по классам
// buy и sell + матрица ошибок.
func (m *TradingModel) Evaluate(val []LabeledBar) *EvalResult {
	v, _ := m.EvaluateContext(context.Background(), val)
	return v
}

// evaluateCandidateContext binds the held-out partition before creating the
// report's model identity. The caller owns an unpublished candidate.
func (m *TradingModel) evaluateCandidateContext(ctx context.Context, val []LabeledBar) (*EvalResult, error) {
	sample, err := describeClassifierSample(ctx, val)
	if err != nil {
		return nil, err
	}
	if m.fit == nil || sample == nil || sample.FirstBar.Before(m.fit.Through) || sample.FirstBar.Before(m.fit.CalibrationThrough) {
		return nil, fmt.Errorf("classifier validation is missing causal separation from training or calibration")
	}
	m.fit.Validation = sample
	result, err := m.evaluateContext(ctx, val, sample.DatasetSHA256)
	if err == nil && result == nil {
		err = fmt.Errorf("classifier validation did not produce a report")
	}
	return result, err
}

func (m *TradingModel) EvaluateContext(ctx context.Context, val []LabeledBar) (*EvalResult, error) {
	return m.evaluateContext(ctx, val, "")
}

func (m *TradingModel) evaluateContext(ctx context.Context, val []LabeledBar, validationSHA256 string) (*EvalResult, error) {
	if err := workCheck(ctx); err != nil {
		return nil, err
	}
	work := m.detached()
	if !work.trained || work.featureSchema != DenseFeatureSchema || checkLabeledFeatures(val, work.names) != nil {
		return nil, nil
	}
	// Scoring cannot fit its own labels. Calibrate explicitly on a separate,
	// chronologically earlier calibration set before evaluating new observations.
	core, err := snapshotModel(work)
	if err != nil {
		return nil, nil
	}
	res := &EvalResult{
		N: len(val), ModelID: core.Info().ID, Scope: "classification_labels_only",
		ValidationSHA256: validationSHA256, validationBound: validationSHA256 != "",
	}
	res.PerTicker = map[string]TickerAccStat{} // пер-тикерная точность ([T320] пункт 5)
	// Заполняем матрицу ошибок.
	var tpB, fpB, fnB, tpS, fpS, fnS int
	// Прогнозные классы получаем через Predict; prev — как при обучении (forEachWithPrev),
	// чтобы производные признаки валидации совпадали с тренировочными (а не обнулялись).
	forEachWithPrev(val, func(lb *LabeledBar, prev *BarRecord) {
		if workCheck(ctx) != nil {
			return
		}
		x := BuildFeatures(Config{StrategyNames: work.strategyNames()}, lb.BarRecord, prev)
		p := work.Predict(x)
		pred := classOfAction(p.Action)
		truth := lb.Target // 1/-1/0
		ti := (truth + 1)  // 2,0,1
		_ = ti
		// truth: 1=buy, -1=sell, 0=hold.
		truthIdx := 0
		switch truth {
		case TargetBuy:
			truthIdx = 0
		case TargetSell:
			truthIdx = 1
		default:
			truthIdx = 2
		}
		res.Confusion[truthIdx][pred]++
		// Пер-тикерная точность: направленный прогноз (BUY/SELL) считается hit-ом,
		// только если разметка подтверждает направление — та же логика, что и в
		// precision классов выше.
		if pred == 0 || pred == 1 {
			st := res.PerTicker[lb.Ticker]
			st.Total++
			if (pred == 0 && truth == TargetBuy) || (pred == 1 && truth == TargetSell) {
				st.Hits++
			}
			res.PerTicker[lb.Ticker] = st
		}
		if pred == 0 && truth == TargetBuy {
			tpB++
		}
		if pred == 0 && truth != TargetBuy {
			fpB++
		}
		if pred != 0 && truth == TargetBuy {
			fnB++
		}
		if pred == 1 && truth == TargetSell {
			tpS++
		}
		if pred == 1 && truth != TargetSell {
			fpS++
		}
		if pred != 1 && truth == TargetSell {
			fnS++
		}
	})
	res.PrecisionBuy = precRec(tpB, fpB)
	res.RecallBuy = precRec(tpB, fnB)
	res.F1Buy = f1(res.PrecisionBuy, res.RecallBuy)
	res.PrecisionSell = precRec(tpS, fpS)
	res.RecallSell = precRec(tpS, fnS)
	res.F1Sell = f1(res.PrecisionSell, res.RecallSell)
	if err := catchUpLock(ctx, m.mu.TryLock); err != nil {
		return nil, err
	}
	if m.generation == work.generation {
		m.LastEval = copyEvalResult(res)
	}
	m.mu.Unlock()
	return res, workCheck(ctx)
}

// EvaluateNet cannot infer trading P/L from sparse oracle labels. GainPct is a
// future labeling target, not an entry, executable exit or loss observation.
// Keep signal counts as classification diagnostics; require a separate causal
// execution/backtest study for economic returns.
func (m *TradingModel) EvaluateNet(val []LabeledBar, costPct float64) *NetEval {
	result, _ := m.EvaluateNetContext(context.Background(), val, costPct)
	return result
}

func (m *TradingModel) EvaluateNetContext(ctx context.Context, val []LabeledBar, costPct float64) (*NetEval, error) {
	if err := workCheck(ctx); err != nil {
		return nil, err
	}
	ne := &NetEval{Scope: "label_diagnostic_only", Reason: "execution_outcomes_missing"}
	if math.IsNaN(costPct) || math.IsInf(costPct, 0) || costPct < 0 {
		ne.Reason = "invalid_cost_assumption"
		return ne, nil
	}
	work := m.detached()
	var cause error
	forEachWithPrev(val, func(lb *LabeledBar, prev *BarRecord) {
		if cause != nil {
			return
		}
		if cause = workSpend(ctx, "", 0, 1); cause != nil {
			return
		}
		x := BuildFeatures(Config{StrategyNames: work.strategyNames()}, lb.BarRecord, prev)
		p := work.Predict(x)
		switch p.Action {
		case "BUY":
			ne.BuyN++
		case "SELL":
			ne.SellN++
		}
	})
	if cause != nil {
		return nil, cause
	}
	return ne, workCheck(ctx)
}

// classOfAction переводит строку действия в индекс класса {0:buy, 1:sell, 2:hold}.
func classOfAction(a string) int {
	switch a {
	case "BUY":
		return 0
	case "SELL":
		return 1
	default:
		return 2
	}
}

func precRec(tp, bad int) float64 {
	if tp+bad == 0 {
		return 0
	}
	return float64(tp) / float64(tp+bad)
}

func f1(p, r float64) float64 {
	if p+r == 0 {
		return 0
	}
	return 2 * p * r / (p + r)
}

// ---- Сериализация ----

type savedModel struct {
	Fit           *FitLineage `json:"fit,omitempty"`
	FeatureSchema string      `json:"featureSchema,omitempty"`
	StrategyNames []string    `json:"strategyNames,omitempty"`
	Cfg           ModelCfg    `json:"cfg"`
	NFeatures     int         `json:"nFeatures"`
	Trained       bool        `json:"trained"`
	BuyTrees      []*gbNode   `json:"buyTrees"`
	SellTrees     []*gbNode   `json:"sellTrees"`
	BuyBase       float64     `json:"buyBase,omitempty"`  // базовый перехват бустера BUY (обратная совм.: 0 у старых моделей)
	SellBase      float64     `json:"sellBase,omitempty"` // базовый перехват бустера SELL
	CalibT        float64     `json:"calibT,omitempty"`   // kalibrovka temperature (1 - starye modeli)
	LastEval      *EvalResult `json:"lastEval,omitempty"`
}

// SaveModel (save_model) — сохранить модель в JSON.
func (m *TradingModel) SaveModel(path string) error {
	b, err := m.modelBytes()
	if err != nil {
		return err
	}
	if err := verifyClassifierModelInputs(context.Background(), classifierModelFileConfig(path), b); err != nil {
		return err
	}
	return durablefile.Write(path, b, 0o600)
}

func (m *TradingModel) modelBytes() ([]byte, error) {
	work := m.detached()
	sm := savedModel{
		Cfg: work.cfg, NFeatures: work.nFeatures, Trained: work.trained, FeatureSchema: work.featureSchema,
		StrategyNames: append([]string(nil), work.names...), Fit: cloneFit(work.fit),
		BuyTrees: work.buyTrees, SellTrees: work.sellTrees,
		BuyBase: work.buyBase, SellBase: work.sellBase, LastEval: work.LastEval,
		CalibT: work.calibT,
	}
	if err := validateModelCore(sm); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(sm)
	if err == nil && len(raw) > maxCoreArtifactBytes {
		return nil, fmt.Errorf("model file exceeds byte budget")
	}
	return raw, err
}

// LoadModel (load_model) — загрузить модель из JSON.
func (m *TradingModel) LoadModel(path string) error {
	m.mu.RLock()
	generation := m.generation
	m.mu.RUnlock()
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > maxCoreArtifactBytes {
		return fmt.Errorf("aistrat: model file outside byte budget")
	}
	b, err := io.ReadAll(io.LimitReader(f, maxCoreArtifactBytes+1))
	if err != nil {
		return err
	}
	if err := verifyClassifierModelInputs(context.Background(), classifierModelFileConfig(path), b); err != nil {
		return err
	}
	return m.applyModelBytes(b, generation)
}

func (m *TradingModel) loadModelBytes(b []byte) error {
	m.mu.RLock()
	generation := m.generation
	m.mu.RUnlock()
	return m.applyModelBytes(b, generation)
}

func (m *TradingModel) applyModelBytes(b []byte, generation uint64) error {
	if len(b) == 0 || len(b) > maxCoreArtifactBytes || strictjson.Check(b) != nil {
		return fmt.Errorf("aistrat: invalid model file")
	}
	var sm savedModel
	if err := json.Unmarshal(b, &sm); err != nil {
		return err
	}
	if err := validateModelCore(sm); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.generation != generation {
		return fmt.Errorf("aistrat: model changed during load; candidate not published")
	}
	m.generation++
	m.featureSchema = sm.FeatureSchema
	if m.featureSchema == "" {
		m.featureSchema = LegacyFeatureSchema
	}
	if m.featureSchema == DenseFeatureSchema {
		m.names = append([]string(nil), sm.StrategyNames...)
	}
	m.fit = cloneFit(sm.Fit)
	m.cfg = sm.Cfg
	m.nFeatures = sm.NFeatures
	m.buyTrees = sm.BuyTrees
	m.sellTrees = sm.SellTrees
	m.buyBase = sm.BuyBase
	m.sellBase = sm.SellBase
	m.trained = sm.Trained
	m.LastEval = sm.LastEval
	m.calibT = sm.CalibT
	if m.calibT <= 0.05 {
		m.calibT = 1
	}
	m.bindSavedEvaluationLocked()
	return nil
}
