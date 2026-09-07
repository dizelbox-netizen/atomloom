//go:build gui

// Графическая оболочка (--gui): нативное окно, в котором рендерится ровно тот же
// веб-дашборд (webui/*), что и в режиме --web. Строится по build-тегу «gui»:
// обычная сборка (go build ./... без тега) не подтягивает CGO-зависимость webview
// и сохраняет легковесность; вариант с окном собирается как `go build -tags gui`.
package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"time"

	"github.com/webview/webview_go" // пакет называется webview
)

// runGUI запускает графическую оболочку: тот же refreshLoop и локальный HTTP-сервер
// (d.handler() — те же контроллеры, что у --web), показанные внутри нативного окна.
// Блокируется, пока окно открыто; по закрытию гасит сервер и фоновый цикл.
func runGUI(ctx context.Context, d *dashboard) {
	d.ctx = ctx
	go d.refreshLoop(ctx)
	d.startRealtime(ctx) // SSE-поток status/quote/trade

	fmt.Printf("%sГрафическая оболочка запущена%s\n", colorYellow, colorReset)
	fmt.Printf("Дашборд:                http://%s\n", d.addr)
	fmt.Printf("Бумаг в списке: %d | интервал свечи: %d мин | опрос каждые %d с\n",
		len(d.stocks), d.interval, int(d.refresh.Seconds()))
	fmt.Printf("Портфель: %s\n", d.pf.path)

	guiCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	srv := &http.Server{Addr: d.addr, Handler: d.handler()}
	go func() { // гасим сервер по закрытию окна/ctx
		<-guiCtx.Done()
		shutdownCtx, scancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer scancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}()
	time.Sleep(300 * time.Millisecond) // дать серверу подняться до навигации

	// Окно свободно масштабируется (HintNone), размер задан в логических пикселях:
	// на Retina/HiDPI систему учитывает коэффициент масштаба сама (WKWebView), так
	// что карта и текст остаются резкими при любом «масштабе экрана».
	w := webview.New(false)
	defer w.Destroy()
	w.SetTitle("TraderTip — дашборд")
	w.SetSize(1440, 900, webview.HintNone)
	// Внешние ссылки (на Т-Инвестиции, MOEX и т.п.) открываем в системном браузере,
	// а не внутри окна — иначе дашборд «уедет» на чужой сайт. Ссылки на сам дашборд
	// (тот же origin, напр. /analytics, /docs) обрабатываются как обычно.
	if err := w.Bind("ttOpenExternal", openExternal); err != nil {
		fmt.Fprintln(os.Stderr, "Графическая оболочка: привязка внешних ссылок:", err)
	}
	w.Init(externalLinkJS)
	w.Navigate("http://" + d.addr)
	w.Run() // блокируется на главной goroutine (нужно для Cocoa/WebKit на macOS)
}

// externalLinkJS перехватывает клики по внешним ссылкам: предотвращает переход внутри
// окна и передаёт URL в Go (ttOpenExternal), который открывает его во внешнем браузере.
const externalLinkJS = `
document.addEventListener('click', function(e){
  var a = e.target && e.target.closest ? e.target.closest('a') : null;
  if (!a) return;
  var u = a.href || '';
  if (!/^https?:/i.test(u)) return;             // не http(s) — пропускаем
  if (u.indexOf(location.origin) === 0) return; // наш же дашборд — обрабатываем как обычно
  e.preventDefault();
  ttOpenExternal(u);
}, true);
`

// openExternal открывает URL в приложении по умолчанию (системном браузере).
// Вызывается из webview-окна через Bind; функция без возврата.
func openExternal(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "Графическая оболочка: не удалось открыть ссылку:", err)
	}
}
