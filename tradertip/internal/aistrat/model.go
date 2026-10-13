package aistrat

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os"
	"sort"
	"sync"
	"time"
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
	buyTrees  []*gbNode // бустер класса BUY
	sellTrees []*gbNode // бустер класса SELL
	buyBase   float64   // базовый перехват logit(mean) бустера BUY
	sellBase  float64   // базовый перехват logit(mean) бустера SELL
	cfg       ModelCfg
	nFeatures int
	// names — порядок стратегий для согласованного порядка признаков. Записывается из
	// live-потока (makeRecordsWith → SetStrategyNames) и читается обучающими путями,
	// идущими ВНЕ s.mu (trainAndValidate/Evaluate), поэтому защищён своим мьютексом
	// (иначе формальная data race; значение детерминировано, но гоночный доступ —
	// UB для slice header).
	namesMu sync.RWMutex
	names   []string
	trained bool

	// Храним последнюю оценку качества для UI.
	LastEval *EvalResult
}

// SetStrategyNames фиксирует порядок стратегий для построения признаков. Должен
// вызываться до обучения (один и тот же порядок — и в обучении, и в прогнозе).
func (m *TradingModel) SetStrategyNames(names []string) {
	m.namesMu.Lock()
	m.names = append([]string(nil), names...)
	m.namesMu.Unlock()
}

// strategyNames — копия порядка стратегий под блокировкой.
func (m *TradingModel) strategyNames() []string {
	m.namesMu.RLock()
	defer m.namesMu.RUnlock()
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
	N             int
	PrecisionBuy  float64
	RecallBuy     float64
	F1Buy         float64
	PrecisionSell float64
	RecallSell    float64
	F1Sell        float64
	Confusion     [3][3]int // строки: покупка/продажа/hold
}

// NetEval — ЧИСТАЯ (после вычета издержек) оценка прибыльности сигналов на
// отложенной выборке. Отвечает на вопрос «следуя модели, что я заработаю/потеряю
// за сигнал после комиссии+спреда+проскальзывания» — главный фильтр для выбора
// интервала/сетапа, где gross-точность ещё перекрывает издержки.
type NetEval struct {
	BuyN       int     `json:"buy_n"`       // сколько раз модель дала BUY на валидации
	BuyNetPct  float64 `json:"buy_net_pct"` // средний чистый возврат за BUY-сигнал, % (минус издержки)
	BuyHitNet  float64 `json:"buy_hit_net"` // доля BUY-сигналов с чистым возвратом > 0 (0..1)
	SellN      int     `json:"sell_n"`
	SellNetPct float64 `json:"sell_net_pct"`
	SellHitNet float64 `json:"sell_hit_net"`
}

// NewTradingModel создаёт модель под заданную конфигурацию и размер признаков.
func NewTradingModel(cfg ModelCfg, nFeatures int) *TradingModel {
	return &TradingModel{cfg: cfg, nFeatures: nFeatures}
}

// Trained сообщает, обучена ли модель (для режима «только сбор данных»).
func (m *TradingModel) Trained() bool { return m.trained }

// ---- Признаки ----

