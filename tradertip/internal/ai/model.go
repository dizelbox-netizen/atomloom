package ai

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os"
	"sort"
	"strings"
	"time"
)

// GateWeights — веса одного направления LSTM: input, forget, candidate, output.
type GateWeights struct {
	W [4][][]float64 `json:"w"`
	U [4][][]float64 `json:"u"`
	B [4][]float64   `json:"b"`
}

// LSTMModel — двунаправленная LSTM с mean-pooling и двумя полносвязными слоями.
// Реализация на чистом Go выбрана, чтобы советник работал без Python/PyTorch.
type LSTMModel struct {
	InputSize     int    `json:"input_size"`
	HiddenSize    int    `json:"hidden_size"`
	DenseSize     int    `json:"dense_size"`
	FeatureSchema string `json:"feature_schema"`

	Fwd GateWeights `json:"forward"`
	Bwd GateWeights `json:"backward"`

	Dense1W [][]float64 `json:"dense1_w"`
	Dense1B []float64   `json:"dense1_b"`
	Dense2W [][]float64 `json:"dense2_w"`
	Dense2B []float64   `json:"dense2_b"`

	AvgProfit [3]float64 `json:"avg_profit"`
	TrainedAt time.Time  `json:"trained_at"`
}

// lstmCell — значения шага, необходимые для backprop через время.
type lstmCell struct {
	x      []float64
	hPrev  []float64
	cPrev  []float64
	gates  [4][]float64
	c      []float64
	h      []float64
	cTanh  []float64
	dhNext []float64
	dcNext []float64
}

// NewLSTMModel создаёт сеть с фиксированным seed — обучение воспроизводимо.
func NewLSTMModel(input, hidden, dense int, seed int64) *LSTMModel {
	rng := rngFromSeed(seed)
	m := &LSTMModel{InputSize: input, HiddenSize: hidden, DenseSize: dense, FeatureSchema: FeatureSchemaVersion()}
	initGate := func() GateWeights {
		var g GateWeights
		for gi := 0; gi < 4; gi++ {
			g.W[gi] = randMatrix(rng, hidden, input)
			g.U[gi] = randMatrix(rng, hidden, hidden)
			g.B[gi] = randVector(rng, hidden)
		}
		// Забывающий гейт стартует ближе к 1 — сеть не забывает начало окна.
		for i := range g.B[1] {
			g.B[1][i] = 1
		}
		return g
	}
	m.Fwd = initGate()
	m.Bwd = initGate()
	m.Dense1W = randMatrix(rng, dense, 2*hidden)
	m.Dense1B = randVector(rng, dense)
	m.Dense2W = randMatrix(rng, 3, dense)
	m.Dense2B = randVector(rng, 3)
	return m
}

func randMatrix(rng *rand.Rand, rows, cols int) [][]float64 {
	out := make([][]float64, rows)
	fan := math.Sqrt(float64(cols))
	for i := range out {
		out[i] = make([]float64, cols)
		for j := range out[i] {
			out[i][j] = (rng.Float64()*2 - 1) / fan
		}
	}
	return out
}

func randVector(rng *rand.Rand, n int) []float64 {
	out := make([]float64, n)
	fan := math.Sqrt(float64(n))
	for i := range out {
		out[i] = (rng.Float64()*2 - 1) / fan
	}
	return out
}

// lstmForward выполняет проход LSTM по последовательности в выбранном направлении.
func lstmForward(X [][]float64, g GateWeights, reverse bool) []lstmCell {
	cells := make([]lstmCell, len(X))
	var h, c []float64
	if reverse {
		for t := len(X) - 1; t >= 0; t-- {
			cell := lstmStep(X[t], h, c, g)
			cells[t] = cell
			h, c = cell.h, cell.c
		}
		return cells
	}
	for t := 0; t < len(X); t++ {
		cell := lstmStep(X[t], h, c, g)
		cells[t] = cell
		h, c = cell.h, cell.c
	}
	return cells
}

