(() => {
  "use strict";
  const {report,chart,day,clock,rub,color}=window.TraderTipSession;
  const el=id=>document.getElementById(id);
  const esc=v=>String(v??"").replace(/[&<>"']/g,c=>({"&":"&amp;","<":"&lt;",">":"&gt;",'"':"&quot;","'":"&#39;"}[c]));
  const num=(v,places=2)=>v.toLocaleString("ru-RU",{minimumFractionDigits:places,maximumFractionDigits:places});
  const factor=v=>v<0?"∞":num(v);
  const percent=v=>num(v*100,1)+"%";
  const period=el("periods"), ticker=el("ticker"), group=el("group"), from=el("from"), to=el("to");
  const params=new URLSearchParams(location.search);
  const plot=chart(el("chart"),el("chartLegend"),selectTrade);
  const pageSize=50;
  let page=0, trades=[], groups=[], sortBy="pnl", direction=-1, controller=null, signature="", preset=null;
  document.querySelectorAll(".sidebar-sections").forEach(node=>node.remove());
  function set(id,text,tone=""){
    el(id).textContent=text;
    el(id).dataset.tone=tone;
  }
  function status(state,text){
    set("reportState",text);
    el("reportState").dataset.state=state;
  }
  function clear(message){
    signature="";trades=[];groups=[];page=0;
    for(const id of ["vTotal","vCount","vWR","vAvg","vPF","vDelta","vGross","vDD"])set(id,"—");
    for(const id of ["groupsBox","tradesBox","contributions"])set(id,message);
    el("tradePages").hidden=true;
    plot.set([],message);
  }
  // A refresh keeps the same DOM until the new report passes all checks.
  // Restore the visible trade even if a newer close moved it to another page.
  let displayedQuery="";
  const tables=["groupsBox","tradesBox"];
  function loading(start){
    for(const id of tables){
      const box=el(id);
      if(start){
        if(box.querySelector("table"))box.style.setProperty("--loading-size",box.offsetHeight+"px");
        box.setAttribute("aria-busy","true");
      }else{
        box.removeAttribute("aria-busy");
        box.style.removeProperty("--loading-size");
      }
    }
  }
  function keepPlace(){
    const box=el("tradesBox");
    const row=[...box.querySelectorAll("[data-close]")].find(r=>r.getBoundingClientRect().bottom>box.getBoundingClientRect().top+40);
    const anchor=row&&trades[Number(row.dataset.close)];
    const focus=document.activeElement;
    return {id:anchor?.id,offset:row?row.getBoundingClientRect().top-box.getBoundingClientRect().top:0,
      selected:trades[Number(focus.closest("[data-close]")?.dataset.close)]?.id,
      link:focus.matches("a"),sort:focus.dataset.sort,stock:focus.dataset.stock,
      scrollers:[...tables,"contributions"].map(id=>[id,el(id).scrollTop,el(id).scrollLeft])};
  }
  function restorePlace(saved){
    for(const [id,top,left] of saved.scrollers)el(id).scrollTo({top,left,behavior:"instant"});
    const find=id=>id&&document.querySelector('[data-close="'+trades.findIndex(t=>t.id===id)+'"]');
    const row=find(saved.id);
    const box=el("tradesBox");
    if(row&&saved.scrollers[1][1]>0)box.scrollTop+=row.getBoundingClientRect().top-box.getBoundingClientRect().top-saved.offset;
    let focus=find(saved.selected);
    if(saved.link)focus=focus?.querySelector("a");
    if(saved.sort)focus=[...el("groupsBox").querySelectorAll("[data-sort]")].find(n=>n.dataset.sort===saved.sort);
    if(saved.stock)focus=[...document.querySelectorAll("[data-stock]")].find(n=>n.dataset.stock===saved.stock);
    focus?.focus({preventScroll:true});
  }
  function addTicker(value,name){
    if(!value || Array.from(ticker.options).some(o=>o.value===value))return;
    ticker.add(new Option(name?value+" — "+name:value,value));
  }
  function chooseTicker(value){addTicker(value);ticker.value=value;load()}
  function contributions(list){
    const amounts=new Map();
    for(const t of list)amounts.set(t.ticker,(amounts.get(t.ticker)??0)+t.pnl);
    const sorted=[...amounts].sort((a,b)=>b[1]-a[1]);
    const max=Math.max(.01,...sorted.map(row=>Math.abs(row[1])));
    el("contributions").innerHTML=sorted.map(([key,value])=>
      '<button class="share-row" data-stock="'+esc(key)+'" data-tone="'+color(value)+'">'+
      '<b>'+esc(key)+'</b><span class="share-track"><i style="width:'+Math.abs(value)/max*100+'%"></i></span>'+
      '<strong>'+rub(value)+'</strong></button>').join("") || "Нет закрытых сделок";
  }
  const weekdays={Monday:"Понедельник",Tuesday:"Вторник",Wednesday:"Среда",Thursday:"Четверг",Friday:"Пятница",Saturday:"Суббота",Sunday:"Воскресенье"};
  function renderGroups(){
    const box=el("groupsBox");
    set("groupsTitle","Результаты · "+group.selectedOptions[0].text);
    if(!groups.length){box.textContent="Нет закрытых сделок";return}
    const cols={key:group.value==="ticker"?"Акция":"Группа",pnl:"Итог",count:"Сделок",wins:"Без убытка",winRate:"Доля",avgPnl:"Средняя",profitFactor:"Прибыль / убыток"};
    const value=g=>sortBy==="profitFactor"&&g.profitFactor<0?Infinity:g[sortBy];
    const sorted=groups.slice().sort((a,b)=>direction*(sortBy==="key"?a.key.localeCompare(b.key,"ru"):value(a)-value(b)));
    const header=Object.entries(cols).map(([key,title])=>'<th aria-sort="'+(key!==sortBy?"none":direction===1?"ascending":"descending")+
      '"><button data-sort="'+key+'">'+title+(key===sortBy?(direction>0?" ↑":" ↓"):"")+'</button></th>').join("");
    box.innerHTML='<table class="pulse-table"><thead><tr>'+header+'</tr></thead><tbody>'+sorted.map(g=>{
      const key=group.value==="weekday"?weekdays[g.key]||g.key:g.key;
      const name=group.value==="ticker"?'<button class="pulse-link" data-stock="'+esc(key)+'">'+esc(key)+'</button>':esc(key);
      return '<tr><td>'+name+'</td><td data-tone="'+color(g.pnl)+'">'+rub(g.pnl)+'</td><td>'+g.count+'</td><td>'+g.wins+
        '</td><td>'+percent(g.winRate)+'</td><td>'+rub(g.avgPnl)+'</td><td>'+factor(g.profitFactor)+'</td></tr>';
    }).join("")+'</tbody></table>';
  }
  function strategyInfo(t){
    const {id, strategy: originalStrategy} = t.entryDecision || {};
    const source = originalStrategy === "api-request" ? "Запрос через API" : originalStrategy;
    const decision = !t.entryDecisionIssue && typeof id === "string" && /^[0-9a-f]{64}$/.test(id)
      ? `<small class="d-block text-body-secondary" data-entry-decision-id="${id}" title="${id}">Решение входа ${id.slice(0,12)}${source && originalStrategy !== t.strategy ? " · "+esc(source) : ""}</small>` : "";
    const strategy = t.strategy === "api-request" ? "Запрос через API" : t.strategy || "—";
    const ref = decision && window.tradeStrategyLinks.find(t.strategyLink, id, originalStrategy);
    const strategyLink = ref
      ? '<a class="fw-semibold text-decoration-underline" href="'+esc(ref.href)+'">'+esc(ref.label)+' ↗</a>'+
        (ref.migrated ? '<small class="d-block text-body-secondary">Формула после переноса</small>' : '')
      : '<span>'+esc(strategy)+'</span>';

    return strategyLink+decision;
  }
  function renderTrades(){
    const box=el("tradesBox"), start=page*pageSize;
    el("tradePages").hidden=trades.length<=pageSize;
    if(!trades.length){box.textContent="Нет закрытых сделок";return}
    el("prevTrades").disabled=page===0;
    el("nextTrades").disabled=start+pageSize>=trades.length;
    set("tradeRange",(start+1)+"–"+Math.min(start+pageSize,trades.length)+" из "+trades.length);
    const stamp=v=>Number.isFinite(Date.parse(v))?new Date(v).toLocaleString("ru-RU",{timeZone:"Europe/Moscow"}):"—";
    const price=v=>num(v,v<10?3:2);
    box.innerHTML='<table class="pulse-table deals"><thead><tr><th>Акция</th><th>Итог · % входа</th><th>Комиссия</th>'+
      '<th>Вход → выход</th><th>Открытие и закрытие</th><th>Стратегия и выход</th></tr></thead><tbody>'+
      trades.slice(start,start+pageSize).map((t,i)=>
        '<tr tabindex="-1" data-close="'+(start+i)+'"><td><b>'+esc(t.ticker)+'</b><small>'+(t.isShort?"Шорт":"Лонг")+' · '+t.qty+' шт.</small></td>'+
        '<td data-tone="'+color(t.pnl)+'">'+rub(t.pnl)+'<small>'+(t.pnlPct>0?"+":"")+num(t.pnlPct)+'%</small></td>'+
        '<td>'+rub(t.commission,false)+'</td><td>'+price(t.entryPrice)+' → '+price(t.exitPrice)+'</td>'+
        '<td>'+stamp(t.entryTime)+'<small>'+stamp(t.exitTime)+'</small></td><td>'+strategyInfo(t)+
        '<small>'+esc(t.reason||"Причина не указана")+'</small></td></tr>'
      ).join("")+'</tbody></table>';
  }
  function selectTrade(t){
    const i=trades.indexOf(t);
    if(i<0)return;
    page=Math.floor(i/pageSize);renderTrades();
    const row=document.querySelector('[data-close="'+i+'"]');
    row.focus({preventScroll:true});row.scrollIntoView({block:"center"});
  }
  function range(n){
    const today=day();
    from.value=n?day(Date.parse(today+"T12:00:00Z")-(n-1)*86400000):"";
    to.value=n?today:"";
    preset=n;
  }
  function setMode(mode){
    plot.mode(mode);
    el("chartModes").querySelectorAll("button").forEach(b=>b.setAttribute("aria-pressed",b.dataset.mode===mode));
  }
  function syncURL(query){
    const url=new URLSearchParams(query);
    if(preset!==null)url.set("days",preset);
    const mode=el("chartModes").querySelector('[aria-pressed="true"]').dataset.mode;
    if(mode!=="total")url.set("mode",mode);
    history.replaceState(null,"",location.pathname+"?"+url+location.hash);
  }
  function query(){
    const q=new URLSearchParams({group:group.value});
    for(const field of [from,to,ticker])if(field.value)q.set(field.id,field.value);
    return q;
  }
  async function load(auto=false){
    if(auto&&controller)return;
    controller?.abort();controller=null;
    if(preset!==null)range(preset);
    period.querySelectorAll("button").forEach(b=>b.setAttribute("aria-pressed",Number(b.dataset.days)===preset));
    el("allTickers").hidden=!ticker.value;
    if(!from.validity.valid||!to.validity.valid||from.value&&to.value&&from.value>to.value){
      const msg="Проверьте даты. Начало периода должно быть не позже окончания.";
      loading(false);clear(msg);status("error",msg);return;
    }
    const q=query();
    syncURL(q);
    const ctl=new AbortController();controller=ctl;
    const timer=setTimeout(()=>ctl.abort(),8000);
    const same=signature && displayedQuery===q.toString();
    if(!same){loading(true);clear("Загружаем сделки…")}
    if(!auto||!signature)status("loading","Обновляем отчёт…");
    try{
      const res=await fetch("/api/analytics?"+q,{cache:"no-store",signal:ctl.signal});
      if(!res.ok)throw Error("http");
      const data=await res.json();
      if(controller!==ctl)return;
      const {s,fees,points,drawdown}=report(data);
      const rows=data.groups??[], eq=data.equity??[];
      if(!Array.isArray(rows)||!Array.isArray(eq)||eq.some(p=>typeof p?.date!=="string"||!Number.isFinite(p.pnl))||
         rows.some(g=>typeof g?.key!=="string"||![g.pnl,g.count,g.avgPnl,g.winRate,g.wins,g.profitFactor].every(Number.isFinite))||
         rows.reduce((n,g)=>n+g.count,0)!==s.count || Math.abs(rows.reduce((n,g)=>n+g.pnl,0)-s.total)>.005)throw Error("totals");
      const key=JSON.stringify([q.toString(),data.trades,rows,s]);
      if(signature!==key){
        const saved=same?keepPlace():null;
        groups=rows;trades=points.map(p=>p.t).reverse();
        const anchor=saved?.id && (page||el("tradesBox").scrollTop>0)?trades.findIndex(t=>t.id===saved.id):-1;
        page=!same?0:anchor>=0?Math.floor(anchor/pageSize):Math.min(page,Math.max(0,Math.ceil(trades.length/pageSize)-1));
        set("vDelta",rub(fees,false));set("vGross",rub(s.total+fees));
        set("vDD",s.count?rub(drawdown):"—",color(drawdown));
        set("vTotal",rub(s.total),color(s.total));set("vCount",s.count);
        set("vWR",s.count?s.wins+" / "+s.count+" · "+percent(s.winRate):"—");
        set("vPF",s.count?factor(s.profitFactor):"—");
        set("vAvg",s.count?rub(s.total/s.count):"—",color(s.total));
        plot.set(points);contributions(trades);renderGroups();renderTrades();signature=key;displayedQuery=q.toString();
        if(saved)restorePlace(saved);
      }
      status(s.count?"ready":"empty",(s.count?"Журнал сделок":"Нет закрытых сделок")+" · "+clock(Date.now())+" МСК");
    }catch(e){
      if(controller!==ctl)return;
      const msg=e.message==="totals"?"Суммы отчёта расходятся со сделками. Обновите данные.":"Отчёт недоступен. Нажмите «Обновить».";
      clear(msg);status("error",msg);
    }finally{
      clearTimeout(timer);
      if(controller===ctl){loading(false);controller=null}
    }
  }
  el("apply").onclick=()=>load();
  el("allTickers").onclick=()=>chooseTicker("");
  for(const field of [from,to,group,ticker])field.onchange=()=>{
    if(field===from||field===to)preset=null;
    load();
  };
  el("prevTrades").onclick=()=>{page--;renderTrades()};
  el("nextTrades").onclick=()=>{page++;renderTrades()};
  document.querySelector(".performance").addEventListener("click",e=>{
    const button=e.target.closest("button");
    if(!button)return;
    const {days,mode,stock,sort}=button.dataset;
    if(days!==undefined){range(Number(days));load()}
    if(mode){setMode(mode);syncURL(query())}
    if(stock)chooseTicker(stock);
    if(sort){
      direction=sortBy===sort?-direction:sort==="key"?1:-1;
      sortBy=sort;renderGroups();
      el("groupsBox").querySelector('[data-sort="'+sort+'"]').focus({preventScroll:true});
    }
  });
  if(["0","1","7","30","90"].includes(params.get("days")))range(Number(params.get("days")));
  else if(params.has("from")||params.has("to")||params.has("group")){
    from.value=params.get("from")||"";to.value=params.get("to")||"";
  }else range(1);
  if([...group.options].some(o=>o.value===params.get("group")))group.value=params.get("group");
  const initial=(params.get("ticker")||"").trim().toUpperCase();
  addTicker(initial);ticker.value=initial;
  if(["trade","drawdown"].includes(params.get("mode")))setMode(params.get("mode"));
  fetch("/api/stocks",{signal:AbortSignal.timeout(8000)}).then(r=>r.json()).then(list=>{
    for(const s of list)addTicker(s.ticker,s.name);
  }).catch(()=>{ticker.title="Список акций недоступен. Выберите акцию в отчёте."});
  const refresh=()=>{
    if(!document.hidden && (preset!==null||!to.value||to.value>=day()))load(true);
  };
  load();setInterval(refresh,15000);document.addEventListener("visibilitychange",refresh);
})();
