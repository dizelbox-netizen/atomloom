package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/moex"
)

type streamImportTransport struct{ calls int }

func (s *streamImportTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != "iss.moex.com" || r.Method != http.MethodGet {
		return nil, fmt.Errorf("unexpected synthetic request")
	}
	s.calls++
	if s.calls > 80 {
		return nil, fmt.Errorf("finite synthetic HTTP budget exhausted")
	}
	offset, err := strconv.Atoi(r.URL.Query().Get("start"))
	if err != nil {
		return nil, err
	}
	rows := [][]any{}
	for n := offset; n < 4800 && n < offset+500; n++ {
		day, minute := n/600, n%600
		p := 100 + .02*float64(minute) + math.Sin(float64(minute))*.2
		at := time.Date(2018, 1, 10+day, 10, 0, 0, 0, time.FixedZone("MSK", 10800)).Add(time.Duration(minute) * time.Minute)
		rows = append(rows, []any{p, p + .05, p + .3, p - .3, 1000 + minute, at.Format("2006-01-02 15:04:05")})
	}
	raw, _ := json.Marshal(map[string]any{"candles": map[string]any{"columns": []string{"open", "close", "high", "low", "volume", "begin"}, "data": rows}})
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(raw))), Request: r}, nil
}

func TestStreamImportCompletesHistoryLargerThanUnchangedAllowance(t *testing.T) {
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	cfg.AnalysisIntervalMin = 1
	cfg.Model.Trees, cfg.Model.Depth, cfg.Model.ValDays = 4, 2, 0
	cfg.CatchUpWork.MaxRows, cfg.CatchUpWork.MaxDays = 2500, 1
	ai := aistrat.NewAIStrategy(cfg, nil)
	configuration, err := ai.ResearchConfigurationID()
	if err != nil {
		t.Fatal(err)
	}
	job, err := openImportJob(context.Background(), filepath.Join(cfg.BaseDir(), "history-import"), configuration, []string{"SBER"}, 1, 10, false, time.Date(2018, 1, 20, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	prior := http.DefaultTransport
	transport := &streamImportTransport{}
	http.DefaultTransport = transport
	defer func() { http.DefaultTransport = prior }()
	var result importBatchResult
	for call := 0; call < 6; call++ {
		result, err = runImportJob(context.Background(), cfg, ai, job, moex.New(time.Second), nil)
		if err == nil && result.DataComplete {
			break
		}
		job, err = openImportJob(context.Background(), job.root, configuration, job.plan.Tickers, 1, 10, true, job.plan.AsOf.Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		ai = aistrat.NewAIStrategy(cfg, nil)
	}
	t.Logf("HSI1_STREAM budget=%d source=4800 requestedHTTP=%d result=%+v cause=%v", cfg.CatchUpWork.MaxRows, transport.calls, result, err)
	if !result.DataComplete || result.Completed != 1 || result.TrainingVersion == "" {
		t.Fatal("complete source remains unavailable solely because full-slice adapter exceeds one allowance", result, err)
	}
	if cfg.CatchUpWork.MaxRows != 2500 || ai.Trained() {
		t.Fatal("allowance enlarged or automatic fitting during import")
	}
}
