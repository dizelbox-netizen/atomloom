package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"tradertip/internal/moex"
)

type wireStart struct {
	Schema, Plan, Previous, URL, Method string
	Sequence                            int
	StartedAt                           time.Time
}
type wireResponse struct {
	Schema, Start, Status, ErrorCode, BodySHA256, ContentType, ETag, LastModified string
	Sequence, HTTPStatus                                                          int
	ContentLength                                                                 int64
	ReceivedAt                                                                    time.Time
	Body                                                                          []byte
	Complete                                                                      bool
}
type wireTransport struct {
	mu                                      sync.Mutex
	root, plan, last                        string
	count, unknown, invocation, maxAttempts int
	bytes, maxBytes                         int64
	base                                    http.RoundTripper
	acceptedBodies                          map[string]bool
	now                                     func() time.Time
}

func openWire(root, plan string, maxAttempts int, maxBytes int64, base http.RoundTripper, now func() time.Time) (*wireTransport, error) {
	if !digest(plan) || maxAttempts < 1 || maxBytes < 1 || base == nil || now == nil {
		return nil, fmt.Errorf("bounded wire dependencies required")
	}
	if err := safeDirectory(filepath.Join(root, "wire")); err != nil {
		return nil, err
	}
	w := &wireTransport{root: root, plan: plan, maxAttempts: maxAttempts, maxBytes: maxBytes, base: base, now: now, acceptedBodies: map[string]bool{}}
	entries, err := os.ReadDir(filepath.Join(root, "wire"))
	if os.IsNotExist(err) {
		if _, retained := os.Lstat(filepath.Join(root, "data")); !os.IsNotExist(retained) {
			return nil, fmt.Errorf("wire journal missing with retained capture; fresh fallback forbidden")
		}
	}
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	starts := 0
	responses := map[int]bool{}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".checkpoint-") && entry.Type().IsRegular() {
			continue
		}
		if !entry.Type().IsRegular() {
			return nil, fmt.Errorf("wire journal contains a nonregular entry")
		}
		name := entry.Name()
		if len(name) < 12 {
			return nil, fmt.Errorf("wire journal filename invalid")
		}
		sequence, parseErr := strconv.Atoi(name[:12])
		if parseErr != nil || sequence < 1 || sequence > maxAttempts || fmt.Sprintf("%012d", sequence) != name[:12] {
			return nil, fmt.Errorf("wire journal sequence invalid")
		}
		if len(name) == 26 && name[12:] == ".response.json" {
			responses[sequence] = true
			continue
		}
		if len(entry.Name()) == 23 && entry.Name()[12:] == ".start.json" {
			starts++
			continue
		}
		return nil, fmt.Errorf("wire journal contains unknown entries")
	}
	for sequence := range responses {
		if sequence > starts {
			return nil, fmt.Errorf("wire response has no matching start")
		}
	}
	for sequence := 1; sequence <= starts; sequence++ {
		raw, err := readFile(filepath.Join(root, "wire", fmt.Sprintf("%012d.start.json", sequence)), 16384)
		if err != nil {
			return nil, err
		}
		var start wireStart
		if decode(raw, &start) != nil || start.Schema != "moex-wire-start-v1" || start.Plan != plan || start.Sequence != sequence || start.Previous != w.last || start.Method != http.MethodGet || start.StartedAt.IsZero() || !publicURL(start.URL) {
			return nil, fmt.Errorf("wire attempt chain invalid")
		}
		startHash := hash(raw)
		received, err := readFile(filepath.Join(root, "wire", fmt.Sprintf("%012d.response.json", sequence)), captureFileMax)
		if os.IsNotExist(err) {
			w.unknown++
			w.last = startHash
		} else if err != nil {
			return nil, err
		} else {
			var response wireResponse
			if decode(received, &response) != nil || response.Schema != "moex-wire-response-v1" || response.Sequence != sequence || response.Start != startHash || response.ReceivedAt.Before(start.StartedAt) || response.BodySHA256 != hash(response.Body) || len(response.Body) > wireBodyMax+1 {
				return nil, fmt.Errorf("wire response binding invalid")
			}
			w.last = hash(received)
			if response.Complete && response.HTTPStatus == http.StatusOK && response.ErrorCode == "" {
				w.acceptedBodies[response.BodySHA256] = true
			}
		}
		w.count = sequence
	}
	return w, nil
}

