// Package workerhttp exposes only lease claim and completion over a
// mutually authenticated HTTPS connection to a trusted coordinator.
package workerhttp

import (
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"io"
	"maps"
	"mime"
	"net/http"
	"regexp"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
)

const maxRequest = (512 << 10) + 4096

var nodeName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,63}$`)

type handler struct {
	queue *workerqueue.Queue
	pins  map[[sha256.Size]byte]string
	slots chan struct{}
}

// NewHandler binds exact verified client-certificate fingerprints to queue
// node IDs. The caller must use a TLS 1.3 server with
// tls.RequireAndVerifyClientCert and a private worker CA. The handler will
// fail closed when mounted without that verification. It starts no listener.
func NewHandler(q *workerqueue.Queue, pins map[[sha256.Size]byte]string, parallelism int) (http.Handler, error) {
	if q == nil || len(pins) == 0 || len(pins) > 32 || parallelism < 1 || parallelism > 32 {
		return nil, al.Reject(al.Invalid)
	}
	for pin, node := range pins {
		if pin == ([sha256.Size]byte{}) || !nodeName.MatchString(node) {
			return nil, al.Reject(al.Invalid)
		}
	}
	return &handler{queue: q, pins: maps.Clone(pins), slots: make(chan struct{}, parallelism)}, nil
}

func (h *handler) node(req *http.Request) string {
	tlsState := req.TLS
	if tlsState == nil || tlsState.Version < tls.VersionTLS13 || !tlsState.HandshakeComplete ||
		len(tlsState.PeerCertificates) == 0 || tlsState.PeerCertificates[0] == nil {
		return ""
	}
	raw := tlsState.PeerCertificates[0].Raw
	if len(raw) == 0 {
		return ""
	}
	for _, chain := range tlsState.VerifiedChains {
		if len(chain) != 0 && chain[0] != nil && bytes.Equal(chain[0].Raw, raw) {
			return h.pins[sha256.Sum256(raw)]
		}
	}
	return ""
}

func write(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func reject(w http.ResponseWriter, code al.Code) {
	status := http.StatusInternalServerError
	switch code {
	case al.Invalid:
		status = http.StatusBadRequest
	case al.Denied:
		status = http.StatusForbidden
	case al.Unavailable:
		status = http.StatusNotFound
	case al.Conflict, al.Version:
		status = http.StatusConflict
	case al.Limit:
		status = http.StatusRequestEntityTooLarge
	case al.Temporary, al.Canceled:
		status = http.StatusServiceUnavailable
	default:
		code = al.Failed
	}
	write(w, status, al.Inputs{"version": int64(1), "error": code})
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	node := h.node(r)
	if node == "" {
		reject(w, al.Denied)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		write(w, http.StatusMethodNotAllowed, al.Inputs{"version": int64(1), "error": "invalid_input"})
		return
	}
	path := r.URL.Path
	if (path != "/v1/claim" && path != "/v1/finish") || r.URL.RawPath != "" || r.URL.RawQuery != "" || r.URL.ForceQuery {
		reject(w, al.Unavailable)
		return
	}
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" || r.Header.Get("Content-Encoding") != "" {
		reject(w, al.Invalid)
		return
	}
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	default:
		reject(w, al.Temporary)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequest))
	if err != nil {
		reject(w, al.Limit)
		return
	}
	value, err := al.Decode(body)
	request, ok := value.(al.Inputs)
	if err != nil || !ok || request["version"] != int64(1) {
		reject(w, al.Invalid)
		return
	}
	if path == "/v1/claim" {
		if len(request) != 1 {
			reject(w, al.Invalid)
			return
		}
		a, ok, e := h.queue.Claim(r.Context(), node)
		if e != nil {
			reject(w, al.CodeOf(e))
			return
		}
		response := al.Inputs{"version": int64(1), "state": "empty"}
		if ok {
			response = al.Inputs{"version": int64(1), "state": "assigned", "job": a.Job,
				"attempt": a.Attempt, "token": a.Token, "plan_hash": a.PlanHash, "task_hash": a.TaskHash,
				"lease_until": a.LeaseUntil.UTC().Format(time.RFC3339Nano), "formula": a.Formula, "inputs": a.Inputs}
		}
		write(w, http.StatusOK, response)
		return
	}
	job, jOK := request["job"].(string)
	attempt, aOK := request["attempt"].(int64)
	token, tOK := request["token"].(string)
	plan, pOK := request["plan_hash"].(string)
	task, kOK := request["task_hash"].(string)
	if len(request) != 7 || !jOK || !aOK || !tOK || !pOK || !kOK || attempt < 1 || attempt > 16 {
		reject(w, al.Invalid)
		return
	}
	completion := workerqueue.Completion{Token: token, PlanHash: plan, TaskHash: task, Attempt: int(attempt)}
	switch {
	case request["outputs"] != nil:
		out, ok := request["outputs"].(al.Inputs)
		if !ok {
			reject(w, al.Invalid)
			return
		}
		completion.Outputs, err = json.Marshal(out)
		if err != nil {
			reject(w, al.Invalid)
			return
		}
	case request["failure"] != nil:
		code, ok := request["failure"].(string)
		if !ok || code == "" {
			reject(w, al.Invalid)
			return
		}
		completion.Error = al.Code(code)
	default:
		reject(w, al.Invalid)
		return
	}
	receipt, e := h.queue.Finish(r.Context(), node, job, completion)
	if e != nil {
		reject(w, al.CodeOf(e))
		return
	}
	write(w, http.StatusOK, al.Inputs{"version": int64(1), "state": "committed", "job": receipt.Job,
		"attempt": receipt.Attempt, "status": receipt.Status, "failure": receipt.Error,
		"due": receipt.Due.UTC().Format(time.RFC3339Nano)})
}
