package portfoliorelease

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"tradertip/internal/executionprofile"
	"tradertip/internal/proactive"
	"tradertip/internal/release"
	"tradertip/internal/risk"
	"tradertip/internal/strictjson"
)

const PortfolioReviewSchema = "tradertip-sandbox-portfolio-review-v3"
const PortfolioPackageMaxBytes = 64 << 20

// PortfolioReview binds a reviewed optimizer proposal, startup values and the
// complete effective definition to an independently evaluated sandbox release.
// The independent reviewer owns the reported measurements and their evidence.
type PortfolioReview struct {
	Schema           string    `json:"schema"`
	ProposalID       string    `json:"proposalID"`
	BinarySHA256     string    `json:"binarySHA256"`
	AccountSHA256    string    `json:"accountSHA256"`
	PresetSHA256     string    `json:"presetSHA256"`
	DefinitionSHA256 string    `json:"definitionSHA256"`
	EvaluationSHA256 string    `json:"evaluationSHA256"`
	DataSHA256       string    `json:"dataSHA256"`
	MarketTapeSHA256 string    `json:"marketTapeSHA256"`
	DevelopmentEnd   time.Time `json:"developmentEnd"`
	EvaluationStart  time.Time `json:"evaluationStart"`
	EvaluationEnd    time.Time `json:"evaluationEnd"`
	NotBefore        time.Time `json:"notBefore"`
	ExpiresAt        time.Time `json:"expiresAt"`
	InitialEquity    float64   `json:"initialEquity"`
	FinalEquity      float64   `json:"finalEquity"`
	Costs            float64   `json:"costs"`
	MaxDrawdown      float64   `json:"maxDrawdown"`
}

// The signature covers the exact bytes in Review. The review in turn binds the
// other three byte strings, so reformatting or substituting an input is rejected.
type PortfolioPackage struct {
	Review     string `json:"review"`
	Signature  string `json:"signature"`
	Preset     string `json:"preset"`
	Definition string `json:"definition"`
	Evaluation string `json:"evaluation"`
}

type PortfolioGrant struct {
	review          PortfolioReview
	performance     PortfolioPerformance
	ledgerSourceIDs []string
	configuration   string
	adaptiveRules   string
	technicalOnly   []string
	universe        []string
	intervalMinutes int
	id, preset      string
	recoveryOnly    bool
}

func (g *PortfolioGrant) ID() string                    { return g.id }
func (g *PortfolioGrant) Review() PortfolioReview       { return g.review }
func (g *PortfolioGrant) Preset() []byte                { return []byte(g.preset) }
func (g *PortfolioGrant) Universe() []string            { return slices.Clone(g.universe) }
func (g *PortfolioGrant) TechnicalStrategies() []string { return slices.Clone(g.technicalOnly) }
func (g *PortfolioGrant) RecoveryOnly() bool            { return g != nil && g.recoveryOnly }

func (g *PortfolioGrant) LedgerSourceSHA256() []string { return slices.Clone(g.ledgerSourceIDs) }

// ReviewedInputs are taken from the verified definition, before runtime startup.
func (g *PortfolioGrant) ReviewedInputs() (configuration, adaptiveRules []byte) {
	return []byte(g.configuration), []byte(g.adaptiveRules)
}

// ForRecovery keeps the verified preset and identity while permanently
// removing entry authority from this copy, including after a clock correction.
func (g *PortfolioGrant) ForRecovery() *PortfolioGrant {
	restricted := *g
	restricted.recoveryOnly = true
	return &restricted
}

func (g *PortfolioGrant) Performance() PortfolioPerformance {
	p := g.performance
	if p.MarketCoverage != nil {
		coverage := *p.MarketCoverage
		p.MarketCoverage = &coverage
	}
	p.AcceptedEntriesByDay = maps.Clone(p.AcceptedEntriesByDay)
	return p
}

func PortfolioAccountID(account string) string {
	return release.Hash([]byte("tinkoff\x00sandbox\x00" + account))
}

