(() => {
  "use strict";
  const {report,chart,day,clock,rub,color,timeLabel}=window.TraderTipSession;
  const el=id=>document.getElementById(id);
  const integer=n=>Number.isSafeInteger(n)&&n>=0;
  const fmt=n=>integer(n)?n.toLocaleString("ru-RU"):"—";
  function set(id,v,tone=""){
    const node=el(id);
    if(node.textContent!==v)node.textContent=v;
    if(node.dataset.tone!==tone)node.dataset.tone=tone;
  }
  // Only geometry is remembered. Never put prices, balances or signals in storage.
  // Let the browser restore its own scroll offset against correctly sized sections.
  function reserveLayout(){
    if(!window.TraderTipGeometry)return;
    const {keys,storage,layout,valid,style,sizes:initial}=window.TraderTipGeometry;
    const sections=keys.map(key=>document.querySelector(key));
    if(sections.some(node=>!node)||!window.ResizeObserver){style.remove();return}
    let width=layout(),sizes=initial;
    const defaults=innerWidth<=720?[600,310,0,680,0,0]:innerWidth>1170?[284,128,0,450,0,0]:[555,140,0,480,0,0];
    function reserve(i,px){
      if(valid(px))sections[i].style.setProperty("--desk-space",px+"px");
    }
    keys.forEach((key,i)=>reserve(i,sizes[key]??defaults[i]));
    style.remove();
    const expanded=i=>i===3&&(el("ordersSec").dataset.view!=="now"||el("orderDiagnostics")?.open)||
      i===4&&(el("mapFilter").value!=="all"||el("mapSector").value!=="")||
      i===5&&!el("prepRegion").hidden;
    function release(i){
      sections[i].style.removeProperty("--desk-space");
    }
    let timer;
    function measure(){
      if(layout()!==width){width=layout();sizes={};sections.forEach((_,i)=>release(i))}
      sections.forEach((node,i)=>{
        if(expanded(i))return;
        const h=node.getBoundingClientRect().height;
        if(!h||h>6000)return;
        sizes[keys[i]]=h;
        // Keep small text changes in the same footprint. User actions may change height.
        if(i===0||i===1||i===3)reserve(i,h);
      });
      try{sessionStorage.setItem(storage,JSON.stringify({width,sizes,at:Date.now()}))}catch{}
    }
    const observer=new ResizeObserver(()=>{
      clearTimeout(timer);timer=setTimeout(measure,250);
    });
    function ready(){
      sections.forEach((_,i)=>{if(i!==0&&i!==1&&i!==3)release(i)});
      sections.forEach(n=>observer.observe(n));
      measure();
    }
    const start=Date.now();
    const pending=setInterval(()=>{
      if(Date.now()-start<8500&&(el("prepTicker").disabled||!el("signalOverview").hasAttribute("data-ready")||!el("map").querySelector("[data-ticker]")||
        el("posRows").querySelector(".ldr")||!el("orderFlow").hasAttribute("data-flow")||el("labData").hidden))return;
      clearInterval(pending);ready();
    },150);
    for(const i of [3,4,5]){
      for(const name of ["click","change"])sections[i].addEventListener(name,()=>release(i),true);
    }
    // A missed quote must not collapse the position or its monitoring panel.
    // Reserve only geometry, scoped to the viewport, open position count and tab.
    const portfolio=el("portfolioSec"),watch=el("profitWatch"),orders=el("ordersSec");
    const slots=[portfolio,watch],heights=new Map();
    let count=null,slotWidth=layout(),view=orders.dataset.view;
    function clearSlots(){
      heights.clear();
      for(const node of slots)node.style.removeProperty("min-block-size");
    }
    function syncSlots(){
      if(slotWidth!==layout()){
        slotWidth=layout();clearSlots();
      }
      const positions=watch.querySelectorAll("article").length;
      // During an outage the broker has not confirmed a change of positions.
      if(positions||watch.querySelector(":scope > small")?.dataset.empty==="true"){
        if(count!==positions){count=positions;clearSlots()}
      }
      if(view!==orders.dataset.view){
        view=orders.dataset.view;
        watch.style.removeProperty("min-block-size");
      }
      for(const node of slots){
        const key=node===portfolio?"positions":view==="watch"?"full":"compact";
        const h=node.getBoundingClientRect().height;
        if(!count||!valid(h)||!h)continue;
        const previous=heights.get(key)||0;
        const next=Math.max(h,previous);
        if(next>previous)heights.set(key,next);
        if(node.style.minBlockSize!==next+"px")node.style.minBlockSize=next+"px";
      }
    }
    const slotObserver=new ResizeObserver(syncSlots);
    for(const node of slots)slotObserver.observe(node);
    const modeObserver=new MutationObserver(syncSlots);
    modeObserver.observe(orders,{attributes:true,attributeFilter:["data-view"]});
    modeObserver.observe(watch,{childList:true});
    // The component list always has nine rows. Its disclosure stays independently resizable.
    const profile=document.querySelector("#candidateProfileCard .profile-readout");
    if(profile){
      let measuredWidth=0;
      new ResizeObserver(()=>{
        const {width:w,height:h}=profile.getBoundingClientRect();
        if(!w||!h)return;
        if(measuredWidth!==w){
          measuredWidth=w;
          profile.style.removeProperty("min-block-size");
        }
        const size=profile.getBoundingClientRect().height;
        if(valid(size))profile.style.minBlockSize=size+"px";
      }).observe(profile);
    }
    window.addEventListener("resize",()=>{if(layout()!==width)measure();syncSlots()});
  }
  reserveLayout();
  const plot=chart(el("sessionChart"),el("sessionLegend"));
  let last="", until=0;
  const orders=el("ordersSec");
  const tabs=orders.querySelector(".desk-controls");
  const rail=orders.querySelector(".decision-rail");
  const watch=orders.querySelector('[data-desk="watch"]');
  const events=el("ordersEvents").closest("details");
  const journal=el("recordedOrderHistory").closest("details");
  function switchTo(view){
    orders.dataset.view=view;
    for(const b of tabs.querySelectorAll("button"))b.setAttribute("aria-pressed",b.dataset.desk===view);
    if(view==="history")journal.open=true;
  }
  for(const b of orders.querySelectorAll("[data-desk],[data-show]")){
    b.addEventListener("click",()=>switchTo(b.dataset.desk||b.dataset.show));
  }
  journal.classList.add("trade-history");events.classList.add("trade-history");
  tabs.hidden=false;switchTo("now");
  function update(data,validUntil){
    until=validUntil||0;
    const obs=data?.decision?.observation;
    const stamp=data?.decision?.completedAt||obs?.finishedAt;
    const known=data&&Date.now()<=until;
    const open=known&&Array.isArray(data.orders)?data.orders:null;
    const pending=known&&Array.isArray(data.pending)?data.pending.length:null;
    const current=open?.filter(row=>row.orderId&&!row.stateIssue&&["в работе","частично исполнена"].includes(row.status));
    set("deskOrders",known?"В работе "+fmt(current?.length)+" · Ждут подтверждения "+fmt(pending):"Заявки требуют сверки",known?"":"warn");
    rail.hidden=false;
    const available=known&&obs&&Number.isFinite(Date.parse(stamp));
    rail.toggleAttribute("data-offline",!known);
    if(!available){
      const cached=!known&&el("orderFlow").dataset.flow;
      set("decisionStamp",cached?"Связь прервана. Ниже показан предыдущий ответ движка.":"Ждём подтверждения решения движка","warn");
      for(const id of ["deskStrategies","deskSignals","deskCandidates","deskAttempts"])set(id,"—");
    }else{
      const roster=obs.labRoster;
      orders.querySelector("[data-flow-status]")?.toggleAttribute("data-error",obs.placementErrors>0);
      set("decisionStamp",(data.decision.restored?"Сохранённый расчёт":"Последний расчёт")+" · "+timeLabel(stamp)+" МСК"+
        (roster&&!roster.selectionUnavailable?" · "+fmt(roster.instruments)+" бумаг · "+fmt(roster.assignments)+" назначений":""),
        data.decision.restored?"warn":"");
      set("deskStrategies",fmt(roster?.selectionUnavailable?null:roster?.strategies));
      set("deskSignals",fmt(obs.buySignals));set("deskCandidates",fmt(obs.decisions));
      set("deskAttempts",fmt(obs.placementAttempts),obs.placementErrors?"warn":"");
    }
  }
  const syncWatch=()=>{
    const hidden=el("profitWatch").hidden;
    watch.hidden=hidden;
    if(hidden&&orders.dataset.view==="watch")switchTo("now");
  };
  new MutationObserver(syncWatch).observe(el("profitWatch"),{attributes:true,attributeFilter:["hidden"]});
  syncWatch();
  window.TraderTipDesk={update};
  function poll(read,delay,onError){
    let busy=false;
    const tick=async()=>{
      if(busy||document.hidden)return;
      busy=true;
      const ctl=new AbortController(), timer=setTimeout(()=>ctl.abort(),8000);
      try{
        await read(async path=>{
          const r=await fetch("/api/"+path,{cache:"no-store",signal:ctl.signal});
          if(!r.ok)throw Error("request");
          return r.json();
        });
      }catch{onError()}finally{clearTimeout(timer);busy=false}
    };
    document.addEventListener("visibilitychange",tick);
    setInterval(tick,delay);tick();
  }
  poll(async get=>{
    const date=day();
    const d=await get("analytics?from="+date+"&to="+date+"&group=ticker");
    const {s,points,fees}=report(d);
    if(date!==day()||points.some(p=>day(p.t.exitTime)!==date))throw Error("range");
    const key=JSON.stringify([date,points]);
    if(key!==last){
      set("sessionTotal",rub(s.total),color(s.total));
      set("sessionCounts","Закрыто "+fmt(s.count)+" · В плюс "+fmt(points.filter(p=>p.trade>0).length)+" · В минус "+fmt(s.losses));
      plot.set(points,"Сегодня закрытых сделок пока нет");last=key;
    }
    set("sessionStamp","Комиссии "+rub(fees,false)+" · Журнал сделок · "+clock(Date.now())+" МСК");
  },15000,()=>{
    last="";plot.set([],"Нет подтверждённого итога");set("sessionTotal","—");
    set("sessionCounts","");set("sessionStamp","Журнал недоступен. Повторим через 15 секунд.","warn");
  });
  function progress(id,value,max){
    const bar=el(id);bar.max=Math.max(1,max);bar.value=value;
  }
  poll(async get=>{
    const q=await get("research/strategy-ideas?action=queue");
    const c=q.counts??{}, waiting=c.queued??0, busy=(c.running??0)+(c.cancelling??0);
    const age=Date.now()-Date.parse(q.observedAt);
    const finished=q.total-waiting-busy;
    if(!Number.isFinite(age)||age>60000||age< -10000||![busy,waiting,q.total,finished].every(integer)||
        !Object.values(c).every(integer)||Object.values(c).reduce((n,v)=>n+v,0)!==q.total)throw Error("queue");
    const live=q.state==="running"&&!q.storagePaused;
    const status={running:busy?"В работе "+fmt(busy):"Ожидаем расчёта",paused:"На паузе",done:"Запуск завершён",idle:"Нет запуска"};
    set("labState",q.storagePaused?"Недостаточно места на диске":status[q.state]||"Проверьте очередь",
      q.storagePaused||q.state==="paused"?"warn":"");
    set("labTime",clock(q.observedAt)+" МСК");
    el("labData").hidden=!q.total;
    set("labFinished",fmt(finished)+" / "+fmt(q.total));
    progress("labBar",finished,q.total);
    set("labSub","Рассчитано полностью "+fmt(c.complete??0)+" · В очереди "+fmt(waiting));
    const current=q.runningSessions, steps=q.runningSteps;
    el("labCurrent").hidden=!(live&&integer(current?.done)&&integer(current?.total)&&current.total>0&&current.done<=current.total);
    if(!el("labCurrent").hidden){
      set("labSessions",fmt(current.done)+" / "+fmt(current.total));
      progress("labSessionBar",current.done,current.total);
      const est=q.sessionEstimate;
      const eta=est?.jobs && Date.parse(est.finishAt)>Date.now() && q.attention?.kind!=="stalled" ?
        " · Этап ≈ "+(day(est.finishAt)===day()?clock(est.finishAt).slice(0,5):timeLabel(est.finishAt))+" МСК ("+fmt(est.jobs)+" зад.)":"";
      set("labSteps",(steps?.total?"Шаги "+fmt(steps.done)+" / "+fmt(steps.total):"")+eta);
    }
    const mins=Math.floor((Date.parse(q.observedAt)-Date.parse(q.attention?.since))/60000);
    const alert={no_results:"Нет новых итогов",stalled:"Нет прогресса"}[q.attention?.kind];
    el("labAlert").hidden=!(live&&alert&&mins>=0);
    if(!el("labAlert").hidden)set("labAlert",alert+" "+(mins>=60?Math.floor(mins/60)+" ч ":"")+mins%60+" мин","warn");
  },10000,()=>{
    el("labData").hidden=true;set("labTime","");set("labState","Нет свежих данных очереди","warn");
  });
  poll(async get=>{
    const [opt,grid,auto]=await Promise.all(["tune/opt/state","tune/grid/state","tune/state"].map(get));
    if(typeof opt.running!=="boolean"||typeof grid.running!=="boolean")throw Error("tune");
    const text=(src,label)=>src.running?label+(src.total?" "+fmt(src.done)+" / "+fmt(src.total):""):"";
    const active=[text(opt,"Поиск"),text(grid,"Перебор")].filter(Boolean).join(" · ");
    set("tuneMode",active||(auto.mode==="observe"?"Наблюдение · поиска нет":"Поиск не запущен"));
    el("tuneMode").title="Автонастройка · "+clock(Date.now())+" МСК";
  },30000,()=>set("tuneMode","Нет данных","warn"));
  setInterval(()=>{if(until&&Date.now()>until)update(null)},1000);
})();
