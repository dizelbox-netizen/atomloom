package aistrat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"tradertip/internal/moex"
)

type archiveFixtureTransport func(*http.Request) (*http.Response, error)

func (f archiveFixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func archiveFixture(t *testing.T, modify ...func([]Bar)) (Config, HistoricalArchiveRequest, []Bar) {
	t.Helper()
	cfg := trainingTestConfig(t)
	cfg.AnalysisIntervalMin = 1
	cfg.CatchUpWork.MaxRows = 2500
	cfg.CatchUpWork.MaxDays = 1
	cfg.Model.ValDays = 0
	var bars []Bar
	for d := 0; d < 3; d++ {
		for i := 0; i < 600; i++ {
			p := 100 + .02*float64(i) + math.Sin(float64(i))*.2
			at := time.Date(2018, 1, 10+d, 10, 0, 0, 0, mskZone).Add(time.Duration(i) * time.Minute)
			bars = append(bars, Bar{Time: at, Open: p, High: p + .3, Low: p - .3, Close: p + .05, Volume: float64(1000 + i), DurationMinutes: 1})
		}
	}
	for _, apply := range modify {
		apply(bars)
	}
	root, err := filepath.Abs(filepath.Join(cfg.BaseDir(), "history-fixture"))
	if err != nil {
		t.Fatal(err)
	}
	request := HistoricalArchiveRequest{Root: root, Source: moex.CandleCaptureRequest{Binding: trainingHash([]byte("synthetic archive plan")), Ticker: "SBER", Interval: 1, From: forecastDate(bars[0].Time), Through: bars[len(bars)-1].Time.Add(time.Minute)}}
	prior := http.DefaultTransport
	http.DefaultTransport = archiveFixtureTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "iss.moex.com" {
			return nil, fmt.Errorf("unexpected synthetic host")
		}
		offset, _ := strconv.Atoi(r.URL.Query().Get("start"))
		rows := [][]any{}
		for i := offset; i < len(bars) && i < offset+500; i++ {
			b := bars[i]
			rows = append(rows, []any{b.Open, b.Close, b.High, b.Low, int(b.Volume), b.Time.Format("2006-01-02 15:04:05")})
		}
		raw, _ := json.Marshal(map[string]any{"candles": map[string]any{"columns": []string{"open", "close", "high", "low", "volume", "begin"}, "data": rows}})
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(raw)), Request: r}, nil
	})
	out, err := moex.New(time.Second).CaptureCandles(context.Background(), root, request.Source, moex.CandleLimits{MaxRows: 10000, MaxBytes: 8 << 20, MaxRequests: 100})
	http.DefaultTransport = prior
	if err != nil || !out.Complete {
		t.Fatal(out, err)
	}
	request.Snapshot = out.SnapshotID
	return cfg, request, bars
}

func archiveRunToEnd(t *testing.T, cfg Config, request HistoricalArchiveRequest, before string) HistoricalArchiveResult {
	t.Helper()
	s := NewAIStrategy(cfg, nil)
	var out HistoricalArchiveResult
	for calls := 0; calls < 100; calls++ {
		var err error
		out, err = s.ImportHistoricalArchiveContext(context.Background(), request, before)
		if err != nil {
			t.Fatal("archive step", calls, out, err)
		}
		if out.DataComplete {
			return out
		}
		if out.StateID == "" || out.StateID == before {
			t.Fatal("archive stalled", out)
		}
		before = out.StateID
		s = NewAIStrategy(cfg, nil)
	}
	t.Fatal("finite archive fixture budget exhausted")
	return out
}

