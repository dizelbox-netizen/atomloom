package moex

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strconv"

	"tradertip/internal/strictjson"
)

const maxReferenceResponseBytes = 4 << 20

type referenceTable struct {
	Columns []string `json:"columns"`
	Data    [][]any  `json:"data"`
}

type referenceDocument struct {
	Securities *referenceTable `json:"securities"`
	MarketData *referenceTable `json:"marketdata"`
	Borders    *referenceTable `json:"borders"`
}

func referenceRequest(ctx context.Context, ticker string) error {
	if ctx == nil {
		return fmt.Errorf("MOEX reference context required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if ticker != "" && !referenceTicker(ticker) {
		return fmt.Errorf("invalid MOEX reference ticker")
	}
	return nil
}

func referenceTicker(ticker string) bool {
	if ticker == "" || len(ticker) > 32 {
		return false
	}
	for _, ch := range ticker {
		if ch != '_' && ch != '-' && (ch < 'A' || ch > 'Z') && (ch < 'a' || ch > 'z') && (ch < '0' || ch > '9') {
			return false
		}
	}
	return true
}

func decodeReferenceResponse(body io.Reader) (referenceDocument, error) {
	raw, err := io.ReadAll(io.LimitReader(body, maxReferenceResponseBytes+1))
	if err != nil {
		return referenceDocument{}, fmt.Errorf("read MOEX reference response: %w", err)
	}
	if len(raw) > maxReferenceResponseBytes {
		return referenceDocument{}, fmt.Errorf("MOEX reference response exceeds byte boundary")
	}
	if err := strictjson.Check(raw); err != nil {
		return referenceDocument{}, fmt.Errorf("invalid MOEX reference JSON: %w", err)
	}
	var document referenceDocument
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&document); err != nil {
		return referenceDocument{}, fmt.Errorf("decode MOEX reference response: %w", err)
	}
	return document, nil
}

// Validate the whole table before returning any partial reference information.
func referenceColumns(table *referenceTable, required ...string) (map[string]int, error) {
	if table == nil || table.Data == nil || len(table.Columns) == 0 {
		return nil, fmt.Errorf("MOEX reference table/columns/data unavailable")
	}
	indices := make(map[string]int, len(table.Columns))
	for index, name := range table.Columns {
		if _, exists := indices[name]; name == "" || exists {
			return nil, fmt.Errorf("MOEX reference columns are empty or duplicated")
		}
		indices[name] = index
	}
	for _, name := range required {
		if _, exists := indices[name]; !exists {
			return nil, fmt.Errorf("MOEX reference column %s unavailable", name)
		}
	}
	for _, row := range table.Data {
		if len(row) != len(table.Columns) {
			return nil, fmt.Errorf("MOEX reference row width differs from columns")
		}
	}
	return indices, nil
}

func referenceIdentities(table *referenceTable, index int) (map[string][]any, error) {
	identities := make(map[string][]any, len(table.Data))
	for _, row := range table.Data {
		ticker, ok := row[index].(string)
		if !ok || !referenceTicker(ticker) {
			return nil, fmt.Errorf("MOEX reference SECID unavailable or invalid")
		}
		if _, exists := identities[ticker]; exists {
			return nil, fmt.Errorf("MOEX reference SECID %s is duplicated", ticker)
		}
		identities[ticker] = row
	}
	return identities, nil
}

func toFloat(value any) (float64, error) {
	var number float64
	var err error
	switch typed := value.(type) {
	case float64:
		number = typed
	case int:
		number = float64(typed)
	case json.Number:
		number, err = typed.Float64()
	case string:
		number, err = strconv.ParseFloat(typed, 64)
	default:
		return 0, fmt.Errorf("MOEX numeric value unavailable or invalid")
	}
	if err != nil || math.IsNaN(number) || math.IsInf(number, 0) {
		return 0, fmt.Errorf("MOEX numeric value must be finite")
	}
	return number, nil
}

func toInt(value any) (int, error) {
	switch typed := value.(type) {
	case int:
		if typed >= 0 {
			return typed, nil
		}
	case float64:
		// Old callers may provide a decoded float. Never truncate fractions or
		// claim exact source integers after float64 has lost their precision.
		if !math.IsNaN(typed) && !math.IsInf(typed, 0) && typed >= 0 && typed <= 1<<53-1 && math.Trunc(typed) == typed {
			return candleVolume(strconv.FormatFloat(typed, 'g', -1, 64))
		}
	case string, json.Number:
		return candleVolume(typed)
	}
	return 0, fmt.Errorf("MOEX integer must be exact, nonnegative and representable")
}
