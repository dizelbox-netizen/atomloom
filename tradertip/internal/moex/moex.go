// Package moex предоставляет клиент к публичному API Московской биржи (ISS).
// Источник: https://iss.moex.com — бесплатный, без авторизации.
package moex

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"tradertip/internal/datacenter"
)

// issBoard — базовый URL доски TQBR; запросы идут к securities.json и
// securities/<TICKER>/candles.json.
const issBoard = "https://iss.moex.com/iss/engines/stock/markets/shares/boards/TQBR"

// moscowLoc — биржевое время MOEX (МСК, UTC+3). Поле begin свечей API отдаёт в этом
// поясе; без явного пояса time.Parse принял бы время за UTC и сдвинул бы момент на −3 ч
// (часы на графиках/в истории «уезжали» бы вперёд на 3 ч от реального времени).
var moscowLoc = time.FixedZone("MSK", 3*60*60)

// Candle — одна свеча (временной интервал OHLC).
type Candle struct {
	Open   float64
	Close  float64
	High   float64
	Low    float64
	Volume int
	Begin  time.Time
	// The established in-memory contract uses shares (the zero value).
	// Adapters must declare lots/unknown explicitly; no current lot is inferred.
	VolumeUnit string `json:"volumeUnit,omitempty"`
	// TradedValue is the source's cash turnover in its settlement currency.
	// With positive volume, zero indicates an unavailable observation.
	TradedValue float64 `json:"tradedValue,omitempty"`
}

// Client — HTTP-клиент к MOEX ISS. Поддерживает контроль частоты запросов (RPS)
// и ретраи (блок данных/исполнения) через datacenter.
type Client struct {
	http           *http.Client
	limiter        *datacenter.RateLimiter
	retry          datacenter.RetryOpts
	runtimeHistory *runtimeCandleHistory
}

// New создаёт клиента с заданным таймаутом на запрос (без ретраев и лимита RPS).
func New(timeout time.Duration) *Client {
	return &Client{http: &http.Client{Timeout: timeout}, retry: datacenter.RetryOpts{Attempts: 1}}
}

// NewResilient создаёт клиента с ретраями и контролем RPS из блока данных.
func NewResilient(timeout time.Duration, retry datacenter.RetryOpts, rps float64) *Client {
	c := &Client{http: &http.Client{Timeout: timeout}}
	if retry.Attempts <= 0 {
		retry.Attempts = 1
	}
	c.retry = retry
	if rps > 0 {
		c.limiter = datacenter.NewRateLimiter(rps)
	}
	return c
}

// NewUsingHTTPClient supports an explicitly bounded, observable acquisition
// transport. Existing quote/trading callers retain their original constructors.
func NewUsingHTTPClient(client *http.Client, retry datacenter.RetryOpts, rps float64) (*Client, error) {
	if client == nil || client.Timeout <= 0 {
		return nil, fmt.Errorf("bounded MOEX HTTP client required")
	}
	c := NewResilient(client.Timeout, retry, rps)
	c.http = client
	return c, nil
}