// lstmStep считает input/forget/candidate/output гейты одного шага.
func lstmStep(x, hPrev, cPrev []float64, g GateWeights) lstmCell {
	H := len(g.B[0])
	cell := lstmCell{
		x:     append([]float64(nil), x...),
		hPrev: append([]float64(nil), hPrev...),
		cPrev: append([]float64(nil), cPrev...),
	}
	for gi := 0; gi < 4; gi++ {
		cell.gates[gi] = append([]float64(nil), g.B[gi]...)
	}
	for gi := 0; gi < 4; gi++ {
		for i := 0; i < H; i++ {
			z := cell.gates[gi][i]
			for j, v := range x {
				z += g.W[gi][i][j] * v
			}
			for j, v := range hPrev {
				z += g.U[gi][i][j] * v
			}
			cell.gates[gi][i] = z
		}
	}
	for i := 0; i < H; i++ {
		cell.gates[0][i] = sigmoid(cell.gates[0][i])
		cell.gates[1][i] = sigmoid(cell.gates[1][i])
		cell.gates[2][i] = tanh(cell.gates[2][i])
		cell.gates[3][i] = sigmoid(cell.gates[3][i])
	}
	cell.c = make([]float64, H)
	cell.cTanh = make([]float64, H)
	cell.h = make([]float64, H)
	for i := 0; i < H; i++ {
		cp := 0.0
		if len(cPrev) > 0 {
			cp = cPrev[i]
		}
		cell.c[i] = cell.gates[1][i]*cp + cell.gates[0][i]*cell.gates[2][i]
		cell.cTanh[i] = tanh(cell.c[i])
		cell.h[i] = cell.gates[3][i] * cell.cTanh[i]
	}
	return cell
}

// forwardInternal возвращает вероятности и внутренние значения для обучения.
func (m *LSTMModel) forwardInternal(X [][]float64) ([]float64, []lstmCell, []lstmCell, []float64, []float64) {
	fwd := lstmForward(X, m.Fwd, false)
	bwd := lstmForward(X, m.Bwd, true)
	pool := make([]float64, 2*m.HiddenSize)
	for t := 0; t < len(X); t++ {
		for i := 0; i < m.HiddenSize; i++ {
			pool[i] += fwd[t].h[i]
			pool[m.HiddenSize+i] += bwd[t].h[i]
		}
	}
	inv := 1 / float64(len(X))
	for i := range pool {
		pool[i] *= inv
	}
	hidden1 := make([]float64, m.DenseSize)
	for i := 0; i < m.DenseSize; i++ {
		z := m.Dense1B[i]
		for j, v := range pool {
			z += m.Dense1W[i][j] * v
		}
		hidden1[i] = relu(z)
	}
	logits := make([]float64, 3)
	for i := 0; i < 3; i++ {
		z := m.Dense2B[i]
		for j, v := range hidden1 {
			z += m.Dense2W[i][j] * v
		}
		logits[i] = z
	}
	return softmax(logits), fwd, bwd, pool, hidden1
}

// Predict классифицирует окно признаков K×F (от старого к новому).
func (m *LSTMModel) Predict(X [][]float64) []float64 {
	if len(X) == 0 || len(X[0]) != m.InputSize {
		return []float64{1.0 / 3, 1.0 / 3, 1.0 / 3}
	}
	p, _, _, _, _ := m.forwardInternal(X)
	return p
}

// sampleMetrics считает взвешенный loss, accuracy и F1 по классам.
func sampleMetrics(m *LSTMModel, samples []Sample) (float64, float64, [3]float64) {
	var f1 [3]float64
	if len(samples) == 0 {
		return 0, 0, f1
	}
	var tp, fp, fn [3]int
	var lossSum float64
	correct := 0
	for _, s := range samples {
		p := m.Predict(s.X)
		e := p[s.Y]
		if e < 1e-12 {
			e = 1e-12
		}
		lossSum += -math.Log(e) * s.Weight
		arg := 0
		for i, v := range p {
			if v > p[arg] {
				arg = i
			}
		}
		if arg == s.Y {
			correct++
			tp[s.Y]++
		} else {
			fp[arg]++
			fn[s.Y]++
		}
	}
	loss := lossSum / float64(len(samples))
	acc := float64(correct) / float64(len(samples))
	for i := 0; i < 3; i++ {
		den := float64(2*tp[i] + fp[i] + fn[i])
		if den > 0 {
			f1[i] = 2 * float64(tp[i]) / den
		}
	}
	return loss, acc, f1
}

