package moex

// shares.go — получение полного списка акций основной доски MOEX (TQBR).
// Внутренний список программы (~112 ликвидных) не покрывает и половину реального
// рынка; для CLI-режимов сбора истории (--edge-tf-hist) и расширения рабочего
// списка этот метод отдаёт ВСЕ бумаги рынка акций как есть (включая недавно
// вышедшие и низколиквидные — фильтрацию по данным делает вызывающий).

import (
	"context"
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
	if err := referenceRequest(ctx, ""); err != nil {
		return nil, err
	}
	resp, err := c.get(ctx, "securities.json", url.Values{
		"iss.meta":           {"off"},
		"iss.only":           {"securities,marketdata"},
		"securities.columns": {"SECID,SECNAME,SECTYPE"},
		"marketdata.columns": {"SECID,VALTODAY"},
	})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	doc, err := decodeReferenceResponse(resp.Body)
	if err != nil {
		return nil, err
	}
	indices, err := referenceColumns(doc.Securities, "SECID", "SECTYPE")
	if err != nil {
		return nil, err
	}
	if _, err := referenceIdentities(doc.Securities, indices["SECID"]); err != nil {
		return nil, err
	}
	turn := make(map[string]float64)
	if doc.MarketData != nil {
		columns, err := referenceColumns(doc.MarketData, "SECID")
		if err != nil {
			return nil, err
		}
		identities, err := referenceIdentities(doc.MarketData, columns["SECID"])
		if err != nil {
			return nil, err
		}
		if index, available := columns["VALTODAY"]; available {
			for ticker, row := range identities {
				if row[index] == nil {
					continue // Unavailable turnover is not evidence of liquidity.
				}
				value, err := toFloat(row[index])
				if err != nil || value < 0 {
					return nil, fmt.Errorf("MOEX VALTODAY for %s must be finite and nonnegative", ticker)
				}
				turn[ticker] = value
			}
		}
	}
	out := make([]Security, 0, len(doc.Securities.Data))
	for _, row := range doc.Securities.Data {
		ticker := row[indices["SECID"]].(string)
		securityType, err := toInt(row[indices["SECTYPE"]])
		if err != nil {
			return nil, fmt.Errorf("MOEX SECTYPE for %s unavailable or invalid", ticker)
		}
		if securityType != 1 && securityType != 2 {
			continue
		}
		name := ""
		if index, available := indices["SECNAME"]; available && row[index] != nil {
			var ok bool
			name, ok = row[index].(string)
			if !ok {
				return nil, fmt.Errorf("MOEX SECNAME must be a string")
			}
		}
		out = append(out, Security{Ticker: ticker, Name: name, Turnover: turn[ticker]})
	}
	return out, nil
}
