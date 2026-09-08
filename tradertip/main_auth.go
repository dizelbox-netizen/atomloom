package main

import (
	"os"
	"strings"
)

// Файл main_auth.go — работа с API-токеном и идентификатором счёта: определение
// токена по приоритету (флаг → файл → окружение), чтение файла токена и
// безопасное приведение --account к имени каталога.

// resolveToken определяет API-токен по приоритету: флаг --token, затем файл
// --token-file (локальное хранилище), затем переменная окружения. Возвращает
// сам токен и человекочитаемый источник (для лога).
func resolveToken(cli, file, env string) (string, string) {
	if cli != "" {
		return cli, "из флага --token"
	}
	if v := readTokenFile(file); v != "" {
		return v, "из файла " + file
	}
	if env != "" {
		return env, "из переменной TINKOFF_TOKEN"
	}
	return "", "не найден"
}

// readTokenFile читает API-токен из локального файла (ведущие/хвостовые
// пробелы и переводы строк обрезаются). Отсутствующий/пустой файл — пустая
// строка (токен не задан).
func readTokenFile(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// sanitizeAccount превращает идентификатор счёта --account в безопасный сегмент
// пути хранения сделок data/<аккаунт>/…: оставляет буквы, цифры, . _ и -, а
// прочие символы (в т.ч. пути и разделители) заменяет на '_'. Это защищает от
// выхода за пределы каталога data/ и от подмены каталога через "../".
func sanitizeAccount(s string) string {
	if s == "" {
		return "_"
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '.', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	out := b.String()
	// Пустые/служебные результаты не должны отображаться в пути как "." или "..".
	if out == "" || out == "." || out == ".." {
		return "_"
	}
	return out
}