// chronologicalSplit делит samples по времени и добавляет embargo: метки обучения
// используют future window, поэтому training может заканчиваться только раньше старта
// первого validation-окна на величину этого горизонта. Без embargo соседние
// 60-барные окна дают утечку между train и validation.
func chronologicalSplit(samples []Sample, cfg Config) ([]Sample, []Sample) {
	split := int(float64(len(samples)) * 0.8)
	if split <= 0 {
		split = len(samples) - 1
	}
	valid := samples[split:]
	horizon := time.Duration(cfg.FutureWindow*cfg.CandleInterval) * time.Minute
	cutoff := valid[0].Start.Add(-horizon)
	for split > 0 && samples[split-1].End.After(cutoff) {
		split--
	}
	if split <= 0 {
		return nil, nil
	}
	return samples[:split], valid
}

// Train обучает сеть по хронологии без перемешивания дней, с ранней остановкой
// на последних 20% хронологической выборки.
func (m *LSTMModel) Train(samples []Sample, cfg Config, seed int64) TrainMetrics {
	if len(samples) < 10 || len(samples[0].X) == 0 {
		return TrainMetrics{Samples: len(samples)}
	}
	train, valid := chronologicalSplit(samples, cfg)
	if len(train) == 0 || len(valid) == 0 {
		return TrainMetrics{Samples: len(samples)}
	}
	weights := classWeights(train)
	// Состав всей обучающей выборки по классам — для панели «на чём обучен блок».
	var classCounts [3]int
	for _, s := range samples {
		if s.Y >= 0 && s.Y < 3 {
			classCounts[s.Y]++
		}
	}
	// Средняя потенциальная прибыль нужна только для UI-оценки expected_profit.
	// Считаем ее по train-выборке: использование валидации/теста здесь дало бы
	// мета-утечку будущих исходов в метаданные модели.
	m.AvgProfit = [3]float64{}
	var profitSums [3]float64
	var profitCounts [3]int
	for _, sample := range train {
		if sample.Y >= 0 && sample.Y < 3 {
			profitSums[sample.Y] += sample.Profit
			profitCounts[sample.Y]++
		}
	}
	// HOLD не имеет транзакционного expected profit; храним оценку только для действий.
	for i := 0; i < 3; i++ {
		if i != int(LabelHold) && profitCounts[i] > 0 {
			m.AvgProfit[i] = profitSums[i] / float64(profitCounts[i])
		}
	}
	bestLoss := math.Inf(1)
	patience := 0
	var best *LSTMModel
	var result, bestResult TrainMetrics
	for epoch := 1; epoch <= cfg.Epochs; epoch++ {
		lossSum := 0.0
		correct := 0
		for _, s := range train {
			p := m.trainSample(s, weights[s.Y], cfg.LearningRate)
			lossSum += -math.Log(max(1e-12, p[s.Y])) * s.Weight
			arg := 0
			for i, v := range p {
				if v > p[arg] {
					arg = i
				}
			}
			if arg == s.Y {
				correct++
			}
		}
		vloss, vacc, vf1 := sampleMetrics(m, valid)
		result = TrainMetrics{
			Epoch:         epoch,
			TrainLoss:     lossSum / float64(len(train)),
			TrainAccuracy: float64(correct) / float64(len(train)),
			ValidLoss:     vloss,
			ValidAccuracy: vacc,
			ValidF1:       vf1,
			Samples:       len(samples),
			TrainSamples:  len(train),
			ValidSamples:  len(valid),
			ClassBuy:      classCounts[LabelBuy],
			ClassSell:     classCounts[LabelSell],
			ClassHold:     classCounts[LabelHold],
			FinishedAt:    time.Now().UTC(),
		}
		if vloss < bestLoss-1e-7 {
			bestLoss, patience = vloss, 0
			bestResult = result
			best = m.clone()
		} else {
			patience++
			if patience >= cfg.EarlyStopping {
				break
			}
		}
	}
	if best != nil {
		*m = *best
		result = bestResult
	}
	m.TrainedAt = time.Now().UTC()
	return result
}

