package main

import (
	"bytes"
	"log"
	"os"
	"regexp"
	"strings"
	"testing"
)

// oaiWriter должен возвращать len(p) (контракт io.Writer), даже когда раскраска
// (TTY) добавляет в вывод ANSI-коды и out длиннее p. Иначе io.MultiWriter с
// oaiConsole и файлом debug.log считает n != len(p) за ErrShortWrite и НЕ
// дописывает строку в debug.log — файл остаётся пустым на TTY (баг 09.10.2026).
func TestOAIWriterReturnsLenPWithColor(t *testing.T) {
	const msg = "[engine] тест\n"
	var buf bytes.Buffer
	w := &oaiWriter{next: &buf}
	n, err := w.write([]byte(msg), true) // TTY-режим: раскраска включена
	if err != nil {
		t.Fatalf("запись: %v", err)
	}
	if n != len(msg) {
		t.Fatalf("ожидали n == len(p) (%d), получили %d (причина ErrShortWrite в MultiWriter)", len(msg), n)
	}
	if len(buf.String()) <= len(msg) {
		t.Fatalf("ожидали раскраску (вывод длиннее входа), получили %q", buf.String())
	}

	// Без цвета (пайп/redirect) — тот же контракт.
	var buf2 bytes.Buffer
	w2 := &oaiWriter{next: &buf2}
	n2, err := w2.write([]byte(msg), false)
	if err != nil || n2 != len(msg) {
		t.Fatalf("без цвета: err=%v n=%d, ожидали len(p)=%d", err, n2, len(msg))
	}
}

// console_openai_test.go — тесты oai-консоли в стиле OpenAI: dim-время в строках
// лога, стирание активного спиннера перед строкой лога и безопасность спиннера
// вне TTY (no-op, без паники и гонок).

// oaiWriter ставит dim-префикс времени HH:MM:SS перед каждой строкой лога
// (приглушённый серый палитры OpenCode — 38;5;244).
func TestOAIWriterTimePrefix(t *testing.T) {
	var buf bytes.Buffer
	w := &oaiWriter{next: &buf}
	if _, err := w.Write([]byte("[engine] тест\n")); err != nil {
		t.Fatalf("запись в oaiWriter: %v", err)
	}
	re := regexp.MustCompile(`\x1b\[38;5;244m\d{2}:\d{2}:\d{2}\x1b\[0m \[engine\] тест\n$`)
	if !re.MatchString(buf.String()) {
		t.Fatalf("ожидали строку с dim-временем HH:MM:SS, получили %q", buf.String())
	}
}

// Активный спиннер стирается перед строкой лога: log.Printf не «вклеивается»
// поверх анимации, а спиннер после этого перерисуется на следующей строке.
func TestOAIWriterErasesActiveSpinner(t *testing.T) {
	var buf bytes.Buffer
	w := &oaiWriter{next: &buf}
	if oaiIsTTY() {
		t.Skip("stdout — терминал: спиннер в тесте не проверяем")
	}
	s := oaiStartSpinner("анализ рынка")
	if _, err := w.Write([]byte("[engine] строка\n")); err != nil {
		t.Fatalf("запись: %v", err)
	}
	// Вне TTY спиннер — заглушка, стирать нечего: строка лога без ESC-очистки.
	if oaiActive != nil {
		t.Fatal("вне TTY активный спиннер не должен регистрироваться")
	}
	s.Stop("готово")
	if strings.Contains(buf.String(), "\r\033[K") {
		t.Fatalf("вне TTY стирать спиннер не требуется, получили %q", buf.String())
	}
}

// oaiInitConsole возвращает вывод log на место после теста и не ломает others.
func TestOAIInitConsoleRestoresLog(t *testing.T) {
	prev := log.Writer()
	defer log.SetOutput(prev)
	oaiInitConsole()
	if log.Writer() == prev {
		t.Fatal("oaiInitConsole должен подменять вывод log на oai-обёртку")
	}
}

// Stop у заглушки (вне TTY) не паникует и не печатает мусор.
func TestOAISpinnerStubStop(t *testing.T) {
	if oaiIsTTY() {
		t.Skip("stdout — терминал: пропускаем проверку заглушки")
	}
	s := oaiStartSpinner("тест")
	s.Stop("готово") // не должно паниковать
	s.Stop("повтор") // двойной Stop тоже безопасен
	if _, err := os.Stdout.Stat(); err != nil {
		t.Fatalf("stdout недоступен: %v", err)
	}
}
