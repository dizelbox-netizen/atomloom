// moexcapture receives historical public ISS data only. It never creates a
// broker, AI strategy, fitted model, strategy signal or trading process.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"tradertip/internal/aistrat"
	"tradertip/internal/datacenter"
	"tradertip/internal/moex"
)

type planCore struct {
	Schema, Ticker, BinarySHA256, DeclaredCodeID string
	Interval, MaximumWireAttempts                int
	From, Through                                time.Time
}
type capturePlan struct {
	Schema, ID string
	CreatedAt  time.Time
	Core       planCore
	Request    moex.CandleCaptureRequest
}
type captureReport struct {
	Schema, Mode, PlanID, RunID, BinarySHA256, DeclaredCodeID, Status, ErrorCode                                           string
	StartedAt, EndedAt                                                                                                     time.Time
	Policy                                                                                                                 aistrat.WorkLimits
	ConfigSource                                                                                                           aistrat.ConfigEvidence
	VerificationScope                                                                                                      string
	MaximumWireAttempts, TotalWireAttempts, InvocationWireAttempts, UnknownWireOutcomes                                    int
	InvocationWireBytes                                                                                                    int64
	Capture                                                                                                                moex.CandleCapture
	VerifiedCursor                                                                                                         moex.CandleReplayCursor
	CaptureComplete, StorageVerified, MarketCoverageValidated, PITValidated, ModelTrained, TradingAuthorized, LiveApproved bool
}
type dependencies struct {
	Now       func() time.Time
	Binary    func() (string, error)
	Transport http.RoundTripper
}

func openPlan(root string, core planCore, resume bool, now time.Time) (capturePlan, error) {
	var plan capturePlan
	encoded, err := encode(core)
	if err != nil {
		return plan, err
	}
	id := hash(encoded)
	raw, err := readFile(filepath.Join(root, "plan.json"), 16384)
	if err == nil {
		if !resume {
			return plan, fmt.Errorf("capture plan exists; explicitly resume it or choose a new isolated directory")
		}
		if decode(raw, &plan) != nil || plan.Schema != "moex-capture-plan-v1" || plan.ID != id || plan.Request.Binding != id || plan.CreatedAt.IsZero() || plan.CreatedAt.After(now) {
			return plan, fmt.Errorf("fixed capture request or code changed")
		}
		stored, err := encode(plan.Core)
		if err != nil || !jsonEqual(encoded, stored) {
			return plan, fmt.Errorf("capture plan content changed")
		}
		request := moex.CandleCaptureRequest{Binding: id, Ticker: core.Ticker, Interval: core.Interval, From: core.From, Through: core.Through}
		expected, err := encode(request)
		actual, actualErr := encode(plan.Request)
		if err != nil || actualErr != nil || !jsonEqual(expected, actual) {
			return plan, fmt.Errorf("capture derived source request changed")
		}
		return plan, nil
	}
	if !os.IsNotExist(err) {
		return plan, err
	}
	if resume {
		return plan, fmt.Errorf("capture plan missing; explicit resume cannot create a new plan")
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return plan, err
	}
	for _, entry := range entries {
		if entry.Name() != "writer.lock" {
			return plan, fmt.Errorf("capture plan missing in nonempty directory; fresh fallback forbidden")
		}
	}
	plan = capturePlan{Schema: "moex-capture-plan-v1", ID: id, CreatedAt: now.UTC(), Core: core, Request: moex.CandleCaptureRequest{Binding: id, Ticker: core.Ticker, Interval: core.Interval, From: core.From, Through: core.Through}}
	raw, err = encode(plan)
	if err == nil {
		err = writeFile(filepath.Join(root, "plan.json"), raw, true)
	}
	return plan, err
}
func jsonEqual(a, b []byte) bool { return string(a) == string(b) }

func verifyCaptured(ctx context.Context, root string, plan capturePlan, captured moex.CandleCapture, limits moex.CandleLimits) (moex.CandleReplayCursor, error) {
	var cursor moex.CandleReplayCursor
	// A previous disk cursor proves a historical read, not the current bytes.
	// Re-read the entire chain under this invocation's unchanged resource limits.
	// Oversized archives remain explicitly unverified; collect bounded chunks.
	bounded, err := moex.WithCandleLimits(ctx, limits)
	if err != nil {
		return cursor, err
	}
	for !cursor.Complete {
		_, next, err := moex.ReadCapturedCandlePage(bounded, filepath.Join(root, "data"), plan.Request, limits, cursor)
		if err != nil {
			return cursor, err
		}
		if next.SnapshotID != captured.SnapshotID || next.NextPage <= cursor.NextPage {
			return cursor, fmt.Errorf("capture verification made no bound progress")
		}
		raw, err := encode(next)
		if err != nil {
			return cursor, err
		}
		if err := writeFile(filepath.Join(root, "verification.json"), raw, false); err != nil {
			return cursor, err
		}
		cursor = next
	}
	return cursor, nil
}