// BuildFeatures (build_features) строит числовой вектор признаков из сырого бара
// (и, при необходимости, предыдущего бара для производных).
// Состав: 14 индикаторов + силы всех стратегий (stable order) + базовые OHLCV
// (нормированные) + производные (возврат бара, размах, относительный объём).
func BuildFeatures(cfg Config, rec BarRecord, prev *BarRecord) []float64 {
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
	x = append(x, b.Open/b.Close, b.High/b.Close, b.Low/b.Close, b.Close,
		b.Volume/maxF(1, prevVol(rec)),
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

func prevVol(_ BarRecord) float64 { return 0 }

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
	out := make([]*gbNode, 0, trees)
	// Начальная инициализация: лог-ит F = logit(mean(y)).
	mean, n := 0.0, 0
	for _, s := range samples {
		mean += s.y
		n++
	}
	if n > 0 {
		mean /= float64(n)
	}
	mean = clampF(mean, 0.01, 0.99)
	base := math.Log(mean / (1 - mean))
	F := make([]float64, len(samples))
	for i := range F {
		F[i] = math.Log(mean / (1 - mean))
	}
	nFeat := 0
	if len(samples) > 0 {
		nFeat = len(samples[0].x)
	}
	for t := 0; t < trees; t++ {
		// Псевдо-остатки (отрицательный градиент логистики).
		resid := make([]float64, len(samples))
		for i, s := range samples {
			resid[i] = (s.y - sigmoid(F[i])) * s.w
		}
		// Подвыборка данных.
		idx := make([]int, len(samples))
		for i := range idx {
			idx[i] = i
		}
		if subsample < 1 {
			rng.Shuffle(len(idx), func(i, j int) { idx[i], idx[j] = idx[j], idx[i] })
			idx = idx[:maxI(2, int(float64(len(idx))*subsample))]
		}
		subS := make([]sample, len(idx))
		for k, ii := range idx {
			subS[k] = samples[ii]
		}
		// Подвыборка фич: доля subsample от nFeat.
		featMask := make([]bool, nFeat)
		perm := rng.Perm(nFeat)
		nUse := maxI(1, int(float64(nFeat)*subsample))
		for i := 0; i < nUse && i < len(perm); i++ {
			featMask[perm[i]] = true
		}
		tree := buildTree(subS, depth, featMask)
		// Leaf-значения уже средние по остаткам; масштабируем на lr.
		scaleTreeLeaves(tree, lr)
		out = append(out, tree)
		// Обновляем F(t+1) = F(t) + lr * tree(x).
		for i := range F {
			F[i] += predictTree(out[t], samples[i].x)
		}
	}
	return out, base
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
	if len(s) == 0 {
		return &gbNode{Leaf: 0}
	}
	// leaf: средний остаток (взвешенный).
	node := &gbNode{Leaf: meanResid(s)}
	if depth <= 0 || len(s) < 2 {
		return node
	}
	nFeat := len(s[0].x)
	// Совокупные суммы для правой половины после каждого префикса.
	var totW, totSum, totY2 float64
	for _, e := range s {
		totW += e.w
		totSum += e.y * e.w
		totY2 += e.y * e.y * e.w
	}
	bestFeat, bestThr := -1, 0.0
	bestLoss := totY2 - totSum*totSum/totW // = sse(s)
	ord := make([]int, len(s))
	for i := range ord {
		ord[i] = i
	}
	for f := 0; f < nFeat; f++ {
		if !featMask[f] {
			continue
		}
		sort.Slice(ord, func(a, b int) bool { return s[ord[a]].x[f] < s[ord[b]].x[f] })
		var lW, lSum, lY2 float64
		for i := 0; i < len(ord)-1; i++ {
			e := s[ord[i]]
			lW += e.w
			lSum += e.y * e.w
			lY2 += e.y * e.y * e.w
			if s[ord[i]].x[f] == s[ord[i+1]].x[f] {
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
				bestThr = (s[ord[i]].x[f] + s[ord[i+1]].x[f]) / 2
			}
		}
	}
	if bestFeat < 0 {
		return node
	}
	l, r := splitBy(s, bestFeat, bestThr)
	node.Feat, node.Thr = bestFeat, bestThr
	node.Left = buildTree(l, depth-1, featMask)
	node.Right = buildTree(r, depth-1, featMask)
	return node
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
	var l, r []sample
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
	if n.Left != nil {
		n.Left.Leaf *= lr
		scaleTreeLeaves(n.Left, 1)
	}
	if n.Right != nil {
		n.Right.Leaf *= lr
		scaleTreeLeaves(n.Right, 1)
	}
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
	if len(data) == 0 {
		return fmt.Errorf("aistrat: нет размеченных данных для обучения")
	}
	buf := make([]LabeledBar, len(data))
	copy(buf, data)
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))

	buyS, sellS := m.samplesFor(buf)
	// undersampling hold уже сделан в LabelBars (hold пропускаем): бустеры учатся
	// на бинарных выборках buy-vs-rest и sell-vs-rest с авто-весами классов.
	if retrain || !m.trained {
		m.buyTrees, m.buyBase = fitBoost(buyS, m.cfg.Trees, m.cfg.Depth, m.cfg.LearnRate, m.subsample(), rng)
		m.sellTrees, m.sellBase = fitBoost(sellS, m.cfg.Trees, m.cfg.Depth, m.cfg.LearnRate, m.subsample(), rng)
	} else {
		// Инкрементально: делаем дообучение поверх уже существующих деревьев — чтобы не
		// терять накопленный опыт, лимит числа новых деревьев = Trees (переобучаем целиком,
		// но на окне; инкрементально добавляем один «свежий» бустер к старому — здесь,
		// для чистоты, переобучаем на окне и сохраняем). Для экономии считаем, что окно
		// формирует вызывающий, а здесь идёт чистое переобучение на нём.
		m.buyTrees, m.buyBase = fitBoost(buyS, m.cfg.Trees, m.cfg.Depth, m.cfg.LearnRate, m.subsample(), rng)
		m.sellTrees, m.sellBase = fitBoost(sellS, m.cfg.Trees, m.cfg.Depth, m.cfg.LearnRate, m.subsample(), rng)
	}
	m.trained = true
	return nil
}