func (g *PortfolioGrant) CheckApproval(at time.Time) error {
	if g == nil || g.recoveryOnly || at.IsZero() || at.Before(g.review.NotBefore) || !at.Before(g.review.ExpiresAt) {
		return fmt.Errorf("срок допуска профиля истёк или ещё не начался")
	}
	return nil
}

func (g *PortfolioGrant) CheckDefinition(def *executionprofile.Definition, at time.Time) error {
	if err := g.CheckApproval(at); err != nil {
		return err
	}
	if def == nil || def.Info().ID != g.review.DefinitionSHA256 {
		return fmt.Errorf("параметры или модели движка отличаются от проверенного профиля")
	}
	return nil
}

func decodePortfolio(raw []byte, out any) error {
	if err := strictjson.Check(raw); err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(out)
}

func portfolioDigest(digest string) bool {
	decoded, err := hex.DecodeString(digest)
	return err == nil && len(decoded) == 32 && strings.ToLower(digest) == digest
}

func VerifyPortfolio(raw []byte, key ed25519.PublicKey, binary, account string, now time.Time) (*PortfolioGrant, error) {
	return verifyPortfolio(raw, key, binary, account, now, false)
}

// VerifyPortfolioForStartup permits an expired, fully verified selected
// package to restore account management with entries disabled.
func VerifyPortfolioForStartup(raw []byte, key ed25519.PublicKey, binary, account string, now time.Time) (*PortfolioGrant, error) {
	return verifyPortfolio(raw, key, binary, account, now, true)
}

