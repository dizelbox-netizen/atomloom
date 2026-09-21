package main

import (
	"context"
	"log"
	"time"
	"tradertip/internal/model"
	"tradertip/internal/trades"
)

// Файл main_loops.go — фоновый цикл самообучения модели сделок: периодическое
// переучивание на всей истории закрытых сделок.

// learnLoop — фоновая дообучение самообучаемого анализатора на всей истории
// закрытых сделок: периодически перечитывает хранилище и переучивает модель
// (статистику и нейросеть), чтобы рекомендации учитывали весь накопленный опыт.
func learnLoop(ctx context.Context, ts *trades.Store, an *model.Analyzer) {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	if all, err := ts.All(); err == nil && len(all) > 0 {
		an.Rebuild(all)
		log.Printf("[model] первичное обучение на %d сделках", len(all))
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			all, err := ts.All()
			if err != nil {
				log.Printf("[model] чтение сделок: %v", err)
				continue
			}
			if len(all) == 0 {
				continue
			}
			an.Rebuild(all)
		}
	}
}
