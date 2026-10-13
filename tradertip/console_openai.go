package main

// console_openai.go — консоль в стиле OpenAI (Codex CLI): брейл-спиннер «анализ
// рынка» во время цикла движка, скруглённые рамки карточек конфигурации, бренд-бар
// `▌` в заголовке и компактный dim-префикс времени HH:MM:SS в строках лога.
//
// Ключевая проблема, которую решает файл, — совместность спиннера и лога: спиннер
// перерисовывает одну строку, и любой log.Printf, вклинившийся «поверх», ломает
// анимацию. Поэтому весь вывод пакета log идёт через oaiWriter: перед каждой
// строкой лога спиннер стирается (…\r + ANSI clear line), строка печатается,
// после чего спиннер перерисовывается на следующей строке. Вне TTY (пайп, redirect)
// спиннер не запускается вовсе — вывод остаётся машинно-читаемым.

import (
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"tradertip/internal/console"
)

const (
	// oaiSpinnerFrames — брейл-кадры спиннера (как в Codex CLI: плавное вращение точки).
	oaiSpinnerFrames = "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏"
	// oaiSpinnerInterval — темп перерисовки спиннера.
	oaiSpinnerInterval = 100 * time.Millisecond
)

// Состояние активного спиннера: не более одного за раз (запускается в runTrade).
var (
	oaiMu       sync.Mutex
	oaiActive   *oaiSpinner
	oaiConsole  = &oaiWriter{next: os.Stderr} // единая точка консольного вывода пакета log
	oaiTTYOnce  sync.Once
	oaiIsTTYVal bool
)

// oaiIsTTY — подключён ли stdout к терминалу (спиннер имеет смысл только там).
func oaiIsTTY() bool {
	oaiTTYOnce.Do(func() {
		st, err := os.Stdout.Stat()
		oaiIsTTYVal = err == nil && st.Mode()&os.ModeCharDevice != 0 &&
			os.Getenv("TERM") != "dumb"
	})
	return oaiIsTTYVal
}

// oaiWriter — обёртка консольного вывода пакета log. Перед каждой строкой стирает
// активный спиннер и печатает dim-время HH:MM:SS (Codex CLI не показывает дату в
// каждой строке — она шумит; полная дата остаётся в debug.log через InitDebugLog).
type oaiWriter struct {
	mu   sync.Mutex
	next io.Writer
}

func (w *oaiWriter) Write(p []byte) (int, error) {
	return w.write(p, console.Colors())
}

// write — тело Write с явным признаком раскраски (для тестов: TTY-режим, в котором
// ANSI-коды меняют длину выводимых байт, воспроизводится явно).
func (w *oaiWriter) write(p []byte, color bool) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	oaiMu.Lock()
	sp := oaiActive
	oaiMu.Unlock()
	if sp != nil {
		// стереть строку спиннера, чтобы лог не вклеился «поверх» анимации
		fmt.Fprint(w.next, "\r\033[K")
	}
	fmt.Fprintf(w.next, "%s%s%s ", colorMuted, time.Now().Format("15:04:05"), colorReset)
	// Семантическая раскраска тела строки (как в TUI) — только на TTY; в пайп/
	// файл идёт плоский текст, машинно-читаемый.
	out := string(p)
	if color {
		out = oaiColorize(out)
	}
	if n, err := w.next.Write([]byte(out)); err != nil {
		return 0, err
	} else if n != len(out) {
		return 0, io.ErrShortWrite
	}
	// Контракт io.Writer: возвращаем число ПРИНЯТЫХ байт из p (весь p принят), а не
	// размер записанного out — тот содержит ANSI-коды раскраски и отличен от len(p).
	// Иначе io.MultiWriter(oaiConsole, файл debug.log) на TTY получал n != len(p),
	// считал ErrShortWrite и НЕ дописывал строку в debug.log (файл оставался пустым).
	return len(p), nil
}

