// Пакет main программы text2image: генерация изображения по текстовому описанию.
// Генератор закрыт за интерфейсом Generator, реализаций две — «local» (внешний бинарь
// stable-diffusion.cpp) и «demo» (процедурная заглушка на чистом Go, работает без модели).
package main

import (
	"context"
	"fmt"
)

// Prompt — параметры генерации одного изображения.
type Prompt struct {
	// Text — текстовое описание того, что нужно нарисовать.
	Text string
	// Neg — негативный промпт: чего быть не должно (пустая строка — не используется).
	Neg string

	// W, H — размер выходного изображения в пикселях.
	W, H int
	// Steps — число шагов диффузии (больше — дольше и детальнее).
	Steps int
	// Seed — зерно случайности; значение < 0 означает случайный seed.
	Seed int
	// Cfg — сила следования промпту (cfg-scale).
	Cfg float64
	// Sampler — имя сэмплера в stable-diffusion.cpp (e.g. "euler_a").
	Sampler string
}

// Generator создаёт изображение по описанию и сохраняет его в outPath.
type Generator interface {
	// Generate рисует картинку по p, записывает PNG в outPath и возвращает путь.
	// Сообщения о ходе работы (например прогресс диффузии) пишутся в консоль.
	Generate(ctx context.Context, p Prompt, outPath string) (string, error)
}

// Backend — имя реализации генератора (буквальное значение флага --backend).
type Backend string

const (
	// BackendAuto сам выбирает реализацию: local если задана модель, иначе demo.
	BackendAuto Backend = "auto"
	// BackendLocal запускает локальный Stable Diffusion (внешний бинарь).
	BackendLocal Backend = "local"
	// BackendDemo рисует процедурную заглушку — без модели, для быстрой проверки.
	BackendDemo Backend = "demo"
)

// New собирает генератор по имени бэкенда. auto требует модель и бинарь; local —
// те же требования, но явные; demo работает всегда, без внешних зависимостей.
// Возвращает понятную ошибку, если запрошенный бэкенд недоступен.
func New(be Backend, model, sdBinary string) (Generator, error) {
	switch be {
	case BackendDemo:
		return &demoGenerator{}, nil
	case BackendLocal:
		if model == "" {
			return nil, fmt.Errorf("для бэкенда local нужен путь к модели: укажите --model (GGUF, см. README)")
		}
		return newLocalGenerator(model, sdBinary), nil
	case BackendAuto:
		if model != "" {
			// Модель задана — считаем, что пользователь хочет локальный SD.
			return newLocalGenerator(model, sdBinary), nil
		}
		// Нет модели — работаем в демо-режиме и подсказываем, как включить SD.
		fmt.Println("⚠️  Модель Stable Diffusion не найдена (нет --model) — используем демо-заглушку demo.")
		fmt.Println("   Чтобы включить локальный SD: скачайте GGUF-модель и передайте --model <путь>.")
		return &demoGenerator{}, nil
	default:
		return nil, fmt.Errorf("неизвестный бэкенд %q (допустимо: auto, local, demo)", be)
	}
}
