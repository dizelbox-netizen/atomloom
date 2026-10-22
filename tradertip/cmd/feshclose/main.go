// Command feshclose — разовая утилитель закрытия «хвоста» позиции меньше лота
// (кейс FESH: 9 шт при лоте 10, аудит 22.10.2026). Обычная продажа 9 шт
// отклоняется брокером («меньше одного лота»), поэтому схема:
//  1. пробуем продать всё, что есть (на случай, если лот = 1);
//  2. при отказе докупаем до целого лота и продаём весь лот.
//
// Запуск из корня репозитория:
//
//	go run ./cmd/feshclose
//
// Токен — из файла token (0600), песочница, аккаунт демо-счёта.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"tradertip/internal/broker"
)

func main() {
	log.SetFlags(log.Ltime)
	tokenFile := flag.String("token-file", "token", "файл с API-токеном Т-Инвестиций")
	account := flag.String("account", "fa5065a8-9abe-466c-95a0-4eed6043bc44", "ID счёта (песочница)")
	ticker := flag.String("ticker", "FESH", "тикер хвоста")
	endpoint := flag.String("endpoint", "", "эндпоинт API (пусто = песочница)")
	flag.Parse()

	raw, err := os.ReadFile(*tokenFile)
	if err != nil {
		log.Fatalf("токен: %v", err)
	}
	tok := strings.TrimSpace(string(raw))

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	br, err := broker.NewTinkoff(ctx, broker.TinkoffConfig{
		Token:     tok,
		Endpoint:  *endpoint,
		AccountID: *account,
		Watchlist: []broker.Ref{{Ticker: *ticker}},
	})
	if err != nil {
		log.Fatalf("подключение: %v", err)
	}

	lot := br.Lot(*ticker)
	fmt.Printf("лот %s = %d\n", *ticker, lot)

	pos, err := br.Positions()
	if err != nil {
		log.Fatalf("позиции: %v", err)
	}
	qty := 0
	for _, p := range pos {
		if p.Ticker == *ticker {
			qty = p.Qty
		}
	}
	fmt.Printf("позиция %s у брокера: %d шт\n", *ticker, qty)
	if qty <= 0 {
		fmt.Println("позиции нет — закрывать нечего")
		return
	}

	// Шаг 1: прямая продажа всего хвоста (работает, если хвост кратен лоту).
	if o, err := br.Sell(*ticker, qty, 0); err == nil {
		fmt.Printf("продано %d шт (заявка %s)\n", qty, o.ID)
	} else {
		fmt.Printf("прямая продажа отклонена: %v\n", err)
		// Шаг 2: докупка до целого лота и продажа лота.
		need := lot - (qty % lot)
		if qty%lot == 0 {
			need = 0
		}
		if need > 0 {
			if _, err := br.Buy(*ticker, need, 0); err != nil {
				fmt.Printf("докупка %d шт отклонена: %v — закрыть вручную в T-Invest\n", need, err)
				return
			}
			fmt.Printf("докупили %d шт до лота\n", need)
			time.Sleep(3 * time.Second)
		}
		total := qty + need
		if o, err := br.Sell(*ticker, total, 0); err == nil {
			fmt.Printf("продано %d шт (заявка %s)\n", total, o.ID)
		} else {
			fmt.Printf("продажа лота отклонена: %v — закрыть вручную в T-Invest\n", err)
			return
		}
	}

	time.Sleep(3 * time.Second)
	pos, err = br.Positions()
	if err != nil {
		log.Fatalf("позиции после закрытия: %v", err)
	}
	rest := 0
	for _, p := range pos {
		if p.Ticker == *ticker {
			rest = p.Qty
		}
	}
	if rest == 0 {
		fmt.Printf("ГОТОВО: %s закрыт, хвоста нет\n", *ticker)
	} else {
		fmt.Printf("внимание: осталось %d шт — закрыть вручную в T-Invest\n", rest)
	}
}
