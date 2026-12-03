package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"tradertip/internal/durablefile"
	"tradertip/internal/portfoliorelease"
	"tradertip/internal/researchstore"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
	"tradertip/internal/tune"
)

const portfolioHeadFile = "portfolio-profile-current.json"

var errPortfolioSelectionBusy = errors.New("отправка заявки или переключение торгового профиля уже выполняется, повторите операцию")

func lockPortfolioSelection(root string) (*os.File, error) {
	return lockOptimizerFile(root, "portfolio-profile.lock", true, errPortfolioSelectionBusy)
}

type portfolioSelection struct {
	Generation uint64 `json:"generation"`
	Active     string `json:"active"`
	Previous   string `json:"previous,omitempty"`
}

func (h portfolioSelection) id() string {
	if h.Generation == 0 {
		return "none"
	}
	raw, _ := json.Marshal(h)
	return researchstore.Hash(raw)
}

func readPortfolioSelection(root string) (portfolioSelection, error) {
	var h portfolioSelection
	path, err := optimizerPath(root, portfolioHeadFile)
	if err != nil {
		return h, err
	}
	raw, err := researchstore.ReadFile(path, 4096)
	if os.IsNotExist(err) {
		return h, nil
	}
	if err != nil {
		return h, err
	}
	if decodeOptimizerRun(raw, &h) != nil || h.Generation == 0 || !decisionValidHash(h.Active) ||
		h.Previous != "" && (!decisionValidHash(h.Previous) || h.Previous == h.Active) {
		return h, fmt.Errorf("запись выбора торгового профиля повреждена")
	}
	return h, nil
}

type portfolioReleaseStore struct {
	root, binary, account string
	trust                 ed25519.PublicKey
}

func newPortfolioReleaseStore(root, account, publicKey string) (portfolioReleaseStore, error) {
	store := portfolioReleaseStore{root: root, account: account}
	key, err := hex.DecodeString(publicKey)
	if err != nil || len(key) != ed25519.PublicKeySize || account == "" || strings.TrimSpace(account) != account {
		return store, fmt.Errorf("нужны точный счёт песочницы и открытый ключ независимой проверки")
	}
	path, err := os.Executable()
	if err != nil {
		return store, err
	}
	f, err := os.Open(path)
	if err != nil {
		return store, err
	}
	defer f.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, f); err != nil {
		return store, err
	}
	store.binary, store.trust = hex.EncodeToString(hash.Sum(nil)), ed25519.PublicKey(key)
	return store, nil
}

func (s portfolioReleaseStore) verify(raw []byte, at time.Time, forStartup bool) (*portfoliorelease.PortfolioGrant, error) {
	verify := portfoliorelease.VerifyPortfolio
	if forStartup {
		verify = portfoliorelease.VerifyPortfolioForStartup
	}
	grant, err := verify(raw, s.trust, s.binary, s.account, at)
	if err != nil {
		return nil, err
	}
	if _, err := decodePortfolioPreset(grant.Preset()); err != nil {
		return nil, err
	}
	return grant, nil
}

func (s portfolioReleaseStore) packagePath(id string) (string, error) {
	if !decisionValidHash(id) {
		return "", fmt.Errorf("неверная версия торгового профиля")
	}
	return optimizerPath(s.root, filepath.Join("portfolio-profiles", id+".json"))
}

func (s portfolioReleaseStore) load(id string, at time.Time, forStartup bool) (*portfoliorelease.PortfolioGrant, error) {
	path, err := s.packagePath(id)
	if err != nil {
		return nil, err
	}
	raw, err := researchstore.ReadFile(path, portfoliorelease.PortfolioPackageMaxBytes)
	if err != nil || researchstore.Hash(raw) != id {
		return nil, fmt.Errorf("выбранная версия торгового профиля отсутствует или повреждена")
	}
	grant, err := s.verify(raw, at, forStartup)
	if err != nil || grant.RecoveryOnly() {
		return grant, err
	}
	if err := s.checkORBReview(grant, at); err != nil {
		if forStartup {
			return grant.ForRecovery(), nil
		}
		return nil, err
	}
	return grant, nil
}

