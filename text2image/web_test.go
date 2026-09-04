package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// newTestServer поднимает HTTP-интерфейс поверх demo-генератора без реальной сети.
func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	s := newServer(&demoGenerator{}, t.TempDir())
	// дожидаемся завершения фоновой генерации через статус задачи
	mux := http.NewServeMux()
	mux.HandleFunc("/api/generate", s.generate)
	mux.HandleFunc("/api/job/", s.jobStatus)
	mux.HandleFunc("/outputs/", s.serveOutput)
	return httptest.NewServer(mux)
}

func TestServerGenerate(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()

	resp, err := http.Post(ts.URL+"/api/generate", "application/json",
		strings.NewReader(`{"prompt":"кот","width":128,"height":96}`))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, ожидалось 200", resp.StatusCode)
	}

	var m map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		t.Fatalf("decode: %v", err)
	}
	id, ok := m["job_id"]
	if !ok || id == "" {
		t.Fatalf("нет job_id в ответе: %v", m)
	}

	// Дожидаемся завершения фоновой генерации (demo — почти мгновенно).
	status := ""
	url := ""
	for i := 0; i < 100; i++ {
		jr, err := http.Get(ts.URL + "/api/job/" + id)
		if err != nil {
			t.Fatalf("GET job: %v", err)
		}
		var j map[string]any
		_ = json.NewDecoder(jr.Body).Decode(&j)
		jr.Body.Close()
		status, _ = j["status"].(string)
		if status == "done" {
			url, _ = j["url"].(string)
			break
		}
	}
	if status != "done" {
		t.Fatalf("генерация не завершилась, статус = %q", status)
	}

	// Готовая картинка раздаётся по url.
	img, err := http.Get(ts.URL + url)
	if err != nil {
		t.Fatalf("GET image: %v", err)
	}
	defer img.Body.Close()
	if img.StatusCode != http.StatusOK {
		t.Fatalf("image status = %d, ожидалось 200", img.StatusCode)
	}
	if ct := img.Header.Get("Content-Type"); !strings.HasPrefix(ct, "image/png") {
		t.Fatalf("Content-Type = %q, ожидалось image/png", ct)
	}
}

func TestServerGenerateMissingPrompt(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()
	resp, err := http.Post(ts.URL+"/api/generate", "application/json",
		strings.NewReader(`{"width":128}`))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, ожидалось 400", resp.StatusCode)
	}
}
