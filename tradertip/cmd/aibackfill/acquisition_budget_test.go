package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/moex"
)

type acquisitionBudgetTransport struct {
	trace []int
	fail  bool
}

func (s *acquisitionBudgetTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != "iss.moex.com" || r.Method != http.MethodGet {
		return nil, fmt.Errorf("unexpected synthetic request")
	}
	offset, err := strconv.Atoi(r.URL.Query().Get("start"))
	if err != nil {
		return nil, err
	}
	s.trace = append(s.trace, offset)
	if len(s.trace) > 20 {
		return nil, fmt.Errorf("bounded test request budget exhausted")
	}
	if s.fail && offset >= 1000 {
		return nil, fmt.Errorf("synthetic interrupted download")
	}
	var rows [][]any
	for i := offset; i < 1800 && i < offset+500; i++ {
		day, minute := i/600, i%600
		at := time.Date(2018, 1, 10+day, 10, 0, 0, 0, time.FixedZone("MSK", 10800)).Add(time.Duration(minute) * time.Minute)
		rows = append(rows, []any{100., 100., 101., 99., 1000, at.Format("2006-01-02 15:04:05")})
	}
	if rows == nil {
		rows = [][]any{}
	}
	raw, _ := json.Marshal(map[string]any{"candles": map[string]any{"columns": []string{"open", "close", "high", "low", "volume", "begin"}, "data": rows}})
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(raw))), Request: r}, nil
}

func acquisitionBudgetFixture(t *testing.T, rows int) (aistrat.Config, *aistrat.AIStrategy, *importJob, string, *acquisitionBudgetTransport) {
	t.Helper()
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	cfg.AnalysisIntervalMin = 1
	cfg.Model.Trees, cfg.Model.Depth, cfg.Model.ValDays = 4, 2, 0
	cfg.CatchUpWork.MaxRows, cfg.CatchUpWork.MaxDays = rows, 1
	ai := aistrat.NewAIStrategy(cfg, nil)
	configuration, err := ai.ResearchConfigurationID()
	if err != nil {
		t.Fatal(err)
	}
	j, err := openImportJob(context.Background(), filepath.Join(cfg.BaseDir(), "history-import"), configuration, []string{"SBER"}, 1, 4, false, time.Date(2018, 1, 15, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	transport := &acquisitionBudgetTransport{}
	prior := http.DefaultTransport
	http.DefaultTransport = transport
	t.Cleanup(func() { http.DefaultTransport = prior })
	return cfg, ai, j, configuration, transport
}

func TestAcquisitionBudgetStopsBeforeWholeSourceDownload(t *testing.T) {
	cfg, ai, j, _, transport := acquisitionBudgetFixture(t, 1000)
	out, err := runImportJob(context.Background(), cfg, ai, j, moex.New(time.Second), nil)
	t.Logf("MCA1_BOUND trace=%v out=%+v err=%v", transport.trace, out, err)
	if err == nil || out.DataComplete || ai.DatasetSize() != 0 {
		t.Fatal("over-budget source admitted", out, err)
	}
	if !errors.Is(err, aistrat.ErrWorkBudget) {
		t.Fatal("resource refusal lost classification", err)
	}
	if len(transport.trace) > 3 {
		t.Fatalf("worker row allowance checked after downloading whole source: %v", transport.trace)
	}
}

func TestAcquisitionBudgetResumeRetainsReceivedPrefix(t *testing.T) {
	cfg, ai, j, configuration, transport := acquisitionBudgetFixture(t, 10000)
	transport.fail = true
	first, err := runImportJob(context.Background(), cfg, ai, j, moex.New(time.Second), nil)
	if err == nil || first.DataComplete || ai.DatasetSize() != 0 {
		t.Fatal("interrupted source admitted", first, err)
	}
	firstTrace := append([]int(nil), transport.trace...)
	transport.trace = nil
	transport.fail = false
	reopened, err := openImportJob(context.Background(), j.root, configuration, j.plan.Tickers, 1, 4, true, j.plan.AsOf.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	out, err := runImportJob(context.Background(), cfg, aistrat.NewAIStrategy(cfg, nil), reopened, moex.New(time.Second), nil)
	t.Logf("MCA1_RESUME first=%v next=%v out=%+v err=%v", firstTrace, transport.trace, out, err)
	if len(transport.trace) == 0 || transport.trace[0] < 999 {
		t.Fatalf("successful received prefix downloaded again: first=%v resumed=%v", firstTrace, transport.trace)
	}
	if err != nil || !out.DataComplete {
		t.Fatal("resumed source did not complete", out, err)
	}
}