func (m *TradingModel) subsample() float64 {
	s := m.cfg.Subsample
	if s <= 0 || s > 1 {
		return 0.9
	}
	return s
}

// samplesFor строит бинарные обучающие выборки для buy и sell с авто-весами классов.
// forEachWithPrev — единый проход по размеченным барам в порядке (тикер, время) с
// prev = ПРЕДЫДУЩИЙ РАЗМЕЧЕННЫЙ бар того же тикера (nil для первого). Это ОДНА семантика
// prev для train (samplesFor), val (Evaluate/EvaluateNet) — валидационные метрики
// считаются по тем же производным признакам, что и обучение (раньше Evaluate/EvaluateNet
// передавали nil, и F1/precision/recall считались по ОБНУЛЁННЫМ производным, которых
// модель в живом режиме никогда не увидела бы).
//
// Ограничение (зафиксировано, кандидат на решение): в live (OnTick/ProcessCandles) prev —
// это ПЛОТНЫЙ соседний анализ-бар (кадры подряд), а в датасете хранятся только РАЗМЕЧЕННЫЕ
// бары (разреженные, H1–H6 между ними). Производные признаки от разреженного prev имеют
// другой масштаб, чем от плотного. Полное выравнивание потребовало бы хранения в датасете
// плотного ряда бара — изменение формата и переобучение (не делаем без бэктест-обоснования).
func forEachWithPrev(data []LabeledBar, fn func(lb *LabeledBar, prev *BarRecord)) {
	if len(data) == 0 {
		return
	}
	sorted := make([]LabeledBar, len(data))
	copy(sorted, data)
	sort.SliceStable(sorted, func(a, b int) bool {
		if sorted[a].Ticker != sorted[b].Ticker {
			return sorted[a].Ticker < sorted[b].Ticker
		}
		return sorted[a].Bar.Time.Before(sorted[b].Bar.Time)
	})
	prevBy := map[string]*BarRecord{}
	for i := range sorted {
		fn(&sorted[i], prevBy[sorted[i].Ticker])
		br := sorted[i].BarRecord
		prevBy[sorted[i].Ticker] = &br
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
	// Признак «предыдущий бар» — та же семантика, что у валидации (forEachWithPrev);
	// в live-prev это соседний бар, см. комментарий к forEachWithPrev про ограничение.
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
	if !m.trained || len(x) == 0 {
		return Prediction{Action: "HOLD"}
	}
	if m.nFeatures > 0 && len(x) > m.nFeatures {
		x = x[:m.nFeatures]
	}
	// Трёхклассовая вероятность: софтмакс по лог-оценкам двух бустеров (buy/sell)
	// и нейтрального hold-базиса 0. Раньше брали сигмоиды каждого бустера и
	// нормировали с клампом ph — при насыщении обеих к 1.0 получалось вырожденное
	// 0.5/0.5/0 и действие выбиралось tie-break'ом (шум в композите движка).
	// Софтмакс по лог-оценкам вырожденности не даёт и корректно выбирает доминирующее
	// направление; работало и на переобученной модели без ретрайна.
	// Прибавляем базовый перехват каждого бустера (см. fitBoost), чтобы общая доля
	// класса (редкие buy/sell) честно учитывалась, а не терялась при насыщении деревьев.
	fb := boostLogit(m.buyTrees, x) + m.buyBase
	fs := boostLogit(m.sellTrees, x) + m.sellBase
	pb, ps, ph := softmax3(fb, fs, 0)
	p := Prob{Buy: pb, Sell: ps, Hold: ph}
	act, ap := "HOLD", ph
	if pb >= ps && pb >= ph && pb >= m.cfg.DecisionThreshold {
		act, ap = "BUY", pb
	} else if ps >= pb && ps >= ph && ps >= m.cfg.DecisionThreshold {
		act, ap = "SELL", ps
	}
	return Prediction{Probs: p, Action: act, ActionProb: ap}
}

// Evaluate (evaluate) — оценка на отложенной выборке: precision/recall/F1 по классам
// buy и sell + матрица ошибок.
func (m *TradingModel) Evaluate(val []LabeledBar) *EvalResult {
	if !m.trained {
		return nil
	}
	res := &EvalResult{N: len(val)}
	_ = m
	// Заполняем матрицу ошибок.
	var tpB, fpB, fnB, tpS, fpS, fnS int
	// Прогнозные классы получаем через Predict; prev — как при обучении (forEachWithPrev),
	// чтобы производные признаки валидации совпадали с тренировочными (а не обнулялись).
	forEachWithPrev(val, func(lb *LabeledBar, prev *BarRecord) {
		x := BuildFeatures(Config{StrategyNames: m.strategyNames()}, lb.BarRecord, prev)
		p := m.Predict(x)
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
	m.LastEval = res
	return res
}

// EvaluateNet — чистая оценка прибыльности (net) на отложенной выборке после
// вычета полных издержек круглой сделки costPct (в % от цены: 2×спред/скольжение
// + 2×комиссия). Для каждого сигнала модели BUY/SELL: если разметка подтверждает
// направление, возврат = достижимый ход (GainPct) минус издержки; если модель
// ошиблась направлением — возврат = −costPct (вошли и вышли впустую, издержки
// списаны). BuyNetPct/SellNetPct — среднее по всем сигналам направления; >0 значит
// сигналы в среднем перекрывают издержки.
func (m *TradingModel) EvaluateNet(val []LabeledBar, costPct float64) *NetEval {
	ne := &NetEval{}
	var bSum, sSum float64
	// prev — как при обучении (forEachWithPrev), а не nil: иначе производные признаки
	// net-метрики не соответствуют ни train, ни live.
	forEachWithPrev(val, func(lb *LabeledBar, prev *BarRecord) {
		x := BuildFeatures(Config{StrategyNames: m.strategyNames()}, lb.BarRecord, prev)
		p := m.Predict(x)
		switch p.Action {
		case "BUY":
			ne.BuyN++
			net := -costPct // неверное направление — теряем минимум издержки
			if lb.Target == TargetBuy {
				net = lb.GainPct - costPct
				if net > 0 {
					ne.BuyHitNet++
				}
			}
			bSum += net
		case "SELL":
			ne.SellN++
			net := -costPct
			if lb.Target == TargetSell {
				net = lb.GainPct - costPct
				if net > 0 {
					ne.SellHitNet++
				}
			}
			sSum += net
		}
	})
	if ne.BuyN > 0 {
		ne.BuyNetPct = bSum / float64(ne.BuyN)
		ne.BuyHitNet = ne.BuyHitNet / float64(ne.BuyN)
	} else {
		ne.BuyHitNet = 0
	}
	if ne.SellN > 0 {
		ne.SellNetPct = sSum / float64(ne.SellN)
		ne.SellHitNet = ne.SellHitNet / float64(ne.SellN)
	} else {
		ne.SellHitNet = 0
	}
	return ne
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
	Cfg       ModelCfg    `json:"cfg"`
	NFeatures int         `json:"nFeatures"`
	Trained   bool        `json:"trained"`
	BuyTrees  []*gbNode   `json:"buyTrees"`
	SellTrees []*gbNode   `json:"sellTrees"`
	BuyBase   float64     `json:"buyBase,omitempty"`  // базовый перехват бустера BUY (обратная совм.: 0 у старых моделей)
	SellBase  float64     `json:"sellBase,omitempty"` // базовый перехват бустера SELL
	LastEval  *EvalResult `json:"lastEval,omitempty"`
}

// SaveModel (save_model) — сохранить модель в JSON.
func (m *TradingModel) SaveModel(path string) error {
	sm := savedModel{
		Cfg: m.cfg, NFeatures: m.nFeatures, Trained: m.trained,
		BuyTrees: m.buyTrees, SellTrees: m.sellTrees,
		BuyBase: m.buyBase, SellBase: m.sellBase, LastEval: m.LastEval,
	}
	b, err := json.Marshal(sm)
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

// LoadModel (load_model) — загрузить модель из JSON.
func (m *TradingModel) LoadModel(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var sm savedModel
	if err := json.Unmarshal(b, &sm); err != nil {
		return err
	}
	m.cfg = sm.Cfg
	m.nFeatures = sm.NFeatures
	m.buyTrees = sm.BuyTrees
	m.sellTrees = sm.SellTrees
	m.buyBase = sm.BuyBase
	m.sellBase = sm.SellBase
	m.trained = sm.Trained
	m.LastEval = sm.LastEval
	return nil
}
