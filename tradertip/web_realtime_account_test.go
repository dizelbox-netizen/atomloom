//go:build go1.25

package main

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

func TestRealtimeStatusReadsAccountOnlyForSubscribers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		b := &cycleAccountRetryBroker{snapshotBroker: validSnapshotBroker()}
		d := &dashboard{br: b, ctx: ctx, hub: newRealtimeHub()}
		d.startRealtime(ctx)
		synctest.Wait()
		advance := func() {
			time.Sleep(5 * time.Second)
			synctest.Wait()
		}
		advance()
		if n := len(b.deadlines); n != 0 {
			t.Fatalf("read broker without subscribers: %d", n)
		}
		ch := d.hub.add()
		advance()
		select {
		case event := <-ch:
			if event.Event != "status" || len(b.deadlines) != 1 {
				t.Fatalf("unexpected realtime account read: %+v, reads=%d", event, len(b.deadlines))
			}
		default:
			t.Fatal("subscribed client did not receive account status")
		}
		d.hub.remove(ch)
		advance()
		if n := len(b.deadlines); n != 1 {
			t.Fatalf("continued reading the broker after disconnect: %d", n)
		}
	})
}
