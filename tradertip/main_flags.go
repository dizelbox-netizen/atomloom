package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"tradertip/internal/strategy"
)

// Файл main_flags.go — вспомогательные функции работы с флагами/конфигом:
// признак «флаг задан явно» и чтение «чёрных» дат.

// flagSet сообщает, задан ли флаг с именем name явно в командной строке
// (независимо от значения по умолчанию). Нужно, чтобы для --gui брать иной
// порт по умолчанию, при этом уважая явный --addr.
func flagSet(name string) bool {
	set := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == name {
			set = true
		}
	})
	return set
}

// readDates читает «чёрные» даты из файла (по одной YYYY-MM-DD на строку; # — комментарий).
func readDates(path string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "предупреждение: не прочитан файл «чёрных» дат %s: %v\n", path, err)
		return nil
	}
	var out []string
	for _, ln := range strings.Split(string(data), "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" || strings.HasPrefix(ln, "#") {
			continue
		}
		out = append(out, ln)
	}
	return out
}

// strategyFlagSet validates exact strategy names before any trading startup.
// Exclusions narrow an explicit inclusion list. A complete false map preserves
// an intentionally empty result: SetConfig interprets nil/empty as defaults.
func strategyFlagSet(include, exclude string) (map[string]bool, error) {
	if include == "" && exclude == "" {
		return nil, nil
	}
	names := strategy.NameSet()
	available := strategy.AvailableNames()
	known := make(map[string]bool, len(available))
	for _, name := range available {
		known[name] = true
	}
	parse := func(value, flagName string) ([]string, error) {
		if value == "" {
			return nil, nil
		}
		if len(value) > 16<<10 {
			return nil, fmt.Errorf("%s: список стратегий слишком длинный", flagName)
		}
		parts := strings.Split(value, ",")
		for i, part := range parts {
			name := strings.TrimSpace(part)
			if name == "" {
				return nil, fmt.Errorf("%s: пустое имя стратегии", flagName)
			}
			if !known[name] {
				return nil, fmt.Errorf("%s: неизвестная стратегия %q; допустимы: %s", flagName, name, strings.Join(available, ", "))
			}
			parts[i] = name
		}
		return parts, nil
	}
	inc, err := parse(include, "--strategy")
	if err != nil {
		return nil, err
	}
	exc, err := parse(exclude, "--no-strategy")
	if err != nil {
		return nil, err
	}
	selected := make(map[string]bool, len(names))
	for _, name := range names {
		selected[name] = len(inc) == 0
	}
	for _, name := range inc {
		selected[name] = true
	}
	for _, name := range exc {
		if _, listed := selected[name]; listed {
			selected[name] = false
		}
	}
	var enabled []string
	for name, on := range selected {
		if on {
			enabled = append(enabled, name)
		}
	}
	if _, err := strategy.OpeningRangeSelection(enabled); err != nil {
		return nil, err
	}
	return selected, nil
}
