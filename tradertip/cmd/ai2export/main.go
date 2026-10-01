// ai2export — разовый экспорт сырых баров ИИ-модуля в M15-CSV для python-ансамбля.
// Тот же код, что фоновый экспорт tradertip (main_ai2.go → internal/ai2.ExportOnce);
// удобен для бэктеста/переэкспорта без запуска робота.
//
//	go run ./cmd/ai2export                                  # дефолты прод-каталогов
//	go run ./cmd/ai2export --days 200 --tickers SBER,GAZP
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"tradertip/internal/ai2"
)

func main() {
	rawDir := flag.String("raw", "./ai_strategy_data/raw", "каталог сырых баров ИИ-модуля")
	csvDir := flag.String("out", "./ai_strategy_data/ai2/csv", "каталог для CSV по тикерам")
	days := flag.Int("days", 400, "глубина экспорта, календарных дней")
	tickers := flag.String("tickers", "", "фильтр тикеров через запятую (пусто — все из raw)")
	minBars := flag.Int("min-bars", 120, "минимум 15-мин баров на тикер (0 — писать все)")
	flag.Parse()
	list := []string{}
	for _, t := range strings.Split(*tickers, ",") {
		if t = strings.TrimSpace(t); t != "" {
			list = append(list, t)
		}
	}
	n := ai2.ExportOnce(*rawDir, *csvDir, *days, list, *minBars)
	ents, _ := os.ReadDir(*csvDir)
	fmt.Printf("экспортировано тикеров: %d (csv: %s, файлов: %d)\n", n, filepath.Clean(*csvDir), len(ents))
	if n == 0 {
		log.Printf("подсказка: проверьте --raw (сейчас %s) и глубину --days", *rawDir)
	}
}
