package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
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
