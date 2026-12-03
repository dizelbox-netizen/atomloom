package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const researchConsoleSidebar = `<aside class="sidebar d-none d-lg-flex flex-column p-3 border-end bg-dark text-light" aria-label="Лаборатория"><a href="/research" class="fs-5 text-light text-decoration-none">TraderTip Lab</a><p class="small theme-muted mt-2">Исследовательская консоль</p><hr><a class="nav-link text-light" href="/research">Обзор исследований</a><a class="nav-link text-light" href="/research#dailyQualityHeading">Качество данных</a><a class="nav-link text-light" href="/research#activityHeading">Последние результаты</a><a class="nav-link text-light" href="/research#archiveHeading">Реестр экспериментов</a><a class="nav-link text-light" href="/docs">Документация</a><p class="small theme-muted mt-auto">Только наблюдение. Брокер не подключён.</p></aside><div class="offcanvas offcanvas-start bg-dark text-light" id="sidebarCanvas" tabindex="-1" aria-labelledby="sidebarCanvasLabel"><div class="offcanvas-header"><h5 id="sidebarCanvasLabel">TraderTip Lab</h5><button class="btn-close btn-close-white" data-bs-dismiss="offcanvas" aria-label="Закрыть"></button></div><nav class="offcanvas-body"><a class="nav-link text-light" href="/research">Обзор</a><a class="nav-link text-light" href="/research#dailyQualityHeading">Качество данных</a><a class="nav-link text-light" href="/research#activityHeading">Последние результаты</a><a class="nav-link text-light" href="/research#archiveHeading">Эксперименты</a><a class="nav-link text-light" href="/docs">Документация</a></nav></div>`

func researchConsoleDashboard(root string) *dashboard {
	d := &dashboard{}
	d.setResearchRoot(root)
	return d
}

func (d *dashboard) setResearchRoot(root string) {
	d.researchRoot = root
	d.researchReportPath = filepath.Join(root, "research/platform-status.json")
	d.researchArchiveSource = researchArchiveSource{filepath.Join(root, researchArchivePath), researchArchiveSHA256}
	d.researchExecutionReviewSource = researchArchiveSource{filepath.Join(root, researchExecutionReviewPath), researchExecutionReviewSHA256}
	d.researchLotReviewSource = researchArchiveSource{filepath.Join(root, researchLotReviewPath), researchLotReviewSHA256}
	d.researchPriceReviewSource = researchArchiveSource{filepath.Join(root, researchPriceReviewPath), researchPriceReviewSHA256}
}

// A strict allowlist is applied before the application router. A console can
// never reach broker, model training, tuning or trading mutation handlers.
func researchConsoleHandler(d *dashboard) http.Handler {
	application := d.handler()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "read-only console", http.StatusMethodNotAllowed)
			return
		}
		switch r.URL.Path {
		case "/":
			http.Redirect(w, r, "/research", http.StatusTemporaryRedirect)
			return
		case "/healthz":
			noStore(w)
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"ok":true,"mode":"RESEARCH_CONSOLE","readOnly":true,"brokerConnected":false}`)
			return
		case "/research", "/docs":
			noStore(w)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			page := researchHTML
			if r.URL.Path == "/docs" {
				page = docsHTML
			}
			page = strings.Replace(page, sidebarMarker, researchConsoleSidebar, 1)
			page = strings.Replace(page, `id="inspectSubmissions"`, `id="inspectSubmissions" disabled title="Сверка доступна в основном торговом приложении"`, 1)
			page = strings.Replace(page, `<a href="/analytics">Аналитика фактических сделок ↗</a>`, `<span>Исследовательская консоль · брокер не подключён</span>`, 1)
			io.WriteString(w, page)
			return
		case "/api/research", "/api/research/archive", "/api/research/activity", "/api/research/quotes", "/api/research/prospective-quality", "/api/research/sandbox-orb":
			application.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			application.ServeHTTP(w, r)
			return
		}
		http.NotFound(w, r)
	})
}

func runResearchConsole(args []string, stderr io.Writer) error {
	flags := flag.NewFlagSet("research-console", flag.ContinueOnError)
	flags.SetOutput(stderr)
	root := flags.String("root", ".", "корень существующего проекта tradertip")
	addr := flags.String("addr", "127.0.0.1:8091", "адрес исследовательской консоли")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected console arguments")
	}
	host, _, err := net.SplitHostPort(*addr)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("research console requires an explicit loopback address")
	}
	abs, err := filepath.Abs(*root)
	if err != nil {
		return err
	}
	if _, err := readResearchLocal(filepath.Join(abs, "go.mod"), 1<<20); err != nil {
		return fmt.Errorf("project root unavailable")
	}
	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	server := &http.Server{Handler: researchConsoleHandler(researchConsoleDashboard(abs)), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	fmt.Fprintf(stderr, "TraderTip Lab: http://%s/research (read-only, broker disconnected)\n", listener.Addr())
	err = server.Serve(listener)
	if err == http.ErrServerClosed {
		return nil
	}
	return err
}
