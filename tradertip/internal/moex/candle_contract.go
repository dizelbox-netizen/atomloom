package moex

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
	"time"

	"tradertip/internal/strictjson"
)

// One ISS page is a bounded protocol message, not an entire historical series.
const maxCandlePageBytes = 4 << 20

// ErrUnverifiedCandleVenue means the source did not establish the exchange
// venue required by the caller.
var ErrUnverifiedCandleVenue = errors.New("candle exchange venue is unverified")

func validCandleRequest(ticker string, minutes int, from, through time.Time) error {
	if ticker == "" || len(ticker) > 32 || minutes < 1 || minutes > 1440 || from.IsZero() || through.IsZero() || through.Before(from) {
		return fmt.Errorf("invalid MOEX candle ticker, interval or period")
	}
	for _, ch := range ticker {
		if ch != '_' && ch != '-' && (ch < 'A' || ch > 'Z') && (ch < 'a' || ch > 'z') && (ch < '0' || ch > '9') {
			return fmt.Errorf("invalid MOEX candle ticker")
		}
	}
	return nil
}

func decodeCandlePage(raw []byte) (candlePage, error) {
	if len(raw) > maxCandlePageBytes {
		return candlePage{}, fmt.Errorf("MOEX candle page exceeds byte boundary")
	}
	if err := strictjson.Check(raw); err != nil {
		return candlePage{}, fmt.Errorf("invalid MOEX candle JSON: %w", err)
	}
	var doc struct {
		Candles *struct {
			Columns []string `json:"columns"`
			Data    [][]any  `json:"data"`
		} `json:"candles"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&doc); err != nil {
		return candlePage{}, fmt.Errorf("decode candles: %w", err)
	}
	if doc.Candles == nil || doc.Candles.Data == nil {
		return candlePage{}, fmt.Errorf("MOEX candle block/data array unavailable")
	}
	columns := doc.Candles.Columns
	seen := make(map[string]bool, len(columns))
	for _, name := range columns {
		if name == "" || seen[name] {
			return candlePage{}, fmt.Errorf("MOEX candle columns are empty or duplicated")
		}
		seen[name] = true
	}
	for _, name := range []string{"open", "close", "high", "low", "volume", "begin"} {
		if !seen[name] {
			return candlePage{}, fmt.Errorf("MOEX candle column %s unavailable", name)
		}
	}
	for _, row := range doc.Candles.Data {
		if len(row) != len(columns) {
			return candlePage{}, fmt.Errorf("MOEX candle row width differs from columns")
		}
	}
	return candlePage{columns: columns, data: doc.Candles.Data}, nil
}

func candleNumericText(value any) (string, error) {
	switch number := value.(type) {
	case json.Number:
		return string(number), nil
	case string:
		return number, nil
	default:
		return "", fmt.Errorf("MOEX candle numeric value unavailable")
	}
}

func candlePrice(value any) (float64, error) {
	text, err := candleNumericText(value)
	if err != nil {
		return 0, err
	}
	price, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(price) || math.IsInf(price, 0) || price <= 0 {
		return 0, fmt.Errorf("MOEX candle price must be finite and positive")
	}
	return price, nil
}

func candleVolume(value any) (int, error) {
	text, err := candleNumericText(value)
	if err != nil {
		return 0, err
	}
	if integer, err := strconv.ParseInt(text, 10, strconv.IntSize); err == nil && integer >= 0 {
		return int(integer), nil
	}
	// A short exponent string must not request an unbounded big-number allocation.
	if len(text) > 128 {
		return 0, fmt.Errorf("MOEX candle volume representation exceeds boundary")
	}
	if at := strings.LastIndexAny(text, "eE"); at >= 0 {
		exponent, err := strconv.Atoi(text[at+1:])
		if err != nil || exponent < -128 || exponent > 128 {
			return 0, fmt.Errorf("MOEX candle volume exponent exceeds boundary")
		}
	}
	// ISS may represent integral volume as decimal/scientific JSON numbers.
	// Never route it through float64 or truncate a fractional observation.
	number, ok := new(big.Rat).SetString(text)
	if !json.Valid([]byte(text)) || !ok || !number.IsInt() || number.Sign() < 0 || !number.Num().IsInt64() || number.Num().Int64() > int64(^uint(0)>>1) {
		return 0, fmt.Errorf("MOEX candle volume must be an exact nonnegative representable integer")
	}
	return int(number.Num().Int64()), nil
}

func decodeCandleRow(row []any, idx colIdx) (Candle, error) {
	var candle Candle
	var err error
	if candle.Open, err = candlePrice(row[idx.open]); err != nil {
		return Candle{}, err
	}
	if candle.Close, err = candlePrice(row[idx.close]); err != nil {
		return Candle{}, err
	}
	if candle.High, err = candlePrice(row[idx.high]); err != nil {
		return Candle{}, err
	}
	if candle.Low, err = candlePrice(row[idx.low]); err != nil {
		return Candle{}, err
	}
	if candle.Low > candle.High || candle.Open < candle.Low || candle.Open > candle.High || candle.Close < candle.Low || candle.Close > candle.High {
		return Candle{}, fmt.Errorf("MOEX candle OHLC bounds are inconsistent")
	}
	if candle.Volume, err = candleVolume(row[idx.volume]); err != nil {
		return Candle{}, err
	}
	if idx.value >= 0 {
		// Older pages omit the optional value. A damaged value is likewise
		// unavailable, while the independently checked OHLCV remains usable.
		if value, err := candlePrice(row[idx.value]); err == nil {
			candle.TradedValue = value
		}
	}
	stamp, ok := row[idx.begin].(string)
	if !ok {
		return Candle{}, fmt.Errorf("MOEX candle begin must be an exchange-local timestamp")
	}
	candle.Begin, err = time.ParseInLocation("2006-01-02 15:04:05", stamp, moscowLoc)
	if err != nil || candle.Begin.Second() != 0 || candle.Begin.Nanosecond() != 0 {
		return Candle{}, fmt.Errorf("MOEX candle begin must be a valid whole-minute timestamp")
	}
	return candle, nil
}