type selectedPortfolioProfile struct {
	*portfoliorelease.PortfolioGrant
	root        string
	selectionID string
}

func (s portfolioReleaseStore) loadSelected(at time.Time) (*selectedPortfolioProfile, error) {
	head, err := readPortfolioSelection(s.root)
	if err != nil {
		return nil, err
	}
	if head.Active == "" {
		return nil, fmt.Errorf("нет выбранного проверенного профиля")
	}
	grant, err := s.load(head.Active, at, true)
	if err != nil {
		return nil, err
	}
	return &selectedPortfolioProfile{PortfolioGrant: grant, root: s.root, selectionID: head.id()}, nil
}

func readPortfolioProposal(root, id string) (*optState, error) {
	if !decisionValidHash(id) {
		return nil, fmt.Errorf("неверный идентификатор кандидата автонастройки")
	}
	path, err := optimizerPath(root, filepath.Join("policy-proposals", id+".json"))
	if err != nil {
		return nil, err
	}
	raw, err := researchstore.ReadFile(path, researchstore.ObjectMaxBytes)
	if err != nil {
		return nil, fmt.Errorf("предложение автонастройки недоступно: %w", err)
	}
	var p tune.PolicyProposal
	if decodeOptimizerRun(raw, &p) != nil || p.Version != tune.PolicyProposalVersion || p.ID != id ||
		p.Source != "optimizer-report" || p.ReleaseAllowed {
		return nil, fmt.Errorf("нужно сохранённое предложение автонастройки")
	}
	p.ID = ""
	content, err := json.Marshal(p)
	if err != nil || researchstore.Hash(content) != id {
		return nil, fmt.Errorf("предложение автонастройки изменилось после сохранения")
	}
	var summary optState
	if json.Unmarshal(p.Payload, &summary) != nil || !validOptimizerRunID(summary.RunID) || !decisionValidHash(summary.ReportSHA256) {
		return nil, fmt.Errorf("у предложения нет версии отчёта оптимизатора")
	}
	report, err := readStoredOptimizerRun(root, summary.RunID)
	if err != nil || report == nil || report.Running || report.ReportSHA256 != summary.ReportSHA256 || report.Error != "" ||
		report.Cancelled || report.Interrupted || report.Best == nil || !report.Best.Valid {
		return nil, fmt.Errorf("отчёт предложения изменился или расчёт не завершён")
	}
	var actual bytes.Buffer
	expected, err := json.Marshal(report)
	if err != nil || json.Compact(&actual, p.Payload) != nil || !bytes.Equal(expected, actual.Bytes()) {
		return nil, fmt.Errorf("содержание предложения отличается от завершённого отчёта")
	}
	if review := optimizerCandidateReview(*report); review.Status != "eligible" {
		return nil, errors.New(review.Reason)
	}
	return report, nil
}

func portfolioDevelopmentEnd(folds []wfFold) (time.Time, error) {
	if len(folds) == 0 {
		return time.Time{}, fmt.Errorf("в отчёте нет дат подбора и проверки оптимизатора")
	}
	var end time.Time
	for _, fold := range folds {
		var dates [4]time.Time
		for i, day := range []string{fold.OptStart, fold.OptEnd, fold.ValStart, fold.ValEnd} {
			parsed, err := time.ParseInLocation(time.DateOnly, day, risk.MSK)
			if err != nil {
				return time.Time{}, fmt.Errorf("в отчёте некорректные даты подбора или проверки оптимизатора")
			}
			dates[i] = parsed
		}
		if dates[0].After(dates[1]) || !dates[1].Before(dates[2]) || dates[2].After(dates[3]) {
			return time.Time{}, fmt.Errorf("в отчёте нарушен порядок дат подбора и проверки оптимизатора")
		}
		if boundary := dates[3].AddDate(0, 0, 1); boundary.After(end) {
			end = boundary
		}
	}
	return end, nil
}

