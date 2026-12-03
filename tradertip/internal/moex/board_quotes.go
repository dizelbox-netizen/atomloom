package moex

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"time"
)

// BoardQuote is the last reported trade and its change from the exchange's
// previous reference close. The board snapshot can be delayed.
type BoardQuote struct {
	Price         float64   `json:"price"`
	ChangePct     *float64  `json:"changePct,omitempty"`
	PreviousClose float64   `json:"previousClose,omitempty"`
	PreviousDate  string    `json:"previousDate,omitempty"`
	TradedAt      time.Time `json:"tradedAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

// BoardQuotes reads the latest public TQBR snapshot in one request. The
// reported trade and update times describe the data, not the response clock.
func (c *Client) BoardQuotes(ctx context.Context) (map[string]BoardQuote, error) {
	if err := referenceRequest(ctx, ""); err != nil {
		return nil, err
	}
	resp, err := c.get(ctx, "securities.json", url.Values{
		"iss.meta":           {"off"},
		"iss.only":           {"securities,marketdata"},
		"securities.columns": {"SECID,BOARDID,PREVPRICE,PREVDATE"},
		"marketdata.columns": {"SECID,BOARDID,LAST,NUMTRADES,TIME,UPDATETIME,SYSTIME"},
	})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	doc, err := decodeReferenceResponse(resp.Body)
	if err != nil {
		return nil, err
	}
	return decodeBoardQuotes(doc, time.Now())
}

func decodeBoardQuotes(doc referenceDocument, receivedAt time.Time) (map[string]BoardQuote, error) {
	securities, err := referenceColumns(doc.Securities, "SECID", "BOARDID", "PREVPRICE", "PREVDATE")
	if err != nil {
		return nil, err
	}
	reference, err := referenceIdentities(doc.Securities, securities["SECID"])
	if err != nil {
		return nil, err
	}
	market, err := referenceColumns(doc.MarketData, "SECID", "BOARDID", "LAST", "NUMTRADES", "TIME", "UPDATETIME", "SYSTIME")
	if err != nil {
		return nil, err
	}
	trades, err := referenceIdentities(doc.MarketData, market["SECID"])
	if err != nil {
		return nil, err
	}
	const exchangeClock = "2006-01-02 15:04:05"
	out := make(map[string]BoardQuote)
	for ticker, row := range trades {
		base := reference[ticker]
		if base == nil || base[securities["BOARDID"]] != "TQBR" || row[market["BOARDID"]] != "TQBR" {
			continue
		}
		price, priceErr := toFloat(row[market["LAST"]])
		n, countErr := toInt(row[market["NUMTRADES"]])
		source, _ := row[market["SYSTIME"]].(string)
		lastTime, _ := row[market["TIME"]].(string)
		updateTime, _ := row[market["UPDATETIME"]].(string)
		sourceAt, sourceErr := time.ParseInLocation(exchangeClock, source, moscowLoc)
		if priceErr != nil || price <= 0 || countErr != nil || n == 0 || sourceErr != nil || sourceAt.After(receivedAt.Add(time.Second)) {
			continue
		}
		sourceDay := sourceAt.Format(time.DateOnly)
		lastAt, lastErr := time.ParseInLocation(exchangeClock, sourceDay+" "+lastTime, moscowLoc)
		updateAt, updateErr := time.ParseInLocation(exchangeClock, sourceDay+" "+updateTime, moscowLoc)
		if lastErr != nil || updateErr != nil || lastAt.After(updateAt) || updateAt.After(sourceAt) {
			continue
		}
		q := BoardQuote{Price: price, TradedAt: lastAt, UpdatedAt: updateAt}
		previousDate, _ := base[securities["PREVDATE"]].(string)
		_, dateErr := time.ParseInLocation(time.DateOnly, previousDate, moscowLoc)
		previous, prevErr := toFloat(base[securities["PREVPRICE"]])
		if dateErr == nil && previousDate < sourceDay && prevErr == nil && previous > 0 {
			change := (price/previous - 1) * 100
			if !math.IsInf(change, 0) {
				q.ChangePct = &change
				q.PreviousClose = previous
				q.PreviousDate = previousDate
			}
		}
		out[ticker] = q
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("MOEX board snapshot has no reported trades")
	}
	return out, nil
}
