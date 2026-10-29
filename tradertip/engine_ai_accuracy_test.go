package main

// Файл engine_ai_accuracy_test.go — пер-тикерная историческая точность ИИ
// ([T320] пункт 5, уточнение «Сделать» 29.10.2026): множитель размера байпаса
// ∝ точности ИИ по тикеру; нет данных / экстремумы — нейтрально.

import "testing"

func TestAIAccSizeFactor(t *testing.T) {
	t.Parallel()
	cases := []struct {
		acc  float64
		want float64
		why  string
	}{
		{0, 1, "нет данных — без веса"},
		{0.3, 0.5, "ниже монетки — пол 0.5 (гейт отфильтрует вход целиком)"},
		{0.5, 0.5, "монетка — ×50%"},
		{0.6, 0.6, "размер ∝ точности"},
		{0.9, 0.9, "почти полным размером"},
		{1.5, 1, "экстремум зажат в 1"},
	}
	for _, c := range cases {
		if got := aiAccSizeFactor(c.acc); got != c.want {
			t.Fatalf("aiAccSizeFactor(%.2f) = %.2f, ожидалось %.2f (%s)", c.acc, got, c.want, c.why)
		}
	}
}
