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
  const control=t=>typeof t.strategy==="string" && t.strategy.startsWith("Sandbox QA ");
  function verifiedFees(t){
    return t.commissionSource==="broker" && t.cashFlow?.UnconfirmedFees===false &&
      Number.isFinite(t.commission) && t.commission>=0 && Number.isFinite(t.cashFlow.FeesRub) && Math.abs(t.cashFlow.FeesRub-t.commission)<.000001;
  }
  function onPurchases(list){
    let paid=0,net=0;
    for(const t of list){
      const c=t.cashFlow;
      if(!verifiedFees(t) || t.isShort || c.Short!==false || c.SeedShares!==0 || c.Ticker!==t.ticker ||
        !Number.isSafeInteger(t.qty) || t.qty<=0 || c.EntryShares!==t.qty || c.ExitShares!==t.qty ||
        !Number.isFinite(c.EntryNotionalRub) || c.EntryNotionalRub<=0 ||
        !Number.isFinite(c.ExitNotionalRub) || c.ExitNotionalRub<=0 ||
        Math.abs(c.ExitNotionalRub-c.EntryNotionalRub-c.FeesRub-t.pnl)>=.000001)return null;
      paid+=c.EntryNotionalRub;
      net+=t.pnl;
    }
    const value=net/paid*10000;
    return paid>0 && Number.isFinite(paid) && Number.isFinite(value)?value:null;
  }
  function breakdown(list){
    const qa=list.filter(control);
    const confirmed=list.every(verifiedFees);
    set("netTitle",confirmed?"Закрытые сделки · после комиссий":"Закрытые сделки · предварительный итог");
    el("pendingFees").hidden=confirmed;
    const qaNet=qa.reduce((sum,t)=>sum+t.pnl,0);
    el("qaResult").hidden=el("restResult").hidden=!qa.length;
    set("qaLabel","Контрольные сделки · "+qa.length);
    set("vQA",rub(qaNet),color(qaNet));
    const rest=list.reduce((sum,t)=>sum+t.pnl,0)-qaNet;
    set("vRest",rub(rest),color(rest));
    const lost=list.filter(t=>t.pnl<=0 && t.pnl+t.commission>1e-7).length;
    el("costResult").hidden=!lost || !confirmed;
    set("vCostCount",lost+" из "+list.length);
    const scaled=onPurchases(list);
    el("onPaid").hidden=scaled===null;
    set("vOnPaid",rub(scaled),scaled===null?"":color(scaled));
  }
  function pairGroups(list){
    const rows=new Map();
    for(const t of list){
      const qa=control(t), decision=t.entryDecision;
      const link=!qa && !t.entryDecisionIssue && decision?.ticker===t.ticker &&
        window.tradeStrategyLinks.find(t.strategyLink,decision.id,"");
      const direction=t.isShort?"шорт":"лонг";
      const label=qa?"Контрольные сделки":link?.label||"Без подтверждённой версии";
      const id=JSON.stringify([t.ticker,direction,qa,link?.href,link?.migrated]);
      if(!rows.has(id)){
        const revision=link?t.strategyLink.revision.replace(/^IDEA-/,"").slice(0,10):"";
        rows.set(id,{id,key:[t.ticker,label,direction,revision].join(" "),ticker:t.ticker,label,direction,revision,link,trades:[]});
      }
      rows.get(id).trades.push(t);
    }
    return [...rows.values()].map(row=>{
      const a=row.trades, pnl=a.reduce((n,t)=>n+t.pnl,0), confirmed=a.every(verifiedFees);
      const fees=confirmed?a.reduce((n,t)=>n+t.commission,0):null;
      return {...row,count:a.length,positive:confirmed?a.filter(t=>t.pnl>0).length:null,pnl:confirmed?pnl:null,fees,
        gross:confirmed?pnl+fees:null,scaled:onPurchases(a)};
    });
  }
  function exitLabel(reason){
    const text=typeof reason==="string"?reason.trim().toLowerCase():"";
    if(!text)return "Причина не указана";
    if(text==="выход по формуле лаборатории")return "Формула Лаборатории";
    if(text.startsWith("проактивная фиксация · "))return "Проактивная фиксация";
    if(text.startsWith("проактивное сопровождение · "))return "Проактивное сопровождение";
    if(/^панический стоп(?: шорта)?(?: \(|: )/.test(text))return "Панический стоп";
    if(/^стоп-лосс(?:$|: | \(| t3489: )/.test(text))return "Стоп-лосс";
    if(/^выход по сроку удержания стратегии №\d+/.test(text))return "Срок удержания";
    return "Другая причина";
  }
  function exitDetails(g,expanded){
    const rows=new Map();
    for(const t of g.trades){
      const label=exitLabel(t.reason);
      if(!rows.has(label))rows.set(label,{label,count:0,net:0,confirmed:true});
      const r=rows.get(label);
      r.count++;r.net+=t.pnl;r.confirmed&&=verifiedFees(t);
    }
    const parts=[...rows.values()].sort((a,b)=>a.net-b.net);
    if(parts.length===1)return '<small class="exit-cause">'+parts[0].label+'</small>';
    return '<details class="pair-exits" data-pair="'+esc(g.id)+'"'+(expanded.has(g.id)?' open':'')+'>'+
      '<summary>Причины выхода · '+parts.length+'</summary><ul>'+parts.map(r=>
        '<li><span>'+r.label+' × '+r.count+'</span>'+(r.confirmed?
          '<strong data-tone="'+color(r.net)+'">'+rub(r.net)+'</strong>':'<small>Комиссия не подтверждена</small>')+'</li>'
      ).join("")+'</ul></details>';
  }
  let checkExpiry;
  function resetCheck(message=""){
    clearTimeout(checkExpiry);
    for(const id of ["checkedEquity","checkedChange","checkedClosed","checkedGap"])set(id,"—");
    set("checkedRate","");
    set("checkMessage",message);
  }
  function checkScope(){
    const all=!from.value && !to.value && !ticker.value && from.validity.valid && to.validity.valid;
    el("checkScope").hidden=all;
    el("checkBody").hidden=!all;
    return all;
  }
  function readRub(id){
    const s=el(id).value.trim().replace(/[ \u00a0\u202f]/g,"").replace(",",".").replace("−","-");
    return /^-?\d{1,12}(\.\d{1,2})?$/.test(s)?Number(s):NaN;
  }
  function showCheck(p,s){
    const start=readRub("startRub"), flow=readRub("flowRub");
    if(!(start>0) || !Number.isFinite(flow)){
      resetCheck("Укажите положительную сумму на старте и сумму переводов с точностью до копеек.");
      return;
    }
    const now=Date.now(), at=Date.parse(p?.retrievedAt), until=Date.parse(p?.validUntil);
    if(p?.live!==true || typeof p.sandbox!=="boolean" || p.valuation!=="broker_market" ||
       !Array.isArray(p.positions) || !Number.isFinite(p.deposit) ||
       !(at<=now && now-at<15000 && now<until && until-at<=15000)){
      resetCheck("Нет свежей рыночной оценки брокера. Повторите сверку.");
      return;
    }
    const change=p.deposit-start-flow, gap=change-s.total;
    const pct=flow===0?num(change/start*100,4)+"% к старту":"";
    const uncertain=!trades.every(verifiedFees);
    const detail=uncertain?"Не все комиссии подтверждены брокером.":
      p.positions.length?"Есть открытые позиции. В стоимость счёта входит их рыночная оценка.":
      Math.abs(gap)<.005?"Позиций нет. Суммы совпали до копейки.":
      "Проверьте старт, переводы, другие операции и полноту журнала.";
    resetCheck((p.sandbox?"SANDBOX":"REAL")+" · Брокер · "+clock(at)+" МСК · "+detail);
    set("checkedEquity",rub(p.deposit,false));
    set("checkedChange",rub(change),color(change));
    set("checkedRate",pct,color(change));
    set("checkedClosed",rub(s.total),color(s.total));
    set("checkedGap",rub(gap),Math.abs(gap)>=.005?"warn":"");
    checkExpiry=setTimeout(()=>resetCheck("Оценка устарела. Повторите сверку."),until-now);
  }
  function clear(message){
    signature="";trades=[];groups=[];page=0;
    breakdown([]);resetCheck(message);
    for(const id of ["vTotal","vCount","vWR","vAvg","vPF","vDelta","vGross","vDD"])set(id,"—");
    for(const id of ["groupsBox","tradesBox","contributions"])set(id,message);
    el("tradePages").hidden=true;
    el("pairNote").hidden=true;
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
      pair:focus.closest(".pair-exits")?.dataset.pair,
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
    if(saved.pair)focus=[...el("groupsBox").querySelectorAll(".pair-exits")].find(n=>n.dataset.pair===saved.pair)?.querySelector("summary");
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
    const sorted=[...amounts].sort((a,b)=>Math.abs(b[1])-Math.abs(a[1]) || a[0].localeCompare(b[0],"ru"));
    const max=Math.max(.01,...sorted.map(row=>Math.abs(row[1])));
    el("contributions").innerHTML=sorted.map(([key,value])=>
      '<button class="share-row" data-stock="'+esc(key)+'" data-tone="'+color(value)+'">'+
      '<b>'+esc(key)+'</b><span class="share-track"><i style="width:'+Math.abs(value)/max*100+'%"></i></span>'+
      '<strong>'+rub(value)+'</strong></button>').join("") || "Нет закрытых сделок";
  }
  const weekdays={Monday:"Понедельник",Tuesday:"Вторник",Wednesday:"Среда",Thursday:"Четверг",Friday:"Пятница",Saturday:"Суббота",Sunday:"Воскресенье"};
  function renderGroups(){
    const box=el("groupsBox");
    const paired=group.value==="pair";
    const expanded=new Set([...box.querySelectorAll(".pair-exits[open]")].map(n=>n.dataset.pair));
    el("pairNote").hidden=!paired || !groups.length;
    set("groupsTitle","Результаты · "+group.selectedOptions[0].text);
    if(!groups.length){box.textContent="Нет закрытых сделок";return}
    const cols=paired?{key:"Акция и стратегия",pnl:"После комиссий",count:"Сделок",positive:"В плюс",gross:"До комиссий",fees:"Комиссии",scaled:"На 10 000 ₽ покупок"}:
      {key:group.value==="ticker"?"Акция":"Группа",pnl:"Итог",count:"Сделок",wins:"Без убытка",winRate:"Доля",avgPnl:"Средняя",profitFactor:"Прибыль / убыток"};
    const value=g=>sortBy==="profitFactor"&&g.profitFactor<0?Infinity:g[sortBy];
    const sorted=groups.slice().sort((a,b)=>{
      if(value(a)===null || value(b)===null)return Number(value(a)===null)-Number(value(b)===null);
      return direction*(sortBy==="key"?a.key.localeCompare(b.key,"ru"):value(a)-value(b));
    });
    const header=Object.entries(cols).map(([key,title])=>'<th aria-sort="'+(key!==sortBy?"none":direction===1?"ascending":"descending")+
      '"><button data-sort="'+key+'">'+title+(key===sortBy?(direction>0?" ↑":" ↓"):"")+'</button></th>').join("");
    box.innerHTML='<table class="pulse-table'+(paired?' pair-table':'')+'"><thead><tr>'+header+'</tr></thead><tbody>'+sorted.map(g=>{
      if(paired){
        const name=g.link?'<a href="'+esc(g.link.href)+'">'+esc(g.label)+' ↗</a>':esc(g.label);
        const tag=g.link?' · '+esc(g.revision)+(g.link.migrated?' · после переноса':''):'';
        const cell=(key,text,tone="")=>'<td data-label="'+cols[key]+'" data-tone="'+tone+'">'+text+'</td>';
        return '<tr><td><button class="pulse-link" data-stock="'+esc(g.ticker)+'">'+esc(g.ticker)+'</button> · '+name+
          '<small>'+g.direction+tag+'</small>'+exitDetails(g,expanded)+'</td>'+
          cell("pnl",g.fees===null?'—<small>Комиссия не подтверждена</small>':rub(g.pnl),g.fees===null?"":color(g.pnl))+cell("count",g.count)+
          cell("positive",g.positive??"—")+cell("gross",rub(g.gross))+cell("fees",rub(g.fees,false))+
          cell("scaled",rub(g.scaled),color(g.scaled))+'</tr>';
      }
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
  async function load(auto=false,check=false){
    if(auto&&controller)return;
    controller?.abort();controller=null;
    const compare=checkScope() && check && el("accountCheck").open;
    el("checkNow").disabled=compare;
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
    if(compare)resetCheck("Сверяем журнал и счёт…");
    if(!auto||!signature)status("loading","Обновляем отчёт…");
    try{
      const apiQuery=new URLSearchParams(q);
      if(apiQuery.get("group")==="pair")apiQuery.set("group","ticker");
      const res=await fetch("/api/analytics?"+apiQuery,{cache:"no-store",signal:ctl.signal});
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
        trades=points.map(p=>p.t).reverse();
        groups=group.value==="pair"?pairGroups(trades):rows;
        const anchor=saved?.id && (page||el("tradesBox").scrollTop>0)?trades.findIndex(t=>t.id===saved.id):-1;
        page=!same?0:anchor>=0?Math.floor(anchor/pageSize):Math.min(page,Math.max(0,Math.ceil(trades.length/pageSize)-1));
        set("vDelta",rub(fees,false));set("vGross",rub(s.total+fees));
        breakdown(trades);
        if(!compare)resetCheck(same?"Журнал изменился. Повторите сверку.":"");
        set("vDD",s.count?rub(drawdown):"—",color(drawdown));
        set("vTotal",rub(s.total),color(s.total));set("vCount",s.count);
        set("vWR",s.count?s.wins+" / "+s.count+" · "+percent(s.winRate):"—");
        set("vPF",s.count?factor(s.profitFactor):"—");
        set("vAvg",s.count?rub(s.total/s.count):"—",color(s.total));
        plot.set(points);contributions(trades);renderGroups();renderTrades();signature=key;displayedQuery=q.toString();
        if(saved)restorePlace(saved);
      }
      status(s.count?"ready":"empty",(s.count?"Журнал сделок":"Нет закрытых сделок")+" · "+clock(Date.now())+" МСК");
      if(compare){
        try{
          const r=await fetch("/api/portfolio?poll=1",{cache:"no-store",signal:ctl.signal});
          if(!r.ok)throw Error("portfolio");
          const p=await r.json();
          if(controller===ctl && checkScope() && el("accountCheck").open)showCheck(p,s);
        }catch{
          if(controller===ctl)resetCheck("Брокер не подтвердил стоимость счёта. Повторите сверку.");
        }
      }
    }catch(e){
      if(controller!==ctl)return;
      const msg=e.message==="totals"?"Суммы отчёта расходятся со сделками. Обновите данные.":"Отчёт недоступен. Нажмите «Обновить».";
      clear(msg);status("error",msg);
    }finally{
      clearTimeout(timer);
      if(controller===ctl){loading(false);controller=null;el("checkNow").disabled=false}
    }
  }
  el("apply").onclick=()=>load();
  el("showLedger").onclick=()=>{range(0);chooseTicker("")};
  el("checkNow").onclick=()=>load(false,true);
  for(const id of ["startRub","flowRub"])el(id).oninput=()=>resetCheck();
  el("accountCheck").ontoggle=()=>{if(!el("accountCheck").open)resetCheck()};
  el("allTickers").onclick=()=>chooseTicker("");
  for(const field of [from,to,group,ticker])field.onchange=()=>{
    if(field===group){sortBy="pnl";direction=group.value==="pair"?1:-1}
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
  if(group.value==="pair")direction=1;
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
