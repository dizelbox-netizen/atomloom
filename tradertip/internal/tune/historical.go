package tune

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"

	"tradertip/internal/durablefile"
	"tradertip/internal/trades"
)

const HistoricalDiagnosticVersion = 1
const ClosedTradeSubsetScope = "closed-trade-subset"

var moscow = time.FixedZone("MSK", 3*60*60)

// HistoricalEvidence binds diagnostics to admitted records and config. These
// fields deliberately contain no authorization to change trading policy.
type HistoricalEvidence struct {
	Version            int                          `json:"version"`
	Scope              string                       `json:"scope"`
	DataSHA256         string                       `json:"dataSHA256"`
	InputSHA256        string                       `json:"inputSHA256"`
	ConfigSHA256       string                       `json:"configSHA256"`
	CandidateSHA256    string                       `json:"candidateSHA256"`
	Records            int                          `json:"records"`
	TrainCutoff        string                       `json:"trainCutoff,omitempty"`
	TrainN             int                          `json:"trainN"`
	PurgedTrainN       int                          `json:"purgedTrainN"`
	Reason             string                       `json:"reason"`
	ContextAdmission   trades.EntryContextAdmission `json:"contextAdmission"`
	FinancialAdmission *trades.LearningAdmission    `json:"financialAdmission,omitempty"`
}

func copyHistoricalEvidence(e HistoricalEvidence) HistoricalEvidence {
	if e.FinancialAdmission != nil {
		copy := *e.FinancialAdmission
		copy.Excluded = make(map[string]int, len(copy.Excluded))
		for reason, n := range e.FinancialAdmission.Excluded {
			copy.Excluded[reason] = n
		}
		e.FinancialAdmission = &copy
	}
	excluded := make(map[string]int, len(e.ContextAdmission.Excluded))
	for reason, n := range e.ContextAdmission.Excluded {
		excluded[reason] = n
	}
	e.ContextAdmission.Excluded = excluded
	return e
}

func historicalHash(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func historicalConfigHash(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return historicalHash(b)
}

func historicalEvidence(all []trades.Trade, config any, asOf time.Time) ([]trades.Trade, HistoricalEvidence, error) {
	e := HistoricalEvidence{Version: HistoricalDiagnosticVersion, Scope: ClosedTradeSubsetScope,
		ContextAdmission: trades.AssessEntryContexts(all),
		ConfigSHA256:     historicalConfigHash(config), Records: len(all),
		InputSHA256: historicalConfigHash(all),
		Reason:      "closed-trade filtering does not model total capital, replacement opportunities or execution; independent release required"}
	if e.ConfigSHA256 == "" {
		return nil, e, fmt.Errorf("invalid historical diagnostic configuration")
	}
	accepted, admission := trades.PrepareLearningOutcomes(all, asOf)
	e.FinancialAdmission = &admission
	e.DataSHA256 = admission.DatasetSHA256
	if len(all) == 0 || len(accepted) != len(all) {
		return nil, e, fmt.Errorf("historical outcomes rejected: accepted %d/%d; exclusions %v", len(accepted), len(all), admission.Excluded)
	}
	for _, tr := range accepted {
		if _, err := time.Parse(time.RFC3339Nano, tr.EntryTime); err != nil {
			return nil, e, fmt.Errorf("historical trade has no entry time")
		}
		if tr.ContextSource != "snapshot" && tr.ContextSource != "raw-replay" {
			return nil, e, fmt.Errorf("historical trade has no recognized entry context")
		}
		for _, v := range []float64{tr.Score, tr.EntryRvol, tr.EntryTurnover, tr.Vol} {
			if v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
				return nil, e, fmt.Errorf("invalid historical entry features")
			}
		}
	}
	return accepted, e, nil
}

func candidateHash(c *Candidate, bases Bases) string {
	return historicalConfigHash(struct {
		Bases                          Bases
		MinScoreAdd, RVOLAdd, TurnMult float64
		DataSHA256, ConfigSHA256       string
	}{bases, c.MinScoreAdd, c.RVOLAdd, c.TurnMult, c.Evidence.DataSHA256, c.Evidence.ConfigSHA256})
}

func nextMoscowDay(day string) time.Time {
	d, _ := time.ParseInLocation("2006-01-02", day, moscow)
	return d.AddDate(0, 0, 1)
}

func validHistoricalHash(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// SaveNightDiagnostic retains failed runs and every coordinate trial as well
// as successful comparisons. This is a research artifact, never a config file.
func SaveNightDiagnostic(dataRoot string, c *Candidate) (string, error) {
	if c == nil {
		return "", fmt.Errorf("nil candidate diagnostic")
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return "", err
	}
	path := filepath.Join(dataRoot, "tune", "research-candidates", historicalHash(b)+".json")
	old, err := os.ReadFile(path)
	if err == nil {
		if historicalHash(old) != historicalHash(b) {
			return "", fmt.Errorf("candidate diagnostic artifact was modified")
		}
		return path, nil
	}
	if !os.IsNotExist(err) {
		return "", err
	}
	if err := durablefile.Write(path, b, 0600); err != nil {
		return "", err
	}
	return path, nil
}