func run(parent context.Context, args []string, out, errs io.Writer, deps dependencies) error {
	if parent == nil || out == nil || errs == nil || deps.Now == nil || deps.Binary == nil || deps.Transport == nil {
		return fmt.Errorf("capture context, writers and bounded dependencies required")
	}
	f := flag.NewFlagSet("moexcapture", flag.ContinueOnError)
	f.SetOutput(errs)
	ticker := f.String("ticker", "", "explicit TQBR ticker; no automatic universe selection")
	from := f.String("from", "", "fixed inclusive RFC3339 MSK calendar-day start (00:00:00)")
	through := f.String("as-of", "", "fixed RFC3339 MSK calendar-day end (23:59:59), never defaults to now")
	interval := f.Int("interval", 0, "explicit candle interval in minutes")
	directory := f.String("directory", "", "explicit isolated capture directory")
	config := f.String("ai-config", "", "optional key-free AI resource config; CatchUpWork only")
	code := f.String("code-id", "", "optional declared exact source-manifest SHA256; binary SHA256 is always recorded")
	resume := f.Bool("resume", false, "resume this exact fixed plan; no new observation clock")
	requests := f.Int("request-budget", 0, "total started wire attempts allowed for this plan, capped by configured MaxInputFiles")
	rps := f.Float64("rps", 4, "public-data request rate; existing aibackfill default4")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 || *ticker == "" || *from == "" || *through == "" || *interval < 1 || *interval > 1440 || 1440%*interval != 0 || *directory == "" || math.IsNaN(*rps) || math.IsInf(*rps, 0) || *rps <= 0 || *requests < 0 || *code != "" && !digest(*code) {
		return fmt.Errorf("explicit ticker/from/as-of/interval/directory and valid resource arguments required")
	}
	for _, c := range *ticker {
		if !(c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return fmt.Errorf("invalid public ticker")
		}
	}
	if len(*ticker) > 32 {
		return fmt.Errorf("invalid ticker length")
	}
	begin, e1 := time.Parse(time.RFC3339, *from)
	end, e2 := time.Parse(time.RFC3339, *through)
	if e1 != nil || e2 != nil || begin.IsZero() || !begin.Before(end) || end.After(deps.Now()) {
		return fmt.Errorf("fixed historical RFC3339 bounds/context required")
	}
	msk := time.FixedZone("MSK", 3*60*60)
	b, e := begin.In(msk), end.In(msk)
	if b.Hour() != 0 || b.Minute() != 0 || b.Second() != 0 || b.Nanosecond() != 0 || e.Hour() != 23 || e.Minute() != 59 || e.Second() != 59 || e.Nanosecond() != 0 {
		return fmt.Errorf("ISS capture uses inclusive MSK calendar dates; full-day bounds required")
	}
	if err := parent.Err(); err != nil {
		return err
	}
	// Existing loader validates names before filesystem observation and retains
	// exact config lineage; no model or storage is instantiated.
	cfg, configSource, err := aistrat.ReadConfigSource(*config)
	if err != nil {
		return fmt.Errorf("resource configuration unavailable")
	}
	policy, err := cfg.CatchUpWork.Effective()
	if err != nil {
		return err
	}
	maximum := *requests
	if maximum == 0 {
		maximum = policy.MaxInputFiles
	}
	if maximum > policy.MaxInputFiles {
		return fmt.Errorf("wire budget exceeds configured resource policy")
	}
	binary, err := deps.Binary()
	if err != nil || !digest(binary) {
		return fmt.Errorf("exact executable identity unavailable")
	}
	root, err := filepath.Abs(*directory)
	if err != nil || filepath.Dir(root) == root {
		return fmt.Errorf("isolated capture directory required")
	}
	release, err := writerLock(root)
	if err != nil {
		return err
	}
	defer release()
	core := planCore{Schema: "moex-fixed-source-query-v1", Ticker: *ticker, Interval: *interval, MaximumWireAttempts: maximum, From: begin.UTC(), Through: end.UTC(), BinarySHA256: binary, DeclaredCodeID: *code}
	plan, err := openPlan(root, core, *resume, deps.Now())
	if err != nil {
		return err
	}
	wire, err := openWire(root, plan.ID, maximum, policy.MaxInputBytes, deps.Transport, deps.Now)
	if err != nil {
		return err
	}
	started := deps.Now().UTC()
	runID := uuid.NewString()
	report := captureReport{Schema: "moex-capture-result-v1", Mode: "CAPTURE_ONLY", PlanID: plan.ID, RunID: runID, BinarySHA256: binary, DeclaredCodeID: *code, StartedAt: started, Policy: policy, ConfigSource: configSource, VerificationScope: "FULL_CHAIN_THIS_INVOCATION_WITHIN_RESOURCE_POLICY", MaximumWireAttempts: maximum, Status: "RUNNING"}
	startRaw, err := encode(report)
	if err != nil {
		return err
	}
	if err := writeFile(filepath.Join(root, "runs", runID+".start.json"), startRaw, true); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(parent, time.Duration(policy.TimeoutSeconds)*time.Second)
	defer cancel()
	timeout := 20 * time.Second
	if timeout > time.Duration(policy.TimeoutSeconds)*time.Second {
		timeout = time.Duration(policy.TimeoutSeconds) * time.Second
	}
	client, err := moex.NewUsingHTTPClient(&http.Client{Transport: wire, Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, datacenter.RetryOpts{Attempts: 1}, *rps)
	if err != nil {
		return err
	}
	captured, cause := client.CaptureCandles(ctx, filepath.Join(root, "data"), plan.Request, moex.CandleLimits{MaxRows: policy.MaxRows, MaxBytes: policy.MaxInputBytes, MaxRequests: maximum})
	report.Capture = captured
	report.CaptureComplete = captured.Complete
	if cause == nil && captured.Complete && captured.Rows > 0 {
		verification := moex.WithCandleReadObserver(ctx, wire.verifyPageReceipt)
		report.VerifiedCursor, cause = verifyCaptured(verification, root, plan, captured, moex.CandleLimits{MaxRows: policy.MaxRows, MaxBytes: policy.MaxInputBytes, MaxRequests: policy.MaxInputFiles})
		report.StorageVerified = cause == nil && report.VerifiedCursor.Complete
	}
	switch {
	case cause != nil:
		report.Status = "FAILED"
		report.ErrorCode = "SOURCE_CONTRACT_OR_IO_FAILURE"
		if errors.Is(cause, moex.ErrCandleBudget) || errors.Is(cause, context.DeadlineExceeded) {
			report.Status = "DEFERRED"
			report.ErrorCode = "RESOURCE_DEFERRED"
		}
	case !captured.Complete:
		report.Status = "INCOMPLETE"
		report.ErrorCode = "SOURCE_NOT_TERMINAL"
		cause = fmt.Errorf("capture is incomplete")
	case captured.Rows == 0:
		report.Status = "COMPLETE_EMPTY"
		report.ErrorCode = "NO_OBSERVED_HISTORY"
		cause = fmt.Errorf("no observed historical candles")
	case report.StorageVerified:
		report.Status = "CAPTURED_OBSERVED_HISTORY_ONLY"
	default:
		report.Status = "UNVERIFIED"
		report.ErrorCode = "STORAGE_NOT_VERIFIED"
		cause = fmt.Errorf("capture storage not verified")
	}
	report.EndedAt = deps.Now().UTC()
	report.TotalWireAttempts = wire.count
	report.InvocationWireAttempts = wire.invocation
	report.UnknownWireOutcomes = wire.unknown
	report.InvocationWireBytes = wire.bytes
	raw, err := encode(report)
	if err != nil {
		return err
	}
	if err := writeFile(filepath.Join(root, "runs", runID+".result.json"), raw, true); err != nil {
		return err
	}
	if err := json.NewEncoder(out).Encode(report); err != nil {
		return err
	}
	if cause != nil {
		return fmt.Errorf("capture did not complete (%s); exact local attempt receipts retained", report.ErrorCode)
	}
	return nil
}

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout, os.Stderr, dependencies{Now: time.Now, Binary: executableHash, Transport: http.DefaultTransport}); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