// LatestMinuteCandle reports the last minute in the public TQBR archive.
// It can locate a display date when a paper has stopped trading.
func (c *Client) LatestMinuteCandle(ctx context.Context, ticker string) (time.Time, error) {
	if !referenceTicker(ticker) {
		return time.Time{}, fmt.Errorf("invalid MOEX reference ticker")
	}
	if err := referenceRequest(ctx, ticker); err != nil {
		return time.Time{}, err
	}
	resp, err := c.get(ctx, "securities/"+ticker+"/candleborders.json", url.Values{"iss.meta": {"off"}})
	if err != nil {
		return time.Time{}, err
	}
	defer resp.Body.Close()
	doc, err := decodeReferenceResponse(resp.Body)
	if err != nil {
		return time.Time{}, err
	}
	columns, err := referenceColumns(doc.Borders, "interval", "begin", "end")
	if err != nil {
		return time.Time{}, err
	}
	var latest time.Time
	for _, row := range doc.Borders.Data {
		interval, err := toInt(row[columns["interval"]])
		if err != nil || interval <= 0 {
			return time.Time{}, fmt.Errorf("invalid MOEX candle interval")
		}
		if interval != 1 {
			continue
		}
		const exchangeClock = "2006-01-02 15:04:05"
		begin, _ := row[columns["begin"]].(string)
		end, _ := row[columns["end"]].(string)
		first, firstErr := time.ParseInLocation(exchangeClock, begin, moscowLoc)
		last, lastErr := time.ParseInLocation(exchangeClock, end, moscowLoc)
		if !latest.IsZero() || firstErr != nil || lastErr != nil || last.Before(first) ||
			first.Format(exchangeClock) != begin || last.Format(exchangeClock) != end {
			return time.Time{}, fmt.Errorf("invalid MOEX minute candle borders")
		}
		latest = last
	}
	return latest, nil
}

// LotSizes возвращает размеры лотов всех бумаг доски TQBR одним запросом ISS.
// Некорректная или неоднозначная строка отклоняет весь ответ: пропущенный лот
// нельзя молча заменять единицей. Историческую применимость текущий справочник
// не подтверждает.
func (c *Client) LotSizes(ctx context.Context) (map[string]int, error) {
	if err := referenceRequest(ctx, ""); err != nil {
		return nil, err
	}
	resp, err := c.get(ctx, "securities.json", url.Values{
		"iss.meta":           {"off"},
		"iss.only":           {"securities"},
		"securities.columns": {"SECID,LOTSIZE"},
	})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	doc, err := decodeReferenceResponse(resp.Body)
	if err != nil {
		return nil, err
	}
	indices, err := referenceColumns(doc.Securities, "SECID", "LOTSIZE")
	if err != nil {
		return nil, err
	}
	identities, err := referenceIdentities(doc.Securities, indices["SECID"])
	if err != nil {
		return nil, err
	}
	if len(identities) == 0 {
		return nil, fmt.Errorf("MOEX lot references unavailable")
	}
	out := make(map[string]int, len(identities))
	for ticker, row := range identities {
		lot, err := toInt(row[indices["LOTSIZE"]])
		if err != nil || lot < 1 {
			return nil, fmt.Errorf("MOEX LOTSIZE for %s must be an exact positive integer", ticker)
		}
		out[ticker] = lot
	}
	return out, nil
}

// LastPrice возвращает последнюю цену (LAST) и название бумаги по тикеру.
func (c *Client) LastPrice(ctx context.Context, ticker string) (price float64, shortName string, err error) {
	if err := referenceRequest(ctx, ticker); err != nil {
		return 0, "", err
	}
	if ticker == "" {
		return 0, "", fmt.Errorf("MOEX quote ticker required")
	}
	resp, err := c.get(ctx, "securities/"+ticker+".json", url.Values{
		"iss.meta":           {"off"},
		"iss.only":           {"securities,marketdata"},
		"securities.columns": {"SECID,SHORTNAME"},
		"marketdata.columns": {"SECID,LAST"},
	})
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()

	doc, err := decodeReferenceResponse(resp.Body)
	if err != nil {
		return 0, "", err
	}
	indices, err := referenceColumns(doc.MarketData, "SECID", "LAST")
	if err != nil {
		return 0, "", err
	}
	identities, err := referenceIdentities(doc.MarketData, indices["SECID"])
	if err != nil {
		return 0, "", err
	}
	row, exists := identities[ticker]
	if !exists {
		return 0, "", fmt.Errorf("тикер %q не найден на MOEX", ticker)
	}
	last, err := toFloat(row[indices["LAST"]])
	if err != nil || last <= 0 {
		return 0, "", fmt.Errorf("MOEX LAST must be finite and positive")
	}
	name := ""
	if doc.Securities != nil {
		columns, err := referenceColumns(doc.Securities, "SECID")
		if err != nil {
			return 0, "", err
		}
		names, err := referenceIdentities(doc.Securities, columns["SECID"])
		if err != nil {
			return 0, "", err
		}
		if record, found := names[ticker]; found {
			if index, present := columns["SHORTNAME"]; present && record[index] != nil {
				var ok bool
				name, ok = record[index].(string)
				if !ok {
					return 0, "", fmt.Errorf("MOEX SHORTNAME must be a string")
				}
			}
		}
	}
	return last, name, nil
}

