package main

import (
	"context"
	"log"
	"net/http"
	"time"
	"tradertip/internal/model"
	"tradertip/internal/news"
	"tradertip/internal/trades"
)

// Файл main_loops.go — фоновые циклы самообучения и новостного фона: периодическое
// переучивание модели и перечитывание новостей, плюс перевод списка для маппера.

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

// toListedStocks переводит рабочий список в лёгкие карточки для маппера новостей
// (internal/news не может импортировать корневой пакет main).
func toListedStocks(stocks []Stock) []news.ListedStock {
	out := make([]news.ListedStock, 0, len(stocks))
	for _, s := range stocks {
		out = append(out, news.ListedStock{Ticker: s.Ticker, Name: s.Name, Sector: s.Sector})
	}
	return out
}

// newsLoop — фоновый процесс анализатора новостного фона: сразу опрашивает все
// источники, затем повторяет каждые 5 минут. Сбой одного источника не останавливает
// остальные (учёт ошибок ведёт сам анализатор).
func newsLoop(ctx context.Context, an *news.Analyzer, client *http.Client) {
	an.Refresh(ctx, client)
	log.Printf("[news] первичная выборка новостей завершена (%d новостей)",
		an.Info(nil).TotalNews)
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			an.Refresh(ctx, client)
		}
	}
}

// newsReloadLoop — периодическое перечитывание хранилища новостей для анализатора,
// который НЕ запускает индексатор (--news-index=false): он подхватывает свежие новости,
// собранные индексатором в другом запуске. Без сети; дедупликация по seen в Analyzer
// не даёт задвоить статьи.
func newsReloadLoop(ctx context.Context, an *news.Analyzer) {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			an.Reload()
		}
	}
}
