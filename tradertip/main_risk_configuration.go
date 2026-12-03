package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"strconv"
	"time"

	"tradertip/internal/researchstore"
)

const defaultRiskConfigPath = "risk_config.json"

// Configuration changes are read once at startup. This file cannot select a
// broker, credentials, a trading mode, a capital authorization or another file.
var startupRiskParameterNames = []string{
	"risk-per-trade", "risk-max-pos-share", "risk-use-vol-stop", "risk-stop-pct", "risk-take-pct",
	"risk-max-daily-loss", "risk-max-drawdown", "max-share", "max-positions",
	"max-entries-day", "max-entry-attempts-day", "min-entry-interval", "max-daily-losers",
	"cooldown", "after-loss-cooldown", "max-order-errors", "order-error-cooldown", "max-order-share",
}

func applyStartupRiskConfig(path string, explicit bool, manual map[string]bool) error {
	if path == "" {
		return nil
	}
	data, err := researchstore.ReadFile(path, 1<<20)
	if err != nil {
		// Older deployments without the new default file retain their existing
		// CLI defaults. An explicitly selected missing file is always an error.
		if !explicit && path == defaultRiskConfigPath && errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("конфиг риска: файл недоступен, небезопасен или превышает 1 МиБ")
	}
	spec, err := decodeStartupRiskConfiguration(data, manual)
	if err != nil {
		return err
	}
	allowed := make(map[string]bool, len(startupRiskParameterNames))
	for _, name := range startupRiskParameterNames {
		allowed[name] = true
	}
	return applyStartupProfileValues(spec, manual, allowed)
}

// Shared by startup and the read-only transfer inspector. The inspector has
// no original CLI overrides, so it must validate every selected file value.
func decodeStartupRiskConfiguration(data []byte, manual map[string]bool) (profileSpec, error) {
	spec, err := decodeStartupProfile(data)
	if err != nil {
		return profileSpec{}, fmt.Errorf("конфиг риска: неоднозначный или некорректный JSON")
	}
	allowed := make(map[string]bool, len(startupRiskParameterNames))
	for _, name := range startupRiskParameterNames {
		allowed[name] = true
	}
	for name, value := range spec.Flags {
		if !allowed[name] {
			return profileSpec{}, fmt.Errorf("конфиг риска: параметр вне разрешённого списка")
		}
		if !manual[name] && !validStartupRiskValue(name, value) {
			return profileSpec{}, fmt.Errorf("конфиг риска: некорректное значение --%s", name)
		}
	}
	return spec, nil
}

func validStartupRiskValue(name, value string) bool {
	switch name {
	case "risk-use-vol-stop":
		_, err := strconv.ParseBool(value)
		return err == nil
	case "max-positions", "max-entries-day", "max-entry-attempts-day", "max-daily-losers", "max-order-errors":
		n, err := strconv.ParseInt(value, 0, strconv.IntSize)
		return err == nil && n >= 0
	case "min-entry-interval", "cooldown", "after-loss-cooldown", "order-error-cooldown":
		n, err := time.ParseDuration(value)
		return err == nil && n >= 0
	default:
		n, err := strconv.ParseFloat(value, 64)
		allowZero := name != "risk-per-trade" && name != "risk-max-pos-share" && name != "risk-stop-pct" && name != "risk-take-pct"
		return err == nil && validFractionFlag(n, allowZero)
	}
}

// An accountless diagnostic of effective startup values, not a runtime account
// observation or financial/trading authorization. Never exports arbitrary flags.
func writeStartupRiskConfiguration(w io.Writer, flags *flag.FlagSet) error {
	parameters := make(map[string]string, len(startupRiskParameterNames))
	for _, name := range startupRiskParameterNames {
		f := flags.Lookup(name)
		if f == nil {
			return fmt.Errorf("risk parameter missing")
		}
		parameters[name] = f.Value.String()
		if !validStartupRiskValue(name, parameters[name]) {
			return fmt.Errorf("risk parameter invalid")
		}
	}
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	return encoder.Encode(struct {
		Schema              string            `json:"schema"`
		Parameters          map[string]string `json:"parameters"`
		CapitalSource       string            `json:"capitalSource"`
		BrokerConnected     bool              `json:"brokerConnected"`
		ExecutionAuthorized bool              `json:"executionAuthorized"`
		LiveApproved        bool              `json:"liveApproved"`
	}{Schema: "startup-risk-configuration-v1", Parameters: parameters,
		CapitalSource: "broker_portfolio_not_queried"})
}
