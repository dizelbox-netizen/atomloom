package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/intraday"
)

func TestOrderStatusRespectsEarlySessionClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "current.json")
	scheduleTestPublish(t, path, scheduleTestDay(9, 0), scheduleTestDay(23, 59),
		scheduleTestRecord("", scheduleTestDay(13, 40)))
	e := configuredWindowEngine(EngineConfig{})
	e.SetIntraday(intraday.New(intraday.DefaultConfig()))
	e.sessionSchedule = newRuntimeSessionSchedule(path)
	e.sessionSchedule.refreshAt(scheduleTestDay(12, 0))
	for _, tc := range []struct {
		hour, minute int
		want         string
	}{
		{13, 9, "движок включён"},
		{13, 10, "13:10:00 МСК"},
		{13, 40, "торги по расписанию TQBR закрыты"},
	} {
		got := tradeStatusObserved(e, true, cycleObservation{}, scheduleTestDay(tc.hour, tc.minute))
		if !strings.Contains(got, tc.want) {
			t.Errorf("%02d:%02d got %q, want %q", tc.hour, tc.minute, got, tc.want)
		}
	}
}

func TestDashboardExplainsExpiredScheduleWhenMarketIsClosed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "current.json")
	until := scheduleTestDay(23, 50)
	scheduleTestPublish(t, path, scheduleTestDay(9, 0), until,
		scheduleTestRecord("", scheduleTestDay(18, 55)))
	e := configuredWindowEngine(EngineConfig{})
	e.sessionSchedule = newRuntimeSessionSchedule(path)
	e.sessionSchedule.refreshAt(scheduleTestDay(10, 0))
	at := until.Add(10 * time.Hour)
	d := &dashboard{eng: e, marketGate: true}
	open := d.marketOpenAt(at)
	status := d.executionStatusAt(at)
	want := "предыдущая публикация действовала до " + until.Format("02.01.2006 15:04") + " МСК"
	if open || status.EntryWindow.Open || !strings.Contains(status.EntryWindow.ScheduleReason, want) {
		t.Fatalf("incorrect scheduling observation: %+v", status.EntryWindow)
	}
	orders := tradeSessionStatus(e, open, cycleObservation{}, at)
	if !strings.Contains(orders, status.EntryWindow.ScheduleReason) || status.ExecutionAuthorized {
		t.Fatalf("order status does not explain the expired schedule: %q", orders)
	}
}