func portfolioDevelopmentEvidence(report *optState) (time.Time, []string, error) {
	end, err := portfolioDevelopmentEnd(report.Folds)
	if err != nil {
		return time.Time{}, nil, err
	}
	var sourceIDs []string
	if report.Best.Research != nil && report.Best.Research.DataID != "" {
		sourceIDs = append(sourceIDs, strings.ToLower(report.Best.Research.DataID))
	}
	for _, fold := range report.Best.Validation {
		if fold.Research != nil && fold.Research.DataID != "" {
			sourceIDs = append(sourceIDs, strings.ToLower(fold.Research.DataID))
		}
	}
	if source := report.Source; source != nil {
		through, err := time.ParseInLocation(time.DateOnly, source.Through, risk.MSK)
		if err != nil || !decisionValidHash(source.ID) {
			return time.Time{}, nil, fmt.Errorf("в отчёте некорректная дата или идентификатор архива оптимизатора")
		}
		if boundary := through.AddDate(0, 0, 1); boundary.After(end) {
			end = boundary
		}
		sourceIDs = append(sourceIDs, strings.ToLower(source.ID))
	}
	slices.Sort(sourceIDs)
	return end, slices.Compact(sourceIDs), nil
}

func (s portfolioReleaseStore) verifyProposal(review portfoliorelease.PortfolioReview, ledgerSourceIDs []string) (*optState, error) {
	report, err := readPortfolioProposal(s.root, review.ProposalID)
	if err != nil {
		return nil, err
	}
	end, sourceIDs, err := portfolioDevelopmentEvidence(report)
	if err != nil {
		return nil, err
	}
	if review.DevelopmentEnd.Before(end) {
		return nil, fmt.Errorf("период независимой проверки пересекается с архивом или окнами оптимизатора")
	}
	for _, id := range append([]string{review.DataSHA256, review.MarketTapeSHA256}, ledgerSourceIDs...) {
		if _, found := slices.BinarySearch(sourceIDs, strings.ToLower(id)); found {
			return nil, fmt.Errorf("источник независимой проверки совпадает с источником оптимизатора")
		}
	}
	return report, nil
}

func (s portfolioReleaseStore) verifyApproval(raw []byte, at time.Time) (*portfoliorelease.PortfolioGrant, error) {
	grant, err := s.verify(raw, at, false)
	if err != nil {
		return nil, err
	}
	orb, err := strategy.OpeningRangeSelection(grant.TechnicalStrategies())
	if err != nil {
		return nil, err
	}
	if orb != "" {
		if err := s.verifyORBApproval(grant, orb, at); err != nil {
			return nil, err
		}
		return grant, nil
	}
	report, err := s.verifyProposal(grant.Review(), grant.LedgerSourceSHA256())
	if err != nil {
		return nil, err
	}
	if recorded := report.SandboxLimits; recorded != nil {
		draft, err := sandboxOptimizerCandidatePreset(report)
		if err != nil {
			return nil, err
		}
		if grant.Review().InitialEquity != optimizerInitialCapital(report.Configuration.InitialCapital) {
			return nil, fmt.Errorf("начальный капитал независимой проверки отличается от условий подбора Sandbox")
		}
		actual, err := reviewedOptimizerSandboxLimits(grant.ReviewedInputs())
		if err != nil {
			return nil, err
		}
		expected := *recorded
		expected.SimulationVersion = 0 // This is a property of the optimizer run.
		expected.MaxPositions = report.Best.Cfg.MaxPositions
		if recorded.SimulationVersion == 0 {
			expected.LossRecoverPct = actual.LossRecoverPct // Legacy zero cooldown has no price gate.
		}
		if actual.Cost != expected.Cost {
			return nil, fmt.Errorf("издержки в подписанном профиле отличаются от условий подбора Sandbox")
		}
		if actual.MaxPositions != expected.MaxPositions {
			return nil, fmt.Errorf("лимит --max-positions отличается от кандидата автонастройки")
		}
		if actual.LossRecoverPct != expected.LossRecoverPct {
			return nil, fmt.Errorf("параметр --loss-recover-pct отличается от условий подбора Sandbox")
		}
		if actual != expected {
			return nil, fmt.Errorf("лимиты в подписанном профиле отличаются от условий подбора Sandbox")
		}
		if err := grant.CheckCandidateFlags(draft.Flags); err != nil {
			return nil, fmt.Errorf("параметры кандидата автонастройки отличаются от подписанного профиля: %w", err)
		}
	}
	if names := report.Configuration.Strategies; len(names) > 0 {
		preset, err := decodePortfolioPreset(grant.Preset())
		if err != nil || preset.Flags["strategy"] == "" {
			return nil, fmt.Errorf("стартовый пресет должен содержать --strategy из отчёта оптимизатора")
		}
		if err := grant.CheckCandidateFlags(map[string]string{"strategy": strings.Join(names, ",")}); err != nil {
			return nil, fmt.Errorf("набор стратегий кандидата изменился: %w", err)
		}
	}
	return grant, nil
}

