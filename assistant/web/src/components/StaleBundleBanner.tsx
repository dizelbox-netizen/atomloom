/**
 * Баннер «доступна новая версия интерфейса» (T2879, уточнения владельца
 * 13:47 и 14:00): правки ClarifyCard собираются в новый бандл, но открытая
 * вкладка продолжает работать на старом JS — новые заметки приходят по
 * WebSocket и рисуются старым кодом, владелец видит «псевдокод» после
 * пересборки. Раз в 30 с сверяем бандл из свежего index.html (no-cache,
 * см. server/main.py) с реально запущенным <script type="module">; при
 * рассинхроне показываем плашку с кнопкой обновления страницы.
 */
import { useEffect, useState } from "react";

function runningBundle(): string | null {
  const el = document.querySelector('script[type="module"][src*="/assets/index-"]');
  return el ? el.getAttribute("src") : null;
}

export default function StaleBundleBanner() {
  const [stale, setStale] = useState(false);
  const [hidden, setHidden] = useState(false);

  useEffect(() => {
    let closed = false;
    const check = () => {
      const running = runningBundle();
      if (!running) return; // dev-режим (vite) или нестандартный индекс — детект неприменим
      fetch("/index.html", { cache: "no-store" })
        .then((r) => (r.ok ? r.text() : ""))
        .then((html) => {
          if (closed) return;
          const m = html.match(/assets\/index-[^"']+\.js/);
          if (m && "/".concat(m[0]) !== running) setStale(true);
        })
        .catch(() => {});
    };
    check();
    const iv = window.setInterval(check, 30_000);
    return () => { closed = true; window.clearInterval(iv); };
  }, []);

  if (!stale || hidden) return null;
  return (
    <div
      role="alert"
      className="fixed top-3 left-1/2 -translate-x-1/2 z-50 flex items-center gap-3
        rounded-xl border border-edge bg-panel px-4 py-2 shadow-lg"
    >
      <p className="text-sm">🔄 Обновилась версия интерфейса — обновите страницу, иначе новые блоки могут выглядеть сломанными.</p>
      <button
        onClick={() => window.location.reload()}
        className="shrink-0 rounded-lg border border-edge px-3 py-1.5 text-sm hover:bg-panel-2"
      >
        Обновить
      </button>
      <button
        onClick={() => setHidden(true)}
        aria-label="Скрыть"
        className="shrink-0 text-xs text-muted hover:text-text"
      >
        ✕
      </button>
    </div>
  );
}
