/* ai_forecast.js — общий SVG-график прогноза цены дня (реальные бары → прогноз ИИ).
 *
 * Используется на двух страницах: / (блок «Рынок · подготовка заявок», график под
 * таблицей стратегий) и /ai-strategy (главный график). Чтобы график выглядел
 * идентично на обеих, рендер вынесен сюда, а не продублирован в inline-скриптах.
 *
 * chartSVG(bars, points, forecast, ticker, dayStr):
 *   - bars     — реальные бары дня (синяя линия);
 *   - points   — размеченные BUY/SELL точки (зелёный «вход», красный «выход», оранжевый
 *     «продажа»); для блока рынка можно передать [] — тогда только линии цены;
 *   - forecast — прогноз ИИ на оставшуюся сессию (жёлтая линия, тянет график до 00:00).
 *
 * Модуль самодостаточен: esc/fmt2/toMin/fmtHM определены внутри, чтобы не зависеть от
 * порядка подключения относительно inline-скриптов страницы.
 */
(function (global) {
  function esc(s) { return String(s == null ? "" : s).replace(/[&<>"']/g, c => ({"&":"&amp;","<":"&lt;",">":"&gt;",'"':"&quot;","'":"&#39;"}[c])); }
  function fmt2(n) { return (n == null || isNaN(n)) ? "—" : Number(n).toFixed(2); }
  // toMin — минуты с начала суток по МСК из времени бара/прогноза. Вход может приходить в
  // разных смещениях (UTC "…T04:01:00Z" и "…T07:01:00+03:00" — один и тот же момент; сырые
  // бары дня смешивают оба). Парсим как дату и приводим к МСК (+03:00 фикс., как unixToMskMin),
  // иначе один и тот же бар в двух смещениях попадает в разные точки по X и линия «двоится».
  function toMin(t) { const d = new Date(t || ""); if (isNaN(d)) return 0; const ms = d.getTime() + 3 * 3600 * 1000; return (Math.floor(ms / 3600000) % 24) * 60 + (Math.floor(ms / 60000) % 60); }
  // fmtHM — "HH:MM" из минут с начала суток.
  function fmtHM(min) { min = Math.round(min); let h = Math.floor(min / 60), m = min % 60; h = h % 24; return String(h).padStart(2, "0") + ":" + String(m).padStart(2, "0"); }
  // barTime/barClose — время и цена закрытия бара в двух формах записи: полный BarRecord
  // (страница ИИ: b.bar.Time / b.bar.Close) и компактный aiLeanBar (блок рынка: b.t / b.c).
  function barTime(b) { return (b && (b.bar && b.bar.Time)) || (b && b.t); }
  function barClose(b) { return (b && b.bar && b.bar.Close != null) ? b.bar.Close : (b ? b.c : 0); }
  // маркеры сделок приходят как unix-секунды; график дня в МСК (+03:00 фикс., как бары),
  // поэтому переводим в минуты с начала суток МСК и форматируем HH:MM.
  function unixToMskMin(t) { const d = new Date((t || 0) * 1000); const m = new Date(d.getTime() + 3 * 3600 * 1000); return m.getUTCHours() * 60 + m.getUTCMinutes(); }
  function unixToMskStr(t, withDate) {
    const d = new Date((t || 0) * 1000), m = new Date(d.getTime() + 3 * 3600 * 1000);
    const p = n => String(n).padStart(2, '0');
    let s = p(m.getUTCHours()) + ':' + p(m.getUTCMinutes());
    if (withDate) s = m.getUTCFullYear() + '-' + p(m.getUTCMonth() + 1) + '-' + p(m.getUTCDate()) + ' ' + s;
    return s;
  }

  // chartSVG — линия цены за торговый день на временнóй оси (10:00–00:00):
  // реальные бары — синяя линия, прогноз ИИ на оставшуюся часть сессии — жёлтая,
  // прогноз ИИ2 — розовая пунктирная, консенсус «ИИ+ИИ2» — циановая сплошная.
  function chartSVG(bars, points, forecast, ticker, dayStr, forecast2, forecast3, divergence) {
    if (!bars || bars.length < 2) return `<div class="muted">Нет данных за этот день.</div>`;
    forecast2 = forecast2 || [];
    forecast3 = forecast3 || [];
    const W = 900, H = 320;
    const OPEN = 10 * 60, CLOSE = 24 * 60; // ось дня: от открытия 10:00 до 00:00 (полночь)
    const clampMs = m => Math.max(OPEN, Math.min(CLOSE, m));
    const x = m => 40 + (clampMs(m) - OPEN) / (CLOSE - OPEN) * (W - 70);
    let minC = barClose(bars[0]), maxC = barClose(bars[0]);
    const grow = v => { minC = Math.min(minC, v); maxC = Math.max(maxC, v); };
    bars.forEach(b => grow(barClose(b)));
    (forecast || []).forEach(f => grow(f.price));
    // Конус (lo/hi) в шкалу НЕ входит: бывает шире хода в разы — шкала стянулась
    // бы в горизонтальную полосу. Полоса рисуется с обрезкой по краям шкалы.
    (forecast2 || []).forEach(f => grow(f.price));
    // Консенсус — выпуклая комбинация двух линий, в их шкалу попадает сам; grow на
    // случай крайних весов/интерполяции не мешает.
    (forecast3 || []).forEach(f => grow(f.price));
    if (maxC - minC < 1e-9) maxC = minC + 1;
    const pad = (maxC - minC) * 0.12; minC -= pad; maxC += pad;
    const y = v => H - 30 - (v - minC) / (maxC - minC) * (H - 60);

    const real = bars.map(b => ({ m: toMin(barTime(b)), v: barClose(b) }));
    // Прогноз: жёлтая линия продолжается от последней реальной цены (без разрыва).
    let fcPts = (forecast || []).map(f => ({ m: toMin(f.time), v: f.price }));
    const fcLo = (forecast || []).filter(f => isFinite(f.lo) && isFinite(f.hi)).map(f => ({ m: toMin(f.time), v: f.lo }));
    const fcHi = (forecast || []).filter(f => isFinite(f.lo) && isFinite(f.hi)).map(f => ({ m: toMin(f.time), v: f.hi }));
    if (real.length && fcPts.length) {
      const lr = real[real.length - 1];
      if (fcPts[0].m !== lr.m) {
        fcPts.unshift(lr);
        if (fcLo.length) { fcLo.unshift(lr); fcHi.unshift(lr); }
      }
    }
    // Прогноз ИИ2: розовая пунктирная линия от последнего реального бара + конус
    // неопределённости (lo/hi — квантили 10/90%). Точки ЧУЖОГО дня (за полночь —
    // реплей мог сдвинуть хвост) выбрасываем: x() клампит их к OPEN и линия
    // «заворачивала» в начало графика (ALRS 02.10).
    const fc2raw = (forecast2 || []);
    const fc2day = fc2raw.length ? (fc2raw[0].time || '').slice(0, 10) : '';
    const inDay = f => (f.time || '').slice(0, 10) === fc2day && toMin(f.time) <= CLOSE;
    const fc2Lo = fc2raw.filter(f => isFinite(f.lo) && isFinite(f.hi) && inDay(f)).map(f => ({ m: toMin(f.time), v: f.lo }));
    const fc2Hi = fc2raw.filter(f => isFinite(f.hi) && isFinite(f.lo) && inDay(f)).map(f => ({ m: toMin(f.time), v: f.hi }));
    let fc2Pts = fc2raw.filter(inDay).map(f => ({ m: toMin(f.time), v: f.price }));
    if (real.length && fc2Pts.length) {
      const lr = real[real.length - 1];
      if (fc2Pts[0].m !== lr.m) {
        fc2Pts.unshift(lr);
        if (fc2Lo.length) { fc2Lo.unshift(lr); fc2Hi.unshift(lr); }
      }
    }
    // Консенсус «ИИ + ИИ2»: циановая сплошная линия от последнего реального бара.
    // Точки чужого дня (за полночь) выбрасываем — как у розовой линии.
    const fc3raw = (forecast3 || []);
    const fc3day = fc3raw.length ? (fc3raw[0].time || '').slice(0, 10) : '';
    const fc3Pts = fc3raw
      .filter(f => (f.time || '').slice(0, 10) === fc3day && toMin(f.time) <= CLOSE)
      .map(f => ({ m: toMin(f.time), v: f.price }));
    if (real.length && fc3Pts.length) {
      const lr = real[real.length - 1];
      if (fc3Pts[0].m !== lr.m) fc3Pts.unshift(lr);
    }
    const pts = o => " " + o.map(p => x(p.m).toFixed(1) + "," + y(p.v).toFixed(1)).join(" ");

    let s = `<svg viewBox="0 0 ${W} ${H}" style="background:#0e1116;border-radius:8px;max-width:100%;height:auto">`;
    // Легенда и название сверху.
    s += `<text x="${W/2}" y="18" fill="#8b93a3" font-size="11" text-anchor="middle">${esc(ticker)} · ${dayStr} · ` +
       `<tspan fill="#4da3ff">реальная цена</tspan> → <tspan fill="#ffd54f">прогноз ИИ</tspan> · ` +
       `<tspan fill="#2ecc71">вход</tspan> → <tspan fill="#e74c3c">выход</tspan> · ` +
       `<tspan fill="#ff9800">продажа</tspan> (точки разметки)` +
       (fc2Pts.length ? ` · <tspan fill="#ff5ec7">прогноз ИИ2</tspan>` : ``) +
       (fc3Pts.length ? ` · <tspan fill="#4dd0e1">консенсус</tspan>` + (divergence ? ` (расх. ${Number(divergence).toFixed(2)}%)` : ``) : ``) + `</text>`;
    // Ось X — время по ВСЕЙ сессии 10:00–00:00 (график сразу за весь торговый день).
    const xTicks = 6;
    for (let i = 0; i <= xTicks; i++) {
      const m = OPEN + (CLOSE - OPEN) * i / xTicks, xv = x(m);
      s += `<line x1="${xv.toFixed(1)}" y1="${y(minC).toFixed(1)}" x2="${xv.toFixed(1)}" y2="${H-34}" stroke="#1c2026"/>` +
         `<text x="${xv.toFixed(1)}" y="${H-20}" fill="#8b93a3" font-size="10" text-anchor="middle">${fmtHM(m)}</text>`;
    }
    const ticks = 5;
    for (let i = 0; i <= ticks; i++) {
      const v = minC + (maxC - minC) * i / ticks, yv = y(v);
      s += `<line x1="40" y1="${yv.toFixed(1)}" x2="${W-30}" y2="${yv.toFixed(1)}" stroke="#23282f"/>` +
         `<text x="36" y="${(yv+3).toFixed(1)}" fill="#8b93a3" font-size="10" text-anchor="end">${v.toFixed(0)}</text>`;
    }
    // Граница «сейчас — прогноз»: вертикальный пунктир на последнем реальном баре.
    const lastM = real.length ? x(real[real.length - 1].m) : null;
    if (real.length && forecast && forecast.length) {
      s += `<line x1="${lastM.toFixed(1)}" y1="${y(minC).toFixed(1)}" x2="${lastM.toFixed(1)}" y2="${H-34}" ` +
         `stroke="#555d6a" stroke-width="1" stroke-dasharray="3,3" opacity="0.8"/>`;
    }
    // Прогноз ИИ — конус аналогов (обрезан по шкале) и жёлтая линия (поверх реальной).
    if (fcLo.length > 1 && fcLo.length === fcHi.length) {
      const clY = v => Math.max(minC, Math.min(maxC, v));
      s += `<polygon fill="#ffd54f" fill-opacity="0.07" stroke="none" points="${pts(fcHi.map(p => ({ m: p.m, v: clY(p.v) })))} ${pts(fcLo.slice().reverse().map(p => ({ m: p.m, v: clY(p.v) })))}"/>`;
    }
    if (fcPts.length >= 1) {
      s += `<polyline points="${pts(fcPts)}" fill="none" stroke="#ffd54f" stroke-width="1.6" opacity="0.95"/>`;
    }
    // Прогноз ИИ2 (python-ансамбль) — конус (обрезан по шкале) и розовая линия поверх.
    if (fc2Lo.length > 1 && fc2Lo.length === fc2Hi.length) {
      const cl = v => Math.max(minC, Math.min(maxC, v));
      const band = pts(fc2Hi.map(p => ({ m: p.m, v: cl(p.v) }))) + " " + pts(fc2Lo.slice().reverse().map(p => ({ m: p.m, v: cl(p.v) })));
      s += `<polygon fill="#ff5ec7" fill-opacity="0.09" stroke="none" points="${band}"/>`;
    }
    if (fc2Pts.length >= 1) {
      s += `<polyline points="${pts(fc2Pts)}" fill="none" stroke="#ff5ec7" stroke-width="1.5" stroke-dasharray="5,4" opacity="0.9"/>`;
    }
    // Консенсус «ИИ + ИИ2» — циановая сплошная линия (агрегат двух прогнозов; рисуем
    // под жёлтой и розовой, чтобы исходные линии оставались читаемыми).
    if (fc3Pts.length >= 1) {
      s += `<polyline points="${pts(fc3Pts)}" fill="none" stroke="#4dd0e1" stroke-width="1.8" opacity="0.85"/>`;
    }
    // Реальная цена — синяя линия.
    s += `<polyline points="${pts(real)}" fill="none" stroke="#4da3ff" stroke-width="1.5"/>`;
    // Горизонтальная линия уровня ТЕКУЩЕЙ цены (последний реальный бар) с подписью стоимости.
    const curV = real.length ? real[real.length - 1].v : null;
    if (curV != null) {
      const yc = y(curV);
      s += `<line x1="40" y1="${yc.toFixed(1)}" y2="${yc.toFixed(1)}" x2="${(W-30).toFixed(1)}" ` +
         `stroke="#e91e63" stroke-width="1" stroke-dasharray="5,3" opacity="0.85"/>` +
         `<text x="${(W-30).toFixed(1)}" y="${(yc-3).toFixed(1)}" fill="#e91e63" font-size="10" text-anchor="end">текущая ${fmt2(curV)} ₽</text>`;
    }
    (points || []).forEach(p => {
      const pm = toMin(p.bar.Time), xp = x(pm);
      if (p.Target === 1) {
        s += `<circle cx="${xp.toFixed(1)}" cy="${y(p.bar.Close).toFixed(1)}" r="4" fill="#2ecc71"/>` +
           `<text x="${(xp+5).toFixed(1)}" y="${(y(p.bar.Close)-5).toFixed(1)}" fill="#2ecc71" font-size="10">вход</text>`;
        if (p.exit_time) {
          const ex = x(toMin(p.exit_time)), x1 = ex, y1 = y(p.exit_price);
          if (ex >= xp) {
            const x0 = xp, y0 = y(p.bar.Close);
            s += `<line x1="${x0.toFixed(1)}" y1="${y0.toFixed(1)}" x2="${x1.toFixed(1)}" y2="${y1.toFixed(1)}" stroke="#e74c3c" stroke-width="1.2" stroke-dasharray="4,3" opacity="0.8"/>`;
            s += `<path d="M ${x1.toFixed(1)} ${(y1-5).toFixed(1)} L ${(x1+5).toFixed(1)} ${y1.toFixed(1)} L ${x1.toFixed(1)} ${(y1+5).toFixed(1)} L ${(x1-5).toFixed(1)} ${y1.toFixed(1)} Z" fill="#e74c3c"/>` +
               `<text x="${(x1+7).toFixed(1)}" y="${(y1+4).toFixed(1)}" fill="#e74c3c" font-size="10">выход</text>`;
          }
        }
        // «Несколько максимумов»: каждая выгодная точка фиксации прибыли по покупке
        // (локальный свинг-хай) рисуется отдельной красной точкой «выхода» с временем и
        // ценой — на графике видны ВСЕ максимумы дня, где можно было продать открытый
        // лонг, а не единственный глобальный пик (напр. у SBER 2026-09-23 — выход 18:57/18:59).
        (p.take_profits || []).forEach(tp => {
          if (tp.time === p.exit_time) return;
          const tx = x(toMin(tp.time)), ty = y(tp.price);
          if (!isFinite(tx) || !isFinite(ty)) return;
          s += `<path d="M ${tx.toFixed(1)} ${(ty-4).toFixed(1)} L ${(tx+4).toFixed(1)} ${ty.toFixed(1)} L ${tx.toFixed(1)} ${(ty+4).toFixed(1)} L ${(tx-4).toFixed(1)} ${ty.toFixed(1)} Z" fill="#e74c3c" opacity="0.9"/>` +
             `<text x="${(tx+5).toFixed(1)}" y="${(ty+3).toFixed(1)}" fill="#e74c3c" font-size="9">${fmtHM(toMin(tp.time))} · ${fmt2(tp.price)}</text>`;
        });
      } else if (p.Target === -1) {
        s += `<circle cx="${xp.toFixed(1)}" cy="${y(p.bar.Close).toFixed(1)}" r="4" fill="#ff9800"/>` +
           `<text x="${(xp+5).toFixed(1)}" y="${(y(p.bar.Close)+12).toFixed(1)}" fill="#ff9800" font-size="10">продажа</text>`;
      }
    });
    // Невидимые точки-цели на каждом реальном баре — наведение показывает цену/время.
    bars.forEach((b, i) => {
      s += `<circle class="ai-hover" data-i="${i}" cx="${x(toMin(barTime(b))).toFixed(1)}" cy="${y(barClose(b)).toFixed(1)}" ` +
         `r="7" fill="transparent" style="pointer-events:all;cursor:crosshair"/>`;
    });
    s += `</svg>`;
    return s;
  }

  // indicatorChart — сетка мини-графиков рассчитываемых индикаторов (панели 2 столбца)
  // под графиком цены. Ряды берутся прямо из барной записи: каждый бар дня несёт вектор
  // Ind (14 значений, см. internal/aistrat/indicators.go) с именами IndN. Ось X — та же
  // торговая сессия (10:00–00:00), что и у главного графика, для единообразия.
  function indicatorChart(bars, indN, ticker, dayStr){
    if(!bars || bars.length < 2) return "";
    indN = indN || (bars[0] && bars[0].indN) || [];
    if(!indN.length) return "";
    const W = 900, PANEL_H = 58, LABEL = 24, COLS = 2, GAP = 6;
    const OPEN = 10 * 60, CLOSE = 24 * 60;
    const clampMs = m => Math.max(OPEN, Math.min(CLOSE, m));
    const xIn = m => (clampMs(m) - OPEN) / (CLOSE - OPEN); // 0..1 внутри панели
    const rows = Math.ceil(indN.length / COLS);
    const H = 22 + rows * PANEL_H + 4;
    let s = `<svg viewBox="0 0 ${W} ${H}" style="background:#0e1116;border-radius:8px;max-width:100%;height:auto;margin-top:6px">`;
    s += `<text x="${W/2}" y="14" fill="#8b93a3" font-size="11" text-anchor="middle">` +
         `${esc(ticker)} · индикаторы (${esc(dayStr)})</text>`;
    indN.forEach((nm, i) => {
      // Собираем валидный ряд и его автодиапазон (по нему нормируем панель).
      let lo = Infinity, hi = -Infinity, pts = "";
      bars.forEach(b => {
        const v = b.ind && b.ind[i];
        if (v == null || !isFinite(v)) return;
        if (v < lo) lo = v;
        if (v > hi) hi = v;
        const t = barTime(b);
        if (!t) return;
        pts += (pts ? " " : "") + xIn(toMin(t)).toFixed(4) + "," + v.toFixed(6);
      });
      if (lo === Infinity) return; // ряд пуст/недостаточно данных — панель пропускаем
      if (hi - lo < 1e-12) { lo -= 0.5; hi += 0.5; }
      const col = i % COLS, row = Math.floor(i / COLS);
      const x0 = GAP + col * ((W - GAP) / 2), y0 = 22 + row * PANEL_H;
      const iw = (W - GAP) / 2 - LABEL - GAP;  // ширина области линии внутри панели
      const yv = v => y0 + (PANEL_H - 3) * (1 - (v - lo) / (hi - lo)); // верхи→низ
      s += `<text x="${(x0+LABEL-5).toFixed(1)}" y="${(y0+PANEL_H/2+3).toFixed(1)}" fill="#c98a2d" font-size="9" text-anchor="end">${esc(nm)}</text>`;
      s += `<rect x="${(x0+LABEL).toFixed(1)}" y="${y0.toFixed(1)}" width="${iw.toFixed(1)}" height="${(PANEL_H-3).toFixed(1)}" fill="none" stroke="#1c2026"/>`;
      if (pts) {
        // Пересчитываем точки через реальную X (LABEL-смещение) и Y-нормировку.
        const poly = pts.split(" ").map(p => {
          const [xs, vs] = p.split(",");
          return ((x0 + LABEL + (+xs) * iw).toFixed(1)) + "," + yv(+vs).toFixed(1);
        }).join(" ");
        s += `<polyline points="${poly}" fill="none" stroke="#7fbf7f" stroke-width="1.1" opacity="0.9"/>`;
      }
    });
    s += `</svg>`;
    return s;
  }

  // marketChart — интегральный график дня для блока «Рынок · подготовка заявок».
  // На ОДНОМ SVG совмещены: линия цены (синяя) + прогноз ИИ (жёлтая), на ТУ ЖЕ ценовую
  // шкалу наложены индикаторы SMA20 (оранжевая) и EMA9 (зелёная), а полоса осцилляторов
  // (RSI, MACD-hist, Stoch, MFI) лежит внизу той же сетки — без отдельного блока.
  // График создаётся ОДИН раз на тикер; при обновлении меняются только атрибуты путей
  // живого SVG, поэтому при перерисовке график НЕ исчезает, а фикс. высота контейнера
  // (.market-chart, см. CSS) не даёт таблице «прыгать».
  function marketChart(el, ticker, day, bars, indN, forecast, plan, trades, opts) {
    if (!el || !bars || bars.length < 2) return;
    const NS = 'http://www.w3.org/2000/svg';
    const OPEN = 10 * 60, CLOSE = 24 * 60, W = 900, TITLE = 20, OSC_H = 46, GAP = 14;
    // opts.osc — показывать ли нижние панели осцилляторов (RSI/MACD/Stoch/MFI) в зелёном.
    // На странице «ИИ-прогноз» передают {osc:false}, чтобы график был только цена + прогноз.
    opts = opts || {};
    const showOsc = opts.osc !== false;
    const forecast2 = opts.forecast2 || []; // путь прогноза ИИ2 (python-ансамбль) — розовая линия
    const forecast3 = opts.forecast3 || []; // консенсус «ИИ + ИИ2» — циановая линия
    const OCS = showOsc ? ['RSI14', 'MACD-hist', 'Stoch14', 'MFI14'] : [];
    // Высота ценовой области. С осцилляторами — 300 (4 панели ниже), без них — весь
    // график отдаём цене/прогнозу: итоговая высота SVG (TITLE+PRICE_H=20+540=560) точно
    // совпадает с aspect-ratio контейнера .market-chart (900/560) — график заполняет
    // всю область на странице «ИИ-прогноз», а не оставляет пустоту внизу.
    const PRICE_H = showOsc ? 300 : 540;
    const H = TITLE + PRICE_H + OCS.length * (OSC_H + GAP);
    const XMIN = 56, XW = W - 18 - XMIN; // область оси X 56..W-18 (слева — метки цены)
    const clamp = m => Math.max(OPEN, Math.min(CLOSE, m));
    const X = m => XMIN + (clamp(m) - OPEN) / (CLOSE - OPEN) * XW;
    const bT = b => (b.bar && b.bar.Time) || b.t;
    const bC = b => (b.bar && b.bar.Close != null) ? b.bar.Close : b.c;
    // Индексы индикаторов по именам (ряд из барной записи ind/indN).
    const idx = {};
    (indN && indN.length ? indN : (bars[0] && bars[0].indN) || []).forEach((n, i) => idx[n] = i);
    const ival = (b, name) => { const i = idx[name]; return i == null ? null : (b.ind && b.ind[i]); };

    // Масштаб цены строится по close + SMA20 + EMA9 (все в единицах цены).
    let lo = Infinity, hi = -Infinity;
    const ser = [], sma = [], ema = [];
    bars.forEach(b => {
      const m = toMin(bT(b)), v = bC(b);
      if (isFinite(m) && isFinite(v)) { ser.push([X(m), v, bT(b)]); if (v < lo) lo = v; if (v > hi) hi = v; }
      const s = ival(b, 'SMA20'); if (s != null && isFinite(s)) { sma.push([X(m), s]); if (s < lo) lo = s; if (s > hi) hi = s; }
      const e = ival(b, 'EMA9');  if (e != null && isFinite(e)) { ema.push([X(m), e]); if (e < lo) lo = e; if (e > hi) hi = e; }
    });
    if (ser.length < 2) return;
    if (hi - lo < 1e-9) { lo -= 1; hi += 1; }
    const pad = (hi - lo) * 0.06; lo -= pad; hi += pad;
    const Y = v => TITLE + 4 + (PRICE_H - 8) * (1 - (v - lo) / (hi - lo));
    const pts = arr => arr.map(p => p[0].toFixed(1) + ',' + Y(p[1]).toFixed(1)).join(' ');
    // Прогноз: точки с временем (для ховера) и ценой (+ конус аналогов lo/hi —
    // честный разброс «похожих дней»; в шкалу НЕ входит, рисуется с обрезкой).
    const foreObj = (forecast || []).map(f => ({ x: X(toMin(f.time)), v: f.price, t: (f.time || '').slice(11, 16) }));
    const foreLo = (forecast || []).filter(f => isFinite(f.lo) && isFinite(f.hi)).map(f => ({ x: X(toMin(f.time)), v: f.lo }));
    const foreHi = (forecast || []).filter(f => isFinite(f.lo) && isFinite(f.hi)).map(f => ({ x: X(toMin(f.time)), v: f.hi }));
    // Прогноз ИИ2 (python-ансамбль): те же точки, розовая линия. Прогон питона ОДИН на
    // последний CSV-бар, поэтому на странице «ИИ-прогноз» (opts.atMin — точка ползунка,
    // минуты МСК) путь ПЕРЕРИСОВЫВАЕТСЯ вместе с ползунком: относительная форма прогона
    // (прогнозные доходности от старта пути) переносится на точку at и склеивается с
    // реальной ценой последнего бара ≤ at — как у жёлтой линии. Без atMin (блок «Рынок»
    // на главной) — путь как есть, со стыком к последнему бару.
    const fc2 = (forecast2 || []);
    const fore2Obj = [], fore2Lo = [], fore2Hi = [];
    let fc2StartMin = 0;
    // Конус неопределённости ИИ2 (lo/hi — квантили 10/90% в точках пути):
    // реплеится вместе с розовой линией тем же переносом относительной формы.
    if (fc2.length && opts.atMin != null) {
      // Реплей формы: якорь — последний реальный бар ≤ at.
      let anchor = null;
      for (let i = 0; i < ser.length; i++) { if (ser[i][0] <= X(opts.atMin) + 0.5) anchor = ser[i]; else break; }
      if (anchor && fc2[0].price > 0) {
        fc2StartMin = opts.atMin;
        // Сдвиг точек прогона — по ПОЛНЫМ временным меткам (Date.parse), а не по
        // toMin(): прогон ИИ2 пересекает полночь (точки 19:15 → 02:45 следующего
        // дня), и toMin() заворачивает их в утро — сдвиг становился отрицательным,
        // хвост розовой линии уезжал влево через весь график (или, после обрезки
        // по завороту, терялся: план BUY/SELL от сервера, где арифметика по
        // настоящему времени, рисовал точки до 19:45, а линия обрывалась в 16:30).
        // Дата-разница честно продолжает путь за полночь: точка «00:00 след. дня»
        // = +285 минут от старта прогона. За краем дня (m2 > 24:00) — не рисуем,
        // как и серверный rebaseAI2Forecast.
        const t0 = Date.parse(fc2[0].time);
        for (const f of fc2) {
          const off = (Date.parse(f.time) - t0) / 60000; // минуты от старта прогона
          if (!isFinite(off)) continue;
          const m2 = opts.atMin + off;
          if (m2 > CLOSE) break; // за пределами торгового дня не рисуем
          fore2Obj.push({ x: X(m2), v: anchor[1] * (f.price / fc2[0].price) });
          if (isFinite(f.lo) && isFinite(f.hi)) {
            fore2Lo.push({ x: X(m2), v: anchor[1] * (f.lo / fc2[0].price) });
            fore2Hi.push({ x: X(m2), v: anchor[1] * (f.hi / fc2[0].price) });
          }
        }
        if (fore2Obj.length) fore2Obj.unshift({ x: X(opts.atMin), v: anchor[1] });
        if (fore2Lo.length) { fore2Lo.unshift({ x: X(opts.atMin), v: anchor[1] }); fore2Hi.unshift({ x: X(opts.atMin), v: anchor[1] }); }
      }
    } else if (fc2.length) {
      fc2StartMin = toMin(fc2[0].time);
      let prevM2 = -1;
      for (const f of fc2) {
        const m2 = toMin(f.time);
        if (m2 > CLOSE || (prevM2 >= 0 && m2 < prevM2)) break; // за полночь — день кончился (заворот в утро)
        prevM2 = m2;
        fore2Obj.push({ x: X(m2), v: f.price });
        if (isFinite(f.lo) && isFinite(f.hi)) {
          fore2Lo.push({ x: X(m2), v: f.lo });
          fore2Hi.push({ x: X(m2), v: f.hi });
        }
      }
      if (fore2Obj.length && ser.length) {
        let lr2 = ser[0];
        for (let i = 1; i < ser.length; i++) { if (ser[i][0] <= fore2Obj[0].x) lr2 = ser[i]; else break; }
        if (Math.abs(fore2Obj[0].x - lr2[0]) > 0.5) {
          fore2Obj.unshift({ x: lr2[0], v: lr2[1] });
          if (fore2Lo.length) { fore2Lo.unshift({ x: lr2[0], v: lr2[1] }); fore2Hi.unshift({ x: lr2[0], v: lr2[1] }); }
        }
      }
    }
    fore2Obj.forEach(o => { if (isFinite(o.v)) { if (o.v < lo) lo = o.v; if (o.v > hi) hi = o.v; } });
    // Консенсус «ИИ + ИИ2» (циановая линия): сервер отдаёт его уже привязанным к тому
    // же якорю, что и розовый путь (на странице — точке at; на главной — последнему
    // бару), поэтому реплей идентичен реплею fc2: форма от первой точки переносится на
    // якорь (сдвиг нулевой — идемпотентно). Вне перекрытия двух моделей консенсуса нет.
    const fc3 = (forecast3 || []);
    const fore3Obj = [];
    if (fc3.length && opts.atMin != null) {
      let anchor3 = null;
      for (let i = 0; i < ser.length; i++) { if (ser[i][0] <= X(opts.atMin) + 0.5) anchor3 = ser[i]; else break; }
      if (anchor3 && fc3[0].price > 0) {
        const t0 = Date.parse(fc3[0].time);
        for (const f of fc3) {
          const off = (Date.parse(f.time) - t0) / 60000;
          if (!isFinite(off)) continue;
          const m3 = opts.atMin + off;
          if (m3 > CLOSE) break;
          fore3Obj.push({ x: X(m3), v: anchor3[1] * (f.price / fc3[0].price) });
        }
        if (fore3Obj.length) fore3Obj.unshift({ x: X(opts.atMin), v: anchor3[1] });
      }
    } else if (fc3.length) {
      let prevM3 = -1;
      for (const f of fc3) {
        const m3 = toMin(f.time);
        if (m3 > CLOSE || (prevM3 >= 0 && m3 < prevM3)) break;
        prevM3 = m3;
        fore3Obj.push({ x: X(m3), v: f.price });
      }
      if (fore3Obj.length && ser.length) {
        let lr3 = ser[0];
        for (let i = 1; i < ser.length; i++) { if (ser[i][0] <= fore3Obj[0].x) lr3 = ser[i]; else break; }
        if (Math.abs(fore3Obj[0].x - lr3[0]) > 0.5) fore3Obj.unshift({ x: lr3[0], v: lr3[1] });
      }
    }
    // Конус неопределённости (fore2Lo/Hi) в шкалу цены НЕ входит: конус бывает
    // шире дневного хода в разы — иначе шкала растягивается до «горизонтальной
    // полосы» (02.10). Полоса рисуется с обрезкой по краям шкалы (clamp ниже).
    // Соединяем прогноз с последним реальным баром, НЕ ПОЗЖЕ начала прогноза (а не обязательно
    // с концом ряда). Это нужно странице «ИИ-прогноз», где реальная линия — весь известный
    // день, а прогноз начинается в точке ползунка at (жёлтая линия выходит из at, а не из
    // конца дня). Для обычного графика «остаток дня» начало прогноза ≈ последний бар — lr тот же.
    if (foreObj.length && ser.length) {
      let lr = ser[0];
      for (let i = 1; i < ser.length; i++) { if (ser[i][0] <= foreObj[0].x) lr = ser[i]; else break; }
      if (Math.abs(foreObj[0].x - lr[0]) > 0.5) {
        foreObj.unshift({ x: lr[0], v: lr[1], t: lr[2].slice(11, 16) });
        if (foreLo.length) { foreLo.unshift({ x: lr[0], v: lr[1] }); foreHi.unshift({ x: lr[0], v: lr[1] }); }
      }
    }
    // Жёлтый прогноз и точки плана (BUY/SELL) — содержимое ценовой области: ВХОДЯТ в
    // шкалу цены (как на странице ИИ-стратегий). Иначе при прогнозе, выходящем за
    // дневной ход, линия и маркеры покупки/продажи (они стоят на экстремумах прогнозной
    // кривой) рисуются ВНЕ ценовой области — в заголовке/зоне осцилляторов/за краем —
    // и выглядят «рандомными». Конусы (lo/hi) по-прежнему в шкалу не входят: шире хода
    // в разы, рисуются с обрезкой по краям шкалы.
    foreObj.forEach(o => { if (isFinite(o.v)) { if (o.v < lo) lo = o.v; if (o.v > hi) hi = o.v; } });
    ((plan && plan.points) || []).forEach(pt => {
      if (isFinite(pt.price)) { if (pt.price < lo) lo = pt.price; if (pt.price > hi) hi = pt.price; }
    });
    const yTop = TITLE + PRICE_H + GAP;

    // Создаём SVG один раз на (элемент,тикер,дата); дальше — только обновление
    // path-атрибутов. Критерий пересоздания — смена ТИКЕРА или ДАТЫ (mc.day !== day)
    // либо осиротевший SVG (!el.contains). Смена даты обязана перерисовать график
    // целиком: заголовок с днём пишется только при создании SVG, а пути — при каждом
    // вызове, поэтому после наступления нового дня без пересоздания заголовок (и старые
    // маркеры/конусы) оставались бы за прошлую дату — «график за вчера, хотя день уже
    // новый» (блок «Рынок · подготовка заявок»). dayLabel меняется ровно тогда, когда
    // сервер начал отдавать бары нового дня (фолбэк DayShown снимается), — пересоздание
    // срабатывает один раз на смену дня, без «моргания» внутри дня.
    let mc = el._mc;
    if (!mc || mc.day !== day || mc.ticker !== ticker || !el.contains(mc.svg)) {
      el.innerHTML = '';
      el.style.position = 'relative';
      const svg = document.createElementNS(NS, 'svg');
      svg.setAttribute('viewBox', '0 0 ' + W + ' ' + H);
      svg.style.cssText = 'background:#0e1116';
      el.appendChild(svg);
      const pl = () => document.createElementNS(NS, 'polyline');
      const poly = (p, color, width) => { p.setAttribute('fill', 'none'); p.setAttribute('stroke', color); p.setAttribute('stroke-width', width); return p; };
      const text = (x, y, fill, size, anchor, cls) => {
        const t = document.createElementNS(NS, 'text');
        t.setAttribute('x', x); t.setAttribute('y', y); t.setAttribute('fill', fill);
        t.setAttribute('font-size', size); t.setAttribute('text-anchor', anchor);
        if (cls) t.setAttribute('class', cls);
        return t;
      };
      mc = { ticker: ticker, day: day, svg: svg, W: W, XMIN: XMIN, XW: XW, OPEN: OPEN, CLOSE: CLOSE,
             TITLE: TITLE, PRICE_H: PRICE_H, H: H, yTop: yTop,
             price: poly(pl(), '#4da3ff', 1.5), sma: poly(pl(), '#ff9800', 1.1),
             ema: poly(pl(), '#2ecc71', 1.1), fore: poly(pl(), '#ffd54f', 1.6),
             foreBand: (() => { const p = document.createElementNS(NS, 'polygon'); p.setAttribute('fill', '#ffd54f'); p.setAttribute('fill-opacity', '0.07'); p.setAttribute('stroke', 'none'); return p; })(),
             fore2: (() => { const p = poly(pl(), '#ff5ec7', 1.5); p.setAttribute('stroke-dasharray', '5,4'); return p; })(),
             fore2Band: (() => { const p = document.createElementNS(NS, 'polygon'); p.setAttribute('fill', '#ff5ec7'); p.setAttribute('fill-opacity', '0.09'); p.setAttribute('stroke', 'none'); return p; })(),
             fore3: poly(pl(), '#4dd0e1', 1.8),
             osc: {}, yLabel: [], hGrid: [], guide: null, dot: null, tip: null,
             markers: document.createElementNS(NS, 'g') };
      // Заголовок.
      const title = text(W / 2, 14, '#8b93a3', 11, 'middle');
      title.textContent = esc(ticker) + ' · ' + esc(day) + '  —  цена · SMA20 · EMA9 → прогноз';
      svg.appendChild(title);
      // Лева метки цены (6 делений) + горизонтальные линии — позиции обновляются каждый раз.
      const yticks = 5;
      for (let i = 0; i <= yticks; i++) {
        const hl = document.createElementNS(NS, 'line');
        hl.setAttribute('x1', XMIN); hl.setAttribute('x2', W - 18); hl.setAttribute('stroke', '#23282f');
        svg.appendChild(hl);
        const lv = text(XMIN - 6, 0, '#8b93a3', 10, 'end');
        svg.appendChild(lv);
        mc.hGrid.push(hl); mc.yLabel.push(lv);
      }
      // Вертикальная ось времени: деления 10:00..00:00 + живой крестик наведения.
      const xticks = 6;
      for (let i = 0; i <= xticks; i++) {
        const m = OPEN + (CLOSE - OPEN) * i / xticks, xv = X(m);
        const gl = document.createElementNS(NS, 'line');
        gl.setAttribute('x1', xv); gl.setAttribute('x2', xv); gl.setAttribute('y1', TITLE + 4); gl.setAttribute('y2', H - 6);
        gl.setAttribute('stroke', '#1c2026');
        svg.appendChild(gl);
        const lb = text(xv, TITLE + PRICE_H + 8, '#8b93a3', 10, 'middle');
        lb.textContent = fmtHM(m);
        svg.appendChild(lb);
      }
      // Линия-прицел и точка при наведении.
      const guide = document.createElementNS(NS, 'line');
      guide.setAttribute('stroke', '#555d6a'); guide.setAttribute('stroke-width', '1');
      guide.setAttribute('stroke-dasharray', '3,3'); guide.setAttribute('opacity', '0.8');
      guide.setAttribute('visibility', 'hidden');
      mc.guide = guide; svg.appendChild(guide);
      const dot = document.createElementNS(NS, 'circle');
      dot.setAttribute('r', '3'); dot.setAttribute('fill', '#ffd54f'); dot.setAttribute('visibility', 'hidden');
      mc.dot = dot; svg.appendChild(dot);
      // Полосы осцилляторов: рамка + подпись имени + живая полилиния.
      if (showOsc) OCS.forEach((name, k) => {
        const y0 = yTop + k * (OSC_H + GAP);
        const rect = document.createElementNS(NS, 'rect');
        rect.setAttribute('x', XMIN); rect.setAttribute('y', y0); rect.setAttribute('width', XW); rect.setAttribute('height', OSC_H);
        rect.setAttribute('fill', 'none'); rect.setAttribute('stroke', '#1c2026');
        svg.appendChild(rect);
        const lb = text(XMIN - 6, y0 + OSC_H / 2 + 3, '#c98a2d', 9, 'end');
        lb.textContent = name;
        svg.appendChild(lb);
        mc.osc[name] = poly(pl(), '#7fbf7f', 1.1);
        svg.appendChild(mc.osc[name]);
      });
      // Горизонтальная линия уровня ТЕКУЩЕЙ цены (последний реальный бар) + подпись стоимости.
      const pxLine = document.createElementNS(NS, 'line');
      pxLine.setAttribute('x1', XMIN); pxLine.setAttribute('x2', W - 18);
      pxLine.setAttribute('stroke', '#e91e63'); pxLine.setAttribute('stroke-width', '1');
      pxLine.setAttribute('stroke-dasharray', '5,3'); pxLine.setAttribute('opacity', '0.85');
      svg.appendChild(pxLine);
      const pxLabel = text(W - 20, 0, '#e91e63', 10, 'end');
      svg.appendChild(pxLabel);
      mc.pxLine = pxLine; mc.pxLabel = pxLabel;
      // Вертикальная ПУНКТИРНАЯ линия начала прогноза — отмечает точку, ОТКУДА строится
      // прогноз: границу реальных баров и жёлтой кривой (позиция ползунка at). Рисуется
      // на всю высоту ценовой области; прячется, когда прогноза нет или он начинается с
      // самого первого бара. К позиции остаётся подпись «прогноз от HH:MM».
      const fsLine = document.createElementNS(NS, 'line');
      fsLine.setAttribute('y1', TITLE + 4); fsLine.setAttribute('y2', TITLE + PRICE_H);
      fsLine.setAttribute('stroke', '#4dd0e1'); fsLine.setAttribute('stroke-width', '1');
      fsLine.setAttribute('stroke-dasharray', '5,4'); fsLine.setAttribute('opacity', '0.9');
      fsLine.setAttribute('visibility', 'hidden');
      mc.foreStart = fsLine;
      const fsLabel = text(0, TITLE + 16, '#4dd0e1', 10, 'middle');
      fsLabel.setAttribute('visibility', 'hidden');
      mc.foreStartLabel = fsLabel;
      // Розовая линия начала ИИ2-прогноза + подпись времени последнего прогона питона:
      // делает наглядным, что розовый путь привязан к прогону, а не к ползунку.
      const fs2Line = document.createElementNS(NS, 'line');
      fs2Line.setAttribute('y1', TITLE + 4); fs2Line.setAttribute('y2', TITLE + PRICE_H);
      fs2Line.setAttribute('stroke', '#ff5ec7'); fs2Line.setAttribute('stroke-width', '1');
      fs2Line.setAttribute('stroke-dasharray', '2,3'); fs2Line.setAttribute('opacity', '0.7');
      fs2Line.setAttribute('visibility', 'hidden');
      mc.fore2Start = fs2Line;
      const fs2Label = text(0, TITLE + 30, '#ff5ec7', 10, 'middle');
      fs2Label.setAttribute('visibility', 'hidden');
      mc.fore2StartLabel = fs2Label;
      // Порядок наложения: линия текущей цены, затем прогноз поверх цены; индикаторы между ними.
      // fore2 (розовый ИИ2) добавляем ДО fore (жёлтый) — розовая линия под жёлтой;
      // конус неопределённости — под розовой линией.
      svg.appendChild(mc.pxLine);
      svg.appendChild(mc.price);
      svg.appendChild(mc.sma);
      svg.appendChild(mc.ema);
      svg.appendChild(mc.foreBand);
      svg.appendChild(mc.fore3); // консенсус — под розовой и жёлтой линиями
      svg.appendChild(mc.fore2Band);
      svg.appendChild(mc.fore2);
      svg.appendChild(mc.fore);
      svg.appendChild(mc.markers);
      // Линия начала прогноза и её подпись — поверх содержимого, чтобы не перекрывались ценой.
      svg.appendChild(mc.foreStart);
      svg.appendChild(mc.foreStartLabel);
      svg.appendChild(mc.fore2Start);
      svg.appendChild(mc.fore2StartLabel);
      // Тултип значения при наведении (отдельный от SVG div-плашка).
      const tip = document.createElement('div');
      tip.style.cssText = 'position:absolute;pointer-events:none;display:none;background:#11151b;' +
        'border:1px solid #2a3039;color:#e8edf4;padding:3px 9px;border-radius:6px;font-size:11px;' +
        'line-height:1.4;z-index:6;white-space:nowrap';
      el.appendChild(tip);
      mc.tip = tip;
      svg.addEventListener('mousemove', ev => onMarketMove(ev, mc, el));
      svg.addEventListener('mouseleave', () => {
        mc.tip.style.display = 'none';
        mc.guide.setAttribute('visibility', 'hidden');
        mc.dot.setAttribute('visibility', 'hidden');
      });
      el._mc = mc;
    }

    // Обновляем атрибуты живых путей + метки цены (SVG не пересоздаётся → не исчезает).
    mc.price.setAttribute('points', pts(ser));
    mc.sma.setAttribute('points', sma.length ? pts(sma) : '');
    mc.ema.setAttribute('points', ema.length ? pts(ema) : '');
    mc.fore.setAttribute('points', foreObj.map(o => o.x.toFixed(1) + ',' + Y(o.v).toFixed(1)).join(' ') || '');
    // Конус жёлтого ИИ-прогноза: полигон между hi и lo, ОБРЕЗАННЫЙ по шкале цены
    // (конус в шкалу не входит — иначе растягивает ось в горизонтальную полосу).
    if (mc.foreBand) {
      const clF = v => Math.max(lo, Math.min(hi, v));
      const bpF = foreLo.length > 1
        ? foreHi.map(o => o.x.toFixed(1) + ',' + Y(clF(o.v)).toFixed(1)).join(' ') + ' ' +
          foreLo.slice().reverse().map(o => o.x.toFixed(1) + ',' + Y(clF(o.v)).toFixed(1)).join(' ')
        : '';
      mc.foreBand.setAttribute('points', bpF);
      mc.foreBand.setAttribute('visibility', bpF ? 'visible' : 'hidden');
    }
    mc.fore2.setAttribute('points', fore2Obj.map(o => o.x.toFixed(1) + ',' + Y(o.v).toFixed(1)).join(' ') || '');
    mc.fore2.setAttribute('visibility', fore2Obj.length ? 'visible' : 'hidden');
    // Консенсус «ИИ + ИИ2» — циановая линия (атрибуты обновляются на месте, как у прочих).
    if (mc.fore3) {
      mc.fore3.setAttribute('points', fore3Obj.map(o => o.x.toFixed(1) + ',' + Y(o.v).toFixed(1)).join(' ') || '');
      mc.fore3.setAttribute('visibility', fore3Obj.length ? 'visible' : 'hidden');
    }
    // Конус неопределённости: полигон между верхней (прямой ход) и нижней
    // (обратный порядок) границами, ОБРЕЗАННЫЙ по шкале цены (конус вне шкалы
    // не растягивает её — рисуем до края). Прячется, если конуса нет (старый прогноз).
    if (mc.fore2Band) {
      const cl = v => Math.max(lo, Math.min(hi, v));
      const bp = fore2Lo.length > 1
        ? fore2Hi.map(o => o.x.toFixed(1) + ',' + Y(cl(o.v)).toFixed(1)).join(' ') + ' ' +
          fore2Lo.slice().reverse().map(o => o.x.toFixed(1) + ',' + Y(cl(o.v)).toFixed(1)).join(' ')
        : '';
      mc.fore2Band.setAttribute('points', bp);
      mc.fore2Band.setAttribute('visibility', bp ? 'visible' : 'hidden');
    }
    // Лева метки цены + сетка по горизонтали.
    const fmtAxis = v => v >= 1000 ? v.toFixed(0) : v.toFixed(2);
    for (let i = 0; i <= 5; i++) {
      const v = lo + (hi - lo) * i / 5, yv = Y(v);
      mc.hGrid[i].setAttribute('y1', yv); mc.hGrid[i].setAttribute('y2', yv);
      const L = mc.yLabel[i];
      L.setAttribute('y', yv + 3); L.textContent = fmtAxis(v);
    }
    // Линия текущей цены: горизонтальная на уровне последнего реального бара. Значение
    // «текущая X ₽» выводится в ПРАВОМ ВЕРХНЕМ углу графика (а не у самого уровня цены),
    // чтобы всегда читалось поверх другого контента.
    const curV = ser.length ? ser[ser.length - 1][1] : null;
    if (mc.pxLine && curV != null && isFinite(curV) && curV >= lo && curV <= hi) {
      const yc = Y(curV);
      mc.pxLine.setAttribute('y1', yc); mc.pxLine.setAttribute('y2', yc);
      mc.pxLine.setAttribute('visibility', 'visible');
      mc.pxLabel.setAttribute('y', mc.TITLE + 2);
      mc.pxLabel.textContent = 'текущая ' + fmtAxis(curV) + ' ₽';
    } else if (mc.pxLine) {
      mc.pxLine.setAttribute('visibility', 'hidden');
      mc.pxLabel.setAttribute('visibility', 'hidden');
    }
    // Вертикальная линия начала прогноза: ставим по foreObj[0] — той же опорной точке, из
    // которой выходит жёлтая кривая (переход реальные бары → прогноз). Без прогноза прячем.
    if (mc.foreStart && foreObj.length) {
      const fsx = foreObj[0].x;
      mc.foreStart.setAttribute('x1', fsx); mc.foreStart.setAttribute('x2', fsx);
      mc.foreStart.setAttribute('visibility', 'visible');
      if (mc.foreStartLabel) {
        mc.foreStartLabel.setAttribute('x', fsx);
        mc.foreStartLabel.textContent = 'прогноз от ' + (foreObj[0].t || '');
        mc.foreStartLabel.setAttribute('visibility', 'visible');
      }
    } else if (mc.foreStart) {
      mc.foreStart.setAttribute('visibility', 'hidden');
      if (mc.foreStartLabel) mc.foreStartLabel.setAttribute('visibility', 'hidden');
    }
    // Розовый маркер начала ИИ2-прогноза: точка привязки пути (ползунок at на странице
    // «ИИ-прогноз», старт прогона на главной). Прячется вместе с линией.
    if (mc.fore2Start) {
      if (fore2Obj.length && fc2.length) {
        const fx2 = X(fc2StartMin);
        mc.fore2Start.setAttribute('x1', fx2); mc.fore2Start.setAttribute('x2', fx2);
        mc.fore2Start.setAttribute('visibility', 'visible');
        if (mc.fore2StartLabel) {
          mc.fore2StartLabel.setAttribute('x', Math.min(Math.max(fx2, XMIN + 34), W - 44));
          mc.fore2StartLabel.textContent = 'ИИ2 от ' + fmtHM(fc2StartMin);
          mc.fore2StartLabel.setAttribute('visibility', 'visible');
        }
      } else {
        mc.fore2Start.setAttribute('visibility', 'hidden');
        if (mc.fore2StartLabel) mc.fore2StartLabel.setAttribute('visibility', 'hidden');
      }
    }
    // Осцилляторы: нормируем каждый ряд в своей панели (панели отсутствуют, если showOsc=false).
    const hoverOsc = [];
    if (showOsc) OCS.forEach((name, k) => {
      const p = mc.osc[name], i = idx[name];
      const y0 = yTop + k * (OSC_H + GAP);
      let lo = Infinity, hi = -Infinity, arr = [];
      if (i != null) {
        bars.forEach(b => {
          const m = toMin(bT(b)), v = b.ind && b.ind[i];
          if (isFinite(m) && v != null && isFinite(v)) { arr.push([X(m), v, bT(b)]); if (v < lo) lo = v; if (v > hi) hi = v; }
        });
      }
      if (arr.length < 2 || lo === Infinity) { p.setAttribute('points', ''); return; }
      if (hi - lo < 1e-12) { lo -= 0.5; hi += 0.5; }
      const YY = v => y0 + OSC_H * (1 - (v - lo) / (hi - lo));
      p.setAttribute('points', arr.map(pt => pt[0].toFixed(1) + ',' + YY(pt[1]).toFixed(1)).join(' '));
      arr.forEach(pt => hoverOsc.push({ x: pt[0], y: YY(pt[1]), t: pt[2].slice(11, 16), v: pt[1], name: name }));
    });
    mc.hoverOsc = showOsc ? hoverOsc : [];
    // Точки стратегии «ИИ-прогноз» на прогнозной кривой остатка дня. Важно: метки
    // показываем по РЕАЛЬНОЙ СДЕЛКЕ, а не по леге позиции (вход/выход), чтобы зелёная
    // «покупка» ВСЕГДА была ниже красной «продажи»:
    //   BUY  → entry = покупка (в дне), exit = продажа выше;
    //   SELL → entry = продажа (в верху), exit = покупка ниже (закрытие шорта).
    // Иначе для шорта «вход» (зелёный, на верху) оказывался выше «выхода» (красный, внизу)
    // и выглядел как убыток — хотя обе кругосветки прибыльны. Инвариант: покупка < продажа.
    mc.markers.textContent = '';
    if (plan && plan.points && plan.points.length) {
      plan.points.forEach(pt => {
        const px = X(toMin(pt.time)), py = Y(pt.price);
        if (!isFinite(px) || !isFinite(py)) return;
        const isBuy = (pt.action === 'BUY' && pt.kind === 'entry') ||
                      (pt.action === 'SELL' && pt.kind === 'exit');
        // source="ai2" — маркер построен по розовому пути ИИ2 (python-ансамбль):
        // цвет заливки прежний (зелёный/красный — направление), но добавляем РОЗОВЫЙ
        // ободок и пометку «ИИ2», чтобы источник точки был виден на графике.
        const isAI2 = pt.source === 'ai2';
        if (isBuy) {
          const c = document.createElementNS(NS, 'circle');
          c.setAttribute('cx', px); c.setAttribute('cy', py); c.setAttribute('r', '4'); c.setAttribute('fill', '#2ecc71');
          if (isAI2) { c.setAttribute('stroke', '#ff5ec7'); c.setAttribute('stroke-width', '2'); }
          mc.markers.appendChild(c);
          const lb = document.createElementNS(NS, 'text');
          lb.setAttribute('x', px + 5); lb.setAttribute('y', py - 5);
          lb.setAttribute('fill', '#2ecc71'); lb.setAttribute('font-size', 10);
          lb.textContent = isAI2 ? 'ИИ2 покупка' : 'покупка';
          mc.markers.appendChild(lb);
        } else {
          const d = document.createElementNS(NS, 'path');
          d.setAttribute('d', 'M ' + px + ' ' + (py - 5) + ' L ' + (px + 5) + ' ' + py +
            ' L ' + px + ' ' + (py + 5) + ' L ' + (px - 5) + ' ' + py + ' Z');
          d.setAttribute('fill', '#e74c3c');
          if (isAI2) { d.setAttribute('stroke', '#ff5ec7'); d.setAttribute('stroke-width', '1.5'); }
          mc.markers.appendChild(d);
          const lb = document.createElementNS(NS, 'text');
          lb.setAttribute('x', px + 7); lb.setAttribute('y', py + 4);
          lb.setAttribute('fill', '#e74c3c'); lb.setAttribute('font-size', 10);
          lb.textContent = isAI2 ? 'ИИ2 продажа' : 'продажа';
          mc.markers.appendChild(lb);
        }
      });
    }
    // Реальные сделки дня (покупка/продажа с ценой и временем): где движок ФАКТИЧЕСКИ
    // вошёл и вышел по тикеру. В отличие от points плана «ИИ-прогноз» (прогнозные точки),
    // это уже совершённые входы/выходы из хранилища закрытых сделок — их и рисуем, чтобы
    // было видно реальное исполнение поверх графика подготовки заявок. Кольцо-ободок
    // отличает покупку/продажу от одиночной точки плана.
    const hoverTrades = [];
    (trades || []).forEach(mk => {
      const min = unixToMskMin(mk.t), px = X(min), py = Y(mk.price);
      if (!isFinite(px) || !isFinite(py)) return;
      const buy = mk.side === 'покупка', col = buy ? '#2ecc71' : '#e74c3c';
      const c = document.createElementNS(NS, 'circle');
      c.setAttribute('cx', px); c.setAttribute('cy', py); c.setAttribute('r', '4.5');
      c.setAttribute('fill', col); c.setAttribute('stroke', '#0e1116'); c.setAttribute('stroke-width', '1.5');
      mc.markers.appendChild(c);
      const lb = document.createElementNS(NS, 'text');
      lb.setAttribute('x', px + 7); lb.setAttribute('y', py + (buy ? -6 : 14));
      lb.setAttribute('fill', col); lb.setAttribute('font-size', 10);
      lb.textContent = unixToMskStr(mk.t) + ' · ' + fmt2(mk.price) + ' ₽';
      mc.markers.appendChild(lb);
      hoverTrades.push({ x: px, y: py, t: unixToMskStr(mk.t, true) + ' ' + mk.side, v: mk.price, isTrade: true, side: mk.side });
    });
    mc.hoverTrades = hoverTrades;
    // Данные для ховера (координаты уже в viewBox-единицах, масштабируются браузером).
    mc.hoverPrice = ser.map(s => ({ x: s[0], y: Y(s[1]), t: s[2].slice(11, 16), v: s[1] }));
    mc.hoverFore = foreObj.map(o => ({ x: o.x, y: Y(o.v), t: o.t, v: o.v, isFore: true }));
  }

  // onMarketMove — показ значения (время · цена, в т.ч. на прогнозе) при наведении на график.
  function onMarketMove(ev, mc, el) {
    if (!mc.svg.getScreenCTM) return;
    const CTM = mc.svg.getScreenCTM();
    if (!CTM) return;
    const sp = mc.svg.createSVGPoint(); sp.x = ev.clientX; sp.y = ev.clientY;
    const p = sp.matrixTransform(CTM.inverse()); // в координаты viewBox
    let best = null, bd = 1e18;
    const consider = list => (list || []).forEach(o => {
      const d = Math.abs(o.x - p.x);
      if (d < bd) { bd = d; best = o; }
    });
    if (p.y < mc.TITLE + mc.PRICE_H) { consider(mc.hoverPrice); consider(mc.hoverFore); consider(mc.hoverTrades); }
    else consider(mc.hoverOsc);
    if (!best) { mc.tip.style.display = 'none'; return; }
    // Текст: время · значение (для прогноза — пометка; для сделки — дата/время + сторона).
    let txt;
    if (best.isTrade) txt = best.t + ' ₽';
    else if (best.name) txt = best.t + ' · ' + best.name + ': ' + best.v.toFixed(2);
    else if (best.isFore) txt = best.t + ' · ' + best.v.toFixed(2) + ' ₽ (прогноз)';
    else txt = best.t + ' · ' + best.v.toFixed(2) + ' ₽';
    // Сначала показываем плашку, потом меряем её размер (при display:none ширина = 0).
    mc.tip.textContent = txt;
    mc.tip.style.display = 'block';
    const r = el.getBoundingClientRect();
    const tw = mc.tip.offsetWidth, th = mc.tip.offsetHeight;
    let lx = ev.clientX - r.left + 14, ly = ev.clientY - r.top - 30;
    if (lx + tw > r.width - 4) lx = ev.clientX - r.left - tw - 14;
    if (ly < 2) ly = ev.clientY - r.top + 14;
    mc.tip.style.left = lx + 'px'; mc.tip.style.top = ly + 'px';
    // Вертикальная линия-прицел + точка на графике.
    mc.guide.setAttribute('x1', best.x); mc.guide.setAttribute('x2', best.x);
    mc.guide.setAttribute('y1', mc.TITLE + 4); mc.guide.setAttribute('y2', mc.H - 6);
    mc.guide.setAttribute('visibility', 'visible');
    mc.dot.setAttribute('cx', best.x); mc.dot.setAttribute('cy', best.y);
    mc.dot.setAttribute('visibility', 'visible');
  }

  global.chartSVG = chartSVG;
  global.indicatorChart = indicatorChart;
  global.marketChart = marketChart;
  global.toMin = toMin;
  global.fmtHM = fmtHM;
  global.aiForecastChart = { svg: chartSVG, indicators: indicatorChart, market: marketChart, toMin, fmtHM };
})(window);
