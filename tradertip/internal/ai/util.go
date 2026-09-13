package ai

import (
	"bytes"
	"encoding/json"
	"math"
	"math/rand"
	"os"
	"path/filepath"
)

// mustJSON сериализует значение в компактный JSON. Ошибка невозможна для
// типов модуля; паника здесь будет означать ошибку кодирования структуры.
func mustJSON(v any) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		panic("ai: json encode: " + err.Error())
	}
	return buf.Bytes()
}

// writeFileAtomic пишет файл через временный файл и rename, чтобы читатель
// не увидел частичный JSON при обрыве процесса.
func writeFileAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

// softmax считает численно устойчивый softmax.
func softmax(x []float64) []float64 {
	out := make([]float64, len(x))
	max := x[0]
	for _, v := range x[1:] {
		if v > max {
			max = v
		}
	}
	sum := 0.0
	for i, v := range x {
		e := exp(v - max)
		out[i] = e
		sum += e
	}
	if sum == 0 {
		for i := range out {
			out[i] = 1 / float64(len(out))
		}
		return out
	}
	for i := range out {
		out[i] /= sum
	}
	return out
}

func sigmoid(x float64) float64 { return 1 / (1 + exp(-x)) }

func exp(x float64) float64 {
	if x > 700 {
		return 1e308
	}
	if x < -700 {
		return 1e-308
	}
	return math.Exp(x)
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func safeDiv(a, b float64) float64 {
	if b == 0 {
		return 0
	}
	return a / b
}

func nanTo(v, fallback float64) float64 {
	if v != v {
		return fallback
	}
	return v
}

// rngFromSeed создаёт локальный генератор для воспроизводимого обучения.
func rngFromSeed(seed int64) *rand.Rand { return rand.New(rand.NewSource(seed)) }
