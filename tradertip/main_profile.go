package main

// Файл main_profile.go — пресеты параметров через --profile (фаза 8.4 аудита,
// свинг-профиль 1440м). JSON-файл пресета (например profiles/swing.json) несёт
// имя, описание и карту «флаг → значение»; applyProfile применяет её через
// flag.Set ПОВЕРХ значений по умолчанию. Явно заданные в командной строке флаги
// НЕ перезаписываются (пользователь может точечно переопределить пресет). Дефолты
// движка не меняются: пресет работает только когда --profile задан явно.
// Режим, разрешение LIVE, счёт, ключи и пути состояния задаются только CLI.
// LIVE risk limits требуют исходного явного CLI даже при наличии пресета.

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"tradertip/internal/intraday"
	"tradertip/internal/researchstore"
	"tradertip/internal/strictjson"
)

// profileSpec — формат файла пресета параметров.
type profileSpec struct {
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Flags       map[string]string `json:"flags"`
}

const (
	intradayEntryCutoffFlag = "intraday-entry-cutoff-min"
	intradayProfitExitFlag  = "intraday-profit-exit-before-min"
	intradayHardExitFlag    = "intraday-exit-before-min"
)

func registerIntradayMargins(flags *flag.FlagSet) (entry, profit, exit *int) {
	entry = flags.Int(intradayEntryCutoffFlag, int(intraday.DefaultEntryCutoff/time.Minute), "за сколько минут до конца непрерывных торгов закрыть новые внутридневные входы")
	profit = flags.Int(intradayProfitExitFlag, int(intraday.DefaultProfitExitBefore/time.Minute), "за сколько минут до конца непрерывных торгов начать фиксацию прибыли")
	exit = flags.Int(intradayHardExitFlag, int(intraday.DefaultExitBefore/time.Minute), "за сколько минут до конца непрерывных торгов начать обязательный выход")
	return entry, profit, exit
}

// A partial preset can be checked without startup defaults. At startup fill
// the unspecified margins with the actual flag values before applying it.
func readIntradayMargins(preset map[string]string, flags *flag.FlagSet) (intraday.Config, error) {
	cfg := intraday.DefaultConfig()
	entryKnown := false
	for _, margin := range []struct {
		name    string
		minimum time.Duration
		target  *time.Duration
	}{
		{intradayEntryCutoffFlag, intraday.DefaultProfitExitBefore, &cfg.EntryCutoff},
		{intradayProfitExitFlag, intraday.DefaultProfitExitBefore, &cfg.ProfitExitBefore},
		{intradayHardExitFlag, intraday.DefaultExitBefore, &cfg.ExitBefore},
	} {
		value, supplied := preset[margin.name]
		if !supplied && flags != nil {
			f := flags.Lookup(margin.name)
			if f == nil {
				return cfg, fmt.Errorf("параметр расписания --%s недоступен", margin.name)
			}
			value, supplied = f.Value.String(), true
		}
		if !supplied {
			continue
		}
		minutes, err := strconv.ParseInt(value, 0, strconv.IntSize)
		if err != nil || minutes < int64(margin.minimum/time.Minute) || minutes > intraday.DefaultCloseMinutes {
			return cfg, fmt.Errorf("--%s: нужен интервал от %d до %d минут", margin.name, margin.minimum/time.Minute, intraday.DefaultCloseMinutes)
		}
		*margin.target = time.Duration(minutes) * time.Minute
		if margin.name == intradayEntryCutoffFlag {
			entryKnown = true
		} else if entryKnown && *margin.target > cfg.EntryCutoff {
			return cfg, fmt.Errorf("--%s: входы должны закрываться до начала выхода по --%s", intradayEntryCutoffFlag, margin.name)
		}
	}
	return cfg, nil
}

// applyProfile читает файл пресета и применяет перечисленные флаги через flag.Set.
// Флаги, заданные ПРОФИЛЕМ: применяются всегда (если не заданы явно в командной
// строке — приоритет у явных). Флаги, не упомянутые в пресете, не трогаются.
func applyProfile(path string) error {
	return applyStartupProfile(path, explicitStartupFlags(flag.CommandLine))
}

// The original CLI set must be retained when more than one configuration
// layer calls flag.Set; a file value must not masquerade as an explicit CLI.
func applyStartupProfile(path string, manual map[string]bool) error {
	data, err := researchstore.ReadFile(path, 1<<20)
	if err != nil {
		return fmt.Errorf("профиль: файл недоступен, небезопасен или превышает 1 МиБ")
	}
	spec, err := decodeStartupProfile(data)
	if err != nil {
		return err
	}
	return applyStartupProfileValues(spec, manual, nil)
}

