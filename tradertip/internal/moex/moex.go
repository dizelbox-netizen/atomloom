// Package moex предоставляет клиент к публичному API Московской биржи (ISS).
// Источник: https://iss.moex.com — бесплатный, без авторизации.
package moex

import (
	"context"
	"encoding/json"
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
}

// Client — HTTP-клиент к MOEX ISS. Поддерживает контроль частоты запросов (RPS)
// и ретраи (блок данных/исполнения) через datacenter.
type Client struct {
	http    *http.Client
	limiter *datacenter.RateLimiter
	retry   datacenter.RetryOpts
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

// LotSizes возвращает размеры лотов всех бумаг доски TQBR одним запросом ISS.
// Значение 1 — запасной вариант, если колонка/тикер отсутствует. Реальные лоты
// критичны для бэктеста: у дешёвых энергетиков они бывают 1 000–100 000 штук.
func (c *Client) LotSizes(ctx context.Context) (map[string]int, error) {
	resp, err := c.get(ctx, "securities.json", url.Values{
		"iss.meta":           {"off"},
		"iss.only":           {"securities"},
		"securities.columns": {"SECID,LOTSIZE"},
	})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var doc struct {
		Securities struct {
			Columns []string `json:"columns"`
			Data    [][]any  `json:"data"`
		} `json:"securities"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return nil, fmt.Errorf("decode lot sizes: %w", err)
	}
	secIdx, lotIdx := -1, -1
	for i, col := range doc.Securities.Columns {
		switch col {
		case "SECID":
			secIdx = i
		case "LOTSIZE":
			lotIdx = i
		}
	}
	if secIdx < 0 || lotIdx < 0 {
		return nil, fmt.Errorf("MOEX: нет колонок SECID/LOTSIZE")
	}
	out := make(map[string]int, len(doc.Securities.Data))
	for _, row := range doc.Securities.Data {
		if len(row) <= secIdx || len(row) <= lotIdx {
			continue
		}
		ticker, ok := row[secIdx].(string)
		if !ok || ticker == "" {
			continue
		}
		lot, err := toInt(row[lotIdx])
		if err != nil || lot < 1 {
			continue
		}
		out[ticker] = lot
	}
	return out, nil
}

// LastPrice возвращает последнюю цену (LAST) и название бумаги по тикеру.
func (c *Client) LastPrice(ctx context.Context, ticker string) (price float64, shortName string, err error) {
	resp, err := c.get(ctx, "securities/"+ticker+".json", url.Values{
		"iss.meta":           {"off"},
		"iss.only":           {"securities,marketdata"},
		"columns":            {"SECID,SHORTNAME,LAST"},
		"marketdata.columns": {"SECID,LAST"},
	})
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()

	var doc struct {
		MarketData struct {
			Data [][]any `json:"data"`
		} `json:"marketdata"`
		Securities struct {
			Data [][]any `json:"data"`
		} `json:"securities"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return 0, "", fmt.Errorf("decode quote: %w", err)
	}
	if len(doc.MarketData.Data) == 0 || len(doc.MarketData.Data[0]) < 2 {
		return 0, "", fmt.Errorf("тикер %q не найден на MOEX", ticker)
	}
	last := doc.MarketData.Data[0][1]
	price, err = toFloat(last)
	if err != nil {
		return 0, "", fmt.Errorf("LAST: %w", err)
	}
	if len(doc.Securities.Data) > 0 && len(doc.Securities.Data[0]) > 1 {
		if s, ok := doc.Securities.Data[0][1].(string); ok {
			shortName = s
		}
	}
	return price, shortName, nil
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
	// Нативные интервалы MOEX ISS (проверено эмпирически): 1, 10, 60 и 1440 (день).
	if !moexServes(intervalMinutes) {
		// 5-мин и другие нестандартные внутридневные — агрегируем из 1-минутных.
		one, err := c.fetchInterval(ctx, ticker, 1, from, till)
		if err != nil {
			return nil, err
		}
		return resampleMinutes(one, intervalMinutes), nil
	}
	return c.fetchInterval(ctx, ticker, codeOf(intervalMinutes), from, till)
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
		"from":     {from.Format("2006-01-02")},
		"till":     {till.Format("2006-01-02")},
		"interval": {strconv.Itoa(intervalCode)},
	}
	// columns как <block>.<column> в одном поле — отдаём открытый контракт на candles.
	// MOEX по умолчанию отдаёт все колонки блока candles, поэтому columns не задаём.

	idx := colIdx{}
	parsed := false
	var candles []Candle
	for start := 0; ; start += 500 {
		v.Set("start", strconv.Itoa(start))
		page, err := c.candlePage(ctx, ticker, v)
		if err != nil {
			return nil, err
		}
		if !parsed {
			idx = indexOf(page.columns, "open", "close", "high", "low", "volume", "begin")
			if idx.close < 0 || idx.volume < 0 || idx.begin < 0 {
				return nil, fmt.Errorf("MOEX: нет колонок close/volume/begin")
			}
			parsed = true
		}
		for _, row := range page.data {
			c := Candle{}
			// OHLC: MOEX всегда отдаёт колонки open/close/high/low; защищаемся от их
			// отсутствия (idx=-1), чтобы свечные индикаторы (ATR/StochRSI/ADX и др.)
			// работали на полных данных High/Low, а не нулевых.
			if idx.low >= 0 {
				if c.Low, err = toFloat(row[idx.low]); err != nil {
					return nil, fmt.Errorf("low: %w", err)
				}
			}
			if idx.high >= 0 {
				if c.High, err = toFloat(row[idx.high]); err != nil {
					return nil, fmt.Errorf("high: %w", err)
				}
			}
			if idx.open >= 0 {
				if c.Open, err = toFloat(row[idx.open]); err != nil {
					return nil, fmt.Errorf("open: %w", err)
				}
			}
			if c.Close, err = toFloat(row[idx.close]); err != nil {
				return nil, fmt.Errorf("close: %w", err)
			}
			if c.Volume, err = toInt(row[idx.volume]); err != nil {
				return nil, fmt.Errorf("volume: %w", err)
			}
			if t, ok := row[idx.begin].(string); ok {
				// begin — в биржевом времени МСК: парсим в московском поясе, иначе
				// момент свечи уедет на 3 ч (см. moscowLoc).
				if parsedTime, perr := time.ParseInLocation("2006-01-02 15:04:05", t, moscowLoc); perr == nil {
					c.Begin = parsedTime
				} else {
					return nil, fmt.Errorf("begin %q: %w", t, perr)
				}
			}
			candles = append(candles, c)
		}
		// Страница меньше лимита — данных больше нет.
		if len(page.data) < 500 {
			break
		}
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
			cur.Volume += c.Volume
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
}

// candlePage выполняет один запрос страницы свечей (до 500 шт). Ретрай покрывает не
// только HTTP-ошибку, но и сбой чтения/декодирования тела (оборванный поток даёт
// «unexpected EOF») — иначе единичный сбой страницы убивал бы весь тикер. Ждёт слот
// RPS в singleGet.
func (c *Client) candlePage(ctx context.Context, ticker string, v url.Values) (candlePage, error) {
	var page candlePage
	do := func() error {
		resp, err := c.singleGet(ctx, "securities/"+ticker+"/candles.json", v)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		var doc struct {
			Candles struct {
				Columns []string `json:"columns"`
				Data    [][]any  `json:"data"`
			} `json:"candles"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
			return fmt.Errorf("decode candles: %w", err)
		}
		page = candlePage{columns: doc.Candles.Columns, data: doc.Candles.Data}
		return nil
	}
	if c.retry.Attempts > 1 {
		if err := datacenter.Retry(ctx, c.retry, do); err != nil {
			return candlePage{}, err
		}
		return page, nil
	}
	if err := do(); err != nil {
		return candlePage{}, err
	}
	return page, nil
}

type colIdx struct{ open, close, high, low, volume, begin int }

func indexOf(cols []string, names ...string) colIdx {
	res := colIdx{open: -1, close: -1, high: -1, low: -1, volume: -1, begin: -1}
	for i, c := range cols {
		for _, n := range names {
			if c == n {
				switch n {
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
				case "begin":
					res.begin = i
				}
			}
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
		if err := c.limiter.Wait(ctx); err != nil {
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

func toFloat(v any) (float64, error) {
	switch t := v.(type) {
	case float64:
		return t, nil
	case string:
		return strconv.ParseFloat(t, 64)
	case nil:
		return 0, fmt.Errorf("пустое значение")
	default:
		return 0, fmt.Errorf("неожиданный тип %T", v)
	}
}

func toInt(v any) (int, error) {
	switch t := v.(type) {
	case float64:
		return int(t), nil
	case int:
		return t, nil
	case string:
		return strconv.Atoi(t)
	case nil:
		return 0, nil
	default:
		return 0, fmt.Errorf("неожиданный тип %T", v)
	}
}