// trainSample выполняет обратное распространение и SGD по одному окну.
func (m *LSTMModel) trainSample(s Sample, weight, lr float64) []float64 {
	probs, fwd, bwd, pool, hidden1 := m.forwardInternal(s.X)
	dLogits := make([]float64, 3)
	for i, p := range probs {
		dLogits[i] = weight * p
	}
	dLogits[s.Y] -= weight

	dHidden := make([]float64, m.DenseSize)
	for i := 0; i < m.DenseSize; i++ {
		for j := 0; j < 3; j++ {
			dHidden[i] += m.Dense2W[j][i] * dLogits[j]
		}
	}
	for j := 0; j < 3; j++ {
		for i := 0; i < m.DenseSize; i++ {
			m.Dense2W[j][i] -= lr * dLogits[j] * hidden1[i]
		}
		m.Dense2B[j] -= lr * dLogits[j]
	}
	for i := 0; i < m.DenseSize; i++ {
		if hidden1[i] <= 0 {
			dHidden[i] = 0
		}
	}
	dPool := make([]float64, 2*m.HiddenSize)
	// Сначала собираем полный градиент по pre-update весам, затем применяем SGD.
	for i := 0; i < m.DenseSize; i++ {
		if hidden1[i] <= 0 {
			continue
		}
		for j := range dPool {
			dPool[j] += m.Dense1W[i][j] * dHidden[i]
		}
	}
	for i := 0; i < m.DenseSize; i++ {
		if hidden1[i] <= 0 {
			continue
		}
		for j := range dPool {
			m.Dense1W[i][j] -= lr * dHidden[i] * pool[j]
		}
		m.Dense1B[i] -= lr * dHidden[i]
	}

	T := float64(len(s.X))
	dHfwd := make([]float64, m.HiddenSize)
	for i := 0; i < m.HiddenSize; i++ {
		dHfwd[i] = dPool[i] / T
	}
	m.bptt(s.X, fwd, m.Fwd, dHfwd, lr, false)
	dHbwd := make([]float64, m.HiddenSize)
	for i := 0; i < m.HiddenSize; i++ {
		dHbwd[i] = dPool[m.HiddenSize+i] / T
	}
	m.bptt(s.X, bwd, m.Bwd, dHbwd, lr, true)
	return probs
}

