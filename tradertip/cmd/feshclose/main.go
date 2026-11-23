// Command feshclose diagnoses a supplied odd-lot position offline. The old
// buy-then-sell repair bypassed engine risk and did not verify actual fills.
// It is deliberately unavailable: all order mutations belong to Engine.place.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
)

type oddLotReport struct {
	Mode           string `json:"mode"`
	Ticker         string `json:"ticker"`
	Quantity       int    `json:"quantity"`
	Lot            int    `json:"lot"`
	WholeLotShares int    `json:"wholeLotShares"`
	Remainder      int    `json:"remainder"`
	OrdersSent     int    `json:"ordersSent"`
	Next           string `json:"next"`
}

func inspectOddLot(ticker string, qty, lot int) (oddLotReport, error) {
	if !regexp.MustCompile(`^[A-Z0-9]{1,16}$`).MatchString(ticker) || qty < 0 || lot <= 0 {
		return oddLotReport{}, fmt.Errorf("supply --ticker, nonnegative --quantity and positive verified --lot")
	}
	r := oddLotReport{Mode: "OFFLINE_DIAGNOSTIC", Ticker: ticker, Quantity: qty, Lot: lot, WholeLotShares: qty - qty%lot, Remainder: qty % lot}
	switch {
	case qty == 0:
		r.Next = "По указанным данным позиции нет."
	case r.Remainder > 0:
		r.Next = "Неполный лот: сверить позицию и актуальный лот с брокером; закрытие остатка согласовать с брокером. Автоматическая докупка запрещена."
	default:
		r.Next = "Количество кратно лоту. Заявку можно подготовить в основном приложении после сверки позиции и проверок риска."
	}
	return r, nil
}

func run(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("feshclose", flag.ContinueOnError)
	fs.SetOutput(out)
	ticker := fs.String("ticker", "FESH", "тикер")
	qty := fs.Int("quantity", -1, "количество акций из проверенного снимка")
	lot := fs.Int("lot", 0, "актуальный подтверждённый лот")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected positional arguments")
	}
	r, err := inspectOddLot(*ticker, *qty, *lot)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(r)
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
}