func sandboxOptimizerCandidatePreset(report *optState) (profileSpec, error) {
	c, limits := report.Best.Cfg, report.SandboxLimits
	if c.ATRStopK != 0 || c.ATRTakeK != 0 || c.ATRTrailK != 0 || c.MarketRegimeGate != 0 {
		return profileSpec{}, fmt.Errorf("кандидат использует параметры ATR или рыночного режима, доступные только в симуляторе")
	}
	if c.Cooldown < 0 || c.LossCooldown < 0 ||
		int64(max(c.Cooldown, c.LossCooldown)) > math.MaxInt64/int64(optimizerCandleDuration) {
		return profileSpec{}, fmt.Errorf("длительность паузы кандидата вне допустимого диапазона")
	}
	if limits.SimulationVersion == 0 && (c.Cooldown > 0 || c.LossCooldown > 0) {
		return profileSpec{}, fmt.Errorf("паузы в этом отчёте измерялись свечами, требуется новый подбор с отсчётом по времени")
	}
	if c.MaxPositions < 0 || limits.MaxPositions > 0 && c.MaxPositions != limits.MaxPositions {
		return profileSpec{}, fmt.Errorf("лимит позиций кандидата отличается от зарегистрированного ограничения Sandbox")
	}
	margins := optimizerPortfolioIntradayFlags(c)
	if c.Intraday && margins == nil {
		return profileSpec{}, fmt.Errorf("внутридневные сроки кандидата не подтверждены")
	}
	names, err := strategy.TechnicalNames(report.Configuration.Strategies)
	if err != nil {
		return profileSpec{}, err
	}
	draft := optimizerPortfolioPreset(c, margins)
	draft.Flags["strategy"] = strings.Join(names, ",")
	draft.Flags["interval"] = strconv.Itoa(optimizerCandleMinutes)
	draft.Flags["intraday"] = strconv.FormatBool(c.Intraday)
	draft.Flags["max-positions"] = strconv.Itoa(c.MaxPositions)
	draft.Flags["panic-stop"] = strconv.FormatFloat(c.PanicStopPct, 'g', -1, 64)
	draft.Flags["cooldown"] = (time.Duration(c.Cooldown) * optimizerCandleDuration).String()
	draft.Flags["after-loss-cooldown"] = (time.Duration(c.LossCooldown) * optimizerCandleDuration).String()
	if limits.SimulationVersion != 0 {
		draft.Flags["loss-recover-pct"] = strconv.FormatFloat(limits.LossRecoverPct, 'g', -1, 64)
	}
	return draft, nil
}

