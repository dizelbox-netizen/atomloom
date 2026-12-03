package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// This context is cancelled when the engine derives its operation budget,
// after readRuntimeSwitch has already validated the body and context. It
// exercises cancellation inside SetManualContext, rather than the earlier
// request decoder's existing correct rejection.
type modeCancelAtAdmissionContext struct {
	context.Context
	cancel context.CancelFunc
	once   sync.Once
}

func (c *modeCancelAtAdmissionContext) Deadline() (time.Time, bool) {
	c.once.Do(c.cancel)
	return c.Context.Deadline()
}

func TestModeStatusCancelledRequestDoesNotClaimManualProtection(t *testing.T) {
	for _, initial := range []bool{false, true} {
		for _, requested := range []bool{false, true} {
			for _, cancellation := range []string{"before decode", "expired before decode", "engine admission"} {
				e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), &fakeBroker{}, nil)
				e.manual = initial
				var ctx context.Context
				var cancel context.CancelFunc
				if cancellation == "expired before decode" {
					ctx, cancel = context.WithDeadline(context.Background(), time.Unix(0, 0))
				} else {
					ctx, cancel = context.WithCancel(context.Background())
				}
				if cancellation == "engine admission" {
					ctx = &modeCancelAtAdmissionContext{Context: ctx, cancel: cancel}
				} else {
					cancel()
				}
				body := `{"manual":false}`
				if requested {
					body = `{"manual":true}`
				}
				r := httptest.NewRequest(http.MethodPost, "/api/mode", strings.NewReader(body)).WithContext(ctx)
				w := httptest.NewRecorder()
				(&dashboard{eng: e}).handler().ServeHTTP(w, r)
				cancel()
				if w.Code != http.StatusRequestTimeout || e.Manual() != initial {
					t.Fatalf("initial=%t requested=%t cancellation=%s: status=%d manual=%t", initial, requested, cancellation, w.Code, e.Manual())
				}
				if strings.Contains(w.Body.String(), "ручное подтверждение сохранено") || strings.Contains(w.Body.String(), `"ok":true`) {
					t.Fatalf("cancelled request claimed a control effect: %s", w.Body.String())
				}
				if !strings.Contains(w.Body.String(), "проверьте текущий режим") && !strings.Contains(w.Body.String(), "режим не изменён") {
					t.Fatalf("failed control must accurately describe state or request verification: %s", w.Body.String())
				}
				if _, err := os.Stat(e.statePath); !os.IsNotExist(err) {
					t.Fatal("cancelled control created persistent state", err)
				}
			}
		}
	}
}
