package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

//go:embed webui/index.html
var indexHTML string

// genRequest — тело запроса на генерацию изображения.
type genRequest struct {
	Prompt  string  `json:"prompt"`
	Neg     string  `json:"neg,omitempty"`
	W       int     `json:"width"`
	H       int     `json:"height"`
	Steps   int     `json:"steps"`
	Seed    int     `json:"seed"`
	CFG     float64 `json:"cfg"`
	Sampler string  `json:"sampler,omitempty"`
}

// job — одна фоновую генерация: статус, результат или ошибка.
type job struct {
	ID     string `json:"id"`     // короткий id задачи
	Status string `json:"status"` // running | done | error
	Path   string `json:"path"`   // путь к готовому PNG (для done)
	URL    string `json:"url"`    // относительный url для браузера (для done)
	Err    string `json:"err"`    // текст ошибки (для error)
}

// server — HTTP-интерфейс генератора.
type server struct {
	gen     Generator
	outDir  string // каталог для готовых картинок
	mu      sync.Mutex
	jobs    map[string]*job
	created time.Time
}

// newServer — фабрика HTTP-интерфейса.
func newServer(gen Generator, outDir string) *server {
	return &server{gen: gen, outDir: outDir, jobs: map[string]*job{}, created: time.Now()}
}

// runServer поднимает HTTP-сервер и ждёт его завершения.
func runServer(gen Generator, listen, outDir string) error {
	s := newServer(gen, outDir)
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.index)
	mux.HandleFunc("/api/generate", s.generate)
	mux.HandleFunc("/api/job/", s.jobStatus)
	mux.HandleFunc("/outputs/", s.serveOutput)

	fmt.Printf("🌐 Веб-интерфейс: http://127.0.0.1%s\n", listen)
	return http.ListenAndServe(listen, mux)
}

// index отдаёт встроенную страницу интерфейса.
func (s *server) index(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(indexHTML))
}

// generate принимает описание и запускает генерацию в фоне, возвращая id задачи.
// Фон нужен потому, что генерация SD может длиться десятки секунд.
func (s *server) generate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "ожидается POST", http.StatusMethodNotAllowed)
		return
	}
	var req genRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "неверный JSON: "+err.Error(), http.StatusBadRequest)
		return
	}
	if req.Prompt == "" {
		http.Error(w, "поле prompt обязательно", http.StatusBadRequest)
		return
	}
	applyDefaults(&req)

	jd := s.newJobID()
	obj := &job{ID: jd, Status: "running"}
	s.store(obj)

	go s.run(obj, req)

	writeJSON(w, map[string]string{"job_id": jd})
}

// run выполняет генерацию и обновляет статус задачи.
func (s *server) run(obj *job, req genRequest) {
	p := Prompt{
		Text: req.Prompt, Neg: req.Neg,
		W: req.W, H: req.H, Steps: req.Steps, Seed: req.Seed,
		Cfg: req.CFG, Sampler: req.Sampler,
	}
	path := filepath.Join(s.outDir, obj.ID+".png")
	gctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	if _, err := s.gen.Generate(gctx, p, path); err != nil {
		markErr(obj, err)
		s.store(obj)
		return
	}
	obj.Status = "done"
	obj.Path = path
	obj.URL = "/outputs/" + obj.ID + ".png"
	s.store(obj)
}

// jobStatus отдаёт статус задачи по id.
func (s *server) jobStatus(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/job/")
	s.mu.Lock()
	obj := s.jobs[id]
	s.mu.Unlock()
	if obj == nil {
		http.Error(w, "задача не найдена", http.StatusNotFound)
		return
	}
	writeJSON(w, obj)
}

// serveOutput отдаёт готовые PNG из outDir.
func (s *server) serveOutput(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/outputs/")
	if name == "" || strings.Contains(name, "..") {
		http.Error(w, "неверное имя файла", http.StatusBadRequest)
		return
	}
	path := filepath.Join(s.outDir, filepath.Base(name))
	if _, err := os.Stat(path); err != nil {
		http.Error(w, "файл не найден", http.StatusNotFound)
		return
	}
	http.ServeFile(w, r, path)
}

// newJobID генерирует короткий уникальный id задачи по времени запуска.
func (s *server) newJobID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := int(time.Since(s.created).Milliseconds()/10) + 1
	return fmt.Sprintf("job-%d", n%100000)
}

// store обновляет задачу в общей карте.
func (s *server) store(obj *job) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.jobs[obj.ID] = obj
}

// markErr переводит задачу в состояние ошибки.
func markErr(obj *job, err error) {
	obj.Status = "error"
	obj.Err = err.Error()
}

// applyDefaults заполняет пропущенные параметры генерации значениями по умолчанию.
func applyDefaults(req *genRequest) {
	if req.W <= 0 {
		req.W = 512
	}
	if req.H <= 0 {
		req.H = 512
	}
	if req.Steps <= 0 {
		req.Steps = 20
	}
	if req.Seed == 0 {
		req.Seed = -1
	}
	if req.CFG == 0 {
		req.CFG = 7.5
	}
}

// writeJSON отдаёт объект как JSON; ошибку записи в ответ клиенту игнорируем.
func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}