func optimizerPortfolioPreset(c gridCombo, intradayFlags map[string]string) profileSpec {
	decimal := func(value float64) string { return strconv.FormatFloat(value, 'g', -1, 64) }
	flags := map[string]string{
		"min-score": decimal(c.MinScore), "rvol": decimal(c.RVOLMin), "min-turnover": decimal(c.MinTurnover),
		"composite-gate": decimal(c.CompGate), "trend-filter": strconv.Itoa(c.TrendBars), "breadth-min": decimal(c.BreadthMin),
		"max-vol": decimal(c.MaxVol), "peak-pct": decimal(c.PeakPct), "knife-pct": decimal(c.KnifePct),
		"min-price": decimal(c.MinEntryPrice), "conflict-thr": decimal(c.ContradictThr),
		"no-entry-first": strconv.Itoa(c.NoEntryFirstMin), "last-entry": strconv.Itoa(c.LastEntryMinute),
		"momentum-gate": strconv.FormatBool(c.MomentumGate), "vwap-filter": strconv.FormatBool(c.VWAPFilter), "rvol-comp-gate": strconv.FormatBool(c.RvolCompGate),
		"takeprofit": strconv.FormatBool(c.TakeProfit), "trail": strconv.FormatBool(c.Trailing), "min-stop-pct": decimal(c.MinStopPct),
		"manage-winners": strconv.FormatBool(c.ManageWinners), "manage-win-pct": decimal(c.ManageWinPct),
		"scale-out": strconv.FormatBool(c.ScaleOut), "scale-first": decimal(c.ScaleFirst), "rebalance": strconv.FormatBool(c.Rebalance),
		"grind-pct": decimal(c.GrindPct), "grind-mins": strconv.Itoa(c.GrindMins), "min-exit-profit": decimal(c.MinExitProfit),
		"early-exit-loss": decimal(c.EarlyExitLoss), "exit-signal-strong": decimal(c.ExitSignalStrong), "exit-signal-profit": decimal(c.ExitSignalProfit),
		"adv-trial-score": decimal(c.AdvTrialScore), "adv-trial-size": decimal(c.AdvTrialSize),
		"ai-min-rvol": decimal(c.AIMinRvol), "ai-early-min-rvol": decimal(c.AIMinRvolEarly), "ai-early-relax-gate": decimal(c.AIEarlyRelaxSize),
	}
	// A disabled controller has no adaptive rule section in the signed definition.
	if c.AdvStreak > 0 || c.AdvBlockWR > 0 {
		flags["adv-streak"] = strconv.Itoa(c.AdvStreak)
		flags["adv-block-wr"], flags["adv-min-trades"] = decimal(c.AdvBlockWR), strconv.Itoa(c.AdvMinTrades)
		if c.AdvStreak > 0 {
			flags["adv-scale"] = decimal(c.AdvScale)
		}
	}
	for name, value := range intradayFlags {
		flags[name] = value
	}
	return profileSpec{Name: "optimizer-candidate", Description: "Параметры кандидата для независимой проверки", Flags: flags}
}

func optimizerPortfolioIntradayFlags(combo gridCombo) map[string]string {
	if !combo.Intraday || optimizerIntradayMargins(combo) != combo {
		return nil
	}
	flags := map[string]string{
		intradayEntryCutoffFlag: strconv.Itoa(combo.IntradayCutoffMin),
		intradayProfitExitFlag:  strconv.Itoa(combo.IntradayProfitMin),
		intradayHardExitFlag:    strconv.Itoa(combo.IntradayExitMin),
	}
	if _, err := readIntradayMargins(flags, nil); err != nil {
		return nil
	}
	return flags
}

func describePortfolioCandidate(root, id string, out io.Writer) error {
	report, err := readPortfolioProposal(root, id)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			orbErr := describeORBPortfolioCandidate(root, id, time.Now(), out)
			if !errors.Is(orbErr, os.ErrNotExist) {
				return orbErr
			}
		}
		return err
	}
	end, sourceIDs, err := portfolioDevelopmentEvidence(report)
	if err != nil {
		return err
	}
	dataID := ""
	if report.Best.Research != nil {
		dataID = report.Best.Research.DataID
	}
	combo := report.Best.Cfg
	intradayFlags := optimizerPortfolioIntradayFlags(combo)
	draft := optimizerPortfolioPreset(combo, intradayFlags)
	status, presetIssue := "independent_evaluation_required", ""
	if report.SandboxLimits != nil {
		draft, err = sandboxOptimizerCandidatePreset(report)
		if err != nil {
			status, presetIssue = "simulation_only", err.Error()
		}
	} else if names := report.Configuration.Strategies; len(names) > 0 {
		draft.Flags["strategy"] = strings.Join(names, ",")
	}
	var preset *profileSpec
	if presetIssue == "" {
		preset = &draft
	}
	if err := portfoliorelease.ValidatePresetFlags(draft.Flags); err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(struct {
		ProposalID           string                  `json:"proposalID"`
		RunID                string                  `json:"runID"`
		ReportSHA256         string                  `json:"reportSHA256"`
		DevelopmentDataID    string                  `json:"developmentDataID,omitempty"`
		DevelopmentSourceIDs []string                `json:"developmentSourceIDs,omitempty"`
		MinDevelopmentEnd    time.Time               `json:"minDevelopmentEnd"`
		Folds                []wfFold                `json:"folds"`
		Candidate            gridCombo               `json:"candidate"`
		IntradayPresetFlags  map[string]string       `json:"intradayPresetFlags,omitempty"`
		PresetDraft          *profileSpec            `json:"presetDraft,omitempty"`
		PresetIssue          string                  `json:"presetIssue,omitempty"`
		InitialCapital       float64                 `json:"initialCapital"`
		SandboxLimits        *optimizerSandboxLimits `json:"sandboxLimits,omitempty"`
		Status               string                  `json:"status"`
	}{id, report.RunID, report.ReportSHA256, dataID, sourceIDs, end, report.Folds, combo, intradayFlags, preset, presetIssue,
		optimizerInitialCapital(report.Configuration.InitialCapital), report.SandboxLimits, status})
}

