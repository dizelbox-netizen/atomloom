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
	if ts == nil || an == nil {
		return
	}
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	rebuild := func() {
		if ctx.Err() != nil {
			return
		}
		all, err := ts.All()
		if err != nil {
			log.Print("[model] исследовательская история недоступна; повтор через 5 минут")
			return
		}
		an.Rebuild(all)
		info := an.Info(nil)
		log.Printf("[model] исследовательское обучение: допущено %d из %d записей, schema %d; торговая версия не изменена", info.Trades, len(all), info.FeatureSchemaVersion)
	}
	rebuild()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			rebuild()
		case <-an.RebuildRequests():
			rebuild()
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
