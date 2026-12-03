package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"time"

	"tradertip/internal/candlevolume"
	"tradertip/internal/openingrange"
	"tradertip/internal/researchstore"
	"tradertip/internal/sessionstrategy"
)

const (
	orbObservationBuySchema = "sandbox-orb-decision-v1"
	orbObservationSchema    = "sandbox-orb-decision-v2"
	orbObservationM5Schema  = "sandbox-orb-decision-v3"
	orbObservationMaxBytes  = 2 << 20
)

type sandboxORBObservation struct {
	Schema, Ticker               string
	Open, Through, DecisionAt    time.Time
	CalendarID, RecordID         string
	Calendar                     scheduleCheckpoint
	CodeID, PolicyID, EvidenceID string
	ReceiptIDs                   []string
	Signals                      []sandboxORBSignal
}

func (o sandboxORBObservation) publish(root string) (string, error) {
	if root == "" {
		return "", fmt.Errorf("ORB evidence directory missing")
	}
	raw, err := json.Marshal(o)
	if err != nil {
		return "", err
	}
	if err := researchstore.WriteNew(o.path(root), raw); err != nil {
		return "", err
	}
	return researchstore.Hash(raw), nil
}

func orbObservationPath(root, ticker string, through time.Time) string {
	return filepath.Join(root, ticker+"-"+through.UTC().Format("2006-01-02T1504")+"Z.json")
}

func orbObservationPathForSchema(root, ticker string, through time.Time, schema string) string {
	if schema == orbObservationM5Schema {
		root = filepath.Join(root, "m5")
	}
	return orbObservationPath(root, ticker, through)
}

func (o sandboxORBObservation) path(root string) string {
	return orbObservationPathForSchema(root, o.Ticker, o.Through, o.Schema)
}

func orbSignalMinutes(schema string) int {
	if schema == orbObservationM5Schema {
		return openingrange.ReviewedSignalMinutes
	}
	return 1
}

func decodeSandboxORBObservation(raw []byte) (sandboxORBObservation, error) {
	var o sandboxORBObservation
	if err := json.Unmarshal(raw, &o); err != nil {
		return o, fmt.Errorf("invalid ORB evidence record")
	}
	canonical, err := json.Marshal(o)
	validSchema := o.Schema == orbObservationM5Schema || o.Schema == orbObservationSchema ||
		o.Schema == orbObservationBuySchema && orbHasBuy(o.Signals)
	step := time.Duration(orbSignalMinutes(o.Schema)) * time.Minute
	if err != nil || !bytes.Equal(canonical, raw) || !validSchema ||
		!slices.Contains(sandboxORBTickers[:], o.Ticker) || !decisionValidHash(o.CodeID) ||
		!decisionValidHash(o.PolicyID) || !decisionValidHash(o.EvidenceID) ||
		o.DecisionAt.Before(o.Through.Add(orbFirstReadDelay)) || !o.DecisionAt.Before(o.Through.Add(time.Minute)) ||
		!o.Through.Equal(o.Through.Truncate(step)) || len(o.ReceiptIDs) == 0 ||
		len(o.ReceiptIDs) > int(o.Through.Sub(o.Open)/time.Minute) ||
		len(o.Signals) != len(sandboxORBVariants) {
		return o, fmt.Errorf("invalid ORB observation identity, timing or outcomes")
	}
	checkpoint, err := json.Marshal(o.Calendar)
	if err != nil {
		return o, fmt.Errorf("invalid ORB calendar snapshot")
	}
	if _, err := decodeScheduleCheckpoint(checkpoint); err != nil {
		return o, fmt.Errorf("invalid ORB calendar snapshot")
	}
	return o, nil
}