// One durable rename switches both references. A crash before publication can
// leave an unreferenced immutable package. The next selection uses a generation
// ID, so a rollback to the same package cannot revive an old request.
func (s portfolioReleaseStore) switchProfile(expected string, raw []byte, rollback bool, at time.Time) (portfolioSelection, error) {
	if _, err := readPortfolioSelection(s.root); err != nil {
		return portfolioSelection{}, err
	}
	lock, err := lockOptimizerRuns(s.root, true)
	if err != nil {
		return portfolioSelection{}, err
	}
	defer lock.Close()
	h, err := readPortfolioSelection(s.root)
	if err != nil {
		return h, err
	}
	if expected != h.id() || h.Generation == ^uint64(0) {
		return h, fmt.Errorf("выбранная версия профиля изменилась, проверьте состояние")
	}
	target := h.Previous
	if rollback {
		if _, err := s.load(target, at, false); err != nil {
			return h, err
		}
	} else {
		grant, err := s.verifyApproval(raw, at)
		if err != nil {
			return h, err
		}
		target = grant.ID()
		path, err := s.packagePath(target)
		if err != nil {
			return h, err
		}
		stored, err := researchstore.ReadFile(path, portfoliorelease.PortfolioPackageMaxBytes)
		switch {
		case os.IsNotExist(err):
			if err := durablefile.Write(path, raw, 0600); err != nil {
				return h, err
			}
		case err != nil || researchstore.Hash(stored) != target:
			return h, fmt.Errorf("сохранённая версия торгового профиля повреждена")
		}
		if target == h.Active {
			return h, nil
		}
	}
	// Prepare and verify before serializing publication with broker dispatch.
	dispatch, err := lockPortfolioSelection(s.root)
	if err != nil {
		return h, err
	}
	defer dispatch.Close()
	next := portfolioSelection{Generation: h.Generation + 1, Active: target, Previous: h.Active}
	data, _ := json.Marshal(next)
	path, _ := optimizerPath(s.root, portfolioHeadFile)
	if err := durablefile.Write(path, data, 0600); err != nil {
		return h, fmt.Errorf("запись выбора не подтверждена, проверьте состояние: %w", err)
	}
	return next, nil
}