// Candles возвращает свечи заданного интервала (в минутах) за период [from, till].
// Порядок — хронологический (от старой к новой). Метод сам выполняет пагинацию,
// потому что MOEX отдаёт не более 500 свечей за один запрос.
//
// Публичный API MOEX ISS отдаёт нативно только интервалы 1, 10, 60 (минуты) и 1440 (день).
// Остальные внутридневные интервалы (5, 15, 30 и т.п.) MOEX напрямую НЕ предоставляет,
// поэтому они синтезируются: качаются 1-минутные свечи за тот же период и агрегируются
// в целевой интервал (см. resampleMinutes).
func (c *Client) Candles(ctx context.Context, ticker string, intervalMinutes int, from, till time.Time) ([]Candle, error) {
	observation, err := c.ObservedCandles(ctx, ticker, intervalMinutes, from, till, 0)
	return observation.Candles, err
}

// ObservedCandles preserves the receipt time when a current-day response goes
// back to an earlier source candle. A zero maxAge requests an ordinary read.
func (c *Client) ObservedCandles(ctx context.Context, ticker string, intervalMinutes int, from, till time.Time, maxAge time.Duration) (CandleObservation, error) {
	if ctx == nil {
		return CandleObservation{}, fmt.Errorf("MOEX candle context required")
	}
	if err := ctx.Err(); err != nil {
		return CandleObservation{}, err
	}
	if err := validCandleRequest(ticker, intervalMinutes, from, till); err != nil {
		return CandleObservation{}, err
	}
	native := moexServes(intervalMinutes)
	code := 1
	if native {
		code = codeOf(intervalMinutes)
	}
	bars, err := c.fetchRuntimeInterval(ctx, ticker, code, from, till, time.Now())
	if err != nil {
		return CandleObservation{}, err
	}
	if err := ctx.Err(); err != nil {
		return CandleObservation{}, err
	}
	observation := CandleObservation{Candles: bars, ObservedAt: time.Now()}
	var tail time.Time
	if len(bars) > 0 {
		tail = bars[len(bars)-1].Begin
	}
	if !native {
		observation.Candles = resampleMinutes(bars, intervalMinutes)
	}
	if c.runtimeHistory != nil && candleWork(ctx) == nil && maxAge > 0 && intervalMinutes < 1440 &&
		sameMoscowDate(till, observation.ObservedAt) {
		key := candleDateRange{ticker, from.In(moscowLoc).Format(time.DateOnly), till.In(moscowLoc).Format(time.DateOnly), intervalMinutes}
		return c.runtimeHistory.observe(key, tail, observation, maxAge)
	}
	return observation, nil
}

// moexServes — раздаёт ли MOEX ISS интервал нативно. Проверено живыми запросами:
// данные приходят только для 1, 10, 60 минут и 1440 (день, код 24); для 3/5/15/30/120/240 —
// пустой массив.
func moexServes(minutes int) bool {
	return minutes == 1 || minutes == 10 || minutes == 60 || minutes == 1440
}

// codeOf переводит интервал в минутах в код MOEX: "1440 мин" → 24 (дневные свечи),
// остальные совпадают с числом минут.
func codeOf(minutes int) int {
	if minutes == 1440 {
		return 24
	}
	return minutes
}

