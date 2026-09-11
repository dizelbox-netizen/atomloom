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

// strategyFlagSet строит map «имя стратегии → включена» по флагам --strategy
// (включить только перечисленные) и --no-strategy (исключить перечисленные).
// Пустые оба флага → nil (все стратегии включены). Неизвестные имена игнорируются.
func strategyFlagSet(include, exclude string) map[string]bool {
	valid := func(n string) bool {
		for _, v := range strategy.NameSet() {
			if v == n {
				return true
			}
		}
		return false
	}
	var inc, exc []string
	for _, n := range strings.Split(include, ",") {
		n = strings.TrimSpace(n)
		if n != "" && valid(n) {
			inc = append(inc, n)
		} else if n != "" {
			fmt.Fprintf(os.Stderr, "предупреждение: неизвестная стратегия %q — игнорирую\n", n)
		}
	}
	for _, n := range strings.Split(exclude, ",") {
		n = strings.TrimSpace(n)
		if n != "" && valid(n) {
			exc = append(exc, n)
		}
	}
	if len(inc) > 0 {
		m := make(map[string]bool, len(inc))
		for _, n := range inc {
			m[n] = true
		}
		return m
	}
	if len(exc) > 0 {
		m := make(map[string]bool)
		for _, n := range strategy.NameSet() {
			m[n] = true
		}
		for _, n := range exc {
			delete(m, n)
		}
		return m
	}
	return nil
}
