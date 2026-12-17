(() => {
  const get = id => document.getElementById(id);
  const pct = new Intl.NumberFormat("ru-RU", {minimumFractionDigits: 2, maximumFractionDigits: 2, signDisplay: "exceptZero"});
  const rub = new Intl.NumberFormat("ru-RU", {style: "currency", currency: "RUB", maximumFractionDigits: 6});
  const clock = new Intl.DateTimeFormat("ru-RU", {
    timeZone: "Europe/Moscow", day: "numeric", month: "short", hour: "2-digit", minute: "2-digit"
  });
  const day = new Intl.DateTimeFormat("sv-SE", {timeZone: "Europe/Moscow", dateStyle: "short"});
  const sessionLabel = new Intl.DateTimeFormat("ru-RU", {timeZone: "Europe/Moscow", day: "numeric", month: "long"});
  const labels = {up: "Растут", down: "Падают", flat: "Без изменений", unknown: "Без динамики", missing: "Без цены"};
  const lastPrices = new Map();
  let layoutKey = "";
  let tiles = new Map();
  let inspected = "";
  let quotesByTicker = new Map();
  const smallPrice = new Intl.NumberFormat("ru-RU", {maximumFractionDigits:6});
  function inspection() {
    const node=get("mapInspection");
    const row=quotesByTicker.get(inspected);
    if(!row){
      const ranked=[...quotesByTicker.values()].filter(x=>x.change!==null).sort((a,b)=>b.change-a.change);
      const name=r=>r.ticker+" "+pct.format(r.change)+"%";
      setText(node, ranked.length>1 && ranked[0].change!==ranked.at(-1).change ?
        "Максимум  "+name(ranked[0])+"     ·     Минимум  "+name(ranked.at(-1)) :
        "Выберите акцию, чтобы открыть график");
      return;
    }
    const values=[row.ticker,row.name,row.sector,priceText(row),observationText(row)];
    if(row.previous && row.change!==null) values.push("Закрытие "+row.previousDate.split("-").reverse().join(".")+" · "+rub.format(row.previous));
    setText(node,values.filter(Boolean).join("  ·  "));
  }
  function selectTile(event){
    const key=event.target.closest("[data-ticker]")?.dataset.ticker||"";
    if(inspected!==key){inspected=key;inspection()}
  }
  function clearTile(event){
    const key=event.relatedTarget instanceof Element && event.currentTarget.contains(event.relatedTarget)?event.relatedTarget.closest("[data-ticker]")?.dataset.ticker:"";
    if(inspected!==key){inspected=key;inspection()}
  }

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

    const price = element("span", "market-tile-price");

    meta.append(element("strong", "", row.ticker), change);
    link.append(meta, price);
    tiles.set(row.ticker, {link, change, price});
    return link;
  }

  function updateTile(row) {
    const dom = tiles.get(row.ticker);
    if(dom.link.dataset.direction!==row.direction)dom.link.dataset.direction=row.direction;
    const heat = row.change===null?0:Math.min(4,Math.ceil(Math.abs(row.change)/.75));
    if(dom.link.dataset.heat!==String(heat))dom.link.dataset.heat=heat;
    const query = new URLSearchParams({ticker: row.ticker});
    if (row.session) query.set("day", row.session);
    const href = "/ai-forecast?" + query;
    if (dom.link.getAttribute("href") !== href) dom.link.setAttribute("href", href);
    const change = row.change === null ? "—" : pct.format(row.change) + "%";
    const price = priceText(row);
    const time = observationText(row) || "Открыть график";
    setText(dom.change, change);
    setText(dom.price, row.price===null?"Нет цены":smallPrice.format(row.price));
    const note = [row.ticker, row.name, row.sector, price, time, row.change === null ? "динамика недоступна" : change, "открыть график"].filter(Boolean).join(", ");
    if(dom.link.getAttribute("aria-label")!==note)dom.link.setAttribute("aria-label",note);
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
    const previous = boardPrice && tradeDay===session && item.previousDate < session && Number.isFinite(item.previousClose) && item.previousClose>0 ? item.previousClose : null;
    return {price, previous, previousDate:previous?item.previousDate:null, priceAt: useCandle ? candle.at : boardPrice ? tradedAt : null, session, change, useCandle, closed: useCandle && candle.closed,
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

    const counts = {up: 0, down: 0, flat: 0, unknown: 0, missing:0};
    const latestSession = rows.reduce((latest, row) => row.session > latest ? row.session : latest, "");
    let priceCount = 0, newestCandle = 0;
    for (const row of rows) {
      if (row.price === null) {
        row.direction = "missing"; counts.missing++;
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
    get("mapCounts").hidden = !rows.length;
    for (const [key, label] of Object.entries(labels)) {
      const part = get("mapBreadth").querySelector('[data-direction="' + key + '"]');
      part.style.flexGrow = counts[key];
      part.hidden = !counts[key];
      const total = get("mapCounts").querySelector('[data-direction="' + key + '"]');
      total.hidden = (key === "unknown" || key === "missing") && !counts[key];
      setText(total, label + " " + counts[key]);
    }

    const filter = get("mapFilter").value;
    const sector=get("mapSector");
    const sectors=[...new Set(rows.map(row=>row.sector))].sort((a,b)=>a.localeCompare(b,"ru"));
    const menuKey=JSON.stringify(sectors);
    if(sector.dataset.list!==menuKey && stocks.length){
      const selected=sector.value;
      sector.replaceChildren(new Option("Все отрасли",""), ...sectors.map(name=>new Option(name,name)));
      sector.dataset.list=menuKey;
      if(sectors.includes(selected))sector.value=selected;
    }
    if(!map.dataset.bound){
      map.dataset.bound="1";
      for(const name of ["pointerover","focusin"])map.addEventListener(name,selectTile);
      for(const name of ["pointerleave","focusout"])map.addEventListener(name,clearTile);
    }
    const shown=rows.filter(row=>(filter==="all"||row.direction===filter)&&(!sector.value||row.sector===sector.value))
      .sort((a,b)=>a.ticker.localeCompare(b.ticker));
    quotesByTicker = new Map(shown.map(row=>[row.ticker,row]));
    setText(get("mapVisible"),"Показано "+shown.length+" из "+rows.length);
    window.TraderTipSignals?.prices(rows);
    const key = JSON.stringify([shown.map(row=>row.ticker),!shown.length && (rows.length?"empty":readState)]);
    if (key !== layoutKey) {
      layoutKey = key;
      const scroll = map.scrollTop;
      const focused = map.contains(document.activeElement) ? document.activeElement.dataset.ticker : "";
      tiles = new Map();
      if (shown.length) {
        const grid = element("div","market-map-grid");
        grid.append(...shown.map(addTile));
        map.replaceChildren(grid);
      } else {
        map.replaceChildren(element("p", "market-map-empty", rows.length ?
          "В этой группе пока нет акций." : readState==="unavailable"?"Котировки недоступны. Повторяем запрос.":"Загружаем список акций…"));
      }
      map.dataset.state = shown.length ? "ready" : "empty";
      map.scrollTop = scroll;
      tiles.get(focused)?.link.focus({preventScroll: true});
    }
    for (const row of shown) updateTile(row);
    inspection();
  }

  window.TraderTipMarketMap = {render, priceObservation, priceText, observationText};
})();

// One cell per instrument. Only the chosen symbol needs a chart or a forecast.
(() => {
  const el=id=>document.getElementById(id);
  const clock=new Intl.DateTimeFormat("ru-RU",{timeZone:"Europe/Moscow",day:"2-digit",month:"2-digit",hour:"2-digit",minute:"2-digit",second:"2-digit"});
  const text=(node,v)=>{if(node.textContent!==v)node.textContent=v};
  const count=n=>Number.isSafeInteger(n)&&n>=0?n:0;
  const cards=new Map();
  let market=new Map();
  function quote(node, ticker){
    const row=market.get(ticker), output=node.querySelector("em");
    const value=row&&row.price!==null ? window.TraderTipMarketMap.priceText(row):"—";
    const source=row && window.TraderTipMarketMap.observationText(row)||"Цена недоступна";
    text(output,value);
    if(output.title!==source)output.title=source;
    if(node.dataset.label){
      const label=node.dataset.label+" · "+value+" · "+source;
      if(node.title!==label){node.title=label;node.setAttribute("aria-label",label)}
    }
  }
  function prices(rows){
    market=new Map(rows.map(row=>[row.ticker,row]));
    for(const [ticker,node] of cards)if(node.parentElement?.id==="signalActive")quote(node,ticker);
  }
  const label={
    waiting_for_bar:"Ждём свечу выхода",monitoring:"Держим позицию",matched:"Сигнал выхода",
    market_unavailable:"Нет данных для выхода",strategy_unavailable:"Нет формулы выхода"
  };
  function describe(p,row,ctx){
    const lab=row?.laboratory, last=row?.execution?.at(-1);
    const decision=()=>window.TraderTipCycleDecision?.summary(ctx.report,p.ticker)?.text;
    const active=ctx.active;
    const n=count(lab?.assigned)+count(lab?.skippedHeld);
    const checked=count(lab?.evaluated), waiting=count(lab?.waitingForBar), missing=count(lab?.unavailable);
    const entries=Array.isArray(lab?.entries)?lab.entries:[];
    const buy=entries.filter(e=>e.state==="evaluated"&&e.signal==="ПОКУПАТЬ").length;
    const sell=entries.filter(e=>e.state==="evaluated"&&e.signal==="ПРОДАВАТЬ").length;
    const detail=lab?.skippedHeld ? "В позиции · формул "+n :
      lab?"Проверено "+checked+" из "+n : p.stage||"Нет расчёта";
    let state="muted", message="Нет сигнала";
    if(last || row?.awaiting?.length || row?.rejections?.length){
      state=last?"event":"warn";message=decision()||"См. решение";
    }else if(lab?.exitState||lab?.skippedHeld){
      state=["market_unavailable","strategy_unavailable"].includes(lab.exitState)?"warn":"held";
      message=lab.profitLock?.state==="triggered"&&lab.profitLock.shadow===false ?
        "Предложен выход":label[lab.exitState]||"Статус выхода неизвестен";
    }else if(buy||sell){
      state=buy&&sell?"warn":buy?"buy":"sell";
      message=[buy?"↑ Лонг "+buy:"",sell?"↓ Шорт "+sell:""].filter(Boolean).join(" · ");
    }else if(missing){message="Нет данных · "+missing;state="warn"}
    else if(waiting){message="Ждём свечу · "+waiting;state="wait"}
    else if(lab && !checked){message="Нет расчёта";state="wait"}
    else if(!lab){
      if(ctx.lab && ctx.complete && row && !p.ready && !["купить","продать"].includes(p.action))return {compact:true,state:"off",message:"Нет назначенных формул"};
      if(ctx.lab){message="Нет сведений";state="wait"}
      else if(p.signalIssue){message="Нет расчёта";state="wait"}
      else if(p.action==="купить"||p.action==="продать"){message=p.action==="купить"?"↑ Купить":"↓ Продать";state=p.action==="купить"?"buy":"sell"}
      else message=p.signal||"Нет сигнала";
    }
    if(!active)state="muted";
    if(!ctx.available||ctx.readFailed)message="Данные устарели";
    return {state,message,detail,n,checked,waiting,missing,buy,sell};
  }
  function show(prep,selected,report,activity,lab,available){
    const host=el("signalOverview");
    if(!host)return;
    const at=Date.parse(report?.completedAt||report?.at),roster=report?.observation?.labRoster;
    const hasCycle=Number.isFinite(at)&&Array.isArray(report?.symbols);
    const by=new Map(hasCycle?report.symbols.map(row=>[row.ticker,row]):[]);
    const historic=report?.restored||activity?.readFailed||window.TraderTipCycleDecision?.historical?.(report,activity);
    const complete=prep?.length===by.size&&!!roster&&!roster.selectionUnavailable&&!roster.rulesNotLoaded&&!roster.withoutObservation&&
      [...by.values()].filter(r=>r.laboratory).length===roster.instruments;
    const active=available&&!historic&&hasCycle;
    const ctx={lab,complete,report,active,available,readFailed:activity?.readFailed};
    const head=el("signalStamp"), reading=el("signalTotals");
    const note=!available?"Данные рынка недоступны":activity?.readFailed?"Связь с движком потеряна":
      historic?"Прошлый цикл":hasCycle?"Последний завершённый цикл":"Ждём расчёт движка";
    text(head,note+(hasCycle?" · "+clock.format(at)+" МСК":""));
    head.dataset.tone=!available||activity?.readFailed?"warn":"";
    if(!prep?.length){text(reading,prep?"Нет бумаг в расчёте":"Загружаем бумаги…");if(!prep)return}
    const assigned=[],other=[];
    const totals={checked:0,buy:0,sell:0,waiting:0,missing:0};
    for(const p of prep){
      const row=by.get(p.ticker), info=describe(p,row,ctx);
      for(const k of Object.keys(totals))totals[k]+=info[k]||0;
      (info.compact?other:assigned).push({p,info});
    }
    const summary=[];
    if(lab&&complete)summary.push("С формулами "+roster.instruments+" из "+prep.length);
    else summary.push("Бумаг "+prep.length);
    if(lab&&hasCycle){
      if(!complete)summary.push("Неполные данные о формулах");
      summary.push("Проверено формул "+totals.checked,"Лонг "+totals.buy,"Шорт "+totals.sell);
      if(totals.waiting)summary.push("Ждут свечи "+totals.waiting);
      if(totals.missing)summary.push("Недоступно "+totals.missing);
    }
    text(reading,prep.length?summary.join("  ·  "):"Нет бумаг в расчёте");
    const seen=new Set();
    const focus=host.contains(document.activeElement)?document.activeElement.dataset.paper:null;
    for(const [id,items] of [["signalActive",assigned],["signalOther",other]]){
      const grid=el(id);
      let next=grid.firstElementChild;
      for(const {p,info} of items){
        seen.add(p.ticker);
        let node=cards.get(p.ticker);
        if(!node){
          node=document.createElement("button");node.type="button";node.dataset.paper=p.ticker;
          node.setAttribute("aria-controls","prepRegion");
          node.append(document.createElement("b"),document.createElement("em"),document.createElement("span"),document.createElement("small"));
          text(node.firstChild,p.ticker);cards.set(p.ticker,node);
        }
        if(node!==next)grid.insertBefore(node,next);
        next=node.nextElementSibling;
        const value=[p.ticker,p.name,info.message,info.detail,"График и решение"].filter(Boolean).join(" · ");
        if(node.dataset.label!==value)node.dataset.label=value;
        if(!info.compact)quote(node,p.ticker);
        else if(node.title!==value){node.title=value;node.setAttribute("aria-label",value)}
        if(node.dataset.state!==info.state)node.dataset.state=info.state;
        const pressed=String(p.ticker===selected);
        if(node.getAttribute("aria-pressed")!==pressed)node.setAttribute("aria-pressed",pressed);
        text(node.children[2],info.message);text(node.lastChild,info.detail||"");
      }
    }
    for(const [ticker,button] of cards)if(!seen.has(ticker)){button.remove();cards.delete(ticker)}
    if(focus&&cards.has(focus)&&document.activeElement!==cards.get(focus))cards.get(focus).focus({preventScroll:true});
    el("signalOthers").hidden=!other.length;
    text(el("signalOtherLabel"),"Без назначенных формул в этом цикле · "+other.length);
    host.dataset.ready=String((hasCycle||!lab||activity?.readFailed)&&!!prep.length);
  }
  window.TraderTipSignals={show,prices};
})();
