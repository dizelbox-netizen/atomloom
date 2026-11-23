package model

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
)

// NIn — количество признаков сделки, подаваемых на вход сети:
// nInd значений каждого индикатора-компонента (14) + волатильность + one-hot
// режима (3) + one-hot дня недели (5) + два резервных нулевых входа (schema 2) +
// направление (IsShort) + показатели-фильтры входа (RVOL, имнульс/нож, тренд-фильтр,
// старший ТФ up/down) + контекст защитных отклонений перед входом (пик/нож/прочие)
// + сила каждой стратегии набора (nStrats, 11 свечных + ИИ-модуль + ИИ-прогноз)
// = 34 + nStrats.
const NIn = 14 + 1 + 3 + 5 + 1 + 1 + 1 + 5 + 3 + nStrats

// fanIn скрытого слоя (число нейронов).
const nHidden = 8

// mlp — простая сеть прямого распространения с одним скрытым слоем (tanh)
// и сигмоидным выходом — ожидаемый нормализованный исход сделки в (0,1)
// (ближе к 1 — прибыльнее, к 0 — убыточнее; см. outcomeLabel). Обучение —
// онлайн-стохастический градиентный спуск (backprop) по величине результата.
type mlp struct {
	W1 [nHidden][NIn]float64 // веса вход→скрытый
	B1 [nHidden]float64      // смещения скрытого
	W2 [nHidden]float64      // веса скрытый→выход
	B2 float64               // смещение выхода
}

// modelSeed — фиксированная инициализация MLP. Советчик должен быть
// воспроизводимым: одинаковая история сделок должна давать одинаковую модель,
// а тесты не должны зависеть от глобального состояния math/rand.
const modelSeed = 20260911

// newMLP инициализирует веса малыми случайными значениями (Xavier-подобно).
func newMLP() *mlp {
	m := &mlp{}
	rng := rand.New(rand.NewSource(modelSeed))
	fan := float64(NIn)
	for i := 0; i < nHidden; i++ {
		for j := 0; j < NIn; j++ {
			m.W1[i][j] = (rng.Float64()*2 - 1) / math.Sqrt(fan)
		}
		m.B1[i] = (rng.Float64()*2 - 1) / math.Sqrt(fan)
		m.W2[i] = (rng.Float64()*2 - 1) / math.Sqrt(float64(nHidden))
	}
	return m
}

func tanh(x float64) float64 { return math.Tanh(x) }

// predict возвращает ожидаемый нормализованный исход сделки для признаков x.
func (m *mlp) predict(x [NIn]float64) float64 {
	_, o := m.forward(x)
	return o
}

// forward считает скрытый слой и выходное значение (ожидаемый исход).
func (m *mlp) forward(x [NIn]float64) (h [nHidden]float64, out float64) {
	for i := 0; i < nHidden; i++ {
		z := m.B1[i]
		for j := 0; j < NIn; j++ {
			z += m.W1[i][j] * x[j]
		}
		h[i] = tanh(z)
	}
	z := m.B2
	for i := 0; i < nHidden; i++ {
		z += m.W2[i] * h[i]
	}
	out = 1 / (1 + math.Exp(-z))
	return
}

// trainOne — один шаг SGD для образца (x, label∈{0,1}) с шагом lr.
// Веса скрытого и выходного слоёв дополнительно подтягиваются к нулю множителем
// (1 − lr·wd) — лёгкая L2-регуляризация. При 41 признаке и сравнительно малом числе
// сделок сеть легко переобучается; затухание весов сглаживает прогноз между похожими
// сетапами, чтобы в-реальном-времени совет был устойчивым, а не шумом на отдельные сделки.
func (m *mlp) trainOne(x [NIn]float64, label float64, lr float64) {
	h, out := m.forward(x)
	// Градиент бинарной кросс-энтропии по логиту: out - label.
	deltaOut := out - label

	// Скрытый слой: производная tanh = 1 - h².
	var dH [nHidden]float64
	for i := 0; i < nHidden; i++ {
		dH[i] = m.W2[i] * deltaOut * (1 - h[i]*h[i])
	}

	// Обновляем W2 (с затуханием весов), B2.
	for i := 0; i < nHidden; i++ {
		m.W2[i] = m.W2[i]*(1-lr*wd) - lr*deltaOut*h[i]
	}
	m.B2 -= lr * deltaOut

	// Обновляем W1 (с затуханием весов), B1.
	for i := 0; i < nHidden; i++ {
		for j := 0; j < NIn; j++ {
			m.W1[i][j] = m.W1[i][j]*(1-lr*wd) - lr*dH[i]*x[j]
		}
		m.B1[i] -= lr * dH[i]
	}
}

// serialize в JSON-виде (для сохранения модели на диск).
func (m *mlp) marshal() ([]byte, error) {
	return json.Marshal(struct {
		W1 [nHidden][NIn]float64 `json:"w1"`
		B1 [nHidden]float64      `json:"b1"`
		W2 [nHidden]float64      `json:"w2"`
		B2 float64               `json:"b2"`
	}{m.W1, m.B1, m.W2, m.B2})
}

// unmarshal validates the complete architecture before replacing any weights.
// JSON decoding into arrays alone silently pads truncated layers with zeroes.
func (m *mlp) unmarshal(data []byte) error {
	var probe struct {
		W1 [][]float64 `json:"w1"`
		B1 []float64   `json:"b1"`
		W2 []float64   `json:"w2"`
		B2 *float64    `json:"b2"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return err
	}
	if len(probe.W1) != nHidden || len(probe.B1) != nHidden || len(probe.W2) != nHidden || probe.B2 == nil {
		return fmt.Errorf("incomplete or incompatible network layers")
	}
	var next mlp
	for i, row := range probe.W1 {
		if len(row) != NIn {
			return fmt.Errorf("incompatible input dimension: %d, expected %d", len(row), NIn)
		}
		copy(next.W1[i][:], row)
	}
	copy(next.B1[:], probe.B1)
	copy(next.W2[:], probe.W2)
	next.B2 = *probe.B2
	*m = next
	return nil
}