// oaiColorize раскрашивает каждую непустую строку блока семантически.
func oaiColorize(s string) string {
	lines := strings.Split(s, "\n")
	for i, ln := range lines {
		if ln != "" {
			lines[i] = console.ColorizeLog(ln)
		}
	}
	return strings.Join(lines, "\n")
}

// oaiInitConsole устанавливает oaiWriter как вывод пакета log (компактное dim-время
// и совместимость со спиннером). Собственный штамп времени log пакета отключается —
// формат строки теперь задаёт oaiWriter (HH:MM:SS); полный формат с датой пишет
// stampWriter в файл debug.log (см. InitDebugLog). Вызывается в main один раз.
func oaiInitConsole() {
	log.SetFlags(0)
	log.SetOutput(oaiConsole)
}

// stampWriter — префикс полного времени «2006/01/02 15:04:05 » для файлового лога:
// после oaiInitConsole (log.SetFlags(0)) log сам время не пишет, а в debug.log дата
// нужна (анализ ночных инцидентов), поэтому штамп добавляет обёртка.
type stampWriter struct {
	next io.Writer
}

func (w *stampWriter) Write(p []byte) (int, error) {
	fmt.Fprintf(w.next, "%s ", time.Now().Format("2006/01/02 15:04:05"))
	return w.next.Write(p)
}

// oaiSpinner — вращающийся спиннер в стиле Codex CLI: `⠙ Анализ рынка…` на одной
// строке. Stop стирает строку и печатает итог («готово за N с») dim-цветом.
type oaiSpinner struct {
	stop chan struct{}
	done chan struct{}
}

// oaiStartSpinner запускает спиннер с подписью label. Повторный запуск до Stop
// предыдущего запрещён логикой runTrade (последовательные циклы), но для
// надёжности предыдущий здесь останавливается. Вне TTY возвращает nil-заглушку.
func oaiStartSpinner(label string) *oaiSpinner {
	if !oaiIsTTY() {
		return &oaiSpinner{} // нет TTY: все методы — no-op
	}
	oaiMu.Lock()
	if oaiActive != nil {
		oaiActive.stopInternal() // страховка: не оставляем висячую анимацию
	}
	s := &oaiSpinner{stop: make(chan struct{}), done: make(chan struct{})}
	oaiActive = s
	oaiMu.Unlock()
	go func() {
		defer close(s.done)
		t := time.NewTicker(oaiSpinnerInterval)
		defer t.Stop()
		for i := 0; ; i++ {
			select {
			case <-s.stop:
				return
			case <-t.C:
				frame := oaiSpinnerFrames[i%len(oaiSpinnerFrames)]
				fmt.Fprintf(os.Stdout, "\r%s%s%s %s…", colorAccent, string(frame), colorReset, label)
			}
		}
	}()
	return s
}

// Stop останавливает спиннер, стирает строку анимации и печатает итог dim-цветом
// (аналог «• Worked for 12s» в Codex CLI). summary == "" — строка просто стирается.
func (s *oaiSpinner) Stop(summary string) {
	s.stopInternal()
	if summary != "" && oaiIsTTY() {
		fmt.Fprintf(os.Stdout, "%s%s%s\n", colorMuted, summary, colorReset)
	}
}

// stopInternal прекращает анимацию и стирает строку спиннера (без итога).
func (s *oaiSpinner) stopInternal() {
	if s.stop == nil { // заглушка вне TTY
		return
	}
	oaiMu.Lock()
	if oaiActive == s {
		oaiActive = nil
	}
	oaiMu.Unlock()
	select {
	case <-s.stop: // уже остановлен
		return
	default:
	}
	close(s.stop)
	<-s.done
	fmt.Fprint(os.Stdout, "\r\033[K")
}

// oaiBanner печатает стартовый заголовок в стиле OpenCode: бренд-бар `▌`
// (бронзовый акцент), жирное имя и приглушённая строка параметров — обёртка
// над console.Banner (единая палитра с TUI и отчётами).
func oaiBanner(title, subtitle string) {
	console.Banner(title, subtitle)
}
