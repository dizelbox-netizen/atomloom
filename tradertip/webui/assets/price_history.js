// Actual prices are available independently of the forecast and its admission.
(() => {
  const requests = new Map();
  const renders = new WeakMap();
  const time = new Intl.DateTimeFormat("ru-RU", {
    timeZone: "Europe/Moscow", day: "2-digit", month: "2-digit", year: "numeric",
    hour: "2-digit", minute: "2-digit",
  });
  const moscowDate = new Intl.DateTimeFormat("sv-SE", {
    timeZone: "Europe/Moscow", year: "numeric", month: "2-digit", day: "2-digit",
  });

  // History API range names describe views, not necessarily the candle interval.
  const intervals = new Map([["5м", "5 мин"], ["1ч", "1 мин"], ["1д", "1 час"], ["1н", "1 день"], ["1г", "1 день"]]);
  const intraday = ["5м", "1ч", "1д"];

  function historyKey(ticker, day) {
    const query = new URLSearchParams({ticker});
    if (day) query.set("day", day);
    return query.toString();
  }
  function history(ticker, day) {
    const key = historyKey(ticker, day);
    const now = Date.now();
    const previous = requests.get(key);
    if (previous && previous.until > now) return previous.promise;
    const promise = fetch("/api/history?" + key, {
      cache: "no-store",
      signal: AbortSignal.timeout(30000),
    }).then(async response => {
      if (!response.ok) throw new Error("history unavailable");
      const data = await response.json();
      if (data.ticker !== ticker || !data.ranges || day && data.day && data.day !== day) throw new Error("unexpected history");
      return data;
    }).catch(error => {
      if (requests.get(key)?.promise === promise) requests.delete(key);
      throw error;
    });
    requests.delete(key);
    requests.set(key, {until: now + 60000, promise});
    if (requests.size > 256) requests.delete(requests.keys().next().value);
    return promise;
  }

  function usable(points, day) {
    const result = new Map();
    for (const p of Array.isArray(points) ? points : []) {
      if (!p || !Number.isFinite(p.t) || p.t <= 0 || p.t >= 1e12 ||
          ![p.open, p.high, p.low, p.close].every(n => Number.isFinite(n) && n > 0) ||
          p.low > Math.min(p.open, p.close) || p.high < Math.max(p.open, p.close) ||
          day && moscowDate.format(p.t * 1000) !== day) continue;
      result.set(p.t, p);
    }
    return [...result.values()].sort((a, b) => a.t - b.t);
  }

  let stocksRequest;
  async function populate(select, preferred) {
    if (!select.dataset.filled) {
      stocksRequest ??= fetch("/api/stocks", {signal: AbortSignal.timeout(8000)}).then(async response => {
        if (!response.ok) throw new Error("stocks unavailable");
        const stocks = await response.json();
        if (!Array.isArray(stocks) || !stocks.length) throw new Error("no stocks");
        return stocks;
      }).catch(error => {
        stocksRequest = undefined;
        throw error;
      });
      const stocks = await stocksRequest;
      if (!select.dataset.filled) {
        const existing = new Set([...select.options].map(option => option.value));
        for (const s of stocks) {
          if (!s?.ticker || existing.has(s.ticker)) continue;
          select.add(new Option(s.name ? s.ticker + " — " + s.name : s.ticker, s.ticker));
          existing.add(s.ticker);
        }
        select.dataset.filled = "1";
      }
    }
    if (!select.value) {
      const options = [...select.options].filter(option => option.value);
      select.value = options.find(option => option.value === preferred)?.value || options[0]?.value || "";
    }
  }

  function clear(host) {
    renders.get(host)?.observer?.disconnect();
    renders.delete(host);
    delete host.dataset.priceHistory;
  }

  function showUnavailable(host, render, message) {
    render.until = Date.now() + 5000;
    if (render.caption) {
      render.caption.textContent = render.label + " · обновление недоступно";
    } else {
      host.textContent = message;
    }
  }

  async function show(host, ticker, day = "") {
    if (!ticker) {
      clear(host);
      host.textContent = "В рабочем списке нет акций.";
      return;
    }
    const old = renders.get(host);
    const sameView = old && old.ticker === ticker && old.day === day;
    if (sameView && old.until > Date.now()) return;
    if (!sameView) {
      clear(host);
      host.style.removeProperty("aspect-ratio");
      host.textContent = "Загружаем свечи " + ticker + "…";
    }
    const render = {...(sameView ? old : undefined), ticker, day, until: Date.now() + 60000};
    renders.set(host, render);
    host.dataset.priceHistory = ticker;
    try {
      const pending = history(ticker, day);
      const data = await pending;
      if (renders.get(host) !== render) return;
      const ranges = day ? intraday : intervals.keys();
      const options = [...ranges].map(key => [key, usable(data.ranges[key]?.points, day)]);
      const sessionOf = points => points.length ? moscowDate.format(points.at(-1).t * 1000) : "";
      const latestSession = day || options.reduce((latest, [, points]) => {
        const session = sessionOf(points);
        return session > latest ? session : latest;
      }, "");
      const current = options.filter(([, points]) => points.length && sessionOf(points) === latestSession)
        .map(([key, points]) => [key, intraday.includes(key) ? points.filter(p => moscowDate.format(p.t * 1000) === latestSession) : points]);
      const [range, values] = current.find(([, points]) => points.length > 1) || current[0] || [];
      if (!range) {
        const unavailable = options.some(([key]) => data.ranges[key]?.dataIssue === "history_source_unavailable");
        if (unavailable) {
          const key = historyKey(ticker, day);
          if (requests.get(key)?.promise === pending) requests.delete(key);
          showUnavailable(host, render, "Источник свечей " + ticker + " недоступен.");
        } else {
          render.observer?.disconnect();
          render.caption = render.chart = render.observer = undefined;
          host.textContent = day && !data.day ? "Внутридневная история " + ticker + " за " + day + " недоступна."
            : "По акции " + ticker + " нет свечей" + (day ? " за " + day : "") + ".";
        }
        return;
      }
      const series = data.ranges[range];
      const points = day ? values : values.slice(-80);
      const trades = series.trades || [];
      if (!render.chart) {
        render.caption = document.createElement("div");
        render.caption.className = "price-caption";
        render.chart = document.createElement("div");
        render.chart.className = "history-candles";
        host.replaceChildren(render.caption, render.chart);
      }
      const chart = render.chart;
      render.label = ticker + " · свечи " + intervals.get(range) + " · последняя с " + time.format(points.at(-1).t * 1000) + " МСК";
      if (render.caption.textContent !== render.label) render.caption.textContent = render.label;
      const fingerprint = JSON.stringify([range, points, trades]);
      if (render.observer && render.fingerprint === fingerprint) return;
      render.fingerprint = fingerprint;
      render.observer?.disconnect();
      let lastWidth;
      function draw() {
        const width = Math.round(chart.getBoundingClientRect().width);
        if (!width || width === lastWidth) return;
        lastWidth = width;
        chart.innerHTML = CandleChart.draw(points, trades, range, width, width < 540 ? 190 : 250);
      }
      draw();
      render.observer = new ResizeObserver(draw);
      render.observer.observe(chart);
    } catch {
      if (renders.get(host) === render) {
        showUnavailable(host, render, "Не удалось получить свечи " + ticker + ".");
      }
    }
  }
  async function showSelection(host, select, date, fallbackDay, preferred) {
    try {
      await populate(select, preferred);
    } catch {
      if (!select.value) {
        host.textContent = "Рабочий список акций недоступен.";
        return;
      }
    }
    void show(host, select.value, date.value || fallbackDay());
    return select.value;
  }
  window.TraderTipPrices = {show, clear, showSelection, history};
})();