// fetchInterval выполняет постраничную загрузку свечей заданного кода интервала за период
// [from, till]. Возвращает хронологический список.
func (c *Client) fetchInterval(ctx context.Context, ticker string, intervalCode int, from, till time.Time) ([]Candle, error) {
	v := url.Values{
		"iss.meta": {"off"},
		"from":     {from.In(moscowLoc).Format("2006-01-02")},
		"till":     {till.In(moscowLoc).Format("2006-01-02")},
		"interval": {strconv.Itoa(intervalCode)},
	}
	// columns как <block>.<column> в одном поле — отдаём открытый контракт на candles.
	// MOEX по умолчанию отдаёт все колонки блока candles, поэтому columns не задаём.

	var candles []Candle
	firstDay, _ := time.ParseInLocation("2006-01-02", v.Get("from"), moscowLoc)
	lastDay, _ := time.ParseInLocation("2006-01-02", v.Get("till"), moscowLoc)
	endExclusive := lastDay.AddDate(0, 0, 1)
	for start := 0; ; {
		v.Set("start", strconv.Itoa(start))
		page, err := c.candlePage(ctx, ticker, v)
		if err != nil {
			return nil, err
		}
		// Every response declares its own column order. A short nonempty page
		// is not independent proof that the source has no more observations.
		idx := candleColumnIndices(page.columns)
		if len(page.data) == 0 {
			break
		}
		if err := candleSpend(ctx, len(page.data), 0, 0); err != nil {
			return nil, err
		}
		for _, row := range page.data {
			candle, err := decodeCandleRow(row, idx)
			if err != nil {
				return nil, err
			}
			if candle.Begin.Before(firstDay) || !candle.Begin.Before(endExclusive) || len(candles) > 0 && !candle.Begin.After(candles[len(candles)-1].Begin) {
				return nil, fmt.Errorf("MOEX candle time is outside requested dates or not strictly advancing")
			}
			candles = append(candles, candle)
		}
		if len(page.data) > int(^uint(0)>>1)-start {
			return nil, fmt.Errorf("MOEX candle pagination offset overflow")
		}
		start += len(page.data)
	}

	return candles, nil
}

// resampleMinutes агрегирует 1-минутные свечи в более крупные (минуты должно быть >= 1 и
// нацело делить минуту — иначе без изменений). Бакет строится по целочисленной границе
// интервала: Open — первая 1-мин свеча, High/Low — максимум/минимум, Close — последняя,
// Volume — сумма, Begin — начало бакета. Вход хронологический; выход тоже.
func resampleMinutes(candles []Candle, minutes int) []Candle {
	if minutes <= 1 || len(candles) == 0 {
		return candles
	}
	step := int64(minutes * 60)
	out := make([]Candle, 0, len(candles)/minutes+1)
	var cur *Candle
	var curBucket int64 = -1
	for i := range candles {
		c := candles[i]
		bucket := c.Begin.Unix() / step
		if cur != nil && bucket == curBucket {
			if c.High > cur.High {
				cur.High = c.High
			}
			if c.Low < cur.Low {
				cur.Low = c.Low
			}
			cur.Close = c.Close
			cur.AddVolume(c)
			continue
		}
		// Новый бакет: начинаем с копии текущей свечи.
		b := c
		b.Begin = time.Unix(bucket*step, 0).In(moscowLoc)
		out = append(out, b)
		cur = &out[len(out)-1]
		curBucket = bucket
	}
	return out
}

type candlePage struct {
	columns []string
	data    [][]any
	raw     []byte
}

