package main

import (
	"context"
	"log"
	"path/filepath"
	"time"
	"tradertip/internal/model"
	"tradertip/internal/replay"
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

// archiveLoop — почасовое версионирование изменяемых артефактов в
// data/archive/<имя>/: веса модели сделок, прогноз ИИ2, профиль самонастройки и
// состояние движка. Копия создаётся только при изменении содержимого (по хешу).
// Назначение — «что знала система в момент X» остаётся восстановимым для реплея.
func archiveLoop(ctx context.Context, dataDir, accountPath string) {
	targets := []struct {
		src, kind string
	}{
		{filepath.Join(accountPath, "model.json"), "model"},
		{filepath.Join("ai_strategy_data", "ai2", "predictions.json"), "ai2"},
		{filepath.Join(dataDir, "tune", "tune-live.json"), "tune"},
		{filepath.Join(accountPath, "engine_state.json"), "state"},
	}
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	archive := func() {
		for _, t := range targets {
			_, _ = replay.ArchiveCopy(t.src, filepath.Join(dataDir, "archive", t.kind))
		}
	}
	archive()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			archive()
		}
	}
}
