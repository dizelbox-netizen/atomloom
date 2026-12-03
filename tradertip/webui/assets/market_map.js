(() => {
  const get = id => document.getElementById(id);
  const pct = new Intl.NumberFormat("ru-RU", {minimumFractionDigits: 2, maximumFractionDigits: 2, signDisplay: "exceptZero"});
  const rub = new Intl.NumberFormat("ru-RU", {style: "currency", currency: "RUB", maximumFractionDigits: 4});
  const clock = new Intl.DateTimeFormat("ru-RU", {
    timeZone: "Europe/Moscow", day: "numeric", month: "short", hour: "2-digit", minute: "2-digit"
  });
  const day = new Intl.DateTimeFormat("sv-SE", {timeZone: "Europe/Moscow", dateStyle: "short"});
  const sessionLabel = new Intl.DateTimeFormat("ru-RU", {timeZone: "Europe/Moscow", day: "numeric", month: "long"});
  const labels = {up: "Растут", down: "Падают", flat: "Без изменений", unknown: "Без динамики"};
  const lastPrices = new Map();
  let layoutKey = "";
  let tiles = new Map();

  function element(tag, className, text) {
    const item = document.createElement(tag);
    if (className) item.className = className;
    if (text) item.textContent = text;
    return item;
  }

  function setText(node, value) {
    if (node.textContent !== value) node.textContent = value;
  }

  function addTile(row) {
    const link = element("a", "tile market-tile");
    link.dataset.ticker = row.ticker;
    const meta = element("span", "market-tile-meta");
    const change = element("span", "market-tile-change");
    const name = element("span", "market-tile-name");
    const price = element("span", "market-tile-price");
    const time = element("span", "market-tile-time");
    meta.append(element("strong", "", row.ticker), change);
    link.append(meta, name, price, time);
    tiles.set(row.ticker, {link, change, name, price, time});
    return link;
  }

  function updateTile(row) {
    const dom = tiles.get(row.ticker);
    dom.link.dataset.direction = row.direction;
    const query = new URLSearchParams({ticker: row.ticker});
    if (row.session) query.set("day", row.session);
    const href = "/ai-forecast?" + query;
    if (dom.link.getAttribute("href") !== href) dom.link.setAttribute("href", href);
    const change = row.change === null ? "—" : pct.format(row.change) + "%";
    const price = priceText(row);
    const time = observationText(row) || "Открыть график";
    setText(dom.change, change);
    setText(dom.name, row.name || row.sector);
    setText(dom.price, price);
    setText(dom.time, time);
    dom.link.setAttribute("aria-label", [row.ticker, row.name, price, time, row.change === null ? "динамика недоступна" : change, "открыть график"].filter(Boolean).join(", "));
  }

  function priceText(row) {
    return row.price === null ? "Цена недоступна" : rub.format(row.price);
  }

  function observationText(row) {
    return row.priceAt === null ? "" : row.source + " · " + clock.format(row.priceAt) + " МСК";
  }

  function rememberCandle(ticker, last, now) {
    const begin = Date.parse(last?.barBegin);
    const closed = last?.closedAt != null;
    const at = closed ? Date.parse(last.closedAt) : begin;
    const known = lastPrices.get(ticker);
    if (Number.isFinite(begin) && at <= now && (!closed || at > begin) && Number.isFinite(last?.price) &&
        last.price > 0 && (!known || at > known.at || at === known.at && (closed || !known.closed))) {
      lastPrices.set(ticker, {at, closed, session: day.format(begin), price: last.price});
    }
  }

  function priceObservation(ticker, quote, board, now, fresh) {
    const quoteCandle = quote?.lastMapPrice ||
      (fresh(quote, now) ? {price: quote.price, barBegin: quote.entryMarket?.barBegin} : null);
    rememberCandle(ticker, quoteCandle, now);
    if (Object.hasOwn(board?.closes || {}, ticker)) {
      rememberCandle(ticker, board.closes[ticker], now);
    }
    const candle = lastPrices.get(ticker);
    const item = Object.hasOwn(board?.quotes || {}, ticker) ? board.quotes[ticker] : null;
    const tradedAt = Date.parse(item?.tradedAt);
    const boardPrice = Number.isFinite(item?.price) && item.price > 0 && Number.isFinite(tradedAt) && tradedAt <= now + 1000;
    const useCandle = Boolean(candle && (!boardPrice || candle.at > tradedAt));
    const tradeDay = boardPrice ? day.format(tradedAt) : "";
    const session = useCandle ? candle.session : tradeDay;
    const price = useCandle ? candle.price : boardPrice ? item.price : null;
    let raw = !useCandle && boardPrice ? item.changePct : null;
    if (useCandle && boardPrice && Number.isFinite(item.previousClose) && item.previousClose > 0) {
      if (item.previousDate < session && tradeDay === session) {
        raw = (price / item.previousClose - 1) * 100;
      }
    }
    const change = Number.isFinite(raw) ? Math.round(Math.abs(raw) * 100) / 100 * Math.sign(raw) : null;
    return {price, priceAt: useCandle ? candle.at : boardPrice ? tradedAt : null, session, change, useCandle, closed: useCandle && candle.closed,
      source: useCandle ? (candle.closed ? "Закрытие свечи" : "Свеча") : "Сделка MOEX"};
  }

  function render(stocks, quotes, board, readState, fresh, now = Date.now()) {
    const map = get("map");
    const byTicker = new Map(quotes.map(q => [q.ticker, q]));
    const universe = stocks.length ? stocks : quotes;
    const rows = Array.from(new Map(universe.map(stock => [stock.ticker, stock])).values(), stock => {
      const q = byTicker.get(stock.ticker);
      return {ticker: stock.ticker, name: q?.name || stock.name, sector: q?.sector || stock.sector || "Без отрасли",
        ...priceObservation(stock.ticker, q, board, now, fresh)};
    });

    const counts = {up: 0, down: 0, flat: 0, unknown: 0};
    const latestSession = rows.reduce((latest, row) => row.session > latest ? row.session : latest, "");
    let priceCount = 0, newestCandle = 0;
    for (const row of rows) {
      if (row.price === null) {
        row.direction = "missing";
        continue;
      }
      priceCount++;
      if (row.useCandle && row.closed) {
        newestCandle = Math.max(newestCandle, row.priceAt);
      }
      if (row.session !== latestSession) row.change = null;
      row.direction = row.change === null ? "unknown" : row.change > 0 ? "up" : row.change < 0 ? "down" : "flat";
      counts[row.direction]++;
    }

    const compared = counts.up + counts.down + counts.flat;
    const direction = counts.up === counts.down ? "flat" : counts.up > counts.down ? "up" : "down";
    const status = get("mapDirection");
    status.dataset.direction = direction;
    setText(status, compared ? (direction === "up" ? "Больше растущих" : direction === "down" ? "Больше падающих" :
      counts.up ? "Рост и падение поровну" : "Цены без изменений") :
      priceCount ? "Изменение к закрытию недоступно" :
      readState === "loading" ? "Загружаем цены…" : "Цены пока недоступны");
    const coverage = [];
    if (rows.length) coverage.push(`Цены ${priceCount} из ${rows.length}`);
    if (compared && compared < priceCount) coverage.push(`Динамика по ${compared}`);
    if (latestSession) coverage.push("Сессия " + sessionLabel.format(Date.parse(latestSession)));
    if (readState === "unavailable") coverage.push("Обновление MOEX недоступно");
    setText(get("mapCoverage"), coverage.join(" · "));
    const sources = [];
    if (newestCandle) {
      const coverage = rows.filter(row => row.useCandle && row.closed && row.priceAt === newestCandle).length;
      sources.push(`Закрытие свечи на ${clock.format(newestCandle)} МСК · ${coverage} из ${rows.length}`);
    }
    const boardAt = Date.parse(board?.asOf);
    if (boardAt > 0) sources.push((board.restored ? "Сохранённый срез MOEX на " : "Срез MOEX на ") + clock.format(boardAt) + " МСК");
    const sourceLine = get("mapSources");
    setText(sourceLine, sources.join(" · "));
    sourceLine.hidden = !sources.length;
    get("mapBreadth").hidden = !compared;
    get("mapCounts").hidden = !compared;
    for (const [key, label] of Object.entries(labels)) {
      const part = get("mapBreadth").querySelector('[data-direction="' + key + '"]');
      part.style.flexGrow = counts[key];
      part.hidden = !counts[key];
      const total = get("mapCounts").querySelector('[data-direction="' + key + '"]');
      total.hidden = key === "unknown" && !counts[key];
      setText(total, label + " " + counts[key]);
    }

    const filter = get("mapFilter").value;
    const shown = rows.filter(row => filter === "all" || row.direction === filter)
      .sort((a, b) => a.sector.localeCompare(b.sector, "ru") || a.ticker.localeCompare(b.ticker));
    const key = JSON.stringify([filter, shown.map(({ticker, sector}) => [ticker, sector])]);
    if (key !== layoutKey) {
      layoutKey = key;
      const scroll = map.scrollTop;
      const focused = map.contains(document.activeElement) ? document.activeElement.dataset.ticker : "";
      tiles = new Map();
      if (shown.length) {
        const sections = element("div", "market-map-sectors");
        const sectors = new Map();
        for (const row of shown) {
          if (!sectors.has(row.sector)) sectors.set(row.sector, []);
          sectors.get(row.sector).push(row);
        }
        for (const [sector, items] of sectors) {
          const panel = element("section", "market-map-sector");
          const header = element("header");
          header.append(element("h3", "", sector), element("span", "", String(items.length)));
          const grid = element("div", "market-map-grid");
          grid.append(...items.map(addTile));
          panel.append(header, grid);
          sections.append(panel);
        }
        map.replaceChildren(sections);
        map.dataset.anchored = "true";
      } else {
        map.replaceChildren(element("p", "market-map-empty", rows.length ?
          "В этой группе пока нет акций." : "Загружаем список акций…"));
      }
      map.dataset.state = shown.length ? "ready" : "empty";
      map.scrollTop = scroll;
      tiles.get(focused)?.link.focus({preventScroll: true});
    }
    for (const row of shown) updateTile(row);
  }

  window.TraderTipMarketMap = {render, priceObservation, priceText, observationText};
})();