// candlePage выполняет один запрос страницы свечей (до 500 шт). Ретрай покрывает не
// только HTTP-ошибку, но и сбой чтения/декодирования тела (оборванный поток даёт
// «unexpected EOF») — иначе единичный сбой страницы убивал бы весь тикер. Ждёт слот
// RPS в singleGet.
func (c *Client) candlePage(ctx context.Context, ticker string, v url.Values) (candlePage, error) {
	var page candlePage
	do := func() error {
		if err := candleSpend(ctx, 0, 1, 0); err != nil {
			return err
		}
		resp, err := c.singleGet(ctx, "securities/"+ticker+"/candles.json", v)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		allowed, err := candleReadAllowance(ctx, maxCandlePageBytes)
		if err != nil {
			return err
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, allowed+1))
		if spendErr := candleSpend(ctx, 0, 0, min(int64(len(raw)), allowed)); spendErr != nil {
			return spendErr
		}
		if err != nil {
			return fmt.Errorf("read candles: %w", err)
		}
		if int64(len(raw)) > allowed {
			if allowed < maxCandlePageBytes {
				return ErrCandleBudget
			}
			return fmt.Errorf("MOEX candle page exceeds byte boundary")
		}
		page, err = decodeCandlePage(raw)
		if err != nil {
			return err
		}
		page.raw = raw

		return nil
	}
	if c.retry.Attempts > 1 {
		var refusal error
		call := func() error {
			err := do()
			if errors.Is(err, ErrCandleBudget) {
				refusal = err
				return nil
			}
			return err
		}
		if err := datacenter.Retry(ctx, c.retry, call); err != nil {
			return candlePage{}, err
		}
		if refusal != nil {
			return candlePage{}, refusal
		}
		return page, nil
	}
	if err := do(); err != nil {
		return candlePage{}, err
	}
	return page, nil
}

type colIdx struct{ open, close, high, low, volume, value, begin int }

func candleColumnIndices(cols []string) colIdx {
	res := colIdx{open: -1, close: -1, high: -1, low: -1, volume: -1, value: -1, begin: -1}
	for i, c := range cols {
		switch c {
		case "open":
			res.open = i
		case "close":
			res.close = i
		case "high":
			res.high = i
		case "low":
			res.low = i
		case "volume":
			res.volume = i
		case "value":
			res.value = i
		case "begin":
			res.begin = i
		}
	}
	return res
}

// get выполняет запрос с ретраями (datacenter.Retry) и под контролем RPS.
func (c *Client) get(ctx context.Context, path string, v url.Values) (*http.Response, error) {
	var resp *http.Response
	call := func() error {
		// Ожидание RPS вынесено в singleGet — оно должно действовать и в цикле
		// ретраев candlePage (там вызывается singleGet напрямую), чтобы не задваивать паузу.
		r, err := c.singleGet(ctx, path, v)
		if err != nil {
			return err
		}
		resp = r
		return nil
	}
	if c.retry.Attempts > 1 {
		if err := datacenter.Retry(ctx, c.retry, call); err != nil {
			return nil, err
		}
		return resp, nil
	}
	if err := call(); err != nil {
		return nil, err
	}
	return resp, nil
}

// singleGet выполняет один запрос и закрывает тело при не-200 ответе. ЖДЁТ слот
// RPS (лимитер) и просит сервер НЕ сжимать ответ gzip: Go прозрачно распаковывает
// только когда сам запросил gzip, а на обрезанном/битом сжатом потоке декодирование
// падает с «unexpected EOF» при том, что curl тот же запрос отдаёт валидно.
func (c *Client) singleGet(ctx context.Context, path string, v url.Values) (*http.Response, error) {
	if c.limiter != nil {
		wait := c.limiter.Wait
		if c.runtimeHistory != nil && ctx != nil && ctx.Value(priorityCandleReadKey{}) != true {
			wait = c.limiter.WaitBackground
		}
		if err := wait(ctx); err != nil {
			return nil, err
		}
	}
	u := issBoard + "/" + path
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.URL.RawQuery = v.Encode()
	req.Header.Set("User-Agent", "tradertip/1.0")
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		resp.Body.Close()
		return nil, fmt.Errorf("MOEX: http %d: %s", resp.StatusCode, body)
	}
	return resp, nil
}