func TestImportArchiveMatchesCorrectedFullAndStaysPrivateBeforeEOF(t *testing.T) {
	cfg, request, bars := archiveFixture(t)
	s := NewAIStrategy(cfg, nil)
	before := catchUpView(t, cfg).id
	first, err := s.ImportHistoricalArchiveContext(context.Background(), request, "")
	if err != nil || first.DataComplete || first.StateID == "" {
		t.Fatal(first, err)
	}
	if catchUpView(t, cfg).id != before || s.DatasetSize() != 0 || s.Trained() {
		t.Fatal("staging published incomplete source")
	}
	if _, err := os.Stat(filepath.Join(cfg.BaseDir(), "raw", "2018", "01", "10", "SBER.txt")); !os.IsNotExist(err) {
		t.Fatal("raw escaped staging before EOF", err)
	}
	if _, err := NewDayAnalyzer(cfg, nil, nil).AppendToDatasetContext(context.Background(), []LabeledBar{trainingTestRow(0)}); !errors.Is(err, ErrDailyResearchReview) {
		t.Fatal("different research bypassed pending-source hold", err)
	}
	out := archiveRunToEnd(t, cfg, request, first.StateID)
	if !out.DataComplete || out.NativeRows != len(bars) || out.Days != 3 || out.TrainingVersion == before {
		t.Fatal(out)
	}
	controlCfg := cfg
	controlCfg.Storage.Path = t.TempDir()
	controlCfg.CatchUpWork.MaxDays = 10
	control := NewAIStrategy(controlCfg, nil)
	full, err := control.BackfillTickerAtContext(context.Background(), "SBER", bars, 1, request.Source.Through)
	if err != nil {
		t.Fatal(full, err)
	}
	got, err := NewAIStrategy(cfg, nil).LoadDatasetFromDisk(time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	want, err := control.LoadDatasetFromDisk(time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(got)
	b, _ := json.Marshal(want)
	if !bytes.Equal(a, b) || len(got) == 0 {
		t.Fatal("streamed labels/features differ from corrected full", len(got), len(want))
	}
	for d := 10; d < 13; d++ {
		relative := fmt.Sprintf("raw/2018/01/%02d/SBER.txt", d)
		a, e := os.ReadFile(filepath.Join(cfg.BaseDir(), filepath.FromSlash(relative)))
		b, f := os.ReadFile(filepath.Join(controlCfg.BaseDir(), filepath.FromSlash(relative)))
		if e != nil || f != nil || !bytes.Equal(a, b) {
			t.Fatal("raw not exact", d, e, f)
		}
	}
	if hold, err := archiveReadHold(context.Background(), cfg); err != nil || hold != "" {
		t.Fatal("completed hold not released", hold, err)
	}
}

func TestImportArchiveCorruptTailNeverPublishesAndCanRetire(t *testing.T) {
	cfg, request, _ := archiveFixture(t)
	s := NewAIStrategy(cfg, nil)
	base := catchUpView(t, cfg).id
	out, err := s.ImportHistoricalArchiveContext(context.Background(), request, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(request.Root, "pages", "000000000003.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	for calls := 0; calls < 10 && err == nil; calls++ {
		out, err = s.ImportHistoricalArchiveContext(context.Background(), request, out.StateID)
	}
	if err == nil || catchUpView(t, cfg).id != base || s.Trained() {
		t.Fatal("corrupt source published", out, err)
	}
	id, err := archiveRequestID(cfg, request)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RetireHistoricalArchiveContext(context.Background(), id, "synthetic corrupt tail rejected"); err != nil {
		t.Fatal(err)
	}
	if hold, err := archiveReadHold(context.Background(), cfg); err != nil || hold != "" || catchUpView(t, cfg).id != base {
		t.Fatal("retirement changed data/left hold", hold, err)
	}
}

func TestImportArchiveChangedReceiptSourceAndCancellationRefuse(t *testing.T) {
	cfg, request, _ := archiveFixture(t)
	s := NewAIStrategy(cfg, nil)
	out, err := s.ImportHistoricalArchiveContext(context.Background(), request, "")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(archiveStatePath(cfg, out.StateID))
	if err != nil {
		t.Fatal(err)
	}
	var state archiveImportState
	if json.Unmarshal(raw, &state) != nil {
		t.Fatal("fixture")
	}
	state.Rows++
	changed, _ := json.Marshal(state)
	id := trainingHash(changed)
	if err := os.WriteFile(archiveStatePath(cfg, id), changed, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ImportHistoricalArchiveContext(context.Background(), request, id); err == nil {
		t.Fatal("self-hashed unacknowledged state accepted")
	}
	wrong := request
	wrong.Snapshot = trainingHash([]byte("other"))
	if _, err := s.ImportHistoricalArchiveContext(context.Background(), wrong, out.StateID); err == nil {
		t.Fatal("changed source accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.ImportHistoricalArchiveContext(ctx, request, out.StateID); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	archiveRunToEnd(t, cfg, request, out.StateID)
}

func TestImportArchiveCrashHelper(t *testing.T) {
	path := os.Getenv("TRADERTIP_ARCHIVE_CHILD")
	if path == "" {
		t.Skip("explicit process-death helper")
	}
	var input struct {
		Config  Config
		Request HistoricalArchiveRequest
		Phase   string
	}
	raw, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(raw, &input) != nil {
		t.Fatal(err)
	}
	s := NewAIStrategy(input.Config, func(line string) {
		if input.Phase != "publish" && strings.Contains(line, "historical import day committed") || input.Phase == "publish" && strings.Contains(line, "historical archive dataset published") {
			os.Exit(73)
		}
	})
	before := ""
	for calls := 0; calls < 100; calls++ {
		out, err := s.ImportHistoricalArchiveContext(context.Background(), input.Request, before)
		if err != nil {
			t.Fatal(err)
		}
		if out.DataComplete {
			t.Fatal("child missed publication death boundary")
		}
		before = out.StateID
		if input.Phase == "publish" {
			if err := os.WriteFile(path+".state", []byte(before), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Fatal("child did not reach durable staging boundary")
}

func TestImportArchiveActualDeathRequiresReviewAndResumes(t *testing.T) {
	cfg, request, _ := archiveFixture(t)
	input := filepath.Join(t.TempDir(), "request.json")
	raw, _ := json.Marshal(struct {
		Config  Config
		Request HistoricalArchiveRequest
	}{cfg, request})
	if err := os.WriteFile(input, raw, 0600); err != nil {
		t.Fatal(err)
	}
	child := exec.Command(os.Args[0], "-test.run=^TestImportArchiveCrashHelper$", "-test.count=1")
	child.Env = []string{"PATH=/usr/bin:/bin", "TMPDIR=/private/tmp", "TRADERTIP_ARCHIVE_CHILD=" + input}
	output, err := child.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 73 {
		t.Fatal("actual death missed", string(output), err)
	}
	s := NewAIStrategy(cfg, nil)
	if _, err := s.ImportHistoricalArchiveContext(context.Background(), request, ""); !errors.Is(err, ErrDailyResearchReview) {
		t.Fatal("unreviewed crash admitted", err)
	}
	proposal, err := s.InspectResearchReviewContext(context.Background())
	if err != nil || !proposal.EligibleForAbandonment {
		t.Fatal(proposal, err)
	}
	if _, err := s.AbandonResearchReviewContext(context.Background(), proposal.ID, "synthetic process death explicitly reviewed"); err != nil {
		t.Fatal(err)
	}
	archiveRunToEnd(t, cfg, request, "")
}

func TestImportArchiveBudgetDeferralRetainsAcknowledgedProgress(t *testing.T) {
	cfg, request, _ := archiveFixture(t)
	cfg.CatchUpWork.MaxRows = 1000
	before := ""
	deferred := 0
	for calls := 0; calls < 40; calls++ {
		s := NewAIStrategy(cfg, nil)
		out, err := s.ImportHistoricalArchiveContext(context.Background(), request, before)
		if err != nil && !errors.Is(err, ErrWorkBudget) {
			t.Fatal(out, err)
		}
		if errors.Is(err, ErrWorkBudget) {
			deferred++
		}
		if out.DataComplete {
			if deferred == 0 {
				t.Fatal("fixture missed budget boundary")
			}
			return
		}
		if out.StateID == "" || out.StateID == before {
			t.Fatal("resource deferral lost all acknowledged progress", calls, out, err)
		}
		before = out.StateID
	}
	t.Fatal("small unchanged allowance did not finish")
}

func TestImportArchiveUncommittedTerminalCannotAcknowledgeState(t *testing.T) {
	cfg, request, _ := archiveFixture(t)
	s := NewAIStrategy(cfg, nil)
	out, err := s.ImportHistoricalArchiveContext(context.Background(), request, "")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(archiveStatePath(cfg, out.StateID))
	if err != nil {
		t.Fatal(err)
	}
	var state archiveImportState
	if json.Unmarshal(raw, &state) != nil {
		t.Fatal("fixture")
	}
	day, err := time.ParseInLocation("2006-01-02", state.Origin.Day, mskZone)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dailyJobRoot(cfg, day), "current.json")
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var head dailyJobHead
	if json.Unmarshal(original, &head) != nil {
		t.Fatal("fixture")
	}
	head.Count = state.Origin.Sequence
	head.Last = state.Origin.Start
	changed, _ := json.Marshal(head)
	if err := os.WriteFile(path, changed, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ImportHistoricalArchiveContext(context.Background(), request, out.StateID); err == nil {
		t.Fatal("terminal object/index was mistaken for committed journal")
	}
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	archiveRunToEnd(t, cfg, request, out.StateID)
}

func TestImportArchiveFiveMinuteAggregationMatchesCorrectedFull(t *testing.T) {
	cfg, request, bars := archiveFixture(t, func(bars []Bar) {
		for i := range bars {
			bars[i].Open = 100
			bars[i].Close = 100
			bars[i].High = 100.01
			bars[i].Low = 99.99
		}
	})
	cfg.AnalysisIntervalMin = 5
	archiveRunToEnd(t, cfg, request, "")
	controlCfg := cfg
	controlCfg.Storage.Path = t.TempDir()
	controlCfg.CatchUpWork.MaxDays = 10
	controlCfg.CatchUpWork.MaxRows = DefaultWorkLimits().MaxRows
	control := NewAIStrategy(controlCfg, nil)
	if _, err := control.BackfillTickerAtContext(context.Background(), "SBER", bars, 1, request.Source.Through); err != nil {
		t.Fatal(err)
	}
	got, err := NewAIStrategy(cfg, nil).LoadDatasetFromDisk(time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	want, err := control.LoadDatasetFromDisk(time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(got)
	b, _ := json.Marshal(want)
	if len(got) != 265 || !bytes.Equal(a, b) {
		t.Fatal("aggregation at page/day boundaries changed labels", len(got), len(want))
	}
}

func TestImportArchiveActualDeathAfterAtomicPublicationResumesIdempotently(t *testing.T) {
	cfg, request, _ := archiveFixture(t)
	input := filepath.Join(t.TempDir(), "publish-request.json")
	raw, _ := json.Marshal(struct {
		Config  Config
		Request HistoricalArchiveRequest
		Phase   string
	}{cfg, request, "publish"})
	if err := os.WriteFile(input, raw, 0600); err != nil {
		t.Fatal(err)
	}
	child := exec.Command(os.Args[0], "-test.run=^TestImportArchiveCrashHelper$", "-test.count=1")
	child.Env = []string{"PATH=/usr/bin:/bin", "TMPDIR=/private/tmp", "TRADERTIP_ARCHIVE_CHILD=" + input}
	output, err := child.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 73 {
		t.Fatal("publication death missed", string(output), err)
	}
	prior, err := os.ReadFile(input + ".state")
	if err != nil {
		t.Fatal(err)
	}
	s := NewAIStrategy(cfg, nil)
	prepared, err := s.readArchiveState(context.Background(), string(prior))
	if err != nil || prepared.Phase != "publish" {
		t.Fatal(prepared, err)
	}
	committed := catchUpView(t, cfg).id
	if committed != prepared.Target {
		t.Fatal("child did not die after actual atomic publication", committed, prepared.Target)
	}
	if out, err := s.ImportHistoricalArchiveContext(context.Background(), request, string(prior)); !errors.Is(err, ErrDailyResearchReview) || out.DataComplete {
		t.Fatal("unreviewed publication promoted", out, err)
	}
	proposal, err := s.InspectResearchReviewContext(context.Background())
	if err != nil || !proposal.EligibleForAbandonment {
		t.Fatal(proposal, err)
	}
	if _, err := s.AbandonResearchReviewContext(context.Background(), proposal.ID, "synthetic publication process death explicitly reviewed"); err != nil {
		t.Fatal(err)
	}
	out := archiveRunToEnd(t, cfg, request, string(prior))
	if out.TrainingVersion != committed || catchUpView(t, cfg).id != committed {
		t.Fatal("resume duplicated or changed publication", out)
	}
}

func TestImportArchiveKeepsSelectedSandboxGenerationAndExistingModel(t *testing.T) {
	cfg, request, _ := archiveFixture(t)
	if err := datasetFixtureAppend(cfg, []LabeledBar{trainingTestRow(0), trainingTestRow(1)}); err != nil {
		t.Fatal(err)
	}
	s := NewAIStrategy(cfg, nil)
	if err := s.mdl.train([]LabeledBar{trainingTestRow(0), trainingTestRow(1)}, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveModel(); err != nil {
		t.Fatal(err)
	}
	selected := sandboxTestBind(t, s)
	generation := retirementFiles(t, filepath.Join(cfg.BaseDir(), "model-admissions"))
	model := catchUpView(t, cfg).Model
	before := ""
	complete := false
	for calls := 0; calls < 100; calls++ {
		out, err := s.ImportHistoricalArchiveContext(context.Background(), request, before)
		if err != nil {
			t.Fatal(out, err)
		}
		if out.DataComplete {
			complete = true
			break
		}
		before = out.StateID
	}
	if !complete || catchUpView(t, cfg).Model != model || s.SandboxAdmissionStatus().CandidateID != selected.CandidateID {
		t.Fatal("historical collection changed execution generation")
	}
	a, _ := json.Marshal(generation)
	b, _ := json.Marshal(retirementFiles(t, filepath.Join(cfg.BaseDir(), "model-admissions")))
	if !bytes.Equal(a, b) {
		t.Fatal("selected sandbox artifacts changed")
	}
}

func TestImportArchiveRefusesStoreOwnedByActiveCollectorBeforeHold(t *testing.T) {
	cfg, request, _ := archiveFixture(t)
	s, err := StartAIStrategyContext(context.Background(), cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.FlushRecordingContext(context.Background())
	base := catchUpView(t, cfg).id
	if out, err := s.ImportHistoricalArchiveContext(context.Background(), request, ""); err == nil || out.StateID != "" || catchUpView(t, cfg).id != base {
		t.Fatal("active raw store accepted research import", out, err)
	}
	if pending, err := s.HistoricalArchivePendingContext(context.Background()); err != nil || pending != "" {
		t.Fatal("refusal installed an import hold", pending, err)
	}
}
