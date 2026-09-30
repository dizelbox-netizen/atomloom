// Command rawdedup — чистка дублирующихся баров в «сырых» данных ИИ-модуля
// (ai_strategy_data/raw/...). Дубли копятся из-за перезаписей всего окна свечей при
// рестартах/перезапусках сессии (см. internal/aistrat/raw_compact.go). Команда
// переписывает каждый файл дня, оставляя по одному бару на момент времени (МСК),
// и печатает сводку (файлы, удалённые дубли, освобождённые байты).
//
// Запуск:
//
//	go run ./cmd/rawdedup                                      # чистит ai_strategy_data/raw
//	go run ./cmd/rawdedup --path ai_strategy_data/raw --dry-run  # предпросмотр без записи
package main

import (
	"flag"
	"fmt"
	"log"

	"tradertip/internal/aistrat"
)

func main() {
	root := flag.String("path", "ai_strategy_data/raw", "каталог сырых данных ИИ-модуля (raw)")
	dryRun := flag.Bool("dry-run", false, "только посчитать дубли, ничего не перезаписывать")
	flag.Parse()

	mode := "ЧИСТКА"
	if *dryRun {
		mode = "ПРЕДПРОСМОТР"
	}
	logf := func(s string) { fmt.Println(s) }
	st := aistrat.CompactRawDir(*root, func(s string) {
		if *dryRun {
			logf(s)
		} else {
			log.Print(s)
		}
	}, *dryRun)

	var pct int
	if st.BytesBef > 0 {
		pct = int(float64(st.BytesBef-st.BytesAft) / float64(st.BytesBef) * 100)
	}
	fmt.Printf("[%s] файлов=%d баров=%d дублей удалено=%d объем %s → %s (−%d%%)\n",
		mode, st.Files, st.Unique, st.Removed, human(st.BytesBef), human(st.BytesAft), pct)
}

func human(b int64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.1f ГБ", float64(b)/(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.1f МБ", float64(b)/(1<<20))
	default:
		return fmt.Sprintf("%.1f КБ", float64(b)/(1<<10))
	}
}