func (w *wireTransport) verifyPageReceipt(path string, raw []byte) error {
	if filepath.Base(filepath.Dir(path)) != "pages" {
		return nil
	}
	var page struct{ Response []byte }
	if json.Unmarshal(raw, &page) != nil {
		return fmt.Errorf("capture page receipt unavailable")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.acceptedBodies[hash(page.Response)] {
		return fmt.Errorf("capture page has no exact successful wire response")
	}
	return nil
}

func transportCode(err error) string {
	if errors.Is(err, context.Canceled) {
		return "context_canceled"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "deadline_exceeded"
	}
	return "transport_unavailable"
}

func publicURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host == "iss.moex.com" && u.User == nil && u.Fragment == ""
}

func (w *wireTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if request == nil || request.URL == nil {
		return nil, fmt.Errorf("public request required")
	}
	if err := request.Context().Err(); err != nil {
		return nil, err
	}
	if request.Method != http.MethodGet || !publicURL(request.URL.String()) || request.Header.Get("Authorization") != "" || request.Header.Get("Proxy-Authorization") != "" || request.Header.Get("Cookie") != "" {
		return nil, fmt.Errorf("only explicit public MOEX GET requests are allowed")
	}
	if w.count >= w.maxAttempts || w.bytes >= w.maxBytes {
		return nil, moex.ErrCandleBudget
	}
	number := w.count + 1
	start := wireStart{Schema: "moex-wire-start-v1", Plan: w.plan, Previous: w.last, URL: request.URL.String(), Method: request.Method, Sequence: number, StartedAt: w.now().UTC()}
	raw, err := encode(start)
	if err != nil {
		return nil, err
	}
	if err := writeFile(filepath.Join(w.root, "wire", fmt.Sprintf("%012d.start.json", number)), raw, true); err != nil {
		return nil, err
	}
	w.count = number
	w.invocation++
	w.unknown++
	startHash := hash(raw)
	w.last = startHash
	response, transportErr := w.base.RoundTrip(request)
	observation := wireResponse{Schema: "moex-wire-response-v1", Start: startHash, Sequence: number, Status: "no_response", ReceivedAt: w.now().UTC()}
	var body []byte
	var readErr error
	budgetExceeded := false
	if response != nil {
		observation.HTTPStatus = response.StatusCode
		observation.ContentLength = response.ContentLength
		observation.ContentType = response.Header.Get("Content-Type")
		observation.ETag = response.Header.Get("ETag")
		observation.LastModified = response.Header.Get("Last-Modified")
		if response.Body == nil {
			observation.Status = "received_body_unavailable"
			observation.ErrorCode = "body_unavailable"
		} else {
			allowed := int64(wireBodyMax)
			left := w.maxBytes - w.bytes
			if left < allowed {
				allowed = left
			}
			body, readErr = io.ReadAll(io.LimitReader(response.Body, allowed+1))
			_ = response.Body.Close()
			w.bytes += int64(len(body))
			budgetExceeded = int64(len(body)) > allowed && allowed == left
			observation.Status = "received_complete"
			observation.Complete = readErr == nil && int64(len(body)) <= allowed && (response.ContentLength < 0 || int64(len(body)) == response.ContentLength)
			if !observation.Complete {
				observation.Status = "received_partial"
				observation.ErrorCode = "body_read_failed_or_boundary"
			}
		}
	}
	if transportErr != nil {
		observation.ErrorCode = transportCode(transportErr)
	}
	observation.ReceivedAt = w.now().UTC()
	observation.Body = body
	observation.BodySHA256 = hash(body)
	received, err := encode(observation)
	if err != nil {
		return nil, err
	}
	if err := writeFile(filepath.Join(w.root, "wire", fmt.Sprintf("%012d.response.json", number)), received, true); err != nil {
		return nil, err
	}
	w.last = hash(received)
	w.unknown--
	if observation.Complete && observation.HTTPStatus == http.StatusOK && observation.ErrorCode == "" {
		w.acceptedBodies[observation.BodySHA256] = true
	}
	if transportErr != nil {
		return nil, fmt.Errorf("public MOEX transport unavailable (%s): %w", observation.ErrorCode, transportErr)
	}
	if budgetExceeded {
		return nil, moex.ErrCandleBudget
	}
	if response == nil || !observation.Complete {
		return nil, fmt.Errorf("public MOEX response incomplete")
	}
	response.Body = io.NopCloser(bytes.NewReader(body))
	return response, nil
}
