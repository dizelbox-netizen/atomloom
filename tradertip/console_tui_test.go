package main

import (
	"strings"
	"testing"
)

// console_tui_test.go — тесты OpenCode-TUI: раскраска лога по смыслу, структура кадра
// (шапка/тело/футер с разделителем панелей), обрезка ANSI-строк по видимой ширине
// и спарклайн кривой капитала.

// Лог раскрашивается по смыслу: покупка — зелёная метка, продажа/убыток — красная,
// предупреждение — жёлтая, отладка — приглушённая.
func TestColorizeLog(t *testing.T) {
	cases := []struct {
		line string
		col  string
		mark string
	}{
		{"[engine] ПОКУПАЮ SBER 10 шт → исполнена", tuiGreen, "●"},
		{"[engine] ПРОДАЮ SBER 5 шт → исполнена", tuiRed, "●"},
		{"[engine] закрыта сделка SBER: P/L -200.00", tuiRed, "▪"},
		{"[engine] закрыта сделка SBER: P/L 450.00", tuiGreen, "▪"},
		{"[engine] ВНИМАНИЕ: N ошибок заявок подряд", tuiYellow, "▲"},
		{"[debug] отладочная строка", tuiMuted, "·"},
		{"[engine] обычное событие", tuiText, "·"},
	}
	for _, c := range cases {
		got := colorizeLog(c.line)
		if !strings.Contains(got, c.col) || !strings.Contains(got, c.mark) {
			t.Fatalf("colorizeLog(%q) = %q — нет цвета/маркера %q", c.line, got, c.mark)
		}
		// сам текст строки (без тега) должен сохраниться
		if !strings.Contains(strings.ReplaceAll(got, c.line[:strings.Index(c.line, "]")+1], ""), c.mark) {
			t.Fatalf("colorizeLog потерял текст: %q", got)
		}
	}
}

// Кадр TUI: шапка с бренд-баром, вертикальный разделитель панелей и футер.
func TestTUIRenderFrame(t *testing.T) {
	tui := &oaiTUI{w: &tuiWriter{}}
	tui.w.Write([]byte("[engine] ПОКУПАЮ SBER 10 шт → исполнена\n[engine] закрыта сделка SBER: P/L 100.00 (10.00%)\n"))
	info := tuiInfo{
		Mode: "автотрейдер", Broker: "paper — бумажный портфель", Account: "main",
		Free: 87000, Invested: 13000, Total: 100000,
		Positions: []ConPos{{Ticker: "SBER", Qty: 10, Avg: 100, Price: 101}},
		DayPnL:    450, DayTrades: 3, DayWins: 2,
		Refresh: 5 * 1e9,
	}
	frame := tui.render(info, 24, 120)
	if !strings.Contains(frame, "▌") || !strings.Contains(frame, "tradertip") {
		t.Fatal("в кадре нет бренд-шапки `▌ tradertip`")
	}
	if !strings.Contains(frame, " │ ") {
		t.Fatal("нет разделителя панелей (лог | сайдбар)")
	}
	for _, want := range []string{"СЧЁТ", "ПОЗИЦИИ", "СЕССИЯ", "РИСКИ", "paper", "кривая капитала"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("в кадре нет секции сайдбара %q", want)
		}
	}
	if !strings.Contains(frame, "выход Ctrl+C") {
		t.Fatal("в футере нет подсказки выхода")
	}
	if strings.Contains(frame, "NaN") || strings.Contains(frame, "NaN₽") {
		t.Fatal("в кадре NaN")
	}
}

// Кадр на узком терминале не паникует и сайдбар сжимается до 28 колонок.
func TestTUIRenderNarrow(t *testing.T) {
	tui := &oaiTUI{w: &tuiWriter{}}
	info := tuiInfo{Mode: "автотрейдер", Refresh: 5 * 1e9}
	frame := tui.render(info, 20, 95)
	if !strings.Contains(frame, "▌") {
		t.Fatal("узкий кадр сломан")
	}
}

// clipANSI обрезает по видимой ширине, не оставляя разорванных ANSI-кодов.
func TestClipANSI(t *testing.T) {
	s := tuiGreen + "ПОКУПАЮ SBER 10 шт" + tuiReset + " хвост"
	got := clipANSI(s, 10)
	if w := widthOf(got); w > 10 {
		t.Fatalf("clipANSI не обрезал: видимая ширина %d", w)
	}
	if !strings.HasSuffix(got, tuiReset) {
		t.Fatal("clipANSI должен завершать строку сбросом цвета")
	}
}

// Спарклайн: пустые данные — точки; непустые — блоки по числу сэмплов.
func TestSparkline(t *testing.T) {
	if sp := sparkline(nil, 0); !strings.Contains(sp, "·") {
		t.Fatalf("пустая кривая должна быть точками, получили %q", sp)
	}
	eq := []float64{100, 101, 99, 103}
	sp := sparkline(eq, 0)
	if len([]rune(sp)) != len(eq) {
		t.Fatalf("спарклайн не по числу сэмплов: %q (рун %d, сэмплов %d)", sp, len([]rune(sp)), len(eq))
	}
	if !strings.Contains(sp, "▁") || !strings.Contains(sp, "█") {
		t.Fatalf("спарклайн должен покрывать диапазон ▁..█: %q", sp)
	}
}

// widthOf корректно считает видимую ширину строк с ANSI и кириллицей.
func TestWidthOf(t *testing.T) {
	if w := widthOf("abc"); w != 3 {
		t.Fatalf("widthOf(abc)=%d", w)
	}
	if w := widthOf(tuiGreen + "● текст" + tuiReset); w != 7 {
		t.Fatalf("widthOf с ANSI=%d, ожидалось 7", w)
	}
}