func (o sandboxORBObservation) replay(ctx context.Context, directory string, limits candlevolume.StoreLimits, restored *orbCandlePrefix) error {
	f := sandboxORBFeed{config: sessionstrategy.DefaultOpeningRangeConfig()}
	open, first, last := f.observationWindow(o.DecisionAt)
	if !o.Open.Equal(open) || o.Through.Before(first) || o.Through.After(last) {
		return fmt.Errorf("ORB observation does not match the session window")
	}
	phase := o.Calendar.closedObservation(o.Ticker, o.Through, o.DecisionAt, o.Through.Sub(open))
	if !phase.Allowed || phase.RecordID != o.RecordID || phase.CalendarID != o.CalendarID || !o.DecisionAt.Before(phase.PhaseUntil) {
		return fmt.Errorf("ORB observation calendar does not admit the closed window")
	}
	var prefix orbCandlePrefix
	err := candlevolume.VisitCommitted(ctx, directory, limits, o.ReceiptIDs, func(id string, r candlevolume.Receipt) error {
		from := open
		if !prefix.through.IsZero() {
			from = prefix.through.Add(-time.Minute)
		}
		if r.Ticker != o.Ticker || r.Status != "NORMALIZED" || r.IntervalMinutes != 1 ||
			r.CodeID != o.CodeID || r.PolicyID != o.PolicyID || !r.From.Equal(from) ||
			!r.Through.After(from) || !r.Through.After(prefix.through) || r.Through.After(o.Through) ||
			!r.Through.Equal(r.Through.Truncate(time.Minute)) ||
			r.RequestedAt.Before(r.Through.Add(orbFirstReadDelay)) || r.RequestedAt.Before(prefix.observedAt) ||
			r.ReceivedAt.Before(r.RequestedAt) || !r.ReceivedAt.Before(r.Through.Add(time.Minute)) ||
			r.ReceivedAt.After(o.DecisionAt) {
			return fmt.Errorf("ORB candle receipt disagrees with the ordered market window: %s", id)
		}
		batch := candlevolume.Batch{Schema: "sandbox-candle-volume-batch-v1", Environment: r.Environment,
			CodeID: r.CodeID, PolicyID: r.PolicyID, ReceiptID: id, ObservedAt: r.ReceivedAt, Candles: r.Canonical}
		if issue := prefix.append(batch, open, from, r.Through, r.RequestedAt, r.ReceivedAt, o.RecordID, o.Schema); issue != "ready" {
			return fmt.Errorf("ORB candle prefix rejected: %s", issue)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if !prefix.through.Equal(o.Through) || prefix.evidenceID != o.EvidenceID ||
		!slices.Equal(o.Signals, sandboxORBSignals(sandboxORBRules(f.config), prefix.candles, orbSignalMinutes(o.Schema))) {
		return fmt.Errorf("ORB receipt sequence or decision differs")
	}
	if restored != nil {
		*restored = prefix
	}
	return nil
}

type sandboxORBReceiptArchive struct {
	root, codeID string
	daily        bool
	limits       candlevolume.StoreLimits
}

func loadSandboxORBReceiptArchive(path string) (*sandboxORBReceiptArchive, error) {
	cfg, err := loadRuntimeVolumeConfiguration(path)
	if err != nil {
		return nil, err
	}
	root, err := runtimeVolumeRelative(filepath.Dir(path), cfg.Directory)
	if err != nil {
		return nil, err
	}
	return &sandboxORBReceiptArchive{root, cfg.CodeID, cfg.DailyJournal, cfg.Limits}, nil
}

func (a *sandboxORBReceiptArchive) replay(ctx context.Context, doc sandboxORBObservation, restored *orbCandlePrefix) error {
	if a.codeID != doc.CodeID {
		return fmt.Errorf("конфигурация журнала и решение ссылаются на разный код источника")
	}
	root := a.root
	if a.daily {
		root = filepath.Join(root, behaviorMidnight(doc.Through).Format(time.DateOnly))
	}
	return doc.replay(ctx, root, a.limits, restored)
}

func runSandboxORBObservationCheck(args []string, out, stderr io.Writer) error {
	flags := flag.NewFlagSet("orb-observation-check", flag.ContinueOnError)
	flags.SetOutput(stderr)
	observation := flags.String("observation", "", "сохранённое решение ORB")
	volumeConfig := flags.String("volume-config", "", "конфигурация журнала свечей Sandbox")
	expectedID := flags.String("expected-id", "", "SHA-256 решения из панели ORB, если он сохранён отдельно")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *observation == "" || *volumeConfig == "" || flags.NArg() != 0 {
		return fmt.Errorf("укажите --observation и --volume-config")
	}
	raw, err := researchstore.ReadFile(*observation, orbObservationMaxBytes)
	if err != nil {
		return err
	}
	id := researchstore.Hash(raw)
	if *expectedID != "" && id != *expectedID {
		return fmt.Errorf("хеш сохранённого решения не совпадает с указанным")
	}
	doc, err := decodeSandboxORBObservation(raw)
	if err != nil {
		return err
	}
	archive, err := loadSandboxORBReceiptArchive(*volumeConfig)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := archive.replay(ctx, doc, nil); err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(struct {
		Schema, Status, ObservationID, Ticker string
		Through, DecisionAt                   time.Time
		Receipts                              int
		Signals                               []sandboxORBSignal
	}{doc.Schema, "verified", id, doc.Ticker, doc.Through, doc.DecisionAt, len(doc.ReceiptIDs), doc.Signals})
}