func decodeStartupProfile(data []byte) (profileSpec, error) {
	var spec profileSpec
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if strictjson.Check(data) != nil || d.Decode(&spec) != nil || spec.Flags == nil {
		return spec, fmt.Errorf("профиль: нужен однозначный JSON с объектом flags и строковыми значениями")
	}
	var shape map[string]json.RawMessage
	if json.Unmarshal(data, &shape) != nil {
		return spec, fmt.Errorf("профиль: нужен объект JSON")
	}
	for _, raw := range shape {
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return spec, fmt.Errorf("профиль: null не задаёт значение")
		}
	}
	var values map[string]*string
	if json.Unmarshal(shape["flags"], &values) != nil {
		return spec, fmt.Errorf("профиль: flags должны иметь строковые значения")
	}
	for _, value := range values {
		if value == nil {
			return spec, fmt.Errorf("профиль: null не задаёт значение флага")
		}
	}
	return spec, nil
}

func applyStartupProfileValues(spec profileSpec, manual, allowed map[string]bool) error {
	names := make([]string, 0, len(spec.Flags))
	for n := range spec.Flags {
		names = append(names, n)
	}
	sort.Strings(names)
	// Validate the entire preset before the first mutation. Owner-only fields
	// remain forbidden even if the CLI would otherwise shadow their value.
	for _, name := range names {
		if allowed != nil && !allowed[name] {
			return fmt.Errorf("конфиг риска: параметр вне разрешённого списка")
		}
		if ownerOnlyProfileFlag(name) {
			return fmt.Errorf("профиль: --%s задаётся владельцем только в командной строке", name)
		}
		f := flag.Lookup(name)
		if f == nil {
			return fmt.Errorf("профиль: неизвестный флаг")
		}
		if manual[name] {
			continue
		}
		if err := validateProfileValue(f.Value, spec.Flags[name]); err != nil {
			// Never echo raw values: a malformed preset can contain credentials.
			return fmt.Errorf("профиль: неверное или неподдерживаемое значение --%s", name)
		}
	}
	applied := 0
	for _, name := range names {
		if manual[name] {
			continue
		}
		// All standard flag values were parsed above; no custom setter runs.
		if err := flag.Set(name, spec.Flags[name]); err != nil {
			return fmt.Errorf("профиль: не удалось применить --%s", name)
		}
		applied++
	}
	fmt.Fprintf(os.Stderr, "применён профиль %q: флагов %d/%d (%s)\n", spec.Name, applied, len(spec.Flags), strings.Join(names, ", "))
	if spec.Description != "" {
		fmt.Fprintf(os.Stderr, "  %s\n", spec.Description)
	}
	return nil
}

func ownerOnlyProfileFlag(name string) bool {
	switch name {
	case "live", "live-confirm", "live-capital-limit", "sandbox", "trade", "broker", "account", "dashboard-lock-fd",
		"token", "token-file", "data", "journal", "portfolio", "profile", "risk-config", "show-risk-config",
		"portfolio-profile", "portfolio-profile-key", "ai2-shared-read":
		return true
	}
	return false
}

// Only the standard library's side-effect-free scalar flag types may be
// preset. Validation must not invoke an arbitrary application setter.
func validateProfileValue(value flag.Value, text string) error {
	typ := reflect.TypeOf(value)
	getter, ok := value.(flag.Getter)
	if !ok || typ.Kind() != reflect.Pointer || typ.Elem().PkgPath() != "flag" {
		return fmt.Errorf("custom profile setter unsupported")
	}
	var err error
	switch getter.Get().(type) {
	case string:
	case bool:
		_, err = strconv.ParseBool(text)
	case time.Duration:
		_, err = time.ParseDuration(text)
	case int:
		_, err = strconv.ParseInt(text, 0, strconv.IntSize)
	case int64:
		_, err = strconv.ParseInt(text, 0, 64)
	case uint:
		_, err = strconv.ParseUint(text, 0, strconv.IntSize)
	case uint64:
		_, err = strconv.ParseUint(text, 0, 64)
	case float64:
		var number float64
		number, err = strconv.ParseFloat(text, 64)
		if math.IsNaN(number) || math.IsInf(number, 0) {
			return fmt.Errorf("nonfinite preset")
		}
	default:
		return fmt.Errorf("unsupported profile value")
	}
	return err
}
