package main

// Файл main_profile.go — пресеты параметров через --profile (фаза 8.4 аудита,
// свинг-профиль 1440м). JSON-файл пресета (например profiles/swing.json) несёт
// имя, описание и карту «флаг → значение»; applyProfile применяет её через
// flag.Set ПОВЕРХ значений по умолчанию. Явно заданные в командной строке флаги
// НЕ перезаписываются (пользователь может точечно переопределить пресет). Дефолты
// движка не меняются: пресет работает только когда --profile задан явно.

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
)

// profileSpec — формат файла пресета параметров.
type profileSpec struct {
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Flags       map[string]string `json:"flags"`
}

// applyProfile читает файл пресета и применяет перечисленные флаги через flag.Set.
// Флаги, заданные ПРОФИЛЕМ: применяются всегда (если не заданы явно в командной
// строке — приоритет у явных). Флаги, не упомянутые в пресете, не трогаются.
func applyProfile(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("профиль: не прочитан файл %s: %v", path, err)
	}
	var spec profileSpec
	if err := json.Unmarshal(data, &spec); err != nil {
		return fmt.Errorf("профиль %s: невалидный JSON: %v", path, err)
	}
	manual := map[string]bool{}
	flag.Visit(func(f *flag.Flag) { manual[f.Name] = true })
	names := make([]string, 0, len(spec.Flags))
	for n := range spec.Flags {
		names = append(names, n)
	}
	sort.Strings(names)
	applied := 0
	for _, name := range names {
		if manual[name] {
			continue // явный флаг командной строки важнее пресета
		}
		if err := flag.Set(name, spec.Flags[name]); err != nil {
			return fmt.Errorf("профиль %s: флаг --%s: %v", path, name, err)
		}
		applied++
	}
	fmt.Printf("применён профиль %q: флагов %d/%d (%s)\n", spec.Name, applied, len(spec.Flags), strings.Join(names, ", "))
	if spec.Description != "" {
		fmt.Printf("  %s\n", spec.Description)
	}
	return nil
}
