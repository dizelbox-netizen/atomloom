package main

import "testing"

// TestRankAuditStocksByTurnover защищает выбор ликвидных бумаг от ошибки «топ по
// объёму в штуках», при которой копеечные акции вытесняют реально торгуемые.
func TestRankAuditStocksByTurnover(t *testing.T) {
	rows := []auditStock{
		{s: Stock{Ticker: "PENNY"}, turnover: 100 * 1_000_000}, // 100 млн ₽
		{s: Stock{Ticker: "REAL"}, turnover: 300 * 1_000_000},  // 300 млн ₽
		{s: Stock{Ticker: "SMALL"}, turnover: 50 * 1_000_000},  // 50 млн ₽
	}
	rankAuditStocks(rows)
	want := []string{"REAL", "PENNY", "SMALL"}
	for i, ticker := range want {
		if rows[i].s.Ticker != ticker {
			t.Fatalf("rank[%d]=%s, ожидали %s", i, rows[i].s.Ticker, ticker)
		}
	}
}