func verifyPortfolio(raw []byte, key ed25519.PublicKey, binary, account string, now time.Time, allowExpired bool) (*PortfolioGrant, error) {
	var pack PortfolioPackage
	if len(key) != ed25519.PublicKeySize || len(raw) == 0 || len(raw) > PortfolioPackageMaxBytes || decodePortfolio(raw, &pack) != nil ||
		len(pack.Review) > 8192 || len(pack.Preset) == 0 || len(pack.Preset) > 1<<20 || len(pack.Definition) > executionprofile.MaxBytes ||
		len(pack.Evaluation) == 0 || len(pack.Evaluation) > PortfolioEvaluationMaxBytes {
		return nil, fmt.Errorf("неполный или некорректный пакет допуска профиля")
	}
	signature, err := base64.StdEncoding.Strict().DecodeString(pack.Signature)
	if err != nil || len(signature) != ed25519.SignatureSize || !ed25519.Verify(key, []byte(pack.Review), signature) {
		return nil, fmt.Errorf("подпись независимой проверки профиля не подтвердилась")
	}
	var review PortfolioReview
	if decodePortfolio([]byte(pack.Review), &review) != nil || review.Schema != PortfolioReviewSchema {
		return nil, fmt.Errorf("неверный формат независимой проверки профиля")
	}
	// Required zero-valued observations must still be present in the signed review.
	canonical, err := json.Marshal(review)
	if err != nil || !bytes.Equal(canonical, []byte(pack.Review)) {
		return nil, fmt.Errorf("неполное или неоднозначное содержание проверки профиля")
	}
	for _, hash := range []string{review.ProposalID, review.BinarySHA256, review.AccountSHA256, review.PresetSHA256, review.DefinitionSHA256, review.EvaluationSHA256, review.DataSHA256, review.MarketTapeSHA256} {
		if !portfolioDigest(hash) {
			return nil, fmt.Errorf("неверный идентификатор в проверке профиля")
		}
	}
	if account == "" || review.BinarySHA256 != binary || review.AccountSHA256 != PortfolioAccountID(account) ||
		release.Hash([]byte(pack.Preset)) != review.PresetSHA256 || release.Hash([]byte(pack.Definition)) != review.DefinitionSHA256 ||
		release.Hash([]byte(pack.Evaluation)) != review.EvaluationSHA256 {
		return nil, fmt.Errorf("проверка относится к другому профилю, бинарнику, счёту или отчёту")
	}
	expired := !now.Before(review.ExpiresAt)
	if now.IsZero() || review.DevelopmentEnd.IsZero() || !review.DevelopmentEnd.Before(review.EvaluationStart) ||
		!review.EvaluationStart.Before(review.EvaluationEnd) || review.NotBefore.Before(review.EvaluationEnd) ||
		!review.NotBefore.Before(review.ExpiresAt) || now.Before(review.NotBefore) || (expired && !allowExpired) {
		return nil, fmt.Errorf("нужен отдельный завершённый период проверки и действующий допуск")
	}
	if review.InitialEquity <= 0 || review.FinalEquity <= review.InitialEquity || review.Costs < 0 ||
		review.MaxDrawdown < 0 || review.MaxDrawdown > 1 || math.IsInf(review.FinalEquity/review.InitialEquity, 0) {
		return nil, fmt.Errorf("проверка не подтверждает положительный результат после издержек")
	}
	definition, err := executionprofile.ParseDefinition([]byte(pack.Definition))
	if err != nil {
		return nil, fmt.Errorf("полная проверенная конфигурация движка недоступна: %w", err)
	}
	configuration, adaptiveRules := definition.PresetInputs()
	technical := definition.TechnicalOnly()
	interval := definition.IntervalMinutes()
	if err := verifyPreset([]byte(pack.Preset), configuration, adaptiveRules, technical, interval); err != nil {
		return nil, err
	}
	evaluation, err := readPortfolioEvaluation([]byte(pack.Evaluation))
	if err != nil {
		return nil, err
	}
	performance, err := evaluation.verify(review, account)
	if err != nil {
		return nil, err
	}
	var limits struct {
		Engine    struct{ MaxPositions, MaxEntriesDay int } `json:"engine"`
		Proactive *struct {
			Enabled         bool
			MaxTradesPerDay int
		} `json:"activeProactiveConfig"`
	}
	if err := json.Unmarshal(configuration, &limits); err != nil {
		return nil, fmt.Errorf("не удалось прочитать лимиты проверенного профиля: %w", err)
	}
	entryLimit := limits.Engine.MaxEntriesDay
	if plan := limits.Proactive; plan != nil {
		entryLimit = proactive.EffectiveEntryLimit(entryLimit, plan.Enabled, plan.MaxTradesPerDay)
	}
	for _, doc := range evaluation.EntryOrders {
		if doc.ReceivedAt.After(review.NotBefore) {
			return nil, fmt.Errorf("состояние принятой покупки получено после начала допуска")
		}
	}
	if entryLimit > 0 {
		if len(performance.AcceptedEntriesByDay) == 0 {
			return nil, fmt.Errorf("для дневной квоты нужен архив принятых заявок Sandbox")
		}
		days := make([]string, 0, len(performance.AcceptedEntriesByDay))
		for day := range performance.AcceptedEntriesByDay {
			days = append(days, day)
		}
		slices.Sort(days)
		for _, day := range days {
			if count := performance.AcceptedEntriesByDay[day]; count > entryLimit {
				return nil, fmt.Errorf("дневная квота входов превышена %s МСК (лимит %d, принято %d)", day, entryLimit, count)
			}
		}
	}
	// Valuation reconciliation has bound every price map to the open positions
	// after the ledger operations at that time.
	control := risk.New(definition.RiskConfig())
	for _, mark := range evaluation.Equity {
		if limit := limits.Engine.MaxPositions; limit > 0 && len(mark.Prices) > limit {
			return nil, fmt.Errorf("финансовый допуск отклонён на %s МСК (лимит числа позиций %d, открыто %d)",
				mark.At.In(risk.MSK).Format("2006-01-02 15:04:05"), limit, len(mark.Prices))
		}
		if state := control.Update(mark.Equity, mark.At); state.Halted {
			return nil, fmt.Errorf("финансовый допуск отклонён на %s МСК (%s)",
				mark.At.In(risk.MSK).Format("2006-01-02 15:04:05"), state.HaltReason)
		}
	}
	return &PortfolioGrant{
		review: review, performance: performance, ledgerSourceIDs: evaluation.Ledger.SourceSHA256,
		configuration: string(configuration), adaptiveRules: string(adaptiveRules), technicalOnly: technical, intervalMinutes: interval, universe: definition.Universe(),
		id: release.Hash(raw), preset: pack.Preset, recoveryOnly: expired,
	}, nil
}