func runPortfolioRelease(args []string, out, diagnostic io.Writer) error {
	f := flag.NewFlagSet("portfolio-release", flag.ContinueOnError)
	f.SetOutput(diagnostic)
	root := f.String("data", "", "каталог данных TraderTip")
	action := f.String("action", "status", "status, candidate, register-orb, build-evaluation, evaluate, verify-package, activate или rollback")
	proposal := f.String("proposal", "", "ID сохранённого кандидата автонастройки или ORB для candidate")
	orbCandidate := f.String("orb-candidate", "", "проверенный исследовательский результат для register-orb")
	expected := f.String("expected", "", "selectionID из status")
	account := f.String("account", "", "счёт брокерской песочницы")
	key := f.String("trusted-public-key", "", "открытый ключ Ed25519 в hex")
	packageFile := f.String("package", "", "пакет независимой проверки профиля")
	evaluationFile := f.String("evaluation", "", "исходный финансовый отчёт для пересчёта")
	ledgerFile := f.String("ledger", "", "сверенный денежный журнал для build-evaluation")
	marketTapeFile := f.String("market-tape", "", "архив исходных ответов стакана в JSON или gzip для build-evaluation")
	entryOrdersFile := f.String("entry-orders", "", "архив запросов и конечных состояний принятых покупок для build-evaluation")
	definitionID := f.String("definition-sha256", "", "идентификатор определения проверенного алгоритма")
	dataID := f.String("data-sha256", "", "идентификатор набора данных независимой проверки")
	if err := f.Parse(args); err != nil {
		return err
	}
	buildArgs := *ledgerFile != "" || *marketTapeFile != "" || *entryOrdersFile != "" || *definitionID != "" || *dataID != ""
	selectionArgs := *root != "" || *expected != "" || *account != "" || *key != "" || *packageFile != ""
	if *action == "register-orb" {
		if f.NArg() != 0 || *root == "" || *orbCandidate == "" || *proposal != "" || *expected != "" || *account != "" ||
			*key != "" || *packageFile != "" || *evaluationFile != "" || buildArgs {
			return errors.New("для register-orb нужны только --data и --orb-candidate")
		}
		raw, err := researchstore.ReadFile(*orbCandidate, orbReviewMaxBytes)
		if err != nil {
			return err
		}
		id, err := registerORBReviewCandidate(*root, raw, time.Now())
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(struct {
			ProposalID string `json:"proposalID"`
		}{id})
	}
	if *orbCandidate != "" {
		return errors.New("--orb-candidate используется только с register-orb")
	}
	if *action == "candidate" {
		if f.NArg() != 0 || *root == "" || *proposal == "" || *expected != "" || *account != "" || *key != "" ||
			*packageFile != "" || *evaluationFile != "" || buildArgs {
			return errors.New("для candidate нужны только --data и --proposal")
		}
		return describePortfolioCandidate(*root, *proposal, out)
	}
	if *proposal != "" {
		return errors.New("--proposal используется только с действием candidate")
	}
	if *action == "build-evaluation" {
		if f.NArg() != 0 || selectionArgs || *evaluationFile != "" ||
			*ledgerFile == "" || *marketTapeFile == "" || *definitionID == "" || *dataID == "" {
			return errors.New("для build-evaluation укажите --ledger, --market-tape, --definition-sha256, --data-sha256 и, если есть архив заявок, --entry-orders")
		}
		raw, err := buildPortfolioEvaluationFile(*ledgerFile, *marketTapeFile, *entryOrdersFile, *definitionID, *dataID)
		if err != nil {
			return err
		}
		_, err = out.Write(raw)
		return err
	}
	if *action == "evaluate" {
		if f.NArg() != 0 || *evaluationFile == "" || selectionArgs || buildArgs {
			return errors.New("для evaluate укажите только файл --evaluation")
		}
		raw, err := researchstore.ReadFile(*evaluationFile, portfoliorelease.PortfolioEvaluationMaxBytes)
		if err != nil {
			return err
		}
		performance, err := portfoliorelease.MeasurePortfolioEvaluation(raw)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(performance)
	}
	if f.NArg() != 0 || *root == "" || *evaluationFile != "" || buildArgs {
		return errors.New("укажите точный каталог данных")
	}
	head, err := readPortfolioSelection(*root)
	if err != nil {
		return err
	}
	switch *action {
	case "status":
		if *expected != "" || *account != "" || *key != "" || *packageFile != "" {
			return errors.New("для status требуется только каталог данных")
		}
	case "verify-package":
		if *packageFile == "" || *expected != "" {
			return errors.New("для verify-package нужны каталог данных, счёт, открытый ключ и файл пакета")
		}
		store, err := newPortfolioReleaseStore(*root, *account, *key)
		if err != nil {
			return err
		}
		raw, err := researchstore.ReadFile(*packageFile, portfoliorelease.PortfolioPackageMaxBytes)
		if err != nil {
			return err
		}
		grant, err := store.verifyApproval(raw, time.Now())
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(struct {
			ProfileID   string                                `json:"profileID"`
			ProposalID  string                                `json:"proposalID"`
			SelectionID string                                `json:"selectionID"`
			ReadOnly    bool                                  `json:"readOnly"`
			Performance portfoliorelease.PortfolioPerformance `json:"performance"`
		}{grant.ID(), grant.Review().ProposalID, head.id(), true, grant.Performance()})
	case "activate", "rollback":
		if (*action == "activate") != (*packageFile != "") || *expected == "" {
			return errors.New("для переключения нужен ожидаемый selectionID, для активации также нужен пакет допуска")
		}
		store, err := newPortfolioReleaseStore(*root, *account, *key)
		if err != nil {
			return err
		}
		var raw []byte
		if *packageFile != "" {
			raw, err = researchstore.ReadFile(*packageFile, portfoliorelease.PortfolioPackageMaxBytes)
			if err != nil {
				return err
			}
		}
		head, err = store.switchProfile(*expected, raw, *action == "rollback", time.Now())
		if err != nil {
			return err
		}
	default:
		return errors.New("неизвестная операция с профилем")
	}
	return json.NewEncoder(out).Encode(struct {
		portfolioSelection
		SelectionID string `json:"selectionID"`
		Effective   string `json:"effective"`
	}{head, head.id(), "next_sandbox_startup"})
}

