package apphost

import (
	"bytes"
	"encoding/json"
	"html/template"
	"net/http"
	"time"

	"github.com/dizelbox-netizen/atomloom/jobs"
)

type jobView struct {
	Ready     bool
	Job       string
	Ticks     int64
	Succeeded int64
	Failed    int64
	Error     string
	NextUTC   string
	Result    any
	Pretty    string
}

var jobTemplate = template.Must(template.New("job").Parse("<!doctype html><html lang=\"en\"><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\"><title>AtomLoom job</title><style>body{font:16px system-ui;max-width:56rem;margin:3rem auto;padding:0 1rem}dt{font-weight:600}dd{margin:0 0 1rem}pre{white-space:pre-wrap;overflow-wrap:anywhere;background:#f1f2f4;padding:1rem}a{color:#075985}</style><h1>AtomLoom job{{if .Ready}}: {{.Job}}{{end}}</h1><p><a href=\"/\">Refresh</a> · <a href=\"/api/status\">JSON status</a></p>{{if .Ready}}<dl><dt>Committed cycles</dt><dd>{{.Ticks}}</dd><dt>Successful / failed</dt><dd>{{.Succeeded}} / {{.Failed}}</dd><dt>Next run (UTC)</dt><dd>{{.NextUTC}}</dd>{{if .Error}}<dt>Last error</dt><dd>{{.Error}}</dd>{{end}}</dl><h2>Last successful result</h2><pre>{{.Pretty}}</pre>{{else}}<p>No committed run yet.</p>{{end}}</html>"))

// JobDashboard exposes only status and the formula's explicit result output.
// It never exposes inputs, stored state, config, or a control endpoint.
func JobDashboard(snapshot func() (jobs.Record, bool, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
		if r.URL.EscapedPath() != r.URL.Path || r.URL.RawQuery != "" || (r.URL.Path != "/" && r.URL.Path != "/api/status") {
			replyError(w, 404, "route_not_found")
			return
		}
		if r.Method != "GET" {
			w.Header().Set("Allow", "GET")
			replyError(w, 405, "method_not_allowed")
			return
		}
		if snapshot == nil {
			replyError(w, 503, "unavailable")
			return
		}
		s, ready, err := snapshot()
		if err != nil {
			replyError(w, 503, "unavailable")
			return
		}
		v := jobView{Ready: ready}
		if ready {
			v.Job, v.Ticks, v.Succeeded, v.Failed = s.Job, s.Ticks, s.Succeeded, s.Failed
			v.Error = string(s.Error)
			v.NextUTC = time.Unix(s.NextDue, 0).UTC().Format(time.RFC3339)
			v.Result = s.LastResult
			data, e := json.MarshalIndent(s.LastResult, "", "  ")
			if e != nil || len(data) > maxResponse {
				replyError(w, 503, "result_unavailable")
				return
			}
			v.Pretty = string(data)
		}
		if r.URL.Path == "/api/status" {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ready": v.Ready, "job": v.Job, "ticks": v.Ticks, "succeeded": v.Succeeded, "failed": v.Failed,
				"error": v.Error, "next_utc": v.NextUTC, "last_result": v.Result,
			})
			return
		}
		var buf bytes.Buffer
		if err = jobTemplate.Execute(&buf, v); err != nil {
			replyError(w, 500, "render_failed")
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(buf.Bytes())
	})
}
