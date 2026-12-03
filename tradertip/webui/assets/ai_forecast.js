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
  const resizeTargets = new Set();
  let resizeFrame = null;
  global.addEventListener('resize', () => {
    if (resizeFrame != null) global.cancelAnimationFrame(resizeFrame);
    resizeFrame = global.requestAnimationFrame(() => {
      resizeFrame = null;
      for (const el of resizeTargets) {
        if (!el.isConnected) { resizeTargets.delete(el); continue; }
        // Clearing a failed/disabled view must not resurrect its cached graph.
        if (el.clientWidth > 0 && el._mc && el.contains(el._mc.svg) && el._marketArgs) marketChart(...el._marketArgs);
      }
    });
  });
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
  function barTime(b) { return b?.closedAt || b?.bar?.Time || b?.t; }
  function barClose(b) { return (b && b.bar && b.bar.Close != null) ? b.bar.Close : (b ? b.c : 0); }
  const validPrice = v => Number.isFinite(v) && v > 0;
  const validBar = b => Number.isFinite(Date.parse(barTime(b))) && validPrice(barClose(b));
  function observedPricePath(bars, x, y) {
    let previousTime;
    return bars.map(b => {
      const time = toMin(barTime(b));
      const position = x(time).toFixed(1) + ',' + y(barClose(b)).toFixed(1);
      const start = previousTime === undefined || (b.gapBefore && time !== previousTime);
      previousTime = time;
      // A round cap on a zero-length segment keeps an isolated close visible.
      return start ? 'M' + position + 'h0' : 'L' + position;
    }).join(' ');
  }
  function forecastPricePath(points, x, y, dense, breaks) {
    const phases = new Set((breaks || []).map(toMin));
    let previous;
    return points.map(point => {
      const minute = toMin(point.time);
      const position = x(minute).toFixed(1) + ',' + y(point.price).toFixed(1);
      const start = previous === undefined || phases.has(minute) || (dense && minute - previous > 5);
      previous = minute;
      return start ? 'M' + position + 'h0' : 'L' + position;
    }).join(' ');
  }
  const forecastPrices = values => (values || []).filter(f => f && Number.isFinite(Date.parse(f.time)) && validPrice(f.price));
  const forecastInterval = f => validPrice(f.lo) && validPrice(f.hi) && f.lo <= f.hi;
  const marketForecastLines = [['ai', '#ffd54f', 'ИИ-прогноз'], ['ai2', '#ff5ec7', 'ИИ2-прогноз']];
  const alternativeLabels = new Map([
    ['flat_baseline', 'неизменная цена'],
    ['network_uncalibrated', 'сценарий сети без поправки'],
    ['network_one_step', 'ИИ на следующую свечу'],
    ['network_sandbox_candles', 'сценарий на свечах Т-Инвестиций'],
    ['network_archived', 'сценарий архивной модели'],
    ['network_research', 'исследовательский прогноз ИИ'],
    ['price_range_research', 'ИИ-прогноз · диапазон цены'],
  ]);
  function displayForecast(primary, alternative) {
    const points = forecastPrices(primary);
    const label = !points.length && alternativeLabels.get(alternative?.method);
    const comparison = label ? forecastPrices(alternative.points) : [];
    return comparison.length >= 2
      ? {points: comparison, alternative: alternative.method, label, color: alternative.method === 'network_research' ? '#ffd54f' : '#a8b4c5',
        priceRange: alternative.method === 'price_range_research'}
      : {points, alternative: '', label: 'прогноз ИИ', color: '#ffd54f'};
  }
  function oneStepPoint(x, y, price, color) {
    return `<circle data-forecast-target="network_one_step" cx="${x.toFixed(1)}" cy="${y.toFixed(1)}" r="3"
      fill="${color}"><title>Расчёт на следующую свечу · ${fmt2(price)} ₽</title></circle>`;
  }
  // Keep the regular-day view and extend it when actual earlier bars are present.
  // This is a display bound. The exchange calendar controls admission separately.
  function chartStartMinute(bars) {
    let start = 10 * 60;
    for (const bar of bars || []) {
      const time = barTime(bar);
      if (time && Number.isFinite(Date.parse(time))) start = Math.min(start, toMin(time));
    }
    return start;
  }
  function chartEndMinute(start, bars, forecasts, axisThrough) {
    let last = start;
    for (const bar of bars) {
      const time = barTime(bar);
      if (Number.isFinite(Date.parse(time))) last = Math.max(last, toMin(time));
    }
    for (const forecast of forecasts) {
      for (const point of forecast || []) {
        if (Number.isFinite(Date.parse(point.time))) last = Math.max(last, toMin(point.time));
      }
    }
    if (Number.isFinite(axisThrough)) return Math.min(24 * 60, Math.max(start + 1, last, axisThrough));
    return Math.min(24 * 60, Math.max(start + 1, (Math.floor(last / 30) + 1) * 30));
  }
  function axisPrecision(step) {
    return Math.min(6, Math.max(0, Math.ceil(-Math.log10(step))));
  }
  function mskLabel(time) {
    return time && Number.isFinite(Date.parse(time)) ? fmtHM(toMin(time)) : '—';
  }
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
  function ai2AnchorMarkup(points, x, y, min, max, historical = false) {
    return points.map(p => {
      const cx = x(p.m).toFixed(1);
      const clipped = p.lo < min || p.hi > max;
      const label = `${p.t} МСК · ${historical ? 'Архив ИИ2' : 'ИИ2'} ${fmt2(p.v)} ₽ · интервал ${fmt2(p.lo)}–${fmt2(p.hi)} ₽` +
        (clipped ? ' · часть интервала вне шкалы' : '');
      const interval = p.lo <= max && p.hi >= min
        ? `<line x1="${cx}" x2="${cx}" y1="${y(Math.max(min, p.lo)).toFixed(1)}" y2="${y(Math.min(max, p.hi)).toFixed(1)}" stroke="#ff5ec7"/>` : '';
      return `<g data-ai2-anchor=""><title>${esc(label)}</title>${interval}<circle cx="${cx}" cy="${y(p.v).toFixed(1)}" r="4" fill="#ff5ec7"/></g>`;
    }).join('');
  }

  function archivedAI2Range(observation, ticker, day) {
    const row = observation?.publication;
    if (!row || !['pending', 'observed', 'close_unavailable', 'target_close_revision_pending', 'outcome_close_conflict'].includes(observation.state) ||
        row.schema !== 'ai2-sandbox-range-observation-v1' || row.scope !== 'research_only' || row.ticker !== ticker ||
        !Array.isArray(row.scaled) || row.scaled.length !== 2) return null;
    const [from, published, target] = [row.asOf, row.publishedAt, row.targetAt].map(Date.parse);
    const [lo, hi] = row.scaled;
    const minutes = row.rangeMethod === 'evening_m15' ? 15 : 30;
    if (![from, published, target].every(Number.isFinite) || from > published || published >= target ||
        target - from !== minutes * 60000 || !validPrice(lo) || !validPrice(hi) || lo > hi ||
        [from, target].some(ms => unixToMskStr(ms / 1000, true).slice(0, 10) !== day)) return null;
    return {time: row.targetAt, from, lo, hi, minutes, publishedAt: row.publishedAt, morning: row.rangeMethod === 'morning_rolling'};
  }

  function latestAI2RangeObservation(view) {
    if (!view) return null;
    const day = view.dayShown || view.day;
    const regular = archivedAI2Range(view.rangeObservation, view.ticker, day);
    const evening = archivedAI2Range(view.eveningRangeObservation, view.ticker, day);
    return evening && (!regular || evening.from >= regular.from) ? view.eveningRangeObservation : view.rangeObservation;
  }

  function ai2ArchiveMarkup(range, x, y, min, max, width) {
    if (!range) return '';
    const cx = x(toMin(range.time));
    const clampedY = price => y(Math.max(min, Math.min(max, price)));
    const top = clampedY(range.hi), bottom = clampedY(range.lo);
    const placeLeft = cx > width - 80;
    const labelX = cx + (placeLeft ? -7 : 7);
    const labelY = Math.max(y(max) + 12, top - 4);
    const goal = mskLabel(range.time);
    const short = range.minutes === 15;
    const description = short ? 'ИИ2 · вечерний исследовательский диапазон, 15 мин' : range.morning ? 'ИИ2 · ранний диапазон' : 'ИИ2';
    const title = `${description} · ${outcomePrice(range.lo)}–${outcomePrice(range.hi)} ₽ · публикация ${mskLabel(range.publishedAt)}, цель ${goal} МСК` +
      (range.lo < min || range.hi > max ? ' · часть диапазона вне шкалы' : '');
    return `<g data-ai2-range-target="${esc(range.time)}" data-ai2-range-minutes="${range.minutes}" role="img" aria-label="${esc(title)}"><title>${esc(title)}</title>
      <path d="M ${cx-4} ${top} h 8 M ${cx} ${top} V ${bottom} M ${cx-4} ${bottom} h 8" stroke="#ff97db" stroke-width="2" fill="none"/>
      <text x="${labelX}" y="${labelY}" fill="#ff97db" font-size="10" text-anchor="${placeLeft ? 'end' : 'start'}">${short ? 'ИИ2 · 15 мин' : `ИИ2 · ${goal}`}</text></g>`;
  }

  function distinctAI2Range(observation, ticker, day, points) {
    const range = archivedAI2Range(observation, ticker, day);
    return range && (range.minutes === 15 || !points.some(p => Date.parse(p.time) === Date.parse(range.time))) ? range : null;
  }

  function ai2Path(view) {
    return view?.forecast2?.length ? view.forecast2
      : view?.ai2Comparison?.source_issue ? undefined : view?.ai2Comparison?.forecast;
  }

  function chartSVG(bars, points, forecast, ticker, dayStr, forecast2, forecast3, divergence, noBuyPeriods, width = 900, screenedAI2 = false, alternative, rangeObservation, historicalAI2 = false) {
    if (!bars || bars.length < 2) return `<div class="muted">Нет данных за этот день.</div>`;
    const observed = bars.map((bar, index) => ({bar, index})).filter(row => validBar(row.bar));
    if (observed.length < 2) return '<div class="muted">Недостаточно свечей для графика.</div>';
    const priceBars = observed.map(row => row.bar);
    const displayed = displayForecast(forecast, alternative);
    forecast = displayed.points;
    forecast2 = forecastPrices(forecast2);
    forecast3 = forecastPrices(forecast3);
    const archive = distinctAI2Range(rangeObservation, ticker, dayStr, forecast2);
    const W = Math.max(240, Math.round(width)), H = 320, narrow = W < 620;
    const OPEN = Math.min(chartStartMinute(priceBars), archive ? toMin(archive.time) : 1440);
    const CLOSE = chartEndMinute(OPEN, priceBars, [forecast, forecast2, forecast3, archive ? [archive] : []]);
    const clampMs = m => Math.max(OPEN, Math.min(CLOSE, m));
    const x = m => 40 + (clampMs(m) - OPEN) / (CLOSE - OPEN) * (W - 70);
    let minC = barClose(priceBars[0]), maxC = minC;
    const grow = v => { minC = Math.min(minC, v); maxC = Math.max(maxC, v); };
    priceBars.forEach(b => grow(barClose(b)));
    forecast.forEach(f => {
      grow(f.price);
      if (displayed.priceRange && forecastInterval(f)) { grow(f.lo); grow(f.hi); }
    });
    // Конус (lo/hi) в шкалу НЕ входит: бывает шире хода в разы — шкала стянулась
    // бы в горизонтальную полосу. Полоса рисуется с обрезкой по краям шкалы.
    forecast2.forEach(f => grow(f.price));
    // Консенсус — выпуклая комбинация двух линий, в их шкалу попадает сам; grow на
    // случай крайних весов/интерполяции не мешает.
    (forecast3 || []).forEach(f => grow(f.price));
    for (const point of points || []) {
      for (const price of [point.bar?.Close, point.exit_price, ...(point.take_profits || []).map(p => p.price)]) {
        if (Number.isFinite(price) && price > 0) grow(price);
      }
    }
    if (maxC - minC < 1e-9) maxC = minC + 1;
    const pad = (maxC - minC) * 0.12; minC -= pad; maxC += pad;
    const y = v => H - 30 - (v - minC) / (maxC - minC) * (H - 60);

    const real = priceBars.map(b => ({ m: toMin(barTime(b)), v: barClose(b) }));
    // Прогноз: жёлтая линия продолжается от последней реальной цены (без разрыва).
    let fcPts = (forecast || []).map(f => ({ m: toMin(f.time), v: f.price }));
    const fcLo = forecast.filter(forecastInterval).map(f => ({ m: toMin(f.time), v: f.lo }));
    const fcHi = forecast.filter(forecastInterval).map(f => ({ m: toMin(f.time), v: f.hi }));
    if (!displayed.alternative && real.length && fcPts.length) {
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
    const fc2Lo = fc2raw.filter(f => forecastInterval(f) && inDay(f)).map(f => ({ m: toMin(f.time), v: f.lo }));
    const fc2Hi = fc2raw.filter(f => forecastInterval(f) && inDay(f)).map(f => ({ m: toMin(f.time), v: f.hi }));
    let fc2Pts = fc2raw.filter(inDay).map(f => ({ m: toMin(f.time), v: f.price }));
    if (!screenedAI2 && real.length && fc2Pts.length) {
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
    const markerLabel = (px, py, color, text, size = 10) => {
      const alignLeft = px + text.length * size * .75 + 10 > W;
      const lx = px + (alignLeft ? -6 : 6), ly = Math.max(12, Math.min(H - 7, py));
      return `<text x="${lx.toFixed(1)}" y="${ly.toFixed(1)}" fill="${color}" font-size="${size}" text-anchor="${alignLeft ? "end" : "start"}">${esc(text)}</text>`;
    };

    let s = `<svg viewBox="0 0 ${W} ${H}" style="background:#0e1116;border-radius:8px;max-width:100%;height:auto">`;
    (noBuyPeriods || []).filter(p => p.kind === 'retrospective_label').forEach(p => {
      const left = x(toMin(p.from)), right = x(toMin(p.through));
      s += `<rect x="${left}" y="30" width="${Math.max(2,right-left)}" height="${H-60}" fill="#f59e0b" opacity="0.12"><title>${esc(p.reason)} · известно после ${esc(p.known_at)}</title></rect>`;
    });
    // Легенда и название сверху.
    const title = `${esc(ticker)} · ${esc(dayStr)}`;
    s += `<text x="${W/2}" y="18" fill="#aab8ca" font-size="11" text-anchor="middle">${title}` + (narrow ? `</text>` : ` · ` +
       `<tspan fill="#4da3ff">реальная цена</tspan>` + (fcPts.length ? ` · <tspan fill="${displayed.color}">${displayed.label}</tspan>` : ``) + ` · ` +
       `<tspan fill="#2ecc71">вход</tspan> → <tspan fill="#e74c3c">выход</tspan> · ` +
       `<tspan fill="#ff9800">продажа</tspan> (точки разметки)` +
       (fc2Pts.length ? ` · <tspan fill="#ff5ec7">${historicalAI2 ? 'архив ИИ2' : 'прогноз ИИ2'}</tspan>` : ``) +
       (fc3Pts.length ? ` · <tspan fill="#4dd0e1">консенсус</tspan>` + (divergence ? ` (расх. ${Number(divergence).toFixed(2)}%)` : ``) : ``) + `</text>`);
    // The axis follows the observed data and the available forecast.
    const xTicks = narrow ? 4 : 6;
    for (let i = 0; i <= xTicks; i++) {
      const m = OPEN + (CLOSE - OPEN) * i / xTicks, xv = x(m);
      s += `<line x1="${xv.toFixed(1)}" y1="${y(minC).toFixed(1)}" x2="${xv.toFixed(1)}" y2="${H-34}" stroke="#1c2026"/>` +
         `<text x="${xv.toFixed(1)}" y="${H-20}" fill="#8b93a3" font-size="10" text-anchor="middle">${fmtHM(m)}</text>`;
    }
    const ticks = 5;
    const precision = axisPrecision((maxC - minC) / ticks);
    for (let i = 0; i <= ticks; i++) {
      const v = minC + (maxC - minC) * i / ticks, yv = y(v);
      s += `<line x1="40" y1="${yv.toFixed(1)}" x2="${W-30}" y2="${yv.toFixed(1)}" stroke="#23282f"/>` +
         `<text x="36" y="${(yv+3).toFixed(1)}" fill="#8b93a3" font-size="10" text-anchor="end">${v.toFixed(precision)}</text>`;
    }
    // Граница «сейчас — прогноз»: вертикальный пунктир на последнем реальном баре.
    const lastM = real.length ? x(real[real.length - 1].m) : null;
    if (!displayed.alternative && real.length && forecast.length) {
      s += `<line x1="${lastM.toFixed(1)}" y1="${y(minC).toFixed(1)}" x2="${lastM.toFixed(1)}" y2="${H-34}" ` +
         `stroke="#555d6a" stroke-width="1" stroke-dasharray="3,3" opacity="0.8"/>`;
    }
    // Прогноз ИИ — конус аналогов (обрезан по шкале) и жёлтая линия (поверх реальной).
    if (fcLo.length > 1 && fcLo.length === fcHi.length) {
      const clY = v => Math.max(minC, Math.min(maxC, v));
      const fill = displayed.priceRange ? '#72dfc5' : '#ffd54f';
      const opacity = displayed.priceRange ? '0.20' : '0.07';
      const outline = displayed.priceRange ? ' stroke="#72dfc5" stroke-opacity="0.65" stroke-width="1" data-price-range' : ' stroke="none"';
      s += `<polygon fill="${fill}" fill-opacity="${opacity}"${outline} points="${pts(fcHi.map(p => ({ m: p.m, v: clY(p.v) })))} ${pts(fcLo.slice().reverse().map(p => ({ m: p.m, v: clY(p.v) })))}"><title>${displayed.label}</title></polygon>`;
    }
    if (!displayed.priceRange && fcPts.length >= 1) {
      const style = displayed.alternative ? ` data-forecast-alternative="${displayed.alternative}" stroke-dasharray="5,4"` : '';
      s += `<polyline points="${pts(fcPts)}" fill="none" stroke="${displayed.color}" stroke-width="1.6" opacity="0.95"${style}><title>${displayed.label}</title></polyline>`;
      if (displayed.alternative === 'network_one_step') {
        const target = fcPts[fcPts.length - 1];
        s += oneStepPoint(x(target.m), y(target.v), target.v, displayed.color);
      }
    }
    // Прогноз ИИ2 (python-ансамбль) — конус (обрезан по шкале) и розовая линия поверх.
    if (!screenedAI2 && fc2Lo.length > 1 && fc2Lo.length === fc2Hi.length) {
      const cl = v => Math.max(minC, Math.min(maxC, v));
      const band = pts(fc2Hi.map(p => ({ m: p.m, v: cl(p.v) }))) + " " + pts(fc2Lo.slice().reverse().map(p => ({ m: p.m, v: cl(p.v) })));
      s += `<polygon fill="#ff5ec7" fill-opacity="0.09" stroke="none" points="${band}"/>`;
    }
    if (screenedAI2) {
      s += ai2AnchorMarkup(fc2raw.filter(f => forecastInterval(f) && inDay(f)).map(f => ({m: toMin(f.time), t: mskLabel(f.time), v: f.price, lo: f.lo, hi: f.hi})), x, y, minC, maxC, historicalAI2);
    } else if (fc2Pts.length >= 1) {
      s += `<polyline points="${pts(fc2Pts)}" fill="none" stroke="#ff5ec7" stroke-width="1.5" stroke-dasharray="5,4" opacity="0.9"/>`;
    }
    s += ai2ArchiveMarkup(archive, x, y, minC, maxC, W);
    // Консенсус «ИИ + ИИ2» — циановая сплошная линия (агрегат двух прогнозов; рисуем
    // под жёлтой и розовой, чтобы исходные линии оставались читаемыми).
    if (fc3Pts.length >= 1) {
      s += `<polyline points="${pts(fc3Pts)}" fill="none" stroke="#4dd0e1" stroke-width="1.8" opacity="0.85"/>`;
    }
    // Реальная цена — синяя линия.
    s += `<path data-observed-price d="${observedPricePath(priceBars, x, y)}" fill="none" stroke="#4da3ff" stroke-width="1.5" stroke-linecap="round"/>`;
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
           markerLabel(xp, y(p.bar.Close)-5, "#2ecc71", "вход");
        if (p.exit_time) {
          const ex = x(toMin(p.exit_time)), x1 = ex, y1 = y(p.exit_price);
          if (ex >= xp) {
            const x0 = xp, y0 = y(p.bar.Close);
            s += `<line x1="${x0.toFixed(1)}" y1="${y0.toFixed(1)}" x2="${x1.toFixed(1)}" y2="${y1.toFixed(1)}" stroke="#e74c3c" stroke-width="1.2" stroke-dasharray="4,3" opacity="0.8"/>`;
            s += `<path d="M ${x1.toFixed(1)} ${(y1-5).toFixed(1)} L ${(x1+5).toFixed(1)} ${y1.toFixed(1)} L ${x1.toFixed(1)} ${(y1+5).toFixed(1)} L ${(x1-5).toFixed(1)} ${y1.toFixed(1)} Z" fill="#e74c3c"/>` +
               markerLabel(x1, y1+4, "#e74c3c", "выход");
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
             markerLabel(tx, ty+3, "#e74c3c", `${fmtHM(toMin(tp.time))} · ${fmt2(tp.price)}`, 9);
        });
      } else if (p.Target === -1) {
        s += `<circle cx="${xp.toFixed(1)}" cy="${y(p.bar.Close).toFixed(1)}" r="4" fill="#ff9800"/>` +
           markerLabel(xp, y(p.bar.Close)+12, "#ff9800", "продажа");
      }
    });
    // Невидимые точки-цели на каждом реальном баре — наведение показывает цену/время.
    observed.forEach(({bar: b, index: i}) => {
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
    const OPEN = chartStartMinute(bars), CLOSE = 24 * 60;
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
    if (!el) return;
    bars = (bars || []).filter(validBar);
    if (bars.length < 2) {
      el.textContent = 'Недостаточно свечей для графика.';
      el.style.removeProperty('aspect-ratio');
      delete el._mc;
      delete el._marketArgs;
      resizeTargets.delete(el);
      return;
    }
    const NS = 'http://www.w3.org/2000/svg';
    const W = Math.max(240, Math.round(el.clientWidth || 900)), TITLE = 38, OSC_H = 46, GAP = 14;
    // opts.osc — показывать ли нижние панели осцилляторов (RSI/MACD/Stoch/MFI) в зелёном.
    // На странице «ИИ-прогноз» передают {osc:false}, чтобы график был только цена + прогноз.
    opts = opts || {};
    const showOsc = opts.osc !== false;
    const screenedAI2 = opts.screenedAI2 === true;
    const primary = forecast;
    const displayed = displayForecast(primary, opts.forecastAlternative);
    forecast = displayed.points;
    const forecast2 = forecastPrices(opts.forecast2);
    const forecast3 = forecastPrices(opts.forecast3);
    const marketPaths = [forecastPrices(opts.marketResearchPath), forecastPrices(opts.marketAI2Path)];
    const marketLabels = marketForecastLines.map(([key, , label]) =>
      key === 'ai2' && opts.historicalScenario ? 'Исторический сценарий M15' : label);
    const archive = distinctAI2Range(opts.rangeObservation, ticker, day, forecast2);
    const planPoints = forecastPrices(plan?.points);
    const OPEN = Math.min(chartStartMinute(bars), archive ? toMin(archive.time) : 1440);
    const CLOSE = chartEndMinute(OPEN, bars, [forecast, forecast2, forecast3, ...marketPaths, archive ? [archive] : []], opts.axisThrough);
    // Индексы индикаторов по именам (ряд из барной записи ind/indN).
    const idx = {};
    (indN && indN.length ? indN : (bars[0] && bars[0].indN) || []).forEach((n, i) => idx[n] = i);
    const ival = (b, name) => { const i = idx[name]; return i == null ? null : (b.ind && b.ind[i]); };
    const OCS = showOsc ? ['RSI14', 'MACD-hist', 'Stoch14', 'MFI14'].filter(name => {
      const i = idx[name];
      if (i == null) return false;
      let points = 0;
      for (const bar of bars) {
        if (Number.isFinite(bar.ind?.[i]) && ++points === 2) return true;
      }
      return false;
    }) : [];
    const oscKey = OCS.join(',');
    // Match the actual canvas width so labels remain readable on phones.
    const PRICE_H = showOsc || W < 600 ? 300 : 540;
    const H = TITLE + PRICE_H + (OCS.length ? OCS.length * (OSC_H + GAP) : 18);
    el.style.aspectRatio = W + '/' + H;
    el._marketArgs = [el, ticker, day, bars, indN, primary, plan, trades, opts];
    resizeTargets.add(el);
    const XMIN = 56, XW = W - 18 - XMIN; // область оси X 56..W-18 (слева — метки цены)
    const clamp = m => Math.max(OPEN, Math.min(CLOSE, m));
    const X = m => XMIN + (clamp(m) - OPEN) / (CLOSE - OPEN) * XW;


    // Масштаб цены строится по close + SMA20 + EMA9 (все в единицах цены).
    let lo = Infinity, hi = -Infinity;
    const ser = [], sma = [], ema = [];
    bars.forEach(b => {
      const m = toMin(barTime(b)), v = barClose(b);
      ser.push([X(m), v, barTime(b)]);
      lo = Math.min(lo, v);
      hi = Math.max(hi, v);
      // Stock price averages are positive. Zero is a missing/warmup value in
      // legacy recordings and must not pull the price axis down to zero.
      const s = ival(b, 'SMA20'); if (Number.isFinite(s) && s > 0) { sma.push([X(m), s]); if (s < lo) lo = s; if (s > hi) hi = s; }
      const e = ival(b, 'EMA9');  if (Number.isFinite(e) && e > 0) { ema.push([X(m), e]); if (e < lo) lo = e; if (e > hi) hi = e; }
    });
    if (ser.length < 2) return;
    const Y = v => TITLE + 4 + (PRICE_H - 8) * (1 - (v - lo) / (hi - lo));
    const pts = arr => arr.map(p => p[0].toFixed(1) + ',' + Y(p[1]).toFixed(1)).join(' ');
    // Прогноз: точки с временем (для ховера) и ценой (+ конус аналогов lo/hi —
    // честный разброс «похожих дней»; в шкалу НЕ входит, рисуется с обрезкой).
    const foreObj = forecast.map(f => ({ x: X(toMin(f.time)), v: f.price, t: mskLabel(f.time), low: f.lo, high: f.hi }));
    const foreLo = forecast.filter(forecastInterval).map(f => ({ x: X(toMin(f.time)), v: f.lo }));
    const foreHi = forecast.filter(forecastInterval).map(f => ({ x: X(toMin(f.time)), v: f.hi }));
    // The server returns an as-of forecast. Keep its original times and prices;
    // moving the slider never moves a forecast from the future into the past.
    const fc2 = (forecast2 || []);
    const fore2Obj = [], fore2Lo = [], fore2Hi = [], fore2Anchors = [];
    let fc2StartMin = 0;
    if (fc2.length) {
      fc2StartMin = toMin(fc2[0].time);
      let prevM2 = -1;
      for (const f of fc2) {
        const m2 = toMin(f.time);
        if (m2 > CLOSE || (prevM2 >= 0 && m2 < prevM2)) break; // за полночь — день кончился (заворот в утро)
        prevM2 = m2;
        fore2Obj.push({ x: X(m2), v: f.price });
        if (forecastInterval(f)) {
          if (screenedAI2) {
            fore2Anchors.push({m: X(m2), t: mskLabel(f.time), v: f.price, lo: f.lo, hi: f.hi});
          } else {
            fore2Lo.push({ x: X(m2), v: f.lo });
            fore2Hi.push({ x: X(m2), v: f.hi });
          }
        }
      }
      if (!screenedAI2 && fore2Obj.length && ser.length) {
        let lr2 = ser[0];
        for (let i = 1; i < ser.length; i++) { if (ser[i][0] <= fore2Obj[0].x) lr2 = ser[i]; else break; }
        if (Math.abs(fore2Obj[0].x - lr2[0]) > 0.5) {
          fore2Obj.unshift({ x: lr2[0], v: lr2[1] });
          if (fore2Lo.length) { fore2Lo.unshift({ x: lr2[0], v: lr2[1] }); fore2Hi.unshift({ x: lr2[0], v: lr2[1] }); }
        }
      }
    }
    fore2Obj.forEach(o => { if (isFinite(o.v)) { if (o.v < lo) lo = o.v; if (o.v > hi) hi = o.v; } });
    // Consensus uses the same original timestamps and prices as its sources.
    const fc3 = (forecast3 || []);
    const fore3Obj = [];
    if (fc3.length) {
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
    if (!displayed.alternative && foreObj.length && ser.length) {
      let lr = ser[0];
      for (let i = 1; i < ser.length; i++) { if (ser[i][0] <= foreObj[0].x) lr = ser[i]; else break; }
      if (Math.abs(foreObj[0].x - lr[0]) > 0.5) {
        foreObj.unshift({ x: lr[0], v: lr[1], t: mskLabel(lr[2]) });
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
    for (const path of marketPaths) for (const point of path) {
      lo = Math.min(lo, point.price);
      hi = Math.max(hi, point.price);
    }
    if (displayed.priceRange) forecast.filter(forecastInterval).forEach(f => { lo = Math.min(lo, f.lo); hi = Math.max(hi, f.hi); });
    planPoints.forEach(pt => { lo = Math.min(lo, pt.price); hi = Math.max(hi, pt.price); });
    const pad = Math.max((hi - lo) * 0.06, hi * 1e-8);
    lo = Math.max(0, lo - pad);
    hi += pad;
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
    if (!mc || mc.day !== day || mc.OPEN !== OPEN || mc.CLOSE !== CLOSE || mc.ticker !== ticker || mc.W !== W || mc.H !== H || mc.oscKey !== oscKey || !el.contains(mc.svg)) {
      el.innerHTML = '';
      el.style.position = 'relative';
      const svg = document.createElementNS(NS, 'svg');
      svg.setAttribute('viewBox', '0 0 ' + W + ' ' + H);
      svg.style.cssText = 'background:#0e1116';
      el.appendChild(svg);
      const pl = () => document.createElementNS(NS, 'polyline');
      const poly = (p, color, width) => { p.setAttribute('fill', 'none'); p.setAttribute('stroke', color); p.setAttribute('stroke-width', width); return p; };
      const marketLines = marketForecastLines.map(([key, color]) => {
        const line = poly(document.createElementNS(NS, 'path'), color, 1.7);
        line.setAttribute('data-market-forecast', key);
        line.setAttribute('stroke-linecap', 'round');
        const title = document.createElementNS(NS, 'title');
        line.appendChild(title);
        return line;
      });
      const price = poly(document.createElementNS(NS, 'path'), '#4da3ff', 1.5);
      price.setAttribute('data-observed-price', '');
      price.setAttribute('stroke-linecap', 'round');
      const text = (x, y, fill, size, anchor, cls) => {
        const t = document.createElementNS(NS, 'text');
        t.setAttribute('x', x); t.setAttribute('y', y); t.setAttribute('fill', fill);
        t.setAttribute('font-size', size); t.setAttribute('text-anchor', anchor);
        if (cls) t.setAttribute('class', cls);
        return t;
      };
      mc = { ticker: ticker, day: day, svg: svg, W: W, XMIN: XMIN, XW: XW, OPEN: OPEN, CLOSE: CLOSE,
             TITLE: TITLE, PRICE_H: PRICE_H, H: H, yTop: yTop,
             price, sma: poly(pl(), '#ff9800', 1.1),
             ema: poly(pl(), '#2ecc71', 1.1), fore: poly(pl(), '#ffd54f', 1.6),
             forePoint: document.createElementNS(NS, 'g'),
             foreBand: (() => { const p = document.createElementNS(NS, 'polygon'); p.setAttribute('fill', '#ffd54f'); p.setAttribute('fill-opacity', '0.07'); p.setAttribute('stroke', 'none'); return p; })(),
             fore2: (() => { const p = poly(pl(), '#ff5ec7', 1.5); p.setAttribute('stroke-dasharray', '5,4'); return p; })(),
             fore2Anchors: document.createElementNS(NS, 'g'),
             fore2Band: (() => { const p = document.createElementNS(NS, 'polygon'); p.setAttribute('fill', '#ff5ec7'); p.setAttribute('fill-opacity', '0.09'); p.setAttribute('stroke', 'none'); return p; })(),
             fore3: poly(pl(), '#4dd0e1', 1.8),
             marketLines, oscKey, osc: {}, yLabel: [], hGrid: [], guide: null, dot: null, tip: null,
             markers: document.createElementNS(NS, 'g') };
      // Заголовок.
      const title = text(W / 2, 14, '#8b93a3', 11, 'middle');
      title.textContent = ticker + ' · ' + day + (W < 600 ? '' : '  —  цена · SMA20 · EMA9 → прогноз');
      svg.appendChild(title);
      if (title.getComputedTextLength() > W - 12) {
        title.setAttribute('textLength', W - 12);
        title.setAttribute('lengthAdjust', 'spacingAndGlyphs');
      }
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
        const lb = text(xv, TITLE + PRICE_H + 8, '#8b93a3', 10, i === xticks ? 'end' : 'middle');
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
      const selectionLine = document.createElementNS(NS, 'line');
      selectionLine.setAttribute('y1', TITLE + 4);
      selectionLine.setAttribute('y2', TITLE + PRICE_H);
      selectionLine.setAttribute('stroke', '#e8edf4');
      selectionLine.setAttribute('stroke-dasharray', '2,3');
      selectionLine.setAttribute('visibility', 'hidden');
      selectionLine.setAttribute('data-forecast-selection', '');
      mc.selectionLine = selectionLine;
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
      for (const line of mc.marketLines) svg.appendChild(line);
      svg.appendChild(mc.fore3); // консенсус — под розовой и жёлтой линиями
      svg.appendChild(mc.fore2Band);
      svg.appendChild(mc.fore2);
      svg.appendChild(mc.fore2Anchors);
      svg.appendChild(mc.fore);
      svg.appendChild(mc.forePoint);
      svg.appendChild(mc.markers);
      // Линия начала прогноза и её подпись — поверх содержимого, чтобы не перекрывались ценой.
      svg.appendChild(mc.foreStart);
      svg.appendChild(mc.foreStartLabel);
      svg.appendChild(mc.fore2Start);
      svg.appendChild(mc.fore2StartLabel);
      svg.appendChild(mc.selectionLine);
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
    mc.price.setAttribute('d', observedPricePath(bars, X, Y));
    mc.sma.setAttribute('points', sma.length ? pts(sma) : '');
    mc.ema.setAttribute('points', ema.length ? pts(ema) : '');
    mc.fore.setAttribute('points', displayed.priceRange ? '' : foreObj.map(o => o.x.toFixed(1) + ',' + Y(o.v).toFixed(1)).join(' '));
    mc.fore.setAttribute('stroke', displayed.color);
    const target = foreObj[foreObj.length - 1];
    mc.forePoint.innerHTML = displayed.alternative === 'network_one_step' && target
      ? oneStepPoint(target.x, Y(target.v), target.v, displayed.color) : '';
    if (displayed.alternative && !displayed.priceRange) {
      mc.fore.setAttribute('stroke-dasharray', '5,4');
      mc.fore.setAttribute('data-forecast-alternative', displayed.alternative);
    } else {
      mc.fore.removeAttribute('stroke-dasharray');
      mc.fore.removeAttribute('data-forecast-alternative');
    }
    // Конус жёлтого ИИ-прогноза: полигон между hi и lo, ОБРЕЗАННЫЙ по шкале цены
    // (конус в шкалу не входит — иначе растягивает ось в горизонтальную полосу).
    if (mc.foreBand) {
      mc.foreBand.setAttribute('fill', displayed.priceRange ? '#72dfc5' : '#ffd54f');
      mc.foreBand.setAttribute('fill-opacity', displayed.priceRange ? '0.20' : '0.07');
      mc.foreBand.setAttribute('stroke', displayed.priceRange ? '#72dfc5' : 'none');
      mc.foreBand.setAttribute('stroke-opacity', '0.65');
      mc.foreBand.setAttribute('stroke-width', '1');
      mc.foreBand.toggleAttribute('data-price-range', !!displayed.priceRange);
      if (displayed.priceRange) mc.foreBand.setAttribute('aria-label', displayed.label);
      else mc.foreBand.removeAttribute('aria-label');
      const clF = v => Math.max(lo, Math.min(hi, v));
      const bpF = foreLo.length > 1
        ? foreHi.map(o => o.x.toFixed(1) + ',' + Y(clF(o.v)).toFixed(1)).join(' ') + ' ' +
          foreLo.slice().reverse().map(o => o.x.toFixed(1) + ',' + Y(clF(o.v)).toFixed(1)).join(' ')
        : '';
      mc.foreBand.setAttribute('points', bpF);
      mc.foreBand.setAttribute('visibility', bpF ? 'visible' : 'hidden');
    }
    mc.fore2.setAttribute('points', screenedAI2 ? '' : fore2Obj.map(o => o.x.toFixed(1) + ',' + Y(o.v).toFixed(1)).join(' '));
    mc.fore2.setAttribute('visibility', !screenedAI2 && fore2Obj.length ? 'visible' : 'hidden');
    mc.fore2Anchors.innerHTML = ai2AnchorMarkup(fore2Anchors, x => x, Y, lo, hi, opts.historicalAI2) + ai2ArchiveMarkup(archive, X, Y, lo, hi, W);
    for (const [index, line] of mc.marketLines.entries()) {
      const path = marketPaths[index];
      line.firstElementChild.textContent = marketLabels[index];
      line.setAttribute('d', forecastPricePath(path, X, Y, opts.denseForecast, opts.forecastBreaks));
      if (path.length) {
        line.setAttribute('data-forecast-start', path[0].time);
        line.setAttribute('data-forecast-end', path[path.length - 1].time);
      } else {
        line.removeAttribute('data-forecast-start');
        line.removeAttribute('data-forecast-end');
      }
      line.setAttribute('visibility', path.length >= 2 ? 'visible' : 'hidden');
    }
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
    const pricePrecision = Math.max(2, axisPrecision((hi - lo) / 5));
    const fmtAxis = v => v.toFixed(pricePrecision);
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
      mc.pxLabel.setAttribute('y', mc.TITLE - 6);
      mc.pxLabel.setAttribute('visibility', 'visible');
      mc.pxLabel.textContent = 'последняя ' + fmtAxis(curV) + ' ₽';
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
        mc.foreStartLabel.setAttribute('text-anchor', fsx > W / 2 ? 'end' : 'start');
        mc.foreStartLabel.setAttribute('x', fsx);
        mc.foreStartLabel.textContent = (displayed.priceRange ? 'ИИ-прогноз от ' : displayed.alternative ? 'ориентир от ' : 'прогноз от ') + (foreObj[0].t || '');
        mc.foreStartLabel.setAttribute('visibility', 'visible');
      }
    } else if (mc.foreStart) {
      mc.foreStart.setAttribute('visibility', 'hidden');
      if (mc.foreStartLabel) mc.foreStartLabel.setAttribute('visibility', 'hidden');
    }
    const selected = Number.isFinite(opts.selectedMinute);
    mc.selectionLine.setAttribute('visibility', selected ? 'visible' : 'hidden');
    if (selected) {
      const x = X(opts.selectedMinute);
      mc.selectionLine.setAttribute('x1', x);
      mc.selectionLine.setAttribute('x2', x);
      mc.selectionLine.setAttribute('data-forecast-selection', fmtHM(opts.selectedMinute));
    }
    // Розовый маркер начала ИИ2-прогноза: точка привязки пути (ползунок at на странице
    // «ИИ-прогноз», старт прогона на главной). Прячется вместе с линией.
    if (mc.fore2Start) {
      if (!screenedAI2 && fore2Obj.length && fc2.length) {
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
          const m = toMin(barTime(b)), v = b.ind && b.ind[i];
          if (isFinite(m) && v != null && isFinite(v)) { arr.push([X(m), v, barTime(b)]); if (v < lo) lo = v; if (v > hi) hi = v; }
        });
      }
      if (arr.length < 2 || lo === Infinity) { p.setAttribute('points', ''); return; }
      if (hi - lo < 1e-12) { lo -= 0.5; hi += 0.5; }
      const YY = v => y0 + OSC_H * (1 - (v - lo) / (hi - lo));
      p.setAttribute('points', arr.map(pt => pt[0].toFixed(1) + ',' + YY(pt[1]).toFixed(1)).join(' '));
      arr.forEach(pt => hoverOsc.push({ x: pt[0], y: YY(pt[1]), t: mskLabel(pt[2]), v: pt[1], name: name }));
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
    function markLabel(px, py, color, caption) {
      const label = document.createElementNS(NS, 'text');
      const left = px > W / 2;
      label.setAttribute('text-anchor', left ? 'end' : 'start');
      label.setAttribute('x', px + (left ? -7 : 7));
      label.setAttribute('y', Math.max(TITLE + 46, Math.min(TITLE + PRICE_H - 2, py)));
      label.setAttribute('fill', color);
      label.setAttribute('font-size', 10);
      label.textContent = caption;
      mc.markers.appendChild(label);
    }
    if (planPoints.length) {
      planPoints.forEach(pt => {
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
          markLabel(px, py - 5, '#2ecc71', isAI2 ? 'ИИ2 · план покупки' : 'план покупки');
        } else {
          const d = document.createElementNS(NS, 'path');
          d.setAttribute('d', 'M ' + px + ' ' + (py - 5) + ' L ' + (px + 5) + ' ' + py +
            ' L ' + px + ' ' + (py + 5) + ' L ' + (px - 5) + ' ' + py + ' Z');
          d.setAttribute('fill', '#e74c3c');
          if (isAI2) { d.setAttribute('stroke', '#ff5ec7'); d.setAttribute('stroke-width', '1.5'); }
          mc.markers.appendChild(d);
          markLabel(px, py + 4, '#e74c3c', isAI2 ? 'ИИ2 · план продажи' : 'план продажи');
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
      markLabel(px, py + (buy ? -6 : 14), col, unixToMskStr(mk.t) + ' · ' + fmt2(mk.price) + ' ₽');
      hoverTrades.push({ x: px, y: py, t: unixToMskStr(mk.t, true) + ' ' + mk.side, v: mk.price, isTrade: true, side: mk.side });
    });
    mc.hoverTrades = hoverTrades;
    // Данные для ховера (координаты уже в viewBox-единицах, масштабируются браузером).
    mc.hoverPrice = ser.map(s => ({ x: s[0], y: Y(s[1]), t: mskLabel(s[2]), v: s[1] }));
    const closeByTime = new Map((opts.rangeChecks || []).filter(check => check.status === 'observed')
      .map(check => [check.time, check.actual]));
    mc.hoverFore = foreObj.filter((_, i) => !displayed.priceRange || i > 0).map(o => {
      const range = displayed.priceRange && forecastInterval({lo: o.low, hi: o.high}) ? [o.low, o.high] : null;
      return { x: o.x, y: Y(o.v), t: o.t, v: o.v, isFore: true, forecastLabel: displayed.label,
        range, rangeY: range ? [Y(o.high), Y(o.low)] : null, actual: closeByTime.get(o.t) };
    });
    mc.hoverFore.push(...fore2Anchors.map(o => ({ x: o.m, y: Y(o.v), t: o.t + ' · ИИ2', v: o.v, isFore: true })));
    mc.hoverMarket = marketPaths.flatMap((path, index) => path.slice(1).map(point => ({
      x: X(toMin(point.time)), y: Y(point.price), t: mskLabel(point.time), v: point.price,
      isFore: true, forecastLabel: marketLabels[index]
    })));
  }

  // onMarketMove — показ значения (время · цена, в т.ч. на прогнозе) при наведении на график.
  function onMarketMove(ev, mc, el) {
    if (!mc.svg.getScreenCTM) return;
    const CTM = mc.svg.getScreenCTM();
    if (!CTM) return;
    const sp = mc.svg.createSVGPoint(); sp.x = ev.clientX; sp.y = ev.clientY;
    const p = sp.matrixTransform(CTM.inverse()); // в координаты viewBox
    let best = null, bd = 1e18;
    const consider = (list, includeHeight = false) => (list || []).forEach(o => {
      const d = includeHeight ? Math.hypot(o.x - p.x, o.y - p.y) : Math.abs(o.x - p.x);
      if (d < bd) { bd = d; best = o; }
    });
    if (p.y < mc.TITLE + mc.PRICE_H) {
      // On a full day several points can share a screen pixel. Inside the
      // shaded interval, prefer its tooltip to a nearby price candle.
      const padX = 4 / Math.abs(CTM.a), padY = 4 / Math.abs(CTM.d);
      consider(mc.hoverMarket.filter(o => Math.abs(o.x - p.x) <= padX && Math.abs(o.y - p.y) <= padY), true);
      if (!best) consider(mc.hoverFore.filter(o => o.rangeY && Math.abs(o.x - p.x) <= padX &&
        p.y >= o.rangeY[0] - padY && p.y <= o.rangeY[1] + padY));
      if (!best) { consider(mc.hoverPrice); consider(mc.hoverFore); consider(mc.hoverMarket); consider(mc.hoverTrades); }
    } else consider(mc.hoverOsc);
    if (!best) { mc.tip.style.display = 'none'; return; }
    // Текст: время · значение (для прогноза — пометка; для сделки — дата/время + сторона).
    let txt;
    if (best.isTrade) txt = best.t + ' ₽';
    else if (best.name) txt = best.t + ' · ' + best.name + ': ' + best.v.toFixed(2);
    else if (best.range) {
      txt = best.t + ' · ' + best.range.map(outcomePrice).join('–') + ' ₽';
      if (validPrice(best.actual)) txt += ' · факт ' + outcomePrice(best.actual) + ' ₽';
    }
    else if (best.isFore) txt = best.t + ' · ' + best.v.toFixed(2) + ' ₽ (' + (best.forecastLabel || 'прогноз') + ')';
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

  // Safe text rendering shared by all forecast surfaces. Source messages never
  // become HTML and never imply execution authority, including legacy models.
  global.ai2PublicationReason = function(issue) {
    const reasons = {
      prediction_file_missing: 'ожидаем первую публикацию расчёта',
      prediction_file_unavailable: 'файл расчётов недоступен',
      prediction_file_invalid: 'файл расчётов повреждён',
      prediction_file_empty: 'файл расчётов не содержит результатов',
      prediction_ticker_missing: 'по этой бумаге расчёт ещё не опубликован',
      prediction_clock_invalid: 'не удалось подтвердить время расчёта',
      prediction_after_selected_time: 'расчёт опубликован позже выбранного времени',
      prediction_archive_gap: 'в архиве нет действующего расчёта на выбранное время',
      prediction_after_current_time: 'выбранное время ещё не наступило',
      prediction_observation_time_unavailable: 'нет времени наблюдения за выбранную сессию',
      prediction_expired: 'срок действия расчёта истёк',
      prediction_insufficient_history: 'нужно не менее 300 закрытых свечей M15',
      prediction_insufficient_training: 'мало непрерывных окон M15 для обучения',
      prediction_input_coverage_unconfirmed: 'полнота закрытых свечей M15 не подтверждена',
      prediction_input_stale: 'нет свежей полной свечи M15',
      prediction_features_missing: 'по последней закрытой M15 не удалось рассчитать признаки',
      prediction_calculation_failed: 'последний расчёт завершился ошибкой'
    };
    return reasons[issue] || 'на выбранное время нет опубликованного расчёта';
  };

  const outcomePrice = new Intl.NumberFormat("ru-RU", {minimumFractionDigits: 2, maximumFractionDigits: 4}).format;
  const modulePercent = new Intl.NumberFormat("ru-RU", {maximumFractionDigits: 4, signDisplay: "exceptZero"}).format;
  function renderAI2Outcomes(el, outcomes, comparison) {
    if (!el) return;
    el.hidden = !outcomes?.length;
    const price = value => Number.isFinite(value) ? outcomePrice(value) : "—";
    const unavailable = {
      pending: "Свеча ещё не закрылась",
      close_unavailable: "Нет подтверждённого закрытия",
      late_publication: "Прогноз опоздал",
      source_close_conflict: "Источники расходятся по исходной цене. Ошибка прогноза не рассчитана.",
      outcome_close_conflict: "Источники расходятся по цене целевого закрытия",
      source_revised: "Исходная свеча исправлена. Ошибка не рассчитана."
    };
    const comparisons = {
      lower_error: "Ошибка ИИ2 меньше",
      higher_error: "Ошибка ИИ2 больше",
      equal_error: "Ошибки совпали"
    };
    const rows = (outcomes || []).map(row => {
      const time = fmtHM(toMin(row.time));
      const observed = row.status === "observed";
      const fact = observed ? price(row.actual) : unavailable[row.status] || "Факт недоступен";
      const error = price(row.error);
      const flat = Number.isFinite(row.flatError)
        ? `<span class="text-body-secondary d-block">Неизменная цена с исходной M15 · ${price(row.flatError)}</span>` : "";
      const comparison = observed ? comparisons[row.flatComparison] ||
        (flat ? "" : "Нет закрытия исходной M15") : "";
      const reference = row.publicationReference;
      const referenceComparison = observed && Number.isFinite(reference?.price) &&
        Number.isFinite(reference.error) && Number.isFinite(Date.parse(reference.closedAt)) && comparisons[reference.comparison]
        ? `<span class="text-body-secondary d-block" data-ai2-publication-reference="${esc(reference.comparison)}">Закрытие к публикации по архиву · ${esc(mskLabel(reference.closedAt))} МСК · ${price(reference.price)} ₽<br>Ошибка ориентира ${price(reference.error)} ₽ · ${esc(comparisons[reference.comparison])}</span>` : "";
      const interval = observed ? (row.inside ? "В диапазоне" : "Вне диапазона") : "";
      return `<tr data-ai2-outcome="${esc(row.status)}">
        <th scope="row">${esc(row.minutes)} мин · ${esc(time)}</th>
        <td>${price(row.price)}<span class="text-body-secondary d-block">${price(row.lo)}–${price(row.hi)}</span></td>
        <td>${fact}<span class="text-body-secondary d-block">${interval}</span></td>
        <td>${error}${flat}${comparison ? `<span class="d-block" data-flat-comparison="${esc(row.flatComparison || "")}">${comparison}</span>` : ""}${referenceComparison}</td></tr>`;
    }).join("");
    const caption = comparison?.published_at
      ? `ИИ2 · архивный прогноз, опубликован в ${mskLabel(comparison.published_at)} МСК`
      : "ИИ2 · прогноз и фактическое закрытие";
    const html = rows ? `<table class="table table-sm tt-table small mb-2">
      <caption class="caption-top">${esc(caption)}</caption>
      <thead><tr><th>Горизонт, МСК</th><th>Прогноз, ₽</th><th>Факт, ₽</th><th>Ошибка, ₽</th></tr></thead>
      <tbody>${rows}</tbody></table>` : "";
    if (el._ai2Outcomes !== html) {
      el.innerHTML = html;
      el._ai2Outcomes = html;
    }
  }

  global.renderClassifierArchive = function (host, view) {
    if (!host) return;
    const row = view?.publication;
    const actions = {BUY: 'покупка', SELL: 'продажа', HOLD: 'ждать'};
    const signal = value => Object.hasOwn(actions, value?.action) && Number.isFinite(value.score)
      ? actions[value.action] + ' · балл ' + fmt2(value.score) : 'нет оценки';
    let text = '';
    if (view?.status === 'recorded' && row) {
      const captured = new Date(row.capturedAt);
      const recordedAt = Number.isFinite(captured.getTime())
        ? mskLabel(row.capturedAt) + ':' + String(captured.getUTCSeconds()).padStart(2, '0') : '—';
      const parts = [
        `Сохранённый сигнал ИИ · свеча ${mskLabel(row.barClosedAt)}, запись ${recordedAt} МСК`,
        'Штатная модель · ' + signal(row.reference),
        'Модель на десятилетней истории · ' + signal(row.candidate)
      ];
      const outcome = view.outcome;
      const target = mskLabel(row.targetAt) + ' МСК';
      const observedAt = Date.parse(outcome?.observedAt);
      const confirmation = Number.isFinite(observedAt) ? ' · сверено ' + unixToMskStr(observedAt / 1000, true) + ' МСК' : '';
      if (outcome?.status === 'observed' && validPrice(outcome.targetClose)) {
        const net = (name, value) => Number.isFinite(value) ? `${name} ${value > 0 ? '+' : ''}${fmt2(value)}%` : '';
        const scores = [net('штатная', outcome.referenceNetPct), net('десятилетняя', outcome.candidateNetPct)].filter(Boolean);
        parts.push(`Закрытие в ${target} · ${outcomePrice(outcome.targetClose)} ₽` + confirmation +
          (outcome.targetRevised === true ? ' · цена уточнена' : '') +
          (scores.length ? ` · результат с условными расходами ${fmt2(outcome.hypotheticalCostPct)}% · ${scores.join(' · ')}` : ''));
      } else if (outcome?.status === 'pending') {
        parts.push('Целевая свеча к ' + target + ' ещё не закрылась.');
      } else if (outcome?.status === 'close_unavailable') {
        parts.push('Подтверждённое закрытие к ' + target + ' недоступно на выбранное время.');
      } else if (outcome?.status === 'revised') {
        parts.push('Источник исправил исходную свечу. Результат исключён из оценки' + confirmation + '.');
      } else if (outcome?.status === 'unavailable') {
        parts.push('Запись о результате требует сверки.');
      }
      text = parts.join('\n');
    } else if (view?.status === 'no_publication') {
      text = 'К выбранному времени в журнале ИИ нет сохранённых сигналов.';
    } else if (view?.status === 'unavailable') {
      text = 'Журнал сигналов ИИ требует сверки.';
    }
    host.hidden = text === '';
    if (host.textContent !== text) host.textContent = text;
    host.dataset.classifierArchive = view?.status || '';
    host.dataset.capturedAt = row?.capturedAt || '';
  };

  function describeAI2ModuleOutcome(outcome) {
    if (!outcome) return "";
    const sourceDisputed = outcome.status === "source_revised" || outcome.status === "source_close_conflict";
    const estimate = !sourceDisputed && Number.isFinite(outcome.expectedReturnPct)
      ? `оценка ${modulePercent(outcome.expectedReturnPct)}% за ${outcome.minutes} мин`
      : "";
    const reasons = {
      metadata_unavailable: "в публикации нет опорной цены или горизонта сигнала",
      metadata_unverified: "опорная свеча или горизонт сигнала не подтверждены",
      pending: "целевая свеча ещё не закрылась",
      anchor_unavailable: "исходное закрытие недоступно для сверки",
      source_close_conflict: "источники расходятся по исходной цене",
      outcome_close_conflict: "источники расходятся по цене одной из свечей до цели",
      source_revised: "источник исправил исходную цену",
      close_unavailable: "не хватает подтверждённых закрытий до цели",
      late_publication: "цель наступила до публикации",
      forecast_calendar_unavailable: "расписание торгов для исходной свечи не подтверждено",
      forecast_instrument_phase_unconfirmed: "фаза TQBR подтверждена, статус торгов по акции ожидает подтверждения",
      forecast_outside_confirmed_phase: "публикация вне подтверждённой фазы торгов",
      forecast_range_no_remaining_time: "горизонт выходит за подтверждённую фазу или дату"
    };
    const fact = outcome.status === "observed" && Number.isFinite(outcome.actualReturnPct)
      ? `изменение цены ${modulePercent(outcome.actualReturnPct)}%`
      : reasons[outcome.status] || "факт недоступен";
    const direction = outcome.directionMatches === true ? "направление совпало"
      : outcome.directionMatches === false ? "направление не совпало" : "";
    return [estimate, fact, direction].filter(Boolean).join(" · ");
  }

  const horizonQualityLabels = {
    passed: "Проверка пройдена",
    no_baseline_improvement: "Ошибка не снизилась на 2%",
    insufficient_interval_coverage: "Покрытие ниже 65%",
    insufficient_training: "Мало данных для обучения",
    insufficient_calibration: "Мало данных для калибровки",
    insufficient_evaluation: "Мало данных для оценки",
    invalid_evaluation: "Ошибка не поддаётся сравнению"
  };

  function ai2QualityRows(record) {
    const quality = record?.forecast_quality;
    if (quality?.interval_minutes !== 15) return [];
    return Object.entries(quality.horizons || {}).flatMap(([steps, metrics]) => {
      const n = Number(steps);
      return metrics && Number.isSafeInteger(n) && n > 0 && n < 96 ? [{minutes: n * 15, metrics}] : [];
    }).sort((a, b) => a.minutes - b.minutes);
  }

  function renderAI2Quality(host, record, rows) {
    if (!host) return;
    host.hidden = rows.length === 0;
    const target = host.querySelector(".table-responsive");
    const errors = value => Number.isFinite(value) && value >= 0 ? outcomePrice(value * 10000) : "—";
    const count = value => Number.isSafeInteger(value) && value >= 0 ? String(value) : "—";
    const publicationTime = Date.parse(record?.published_at);
    const caption = Number.isFinite(publicationTime) ? `Публикация в ${mskLabel(record.published_at)} МСК` : "Проверка публикации";
    const markup = rows.length ? `<table class="table table-sm tt-table small mb-2">
      <caption class="caption-top">${esc(caption)}. Ошибка RMSE в базисных пунктах, меньшая ошибка лучше.</caption>
      <thead><tr><th>Горизонт</th><th>ИИ2</th><th>Неизменная цена</th><th>Окон / сессий</th><th>Покрытие</th><th>Итог проверки</th></tr></thead>
      <tbody>${rows.map(({minutes, metrics}) => {
        const coverage = Number.isFinite(metrics.coverage) && metrics.coverage >= 0 && metrics.coverage <= 1
          ? fmt2(metrics.coverage * 100) + "%" : "—";
        const label = Object.hasOwn(horizonQualityLabels, metrics.status) ? horizonQualityLabels[metrics.status] : "Статус недоступен";
        return `<tr data-ai2-horizon="${minutes}"><th scope="row">${minutes} мин</th><td>${errors(metrics.model_rmse)}</td>
          <td>${errors(metrics.flat_rmse)}</td><td>${count(metrics.samples)} / ${count(metrics.sessions)}</td><td>${coverage}</td><td>${label}</td></tr>`;
      }).join("")}</tbody></table>` : "";
    if (target._ai2Quality !== markup) {
      target.innerHTML = markup;
      target._ai2Quality = markup;
    }
  }

  const ai2ForecastReasons = {
    no_verified_horizons: 'ни один горизонт не подтверждён проверкой точности',
    forecast_evidence_missing: 'нет подтверждения точности прогноза',
    forecast_evidence_invalid: 'не удалось проверить отчёт о точности',
    forecast_observation_unavailable: 'прогноз недоступен на выбранное время',
    forecast_source_clock_invalid: 'время расчёта расходится со временем закрытия свечи',
    forecast_points_missing: 'в расчёте отсутствуют прогнозные точки',
    forecast_horizon_unverified: 'данные не подтверждают точность опубликованного горизонта',
    input_coverage_unconfirmed: 'полнота исходных 15-минутных свечей не подтверждена',
    outside_observation_day: 'проверенные горизонты выходят за дату наблюдения',
    source_close_conflict: 'источники расходятся по исходной цене',
    source_revised: 'прогноз рассчитан до исправления исходной свечи',
    forecast_calendar_unavailable: 'расписание торгов на выбранное время не подтверждено',
    forecast_instrument_phase_unconfirmed: 'фаза TQBR подтверждена, статус торгов по акции ожидает подтверждения',
    forecast_outside_confirmed_phase: 'выбранное время вне подтверждённой непрерывной фазы торгов',
    forecast_range_no_remaining_time: 'до закрытия фазы нет полного горизонта прогноза',
    forecast_targets_passed_before_publication: 'горизонты завершились до публикации расчёта',
    forecast_targets_elapsed_at_selection: 'к выбранному времени все цели этой публикации уже наступили',
    invalid_forecast_values: 'расчёт времени, цены или границ интервала некорректен'
  };
  global.ai2ForecastReason = issue => Object.hasOwn(ai2ForecastReasons, issue) ? ai2ForecastReasons[issue] : 'ценовой прогноз недоступен';

  global.renderAI2Status = function(el, view, outcomesEl, qualityEl) {
    const comparison = view?.ai2Comparison;
    const publication = view?.ai2?.forecast_publication;
    const forecastModel = publication || view?.ai2;
    const shownForecast = view?.forecast2?.length ? forecastModel : comparison || forecastModel;
    const qualityRows = ai2QualityRows(shownForecast);
    renderAI2Quality(qualityEl, shownForecast, qualityRows);
    renderAI2Outcomes(outcomesEl, comparison?.outcomes || (publication || view?.ai2)?.outcomes, comparison || publication);
    if (!el) return;
    el.hidden = !view?.ai2Configured;
    if (el.hidden) {
      el.textContent = '';
      return;
    }
    const model = view.ai2;
    const archived = archivedAI2Range(latestAI2RangeObservation(view), view.ticker, view.dayShown || view.day);
    const rangeText = comparison && !comparison.source_issue ? `архивный прогноз от ${mskLabel(comparison.as_of)} МСК`
      : archived ? `сохранённый диапазон к ${mskLabel(archived.time)} МСК` : '';
    if (!model) {
      el.textContent = 'ИИ2-модуль · ' + global.ai2PublicationReason(view.ai2Issue) +
        (rangeText ? ' · ИИ2-прогноз · ' + rangeText : '');
      return;
    }
    const direction = model.source_issue ? '' : model.direction === 1 ? 'модель ожидает рост'
      : model.direction === -1 ? 'модель ожидает снижение'
      : model.direction === 0 ? 'модель не выделила направление' : 'направление недоступно';
    const admission = model.source_issue ? '' : model.entry_assessment || (model.validation_status !== 'complete' ? 'историческая проверка не завершена'
      : !model.meta_pass || (model.direction > 0 && model.no_buy) ? 'сигнал не прошёл условия отбора'
      : model.direction === 0 ? 'нет сигнала на сделку' : 'торговый допуск не указан');
    const count = view.forecast2?.length || 0;
    const quality = forecastModel.forecast_quality;
    let forecast;
    if (view.ai2ForecastIssue === 'no_verified_horizons') {
      const evaluated = ai2QualityRows(forecastModel).filter(({metrics}) => Number.isFinite(metrics.model_rmse) &&
        metrics.model_rmse >= 0 && Number.isFinite(metrics.flat_rmse) && metrics.flat_rmse > 0);
      forecast = evaluated.length ? `0 из ${evaluated.length} оценённых горизонтов прошли проверку` : 'мало данных для проверки горизонтов';
    } else if (view.ai2ForecastIssue) {
      forecast = global.ai2ForecastReason(view.ai2ForecastIssue);
    } else if (count && quality?.status === 'passed') {
      const horizonsShown = view.forecast2.map(p => {
        const minutes = (Date.parse(p.time) - Date.parse(forecastModel.as_of)) / 60000;
        const metrics = quality.horizons[minutes / quality.interval_minutes];
        const skill = 1 - metrics.model_rmse / metrics.flat_rmse;
        return `${minutes} мин, RMSE на ${fmt2(skill * 100)}% ниже прогноза неизменной цены, покрытие ${fmt2(metrics.coverage * 100)}% (${metrics.samples} окон)`;
      });
      forecast = horizonsShown.join(' · ') + ' · при непрерывных торгах';
    } else {
      forecast = 'кривая недоступна';
    }
    if (publication) {
      const source = publication.forecast_quality?.input_contract === 'sandbox-iss-m15-v1'
        ? 'исследовательская публикация' : 'публикация';
      forecast = `${source} в ${mskLabel(publication.published_at)} МСК · ${forecast}`;
    }
    if (rangeText && !count) forecast = rangeText + ' · ' + forecast;
    const detail = [];
    if (model.execution_approval === 'research_only') detail.push('исследовательский расчёт');
    if (quality?.input_contract === 'sandbox-iss-m15-v1') detail.push('архив и свечи Sandbox');
    const clock = new Intl.DateTimeFormat('ru-RU', {hour:'2-digit', minute:'2-digit', timeZone:'Europe/Moscow'});
    if (Number.isFinite(Date.parse(model.as_of))) detail.push(`закрытие M15 в ${clock.format(new Date(model.as_of))} МСК`);
    if (Number.isFinite(Date.parse(model.published_at))) detail.push(`публикация в ${clock.format(new Date(model.published_at))} МСК`);
    const outcome = describeAI2ModuleOutcome(model.module_outcome);
    const text = ['ИИ2-модуль', direction, outcome, admission, `ИИ2-прогноз · ${forecast}`, ...detail].filter(Boolean).join(' · ');
    if (el.textContent !== text) el.textContent = text;
  };

  global.renderForecastSource = function(el, source) {
    if (!el) return;
    const detail = source ? (source.detail || "Происхождение прогноза не подтверждено.") : "";
    const text = detail + (source?.onlyTrainingTicker ? " Сеть обучена только на " + source.onlyTrainingTicker + "." : "");
    if (el.textContent !== text) el.textContent = text;
    el.className = "forecast-source small text-break my-2 " + (source?.issue ? "text-warning" : "text-secondary");
    el.setAttribute("role", "status");
    el.dataset.issue = source?.issue || "";
  };

  global.renderForecastDiagnostics = function (forecast, reversal, view, rangeStatus) {
    const source = view?.forecastSource;
    const issue = view?.reversalInput;
    const sameGap = issue?.issue === "forecast_reversal_window_short" &&
      ["forecast_network_window_short", "forecast_no_closed_input"].includes(source?.issue);
    const sameDelay = issue?.issue === "forecast_reversal_input_stale" && source?.issue === "forecast_network_input_stale";
    const path = rangeStatus && view?.trajectoryInfo;
    global.renderForecastSource(forecast, path ? {
      detail: `Линия по истории ${view.ticker} · похожих сессий ${path.priorSessions} · цена закрытия в ${mskLabel(path.at)} МСК`,
    } : source);
    if (rangeStatus) {
      global.renderForecastSource(rangeStatus, path ? source : null);
      rangeStatus.closest('details').hidden = !path && !view?.rangeChecks?.length;
    }
    global.renderForecastSource(reversal, sameGap || sameDelay ? null : issue);
  };

  const ai2RangeStatus = Object.freeze({
      journal_unavailable: 'Журнал наблюдений пока недоступен.',
      journal_ambiguous: 'В журнале есть разные публикации с одинаковым временем записи.',
      no_publication: 'На выбранное время публикаций нет.',
      future_selection: 'Выбранное время ещё не наступило.',
      range_not_calibrated: 'Для этой бумаги диапазон ещё не откалиброван.',
      m15_input_unavailable: 'Нет файла с закрытыми 15-минутными свечами.',
      invalid_m15_input: 'Не удалось проверить файл свечей.',
      unconfirmed_m15_input: 'Источник закрытых свечей не подтверждён.',
      no_closed_candle: 'Ждём первую закрытую свечу.',
      awaiting_first_candle_after_registration: 'Ждём свечу после регистрации модели.',
      insufficient_volatility_history: 'Для расчёта волатильности мало закрытых свечей.',
      awaiting_session_m15: 'Ждём первые семь закрытых 15-минутных свечей с начала сессии.',
      input_has_gap: 'В последних 15-минутных свечах есть пропуск.',
      invalid_volatility: 'Волатильность не удалось рассчитать.',
      invalid_price_range: 'Цены диапазона не прошли проверку.',
      closed_candle_too_old: 'Последняя доступная свеча закрылась более получаса назад.',
      forecast_crosses_date: 'Исходная и целевая свечи приходятся на разные даты.',
      forecast_calendar_unavailable: 'Для этой бумаги нет актуального подтверждённого расписания торгов.',
      forecast_instrument_phase_unconfirmed: 'Фаза TQBR подтверждена. Статус торгов по этой акции ожидает подтверждения.',
      forecast_outside_confirmed_phase: 'Исходная свеча и публикация должны быть в одной непрерывной фазе торгов.',
      forecast_range_no_remaining_time: 'Подтверждённое окно торгов заканчивается раньше цели прогноза.',
      forecast_finished_before_publication: 'Цель закрылась до записи диапазона.',
      outside_evening_range_window: 'Для вечернего расчёта нужна свеча, закрытая с 21:00 до 23:30 МСК.',
      publication_before_source_close: 'Время записи расходится со временем закрытия свечи.',
      pending: 'Целевая свеча ещё не закрылась.',
      close_unavailable: 'Для сверки не хватает подтверждённых закрытых свечей.',
      source_close_conflict: 'Источники расходятся по цене исходного закрытия.',
      outcome_close_conflict: 'Источники расходятся по цене целевого закрытия.',
      target_close_revision_pending: 'Цена закрытия отличается от сохранённой. Ждём сверку.',
      source_close_corrected: 'После публикации источник исправил цену исходной свечи.'
  });

  function ai2RangeMessage(state) {
    return Object.hasOwn(ai2RangeStatus, state) ? ai2RangeStatus[state] : '';
  }

  function ai2RangeTable(observation, evening) {
    let html = '';
    if (observation) {
      const row = observation.publication, outcome = observation.outcome;
      const pooled = row?.rangeMethod === 'pooled_flat';
      const morning = row?.rangeMethod === 'morning_rolling';
      const label = evening ? 'ИИ2 · вечерний исследовательский диапазон на 15 минут' :
        morning ? 'ИИ2 · ранний исследовательский диапазон' : 'ИИ2 · проверка 30-минутного диапазона';
      html = `<div class="fw-semibold">${label}</div>`;
      if (row) {
        const line = (name, band, inside) => `<tr><th scope="row">${name}</th>
          <td>${outcomePrice(band[0])}–${outcomePrice(band[1])}</td>
          <td>${outcome ? (inside ? 'В диапазоне' : 'Вне диапазона') : '—'}</td></tr>`;
        const verdict = outcome && validPrice(outcome.actual)
          ? `${observation.archivedClose ? 'Сохранённое закрытие' : 'Фактическое закрытие'} ${outcomePrice(outcome.actual)} ₽.`
          : ai2RangeMessage(observation.state) || 'Фактическая цена пока недоступна.';
        html += `<div class="text-body-secondary">Исходное закрытие ${mskLabel(row.asOf)}, публикация ${mskLabel(row.publishedAt)},
          цель ${mskLabel(row.targetAt)} МСК. ${verdict}</div>`;
        if (morning && Number.isFinite(Date.parse(row.calibrationBefore))) {
          const cutoff = unixToMskStr(Date.parse(row.calibrationBefore) / 1000, true).slice(0, 10);
          html += `<div class="text-body-secondary">Калибровка по данным до ${esc(cutoff)}.</div>`;
        }
        const issue = ai2RangeMessage(observation.publicationIssue);
        if (issue) html += `<div class="text-body-secondary">Новый диапазон в ${mskLabel(observation.checkedAt)} МСК недоступен. ${issue}</div>`;
        html += `<table class="table table-sm mb-0 small">
            <thead><tr><th>Расчёт диапазона</th><th>Диапазон, ₽</th><th>Фактическая цена</th></tr></thead>
            <tbody>${line(morning ? 'Калибровка по 20 архивным сессиям' : pooled ? 'От исходной цены · общие коэффициенты' : 'ИИ2 · по волатильности', row.scaled, outcome?.scaledInside)}
              ${line(morning ? 'Исходная калибровка' : pooled ? 'От исходной цены · нормальная модель' : 'ИИ2 · фиксированная ширина', row.fixed, outcome?.fixedInside)}
              ${observation.flatScaled ? line('От исходной цены · та же ширина', observation.flatScaled, outcome?.flatScaledInside) : ''}</tbody>
          </table>`;
      } else {
        html += `<div class="text-body-secondary">${ai2RangeMessage(observation.state) || 'Публикация недоступна.'}</div>`;
      }
    }
    return html;
  }

  global.renderAI2RangeObservation = function (host, observation, evening) {
    if (!host) return;
    const html = ai2RangeTable(observation, false) + (evening ? `<div class="mt-3">${ai2RangeTable(evening, true)}</div>` : '');
    if (host.renderedAI2Range !== html) {
      host.innerHTML = html;
      host.renderedAI2Range = html;
    }
    host.hidden = !observation && !evening;
  };

  global.renderPriceRangeEvidence = function (host, view) {
    if (!host) return;
    const alternative = view?.forecastAlternative;
    const anchor = alternative?.method === "price_range_research" ? alternative.points?.[0] : null;
    const checks = view?.rangeChecks;
    const show = anchor && validPrice(anchor.price) && Number.isFinite(Date.parse(anchor.time)) && checks?.length;
    let html = "";
    if (show) {
      const closed = mskLabel(anchor.time), calculated = mskLabel(view.forecastSource?.at);
      const at = calculated !== "—" && calculated !== closed ? `Расчёт на ${calculated} МСК. ` : "";
      const unavailable = {
        pending: "Свеча ещё не закрылась",
        source_candles_corrected: "Брокер уточнил исходные свечи",
        source_close_conflict: "Источники расходятся по исходной цене",
        outcome_close_conflict: "Источники расходятся по цене целевого закрытия"
      };
      const comparable = row => row.status === "observed" && Number.isFinite(row.intervalComparison?.modelScoreBP) &&
        Number.isFinite(row.intervalComparison.lastCloseScoreBP);
      const showComparison = checks.some(comparable);
      const rows = checks.map(row => {
        let verdict = row.inside ? "В диапазоне" : "Вне диапазона";
        if (!row.inside && Number.isFinite(row.miss) && row.miss !== 0) {
          const side = row.miss > 0 ? "Выше" : "Ниже";
          const distance = Math.abs(row.miss);
          verdict = distance < 0.00005 ? `${side} диапазона менее чем на 0,0001 ₽` :
            `${side} диапазона на ${outcomePrice(distance)} ₽`;
        }
        const fact = row.status === "observed"
          ? `${outcomePrice(row.actual)} <span class="text-body-secondary d-block">${verdict}</span>`
          : unavailable[row.status] || "Нет подтверждённого закрытия";
        let comparison = "";
        if (showComparison) {
          if (comparable(row)) {
            const {modelScoreBP, lastCloseScoreBP} = row.intervalComparison;
            comparison = `<td data-interval-comparison>Прогноз ${journalPoints.format(modelScoreBP)}<span class="text-body-secondary d-block">Ориентир ${journalPoints.format(lastCloseScoreBP)}</span></td>`;
          } else {
            comparison = '<td>—</td>';
          }
        }
        return `<tr data-range-outcome="${esc(row.status)}" data-target="${esc(row.time)}">
          <th scope="row">${esc(row.time)} · +${esc(row.minutes)} мин</th>
          <td>${outcomePrice(row.low)}–${outcomePrice(row.high)}</td><td>${fact}</td>${comparison}</tr>`;
      }).join("");
      const rowsID = host.id === "rangeEvidence" ? ' id="rangeEvidenceRows"' : "";
      html = `<div><table class="table table-sm small mb-0">
        <caption class="caption-top">${at}Опорное закрытие ${closed} МСК, ${outcomePrice(anchor.price)} ₽.${showComparison ? ' Ориентир сохраняет ширину диапазона и ставит в центр опорную цену. Меньшая ошибка лучше.' : ''}</caption>
        <thead><tr><th>Цель от опорного закрытия</th><th>Диапазон, ₽</th><th>Факт, ₽</th>${showComparison ? '<th>Ошибка, б. п.</th>' : ''}</tr></thead>
        <tbody${rowsID}>${rows}</tbody></table></div>`;
    }
    if (host.renderedRange !== html) {
      host.innerHTML = html;
      host.renderedRange = html;
      const scrollable = !!show && checks.length > 3;
      host.classList.toggle("forecast-range-scroll", scrollable);
      if (scrollable) {
        host.tabIndex = 0;
        host.setAttribute("role", "region");
        host.setAttribute("aria-label", "Сверка диапазона по горизонтам");
      } else {
        host.removeAttribute("tabindex");
        host.removeAttribute("role");
        host.removeAttribute("aria-label");
      }
    }
    host.hidden = !show;
  };

  function connectRangeJournal(host, selected, route, scoreTable, emptyMessage, query = {}) {
    const status = host.querySelector('[role="status"]');
    const scores = host.querySelector('.table-responsive');
    let key = '', active = null, lastRead = -Infinity, report = null;

    function render(message, html = '') {
      if (status.textContent !== message) status.textContent = message;
      if (scores.renderedJournal !== html) {
        scores.innerHTML = html;
        scores.renderedJournal = html;
      }
      scores.hidden = !html;
    }

    function show(data, failure = '') {
      if (!data) return render(failure);
      if (data.status === 'disabled') return render('Журнал прогнозов выключен.');
      if (data.status === 'excluded') return render('По этой акции и дате журнал прогнозов не ведётся.');
      if (data.publications === 0) {
        return render((emptyMessage(data) || 'За выбранный день сохранённых публикаций пока нет.') + failure);
      }
      const partial = data.partiallyObserved ?? 0;
      const progress = data.progressObserved ?? 0;
      const labels = [`${partial || progress ? 'Полностью сверено' : 'Сверено'} ${data.observed} из ${data.publications} публикаций.`];
      if (data.shortWindows) labels.push(`С горизонтом меньше часа — ${data.shortWindows}.`);
      if (partial) labels.push(`Частично сверено ${partial}.`);
      if (data.pending) labels.push(`Ждут закрытия последней свечи — ${data.pending}.`);
      if (progress) labels.push(`Первые цели сверены — ${progress}.`);
      if (data.closesUnavailable > partial) labels.push(`Нет подтверждённых закрытий — ${data.closesUnavailable - partial}.`);
      if (data.targetRevisionsPending) labels.push(`Ждут сверки цены закрытия — ${data.targetRevisionsPending}.`);
      if (data.correctedInputs) labels.push(`Исходные свечи исправлены — ${data.correctedInputs}.`);
      render(labels.join(' ') + failure, data.observed + partial + progress > 0 ? scoreTable(data) : '');
    }

    async function refresh() {
      if (!host.open) return;
      const {ticker, day} = selected();
      const selection = ticker && day ? JSON.stringify([ticker, day]) : '';
      if (key !== selection) {
        active?.abort();
        active = null;
        lastRead = -Infinity;
        report = null;
        key = selection;
      }
      if (!key) return render('Выберите акцию и дату.');
      if (active || performance.now() - lastRead < 30000) return;
      lastRead = performance.now();
      const controller = active = new AbortController();
      const timeout = setTimeout(() => controller.abort(), 8000);
      let failure = 'Не удалось обновить журнал прогнозов.';
      if (!report) render('Читаем журнал прогнозов…');
      try {
        const q = new URLSearchParams({...query, ticker, day});
        const response = await fetch(route + '?' + q, {signal: controller.signal, cache: 'no-store'});
        if (!response.ok) throw new Error('range journal ' + response.status);
        const data = await response.json();
        const partial = data.partiallyObserved ?? 0;
        const progress = data.progressObserved ?? 0;
        const shortWindows = data.shortWindows ?? 0;
        const revisions = data.targetRevisionsPending ?? 0;
        if ((query.horizon && data.horizonMinutes !== Number(query.horizon)) ||
            (data.status !== 'disabled' && (data.day !== day || data.ticker !== ticker ||
            ![data.publications, data.observed, data.pending, data.closesUnavailable, data.correctedInputs, partial, progress, shortWindows, revisions]
              .every(value => Number.isInteger(value) && value >= 0) ||
            partial > data.closesUnavailable || progress > data.pending || shortWindows > data.publications ||
            data.observed + data.pending + data.closesUnavailable + data.correctedInputs + revisions !== data.publications))) {
          throw new Error('range journal selection or counts');
        }
        if (active === controller) {
          report = data;
          failure = '';
        }
      } catch {
        // Keep the last verified response for this selection on transient failures.
      } finally {
        clearTimeout(timeout);
        if (active === controller) {
          active = null;
          show(report, failure && report ? ' ' + failure : failure);
        }
      }
    }

    host.addEventListener('toggle', () => {
      if (host.open) refresh();
      else if (active) {
        active.abort();
        active = null;
        lastRead = -Infinity;
      }
    });
    return { refresh };
  }

  const journalPoints = new Intl.NumberFormat('ru', {maximumFractionDigits: 2});
  const journalScoreValid = value => Number.isFinite(value) && value >= 0;

  global.connectM5RangeJournal = function (host, selected) {
    const percent = new Intl.NumberFormat('ru', {style: 'percent', maximumFractionDigits: 1});
    return connectRangeJournal(host, selected, '/api/research/m5-range', data => {
      const observed = data.observed + (data.partiallyObserved ?? 0) + (data.progressObserved ?? 0);
      const scores = Array.isArray(data.horizonScores) ? data.horizonScores
        : (Array.isArray(data.scores) ? data.scores : []).map(row => ({...row, observed: data.observed}));
      const rows = scores.filter((row, i) =>
        row?.minutes === 5 * (i + 1) && i < 12 &&
        Number.isInteger(row.observed) && row.observed >= 0 && row.observed <= observed &&
        [row.candidateCoverage, row.controlCoverage].every(value => journalScoreValid(value) && value <= 1) &&
        [row.candidateScoreBP, row.controlScoreBP].every(journalScoreValid));
      const lastClose = Array.isArray(data.lastCloseScores) ? data.lastCloseScores : [];
      const compareLastClose = rows.length > 0 && rows.every(row => {
        const comparison = lastClose[row.minutes / 5 - 1];
        return comparison?.minutes === row.minutes && comparison.observed === row.observed && journalScoreValid(comparison.scoreBP);
      });
      return rows.length ? `<table class="table table-sm small mb-0">
        <caption class="caption-top">Ошибка учитывает ширину диапазона и размер промаха. Меньше — лучше.${compareLastClose ? ' Для сравнения берём ту же ширину с центром на последнем закрытии.' : ''}</caption>
        <thead><tr><th scope="col">Горизонт, мин</th><th scope="col">Свечей</th><th scope="col">Попадания</th>
          <th scope="col">Попадания ранее</th><th scope="col">Ошибка, б. п.</th>
          <th scope="col">Ошибка ранее, б. п.</th>${compareLastClose ? '<th scope="col">От последней цены, б. п.</th>' : ''}</tr></thead><tbody>${rows.map(row => `<tr>
            <th scope="row">${row.minutes}</th><td>${row.observed}</td>${row.observed > 0 ? `<td>${percent.format(row.candidateCoverage)}</td>
            <td>${percent.format(row.controlCoverage)}</td><td>${journalPoints.format(row.candidateScoreBP)}</td>
            <td>${journalPoints.format(row.controlScoreBP)}</td>${compareLastClose ? `<td>${journalPoints.format(lastClose[row.minutes / 5 - 1].scoreBP)}</td>` : ''}`
            : `<td colspan="${compareLastClose ? 5 : 4}">Нет закрытий</td>`}</tr>`).join('')}</tbody></table>` : '';
    }, data => {
      if (!Number.isFinite(Date.parse(data.checkAnchor))) return '';
      return `Ближайшая точка записи — ${mskLabel(data.checkAnchor)} МСК. Для прогноза нужны девять закрытых пятиминутных свечей подряд.`;
    });
  };

  global.connectAI2RangeJournal = function (host, selected, horizon = 30) {
    const evening = horizon === 15;
    const methods = evening ? ['evening_m15'] : ['volatility', 'pooled_flat', 'morning_rolling'];
    const validBand = (band, count) => Number.isInteger(band?.hits) && band.hits >= 0 &&
      band.hits <= count && journalScoreValid(band.meanScoreBP);
    return connectRangeJournal(host, selected, '/api/research/ai2-range', data => {
      const rows = (Array.isArray(data.groups) ? data.groups : []).filter(row =>
        /^[a-f0-9]{64}$/.test(row?.modelSHA256) && methods.includes(row.method) &&
        Number.isInteger(row.observed) && row.observed > 0 &&
        [row.scaled, row.fixed].every(band => validBand(band, row.observed)));
      if (rows.reduce((total, row) => total + row.observed, 0) !== data.observed) return '';
      return `<table class="table table-sm small mb-0">
        <caption class="caption-top">Горизонт ${horizon} минут. Интервальная ошибка учитывает ширину диапазона и размер промаха. Меньшее значение лучше.</caption>
        <thead><tr><th scope="col">Расчёт</th><th scope="col">Попадания</th><th scope="col">Ошибка, б. п.</th></tr></thead>
        ${rows.map(row => {
          const scaled = row.method === 'morning_rolling' ? 'Ранний диапазон · 20 архивных сессий' :
            row.method === 'volatility' || evening ? 'С поправкой на волатильность' : 'От исходной цены · общие коэффициенты';
          const fixed = row.method === 'morning_rolling' ? 'Ранний диапазон · исходная калибровка' :
            row.method === 'volatility' || evening ? 'Фиксированная ширина' : 'От исходной цены · нормальная модель';
          const line = (label, band, count = row.observed) => `<tr><th scope="row">${label}</th><td>${band.hits} из ${count}</td>
            <td>${journalPoints.format(band.meanScoreBP)}</td></tr>`;
          const paired = row.centerComparison;
          let center = '';
          if (row.method === 'volatility' && Number.isInteger(paired?.observed) && paired.observed > 0 &&
              paired.observed <= row.observed && [paired.model, paired.lastPrice].every(band => validBand(band, paired.observed))) {
            if (paired.observed < row.observed) {
              center = line('Прогноз ИИ2 · сопоставимые наблюдения', paired.model, paired.observed);
            }
            center += line('От исходной цены · та же ширина', paired.lastPrice, paired.observed);
          }
          return `<tbody><tr><th scope="rowgroup" colspan="3" title="${row.modelSHA256}">Модель ${row.modelSHA256.slice(0, 12)}</th></tr>
            ${line(scaled, row.scaled)}${line(fixed, row.fixed)}${center}</tbody>`;
        }).join('')}</table>`;
    }, data => {
      const {state, checkedAt} = data.inputStatus || {};
      if (evening && (!state || state === 'journal_unavailable' || state === 'no_publication')) {
        return 'Вечерние публикации появляются после 21:00 МСК.';
      }
      if (state === 'no_publication') return '';
      const message = ai2RangeMessage(state);
      return message && Number.isFinite(Date.parse(checkedAt))
        ? `${message} Последняя проверка в ${mskLabel(checkedAt)} МСК.`
        : message;
    }, evening ? {horizon: '15'} : {});
  };

  global.renderPreviousAISession = function(el, previous, select, showToday) {
    const key = showToday ? 'archive' : previous || '';
    el.selectSession = showToday || (() => select(previous));
    if (el.renderedSession === key) return;
    el.renderedSession = key;
    el.replaceChildren();
    el.hidden = !key;
    if (!key) return;
    const button = document.createElement('button');
    button.type = 'button';
    button.className = 'btn btn-link btn-sm p-0 align-baseline';
    button.textContent = showToday ? 'Показать сегодня' : `Показать сессию ${previous}`;
    button.addEventListener('click', () => el.selectSession());
    el.append(showToday ? 'Сегодня пока мало свечей. Открыта последняя доступная сессия. ' :
      'Для выбранной даты пока нет графика. ', button);
  };
  global.chartSVG = chartSVG;
  global.indicatorChart = indicatorChart;
  global.marketChart = marketChart;
  global.toMin = toMin;
  global.fmtHM = fmtHM;
  global.aiForecastChart = { svg: chartSVG, indicators: indicatorChart, market: marketChart, startMinute: chartStartMinute, ai2Path, archivedAI2Range, latestAI2RangeObservation, mskLabel, toMin, fmtHM };
})(window);
