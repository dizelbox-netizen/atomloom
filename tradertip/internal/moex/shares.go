package moex

// shares.go — получение полного списка акций основной доски MOEX (TQBR).
// Внутренний список программы (~112 ликвидных) не покрывает и половину реального
// рынка; для CLI-режимов сбора истории (--edge-tf-hist) и расширения рабочего
// списка этот метод отдаёт ВСЕ бумаги рынка акций как есть (включая недавно
// вышедшие и низколиквидные — фильтрацию по данным делает вызывающий).

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
)

// Security — бумага рынка акций MOEX (доска TQBR).
type Security struct {
	Ticker   string  // SECID на MOEX (напр. SBER, SBERP)
	Name     string  // SECNAME (полное биржевое название)
	Turnover float64 // VALTODAY — оборот ₽ за последнюю торговую сессию (для ранжирования по ликвидности)
}

// Shares возвращает список АКЦИЙ основной доски (TQBR) с MOEX ISS: тикер +
// полное название + оборот за последнюю сессию. Блоки securities и marketdata
// приходят одним ответом. Доска TQBR кроме акций содержит много инструментов
// (БПИФ/ETF, ПИФы, ГДР) — отсеиваем по SECTYPE, оставляем только акции
// (проверено 09.10.2026: обыкновенные SECTYPE=1, привилегированные =2;
// в списке 214 ао + 48 ап).
func (c *Client) Shares(ctx context.Context) ([]Security, error) {
	resp, err := c.get(ctx, "securities.json", url.Values{
		"iss.meta":           {"off"},
		"iss.only":           {"securities,marketdata"},
		"securities.columns": {"SECID,SECNAME,SECTYPE"},
		"marketdata.columns": {"SECID,VALTODAY"},
	})
	if err != nil {
		return nil, err
	}
	var doc struct {
		Securities struct {
			Columns []string `json:"columns"`
			Data    [][]any  `json:"data"`
		} `json:"securities"`
		Marketdata struct {
			Columns []string `json:"columns"`
			Data    [][]any  `json:"data"`
		} `json:"marketdata"`
	}
	decodeErr := json.NewDecoder(resp.Body).Decode(&doc)
	resp.Body.Close() // тело больше не нужно; закрываем сразу после декодирования
	if decodeErr != nil {
		return nil, fmt.Errorf("decode securities: %w", decodeErr)
	}

	// Индексы колонок securities: SECID, SECNAME, SECTYPE.
	secIdx, nameIdx, typeIdx := -1, -1, -1
	for i, col := range doc.Securities.Columns {
		switch col {
		case "SECID":
			secIdx = i
		case "SECNAME":
			nameIdx = i
		case "SECTYPE":
			typeIdx = i
		}
	}
	if secIdx < 0 {
		return nil, fmt.Errorf("MOEX: нет колонки SECID")
	}
	// Индексы колонок marketdata: SECID и VALTODAY (оборот, может отсутствовать).
	mdSecIdx, mdValIdx := -1, -1
	for i, col := range doc.Marketdata.Columns {
		switch col {
		case "SECID":
			mdSecIdx = i
		case "VALTODAY":
			mdValIdx = i
		}
	}
	turn := map[string]float64{}
	if mdSecIdx >= 0 && mdValIdx >= 0 {
		for _, row := range doc.Marketdata.Data {
			if len(row) <= mdSecIdx || len(row) <= mdValIdx {
				continue
			}
			ticker, ok := row[mdSecIdx].(string)
			if !ok || ticker == "" {
				continue
			}
			if v, err := toFloat(row[mdValIdx]); err == nil {
				turn[ticker] = v
			}
		}
	}

	out := make([]Security, 0, len(doc.Securities.Data))
	for _, row := range doc.Securities.Data {
		if len(row) <= secIdx {
			continue
		}
		ticker, ok := row[secIdx].(string)
		if !ok || ticker == "" {
			continue
		}
		// Оставляем только акции: обыкновенные (1) и привилегированные (2).
		if typeIdx >= 0 && len(row) > typeIdx {
			if st, ok := row[typeIdx].(string); ok && st != "1" && st != "2" {
				continue
			}
		}
		name := ""
		if nameIdx >= 0 && len(row) > nameIdx {
			if s, ok := row[nameIdx].(string); ok {
				name = s
			}
		}
		out = append(out, Security{Ticker: ticker, Name: name, Turnover: turn[ticker]})
	}
	return out, nil
}