func buildPortfolioEvaluationFile(ledgerPath, tapePath, entryOrdersPath, definitionID, dataID string) ([]byte, error) {
	ledger, err := researchstore.ReadFile(ledgerPath, portfoliorelease.PortfolioEvaluationMaxBytes)
	if err != nil {
		return nil, err
	}
	tape, err := researchstore.ReadFile(tapePath, portfoliorelease.PortfolioEvaluationMaxBytes)
	if err != nil {
		return nil, err
	}
	draft, err := portfoliorelease.BuildPortfolioEvaluation(ledger, tape, definitionID, dataID)
	if err != nil {
		return nil, err
	}
	if entryOrdersPath != "" {
		orderBytes, err := researchstore.ReadFile(entryOrdersPath, portfoliorelease.PortfolioEvaluationMaxBytes)
		if err != nil {
			return nil, err
		}
		if err := draft.AttachEntryOrders(orderBytes); err != nil {
			return nil, err
		}
	}
	raw, err := portfoliorelease.MarshalPortfolioEvaluation(draft)
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}

// These parameters can vary in a reviewed preset. Currency, broker, owner risk
// limits, startup modes, configuration paths and feature producers remain in
// the owner's existing startup configuration and in the reviewed definition.
func decodePortfolioPreset(raw []byte) (profileSpec, error) {
	spec, err := decodeStartupProfile(raw)
	if err != nil {
		return spec, err
	}
	if err := portfoliorelease.ValidatePresetFlags(spec.Flags); err != nil {
		return spec, err
	}
	_, err = readIntradayMargins(spec.Flags, nil)
	return spec, err
}

func applyPortfolioPreset(raw []byte, manual map[string]bool) error {
	spec, err := decodePortfolioPreset(raw)
	if err != nil {
		return err
	}
	for name, value := range spec.Flags {
		f := flag.Lookup(name)
		if f == nil || validateProfileValue(f.Value, value) != nil {
			return fmt.Errorf("неверное значение --%s в проверенном пресете", name)
		}
		if manual[name] && f.Value.String() != value {
			return fmt.Errorf("явный параметр --%s отличается от проверенного пресета", name)
		}
	}
	if spec.Flags[intradayEntryCutoffFlag] != "" || spec.Flags[intradayProfitExitFlag] != "" || spec.Flags[intradayHardExitFlag] != "" {
		if _, err := readIntradayMargins(spec.Flags, flag.CommandLine); err != nil {
			return err
		}
	}
	return applyStartupProfileValues(spec, manual, nil)
}
