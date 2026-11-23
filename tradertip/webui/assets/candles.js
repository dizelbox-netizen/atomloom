// candles.js — общий свечной график с отметками сделок (покупка ▲ / продажа ▼).
// Один и тот же рендер используют дашборд (/) и «Аналитика» (/analytics), чтобы график
// при наведении на акцию выглядел одинаково. Возвращает строку SVG для вставки в DOM.
// Данные: points = [{t,open,high,low,close}], trades = [{t,price,side:"покупка"|"продажа"}],
// rangeName — имя текущего горизонта ("5м","1ч","1д","1н","1г") для формата подписей времени.
(function (global) {
  "use strict";
  function css(name, fb) {
    try { return getComputedStyle(document.documentElement).getPropertyValue(name) || fb; } catch (_) { return fb; }
  }
  function num(v) { return v >= 10 ? v.toFixed(2) : v >= 1 ? v.toFixed(3) : v.toFixed(4); }
  function sma(arr, n) {
    const out = new Array(arr.length).fill(null); let s = 0;
    for (let i = 0; i < arr.length; i++) { s += arr[i]; if (i >= n) s -= arr[i - n]; if (i >= n - 1) out[i] = s / n; }
    return out;
  }
  // Подпись времени свечи всегда в биржевом времени МСК (как и «Аналитика»), независимо
  // от часового пояса браузера: внутриднево ЧЧ:ММ, на дальних горизонтах — ДД.ММ.
  function partsOf(t) {
    return new Intl.DateTimeFormat("ru-RU", {
      timeZone: "Europe/Moscow", hour12: false,
      day: "2-digit", month: "2-digit", hour: "2-digit", minute: "2-digit",
    }).formatToParts(new Date(t * 1000));
  }
  const gOf = p => k => (p.find(x => x.type === k) || {}).value || "";
  function stamp(t, intraday) {
    const g = gOf(partsOf(t));
    return intraday ? `${g("hour")}:${g("minute")}` : `${g("day")}.${g("month")}`;
  }
  // Честная сводка отметок для заголовка попапа: число сделок ЗА СЕГОДНЯ и даты. У каждой
  // сделки две отметки (вход+выход), поэтому простое «сделок: N» по числу отметок вводило
  // бы в заблуждение; считаем именно закрытые сделки, совершённые сегодня.
  function markerDays(data) {
    if (!data || !data.trades || !data.trades.length) return "";
    const n = data.nTrades > 0 ? data.nTrades : null;
    const days = [];
    for (const m of data.trades) { const d = stamp(m.t, false); if (days.indexOf(d) < 0) days.push(d); }
    const prefix = n != null ? `сделок за сегодня: ${n}` : `отметок: ${data.trades.length}`;
    return `${prefix} · ${days.join(", ")}`;
  }
  function draw(points, trades, rangeName, width, height) {
    const W = width || 924, H = height || 480, padL = 62, padR = 14, padT = 16, padB = 32;
    if (!points || !points.length) return '<div class="muted" style="padding:30px;text-align:center">нет данных</div>';
    const closes = points.map(p => p.close);
    const t0 = points[0].t, t1 = points[points.length - 1].t;
    let mn = Infinity, mx = -Infinity;
    for (const p of points) { if (p.low < mn) mn = p.low; if (p.high > mx) mx = p.high; }
    const spread = (mx - mn) || 1; mn -= spread * 0.06; mx += spread * 0.06; const range = (mx - mn) || 1;
    const X = t => padL + (t - t0) / ((t1 - t0) || 1) * (W - padL - padR);
    const Y = v => padT + (1 - (v - mn) / range) * (H - padT - padB);
    const cw = Math.max(2, Math.min(9, (W - padL - padR) / points.length * 0.62));
    const intraday = rangeName === "5м" || rangeName === "1ч" || rangeName === "1д";
    let svg = `<svg width="${W}" height="${H}" viewBox="0 0 ${W} ${H}">`;
    // Сетка и подписи цены по оси Y.
    for (let i = 0; i <= 3; i++) {
      const v = mn + range * i / 3, yy = Y(v).toFixed(1);
      svg += `<path d="M${padL} ${yy} H${W - padR}" stroke="${css("--bs-border-color", "#dee2e6")}" stroke-width="0.5"/>`;
      svg += `<text x="${padL - 4}" y="${(parseFloat(yy) + 3).toFixed(1)}" class="lab" text-anchor="end">${num(v)}</text>`;
    }
    // Свечи: тени high/low и тела open/close (зелёные up / красные down).
    let wick = "", bodies = "";
    for (let i = 0; i < points.length; i++) {
      const p = points[i], col = p.close >= p.open ? "up" : "down";
      const x = X(p.t), yO = Y(p.open), yC = Y(p.close), yH = Y(p.high), yL = Y(p.low);
      wick += `<path d="M${x.toFixed(1)} ${yH.toFixed(1)} L${x.toFixed(1)} ${yL.toFixed(1)}" class="wick ${col}"/>`;
      const top = Math.min(yO, yC), h = Math.max(1, Math.abs(yC - yO));
      bodies += `<rect x="${(x - cw / 2).toFixed(1)}" y="${top.toFixed(1)}" width="${cw.toFixed(1)}" height="${h.toFixed(1)}" class="cnd ${col}"/>`;
    }
    svg += wick + bodies;
    // SMA9 / SMA21 поверх свечей.
    for (const l of [{ data: sma(closes, 9), cls: "sm9" }, { data: sma(closes, 21), cls: "sm21" }]) {
      let d = "";
      for (let i = 0; i < l.data.length; i++) { const v = l.data[i]; if (v == null) continue; d += (d ? "L" : "M") + X(points[i].t).toFixed(1) + " " + Y(v).toFixed(1); }
      if (d) svg += `<path d="${d}" class="${l.cls}"/>`;
    }
    // Маркеры сделок: покупка ▲ под точкой, продажа ▼ над точкой (вне диапазона — пропуск).
    const msz = 15;
    if (trades) for (const m of trades) {
      if (m.t < t0 || m.t > t1) continue;
      const x = X(m.t), y = Y(m.price);
      if (m.side === "покупка") svg += `<path d="M${x.toFixed(1)} ${(y + 4).toFixed(1)} l${msz / 2} ${-msz} h${-msz} z" class="mkr buy"/>`;
      else svg += `<path d="M${x.toFixed(1)} ${(y - 4).toFixed(1)} l${msz / 2} ${msz} h${-msz} z" class="mkr sell"/>`;
    }
    // Подписи времени по оси X.
    // Preserve the actual time scale across session gaps. Choose labels by their
    // plotted distance: evenly spaced bar indices can fall in the same few pixels.
    const tickGap = 44; // HH:MM or DD.MM at the chart's 10–11 px label size, plus spacing
    const last = points.length - 1;
    const right = X(points[last].t);
    const ticks = [0];
    for (let i = 1; i < 4 && last > 1; i++) {
      const idx = Math.round(i * last / 4);
      const x = X(points[idx].t);
      if (x - X(points[ticks[ticks.length - 1]].t) >= tickGap && right - x >= tickGap + 12) ticks.push(idx);
    }
    if (last && right - X(points[0].t) >= tickGap + 12) ticks.push(last);
    for (const idx of ticks) {
      const anchor = idx === last ? "end" : "middle";
      svg += `<text x="${X(points[idx].t)}" y="${H - 8}" class="tl" text-anchor="${anchor}">${stamp(points[idx].t, intraday)}</text>`;
    }
    svg += "</svg>";
    return svg;
  }
  global.CandleChart = { draw: draw, markerDays: markerDays };
})(window);
