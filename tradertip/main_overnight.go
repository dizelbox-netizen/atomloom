package main

import (
	"fmt"
	"io"

	"tradertip/internal/backtest"
	"tradertip/internal/execution"
)

func validateOvernightDiagnosticFlags(enabled bool, interval int) error {
	if enabled && interval != 1440 {
		return fmt.Errorf("daily diagnostic requires --interval=1440; intraday bars are not session boundaries")
	}
	return nil
}

// Reporting is separate from data loading and never authorizes a strategy.
func writeOvernightDiagnostic(out io.Writer, stocks []backtest.BasketStock, initial float64, cost execution.CostModel) error {
	full := backtest.AnalyzeDailySessions(stocks, initial, cost)
	if full.InputError != "" {
		return fmt.Errorf("daily diagnostic rejected: %s", full.InputError)
	}
	if _, err := fmt.Fprintf(out, "%s · дневные ценовые компоненты по МСК\nКомиссия %.4f%%, полуспред %.4f%%, проскальзывание %.4f%% на сторону; множитель оборота %.10f\n",
		full.Status, cost.CommissionPct*100, cost.SpreadPct*100, cost.SlippagePct*100, full.RoundTripMultiplier); err != nil {
		return err
	}
	print := func(label string, r *backtest.OVResult) error {
		if r.InputError != "" {
			_, err := fmt.Fprintf(out, "%s: расчёт отклонён: %s\n", label, r.InputError)
			return err
		}
		_, err := fmt.Fprintf(out, "%s: overnight gross %+.4f%% / net %+.4f%%, net DD %.4f%%, net Sharpe %.3f; intraday gross %+.4f%% / net %+.4f%%, net DD %.4f%%; дневной равновесный close→close индекс gross %+.4f%%; дат %d, бумаг на дату %d–%d, наибольший разрыв %d календ. дней\n",
			label, r.OverRetPct, r.OverNetPct, r.OverNetDD*100, r.OverNetSharpe, r.IntrRetPct, r.IntrNetPct, r.IntrNetDD*100,
			r.FullRetPct, r.NDays, r.MinConstituents, r.MaxConstituents, r.MaxObservedGapDays)
		return err
	}
	if err := print("Весь период", full); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(out, "Описательные ранний и поздний периоды с общей границей дат; независимая OOS-проверка не проводилась."); err != nil {
		return err
	}
	for _, segment := range []struct {
		label string
		from  float64
		until float64
	}{{"Ранний период", 0, .5}, {"Поздний период", .5, 1}} {
		r := backtest.AnalyzeDailySessions(backtest.RangeSlice(stocks, segment.from, segment.until), initial, cost)
		if err := print(segment.label, r); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintln(out, "Overnight по дню открытия следующей сессии МСК; описательная разбивка без выбора лучшего дня:"); err != nil {
		return err
	}
	for _, day := range full.Weekdays {
		if _, err := fmt.Fprintf(out, "%s: gross %+.4f%%, net %+.4f%%, дат %d\n", day.Weekday, day.GrossPct, day.NetPct, day.NDays); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintln(out, "Издержки рассчитаны для дробного ценового индекса. Исполнимость, календарь остановок, состав бумаг на дату и корпоративные действия не проверены. Расчёт не даёт допуска к торговле.")
	return err
}
