// Небольшая нейросеть (MLP) оценки эффективности новостных рекомендаций. Один
// скрытый слой (tanh), сигмоидный выход → вероятность «рекомендация по новостному
// фону ведёт к прибыльной сделке». Обучение — онлайн-SGD (backprop) на каждом
// закрытом результате, без внешних зависимостей, чистый Go — по образцу
// внутренней сети анализатора сделок (internal/model).
package news

import (
	"encoding/json"
	"math"
	"math/rand"
)

// Размерности сети: признаки новостного фона на момент сделки.
const (
	NNewsIn    = 4 // число признаков новостного фона
	newsHidden = 8 // fanIn скрытого слоя (число нейронов)
)

// newsMLP — сеть прямого распространения с одним скрытым слоем.
type newsMLP struct {
	W1 [newsHidden][NNewsIn]float64 // веса вход→скрытый
	B1 [newsHidden]float64          // смещения скрытого
	W2 [newsHidden]float64          // веса скрытый→выход
	B2 float64                      // смещение выхода
}

// newsSeed делает инициализацию новостной сети воспроизводимой: одинаковые данные
// должны давать одинаковые веса, а анализ — не зависеть от случайного старта.
const newsSeed = 20260911

// newNewsMLP создаёт сеть с Xavier-подобной инициализацией.
func newNewsMLP() *newsMLP {
	m := &newsMLP{}
	rng := rand.New(rand.NewSource(newsSeed))
	scale1 := 1 / math.Sqrt(NNewsIn)
	for i := range m.W1 {
		for j := range m.W1[i] {
			m.W1[i][j] = (rng.Float64()*2 - 1) * scale1
		}
		m.B1[i] = (rng.Float64()*2 - 1) * scale1
	}
	scale2 := 1 / math.Sqrt(newsHidden)
	for i := range m.W2 {
		m.W2[i] = (rng.Float64()*2 - 1) * scale2
	}
	m.B2 = (rng.Float64()*2 - 1) * scale2
	return m
}

func tanh(x float64) float64 { return math.Tanh(x) }

// predict — прямое распространение: sigmoid-вероятность прибыльного исхода.
func (m *newsMLP) predict(x [NNewsIn]float64) float64 {
	_, out := m.forward(x)
	return out
}

// forward вычисляет скрытый слой и выход; возвращает и то, и другое.
func (m *newsMLP) forward(x [NNewsIn]float64) ([newsHidden]float64, float64) {
	var h [newsHidden]float64
	for i := 0; i < newsHidden; i++ {
		s := m.B1[i]
		for j := 0; j < NNewsIn; j++ {
			s += m.W1[i][j] * x[j]
		}
		h[i] = tanh(s)
	}
	o := m.B2
	for i := 0; i < newsHidden; i++ {
		o += m.W2[i] * h[i]
	}
	return h, 1 / (1 + math.Exp(-o)) // сигмоид
}

// trainOne — один шаг SGD (binary cross-entropy, backprop).
func (m *newsMLP) trainOne(x [NNewsIn]float64, label, lr float64) {
	h, out := m.forward(x)
	dOut := out - label
	for i := 0; i < newsHidden; i++ {
		dh := m.W2[i] * dOut * (1 - h[i]*h[i])
		for j := 0; j < NNewsIn; j++ {
			m.W1[i][j] -= lr * dh * x[j]
		}
		m.B1[i] -= lr * dh
		m.W2[i] -= lr * dOut * h[i]
	}
	m.B2 -= lr * dOut
}

// marshal сериализует веса сети (для сохранения в net.json).
func (m *newsMLP) marshal() ([]byte, error) {
	return json.Marshal(struct {
		W1 [newsHidden][NNewsIn]float64 `json:"w1"`
		B1 [newsHidden]float64          `json:"b1"`
		W2 [newsHidden]float64          `json:"w2"`
		B2 float64                      `json:"b2"`
	}{m.W1, m.B1, m.W2, m.B2})
}

// unmarshal восстанавливает веса сети из байтов.
func (m *newsMLP) unmarshal(data []byte) error {
	return json.Unmarshal(data, m)
}
