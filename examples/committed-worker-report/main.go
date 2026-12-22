//go:build darwin || linux || freebsd

// Reference only: one exact existing pure Worker result and one curated view.
package main

import (
	"context"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"syscall"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
)

//go:embed report.loom
var authoredReport string

const internalRoute = "/project"
const publicRoute = "/api/report"

var jobID = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,63}$`)

type readReport struct {
	slot                                  chan struct{}
	state                                 func() (al.State, error)
	app                                   *apphost.Application
	job, workerPlan, taskPlan, reportPlan string
}

func validPin(s string) bool {
	decoded, e := hex.DecodeString(s)
	return e == nil && len(decoded) == 32 && hex.EncodeToString(decoded) == s
}

func compileReport(pin string) (*apphost.Application, error) {
	if !validPin(pin) {
		return nil, al.Reject(al.Invalid)
	}
	f, e := textdsl.Parse([]byte(authoredReport))
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	// The reference owns this reviewed release. Never compile an arbitrary
	// report or a provider atom supplied by an HTTP caller.
	names := map[string]bool{"object.get_int64@1.0.0": true, "object.set_int64@1.0.0": true}
	if len(f.Steps) != 2 {
		return nil, al.Reject(al.Denied)
	}
	for _, step := range f.Steps {
		if step.Control != nil || !names[step.Use] {
			return nil, al.Reject(al.Denied)
		}
	}
	manifest := al.Inputs{"schema": 1, "name": "worker-report-reference",
		"operations": map[string]al.Formula{"local.worker_report@1.0.0": f},
		"routes":     []al.Inputs{{"method": "POST", "path": internalRoute, "format": "json", "output": "report", "use": "local.worker_report@1.0.0"}}}
	raw, e := json.Marshal(manifest)
	if e != nil {
		return nil, al.Reject(al.Failed)
	}
	app, e := apphost.Compile(raw, std.Registry().Snapshot())
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	routes := app.Contract().Routes
	if len(routes) != 1 || routes[0].Method != "POST" || routes[0].Path != internalRoute || routes[0].PlanHash != pin {
		return nil, al.Reject(al.Conflict)
	}
	return app, nil
}

func sendReport(w http.ResponseWriter, status int, reply al.Inputs) {
	raw, e := json.Marshal(reply)
	if e != nil || len(raw) > 4096 {
		status, raw = http.StatusServiceUnavailable, []byte(`{"state":"unavailable"}`)
	}
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}

func (h readReport) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; frame-ancestors 'none'")
	only := func(status int, state string) { sendReport(w, status, al.Inputs{"state": state}) }
	if r.URL.Path != publicRoute || r.URL.EscapedPath() != publicRoute || r.URL.RawQuery != "" || r.URL.ForceQuery {
		only(http.StatusNotFound, "not_found")
		return
	}
	if r.Method != "GET" {
		w.Header().Set("Allow", "GET")
		only(http.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
		only(http.StatusBadRequest, "invalid_request")
		return
	}
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		only(http.StatusForbidden, "authority_denied")
		return
	}
	select {
	case h.slot <- struct{}{}:
		defer func() { <-h.slot }()
	default:
		only(http.StatusServiceUnavailable, "unavailable")
		return
	}
	state, e := h.state()
	if e != nil {
		only(http.StatusServiceUnavailable, "unavailable")
		return
	}
	bound, e := workerqueue.MatchJobIdentity(state, h.job, h.workerPlan, h.taskPlan)
	if e != nil {
		if al.Is(e, al.Conflict) {
			only(http.StatusConflict, "identity_mismatch")
			return
		}
		only(http.StatusServiceUnavailable, "unavailable")
		return
	}
	switch bound.Status {
	case workerqueue.Queued, workerqueue.Running, workerqueue.Retrying:
		only(http.StatusAccepted, "awaiting")
		return
	case workerqueue.Succeeded:
	default:
		only(http.StatusServiceUnavailable, "unavailable")
		return
	}
	// Do not reopen the store. Match and result refer to exactly the same
	// committed snapshot even when the external worker is running.
	result, e := workerqueue.InspectResult(state, h.job)
	if e != nil {
		only(http.StatusServiceUnavailable, "unavailable")
		return
	}
	out, e := h.app.InvokeRoute(r.Context(), "POST", internalRoute, h.reportPlan, al.Inputs{"result": result.Result})
	if e != nil {
		only(http.StatusServiceUnavailable, "unavailable")
		return
	}
	view, ok := out["report"].(al.Inputs)
	if !ok || len(view) != 1 || al.KindOf(view["count"]) != al.Int {
		only(http.StatusServiceUnavailable, "unavailable")
		return
	}
	sendReport(w, http.StatusOK, al.Inputs{"state": "ready", "report": view})
}

func serve(ctx context.Context, args []string) error {
	if len(args) != 5 || !filepath.IsAbs(args[0]) || !jobID.MatchString(args[1]) ||
		!validPin(args[2]) || !validPin(args[3]) || !validPin(args[4]) {
		return al.Reject(al.Invalid)
	}
	app, e := compileReport(args[4])
	if e != nil {
		return e
	}
	handler := readReport{app: app, slot: make(chan struct{}, 1), job: args[1], workerPlan: args[2], taskPlan: args[3], reportPlan: args[4],
		state: func() (al.State, error) { return al.ReadExistingFileStore(args[0]) }}
	listener, e := apphost.OpenLoopback(ctx, "127.0.0.1:0")
	if e != nil {
		return al.Reject(al.Unavailable)
	}
	defer listener.Close()
	if e = json.NewEncoder(os.Stdout).Encode(al.Inputs{"addr": listener.Addr().String()}); e != nil {
		return al.Reject(al.Unavailable)
	}
	return apphost.ServeHandler(ctx, listener, handler)
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if e := serve(ctx, os.Args[1:]); e != nil {
		fmt.Fprintln(os.Stderr, al.CodeOf(e))
		os.Exit(1)
	}
}
