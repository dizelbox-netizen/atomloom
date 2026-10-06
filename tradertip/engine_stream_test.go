package main

import (
	"testing"
	"time"
)

// Тест окна записи: 09:59 — нет, 10:00 — да, 23:59 — да, 00:30 — нет.
func TestStreamWindowOK(t *testing.T) {
	msk := func(h, m int) time.Time {
		return time.Date(2026, 10, 5, h, m, 0, 0, time.FixedZone("MSK", 3*60*60))
	}
	cases := []struct {
		h, m int
		want bool
	}{
		{9, 59, false}, {10, 0, true}, {23, 59, true}, {0, 30, false}, {5, 0, false},
	}
	for _, c := range cases {
		if got := streamWindowOK(msk(c.h, c.m)); got != c.want {
			t.Fatalf("%02d:%02d: ожидалось %v, got %v", c.h, c.m, c.want, got)
		}
	}
	// Окно считается по МСК независимо от часового пояса сервера.
	if streamWindowOK(time.Date(2026, 10, 5, 3, 0, 0, 0, time.UTC)) { // 06:00 МСК — ночь
		t.Fatal("UTC 03:00 = 06:00 МСК — это ночь, окно должно быть закрыто")
	}
	if !streamWindowOK(time.Date(2026, 10, 5, 8, 0, 0, 0, time.UTC)) { // 11:00 МСК — внутри окна
		t.Fatal("UTC 08:00 = 11:00 МСК — окно должно быть открыто")
	}
}
