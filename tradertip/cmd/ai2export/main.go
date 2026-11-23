// ai2export — разовый экспорт сырых баров ИИ-модуля в M15-CSV для python-ансамбля.
// Тот же код, что фоновый экспорт tradertip (main_ai2.go → internal/ai2.ExportOnce);
// удобен для бэктеста/переэкспорта без запуска робота.
//
//	go run ./cmd/ai2export                                  # дефолты прод-каталогов
//	go run ./cmd/ai2export --days 200 --tickers SBER,GAZP
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"tradertip/internal/ai2"
	"tradertip/internal/datacenter"
	"tradertip/internal/moex"
)

func main() {
	rawDir := flag.String("raw", "./ai_strategy_data/raw", "каталог сырых баров ИИ-модуля")
	csvDir := flag.String("out", "./ai_strategy_data/ai2/"+ai2.CompleteCSVDir, "каталог для полностью наблюдавшихся закрытых M15")
	days := flag.Int("days", 400, "глубина экспорта, календарных дней")
	tickers := flag.String("tickers", "", "фильтр тикеров через запятую (пусто — все из raw)")
	minBars := flag.Int("min-bars", 120, "минимум 15-мин баров на тикер (0 — писать все)")
	issFrom := flag.String("iss-from", "", "первая дата сверки истории MOEX ISS (ГГГГ-ММ-ДД)")
	issThrough := flag.String("iss-through", "", "последняя закрытая дата сверки MOEX ISS включительно")
	issCapture := flag.String("iss-capture", "", "каталог для сохранённых ответов MOEX ISS")
	restoreSandbox := flag.String("restore-sandbox", "", "каталог предыдущего экспорта M15 Sandbox")
	restoreDay := flag.String("restore-day", "", "закрытая дата M15 Sandbox для восстановления (ГГГГ-ММ-ДД)")
	restoreApply := flag.Bool("restore-apply", false, "сохранить недостающие свечи Sandbox в --out")
	flag.Parse()
	list := []string{}
	for _, t := range strings.Split(*tickers, ",") {
		if t = strings.TrimSpace(t); t != "" {
			list = append(list, t)
		}
	}
	if *restoreSandbox != "" || *restoreDay != "" || *restoreApply {
		if *issFrom != "" || *issThrough != "" || *issCapture != "" {
			log.Fatal("сверка ISS и восстановление Sandbox требуют отдельных запусков")
		}
		var output string
		flag.Visit(func(f *flag.Flag) {
			if f.Name == "out" {
				output = *csvDir
			}
		})
		if err := restoreSandboxDay(*restoreSandbox, output, *restoreDay, list, *restoreApply); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *issFrom != "" || *issThrough != "" || *issCapture != "" {
		output := "./ai_strategy_data/ai2/" + ai2.ISSHistoryCSVDir
		flag.Visit(func(f *flag.Flag) {
			if f.Name == "out" {
				output = *csvDir
			}
		})
		if err := exportISS(*issFrom, *issThrough, *issCapture, output, list); err != nil {
			log.Fatal(err)
		}
		return
	}
	n := ai2.ExportCompleteOnce(*rawDir, *csvDir, *days, list, *minBars)
	ents, _ := os.ReadDir(*csvDir)
	fmt.Printf("экспортировано тикеров: %d (csv: %s, файлов: %d)\n", n, filepath.Clean(*csvDir), len(ents))
	if n == 0 {
		log.Printf("подсказка: проверьте --raw (сейчас %s) и глубину --days", *rawDir)
	}
}

func restoreSandboxDay(source, output, dayText string, tickers []string, apply bool) error {
	zone := time.FixedZone("MSK", 3*60*60)
	day, err := time.ParseInLocation(time.DateOnly, dayText, zone)
	if err != nil || source == "" || output == "" || len(tickers) == 0 {
		return fmt.Errorf("для восстановления нужны --restore-sandbox, --restore-day, --out и --tickers")
	}
	valid := regexp.MustCompile(`^[A-Z0-9_-]{1,32}$`)
	seen := make(map[string]bool, len(tickers))
	for _, ticker := range tickers {
		if !valid.MatchString(ticker) || seen[ticker] {
			return fmt.Errorf("некорректный или повторяющийся тикер %q", ticker)
		}
		seen[ticker] = true
	}
	type observation struct {
		Ticker    string `json:"ticker"`
		Available bool   `json:"available"`
		ai2.SandboxHistoryRestore
	}
	now := time.Now()
	results := make([]observation, 0, len(tickers))
	var failures []error
	for _, ticker := range tickers {
		name := ticker + ".csv"
		counts, err := ai2.RestoreSandboxDay(filepath.Join(source, name), filepath.Join(output, name), day, now, apply)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			failures = append(failures, fmt.Errorf("%s: %w", ticker, err))
		}
		results = append(results, observation{Ticker: ticker, Available: err == nil, SandboxHistoryRestore: counts})
	}
	err = json.NewEncoder(os.Stdout).Encode(results)
	return errors.Join(append(failures, err)...)
}

func exportISS(fromText, throughText, capture, output string, tickers []string) error {
	zone := time.FixedZone("MSK", 3*60*60)
	from, fromErr := time.ParseInLocation(time.DateOnly, fromText, zone)
	through, throughErr := time.ParseInLocation(time.DateOnly, throughText, zone)
	if fromErr != nil || throughErr != nil || capture == "" || len(tickers) == 0 {
		return fmt.Errorf("для сверки нужны --iss-from, --iss-through, --iss-capture и --tickers")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	client := moex.NewResilient(15*time.Second, datacenter.RetryOpts{Attempts: 3, BaseDelay: 250 * time.Millisecond, MaxDelay: 2 * time.Second}, 5)
	enc := json.NewEncoder(os.Stdout)
	var failures []error
	for _, ticker := range tickers {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(failures, err)...)
		}
		result, err := ai2.ExportISSHistory(ctx, client, capture, output, strings.ToUpper(ticker), from, through)
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", ticker, err))
			continue
		}
		if err := enc.Encode(result); err != nil {
			return err
		}
	}
	return errors.Join(failures...)
}