// bptt обновляет веса одной ветки LSTM. reverse=false — прямая, true — обратная.
func (m *LSTMModel) bptt(X [][]float64, cells []lstmCell, g GateWeights, dh0 []float64, lr float64, reverse bool) {
	H := m.HiddenSize
	var dW, dU [4][][]float64
	var dB [4][]float64
	for gi := 0; gi < 4; gi++ {
		dW[gi] = zeros2(g.W[gi])
		dU[gi] = zeros2(g.U[gi])
		dB[gi] = make([]float64, H)
	}
	dcNext := make([]float64, H)
	dhNext := make([]float64, H)
	// Backprop всегда идёт против направления вычислений скрытого состояния:
	// forward-ветка — от последнего шага к первому, reverse-ветка — от первого к последнему.
	start, end, step := len(X)-1, -1, -1
	if reverse {
		start, end, step = 0, len(X), 1
	}
	for t := start; t != end; t += step {
		cell := cells[t]
		dh := make([]float64, H)
		dc := make([]float64, H)
		for i := 0; i < H; i++ {
			// Mean-pooling даёт прямой градиент на КАЖДОМ шаге, а не только на последнем.
			dh[i] = dh0[i] + dhNext[i]
			dc[i] = dh[i]*cell.gates[3][i]*(1-cell.cTanh[i]*cell.cTanh[i]) + dcNext[i]
		}
		var di, df, dg, doo []float64
		for i := 0; i < H; i++ {
			cp := 0.0
			if len(cell.cPrev) > 0 {
				cp = cell.cPrev[i]
			}
			di = append(di, dc[i]*cell.gates[2][i]*cell.gates[0][i]*(1-cell.gates[0][i]))
			df = append(df, dc[i]*cp*cell.gates[1][i]*(1-cell.gates[1][i]))
			dg = append(dg, dc[i]*cell.gates[0][i]*(1-cell.gates[2][i]*cell.gates[2][i]))
			doo = append(doo, dh[i]*cell.cTanh[i]*cell.gates[3][i]*(1-cell.gates[3][i]))
		}
		nextDH := make([]float64, H)
		deltas := [4][]float64{di, df, dg, doo}
		for gi := 0; gi < 4; gi++ {
			for i := 0; i < H; i++ {
				for j := 0; j < m.InputSize; j++ {
					dW[gi][i][j] += deltas[gi][i] * cell.x[j]
				}
				dB[gi][i] += deltas[gi][i]
				for j := 0; j < H; j++ {
					if len(cell.hPrev) > 0 {
						dU[gi][i][j] += deltas[gi][i] * cell.hPrev[j]
						nextDH[j] += g.U[gi][i][j] * deltas[gi][i]
					}
				}
			}
		}
		for i := 0; i < H; i++ {
			dcNext[i] = dc[i] * cell.gates[1][i]
		}
		dhNext = nextDH
	}
	for gi := 0; gi < 4; gi++ {
		applySGD(g.W[gi], dW[gi], lr)
		applySGD(g.U[gi], dU[gi], lr)
		for i, d := range dB[gi] {
			g.B[gi][i] -= lr * d
		}
	}
}

// Save пишет модель в читаемый JSON-файл.
func (m *LSTMModel) Save(path string) error {
	return writeFileAtomic(path, mustJSON(m))
}

// LoadLSTMModel читает и проверяет модель.
func LoadLSTMModel(path string) (*LSTMModel, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m LSTMModel
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if m.FeatureSchema != FeatureSchemaVersion() {
		return nil, fmt.Errorf("ai: несовместимая схема признаков %q, ожидалась %q", m.FeatureSchema, FeatureSchemaVersion())
	}
	if err := m.validate(); err != nil {
		return nil, fmt.Errorf("ai: повреждённая модель %s: %w", path, err)
	}
	return &m, nil
}

// validate проверяет все размерности матриц. Это защищает inference от паники
// на частично повреждённом или hand-edited JSON.
func (m *LSTMModel) validate() error {
	if m.InputSize <= 0 || m.HiddenSize <= 0 || m.DenseSize <= 0 {
		return fmt.Errorf("некорректные размерности input=%d hidden=%d dense=%d", m.InputSize, m.HiddenSize, m.DenseSize)
	}
	checkGate := func(name string, g GateWeights) error {
		for gi, gateName := range []string{"input", "forget", "candidate", "output"} {
			if len(g.W[gi]) != m.HiddenSize {
				return fmt.Errorf("%s.%s: строк W=%d, ожидалось %d", name, gateName, len(g.W[gi]), m.HiddenSize)
			}
			for i, row := range g.W[gi] {
				if len(row) != m.InputSize {
					return fmt.Errorf("%s.%s.W[%d]: %d колонок, ожидалось %d", name, gateName, i, len(row), m.InputSize)
				}
			}
			if len(g.U[gi]) != m.HiddenSize {
				return fmt.Errorf("%s.%s: строк U=%d, ожидалось %d", name, gateName, len(g.U[gi]), m.HiddenSize)
			}
			for i, row := range g.U[gi] {
				if len(row) != m.HiddenSize {
					return fmt.Errorf("%s.%s.U[%d]: %d колонок, ожидалось %d", name, gateName, i, len(row), m.HiddenSize)
				}
			}
			if len(g.B[gi]) != m.HiddenSize {
				return fmt.Errorf("%s.%s: длина B=%d, ожидалось %d", name, gateName, len(g.B[gi]), m.HiddenSize)
			}
		}
		return nil
	}
	if err := checkGate("forward", m.Fwd); err != nil {
		return err
	}
	if err := checkGate("backward", m.Bwd); err != nil {
		return err
	}
	if len(m.Dense1W) != m.DenseSize || len(m.Dense1B) != m.DenseSize {
		return fmt.Errorf("dense1: ожидалось %d нейронов", m.DenseSize)
	}
	for i, row := range m.Dense1W {
		if len(row) != 2*m.HiddenSize {
			return fmt.Errorf("dense1.W[%d]: %d колонок, ожидалось %d", i, len(row), 2*m.HiddenSize)
		}
	}
	if len(m.Dense2W) != 3 || len(m.Dense2B) != 3 {
		return fmt.Errorf("dense2: ожидалось 3 класса")
	}
	for i, row := range m.Dense2W {
		if len(row) != m.DenseSize {
			return fmt.Errorf("dense2.W[%d]: %d колонок, ожидалось %d", i, len(row), m.DenseSize)
		}
	}
	return nil
}

// FeatureSchemaVersion — устойчивая версия набора признаков. Порядок и смысл
// значений важен так же, как размерность: старая модель с тем же числом входов,
// но другим вектором, должна быть сброшена, а не использована.
func FeatureSchemaVersion() string {
	return "v1:" + strings.Join(FeatureNames(), "|")
}

func zeros2(src [][]float64) [][]float64 {
	out := make([][]float64, len(src))
	for i := range src {
		out[i] = make([]float64, len(src[i]))
	}
	return out
}

func applySGD(dst, grad [][]float64, lr float64) {
	for i := range dst {
		for j := range dst[i] {
			dst[i][j] -= lr * grad[i][j]
		}
	}
}

func tanh(x float64) float64 { return math.Tanh(x) }

func relu(x float64) float64 {
	if x < 0 {
		return 0
	}
	return x
}

func sortSamplesChronologically(samples []Sample) {
	sort.SliceStable(samples, func(i, j int) bool { return samples[i].End.Before(samples[j].End) })
}

// clone делает копию модели, чтобы обучение шло на отдельном объекте и
// inference в живом цикле не читал одновременно изменяемые веса. Ручная копия
// значительно быстрее JSON-сериализации на каждом успешном шаге обучения.
func (m *LSTMModel) clone() *LSTMModel {
	out := &LSTMModel{
		InputSize:     m.InputSize,
		HiddenSize:    m.HiddenSize,
		DenseSize:     m.DenseSize,
		FeatureSchema: m.FeatureSchema,
		AvgProfit:     m.AvgProfit,
		TrainedAt:     m.TrainedAt,
	}
	out.Fwd = copyGateWeights(m.Fwd)
	out.Bwd = copyGateWeights(m.Bwd)
	out.Dense1W = copyMatrix(m.Dense1W)
	out.Dense1B = copyVector(m.Dense1B)
	out.Dense2W = copyMatrix(m.Dense2W)
	out.Dense2B = copyVector(m.Dense2B)
	return out
}

func copyGateWeights(g GateWeights) GateWeights {
	var out GateWeights
	for gi := 0; gi < len(g.W); gi++ {
		out.W[gi] = copyMatrix(g.W[gi])
		out.U[gi] = copyMatrix(g.U[gi])
		out.B[gi] = copyVector(g.B[gi])
	}
	return out
}

func copyMatrix(src [][]float64) [][]float64 {
	if src == nil {
		return nil
	}
	out := make([][]float64, len(src))
	for i, row := range src {
		out[i] = copyVector(row)
	}
	return out
}

func copyVector(src []float64) []float64 {
	if src == nil {
		return nil
	}
	out := make([]float64, len(src))
	copy(out, src)
	return out
}
