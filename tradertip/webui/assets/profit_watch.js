// Read-only projection. The engine decides when to arm and when to exit.
(function(root){
  "use strict";
  const arm = 0.01, floor = 0.001;
  const labels = {
    waiting:"Ждём роста до +1%", armed:"Следим за откатом", triggered:"Есть сигнал на продажу",
    below_floor:"После расходов меньше +0,10%", priority:"Другое условие выхода имеет приоритет",
    book:"Ждём свежий стакан", session:"Ждём торговую сессию", manual:"Нужно ручное подтверждение",
    unavailable:"Оценка недоступна", structure:"Выход по уровням стратегии"
  };
  const num = (n,max=2,signed=false) => n.toLocaleString("ru-RU",{
    minimumFractionDigits:2,maximumFractionDigits:max,signDisplay:signed?"exceptZero":"auto"
  });
  const pct = n => num(n*100,2,true)+"%";
  const rub = n => num(n,6)+" ₽";
  const clock = new Intl.DateTimeFormat("ru-RU",{timeZone:"Europe/Moscow",timeStyle:"medium"});
  const day = new Intl.DateTimeFormat("ru-RU",{timeZone:"Europe/Moscow",dateStyle:"short"});
  const time = (at,now) => (day.format(at)===day.format(now)?"":day.format(at)+" ")+clock.format(at);
  const valid = n => Number.isFinite(n)&&n>0;
  const esc = t => String(t).replaceAll("&","&amp;").replaceAll("<","&lt;").replaceAll(">","&gt;");
  const metric = (label,value,note,cls="") =>
    '<div><dt>'+esc(label)+'</dt><dd class="'+cls+'">'+esc(value)+'</dd><small>'+esc(note)+'</small></div>';
  let snapshot, previous;
  function receive(o,recorded,until){
    snapshot=o?{until,trade:o.tradeOn,manual:o.manual,orders:o.orders||[],rows:[...recorded.values()]}:null;
  }
  function order(ticker,exit,now){
    if(!snapshot || now>snapshot.until)return "Состояние заявок не подтверждено";
    const sells=snapshot.orders.filter(x=>x.ticker===ticker&&x.isBuy===false);
    const working=sells.filter(x=>["предложена","в работе","частично исполнена"].includes(x.status));
    if(sells.some(x=>x.stateIssue))return "Заявки на продажу требуют сверки";
    const status=working.map(x=>"Продажа "+x.status+(Number.isSafeInteger(x.shares)?" · "+x.shares+" шт.":"")).join(" / ");
    if(exit){
      const action=exit.state==="continuing"?"Выход начат":exit.state==="suspended"?"Выход приостановлен":"Выход требует сверки";
      return [action,exit.remaining>0?"осталось "+exit.remaining+" шт.":"",status,exit.reason].filter(Boolean).join(" · ");
    }
    return status || "Активных заявок на продажу нет";
  }
  function scale(entry,current,peak,target){
    const lo=Math.min(entry,current),hi=Math.max(peak,target);
    const x=v=>(3+94*(v-lo)/(hi-lo)).toFixed(3)+"%";
    const mark=(cl,v)=>'<i class="pw-'+cl+'" style="left:'+x(v)+'"></i>';
    return '<div class="pw-scale" aria-hidden="true"><i class="pw-run" style="left:'+x(lo)+';right:'+(100-parseFloat(x(peak)))+'%"></i>'+
      mark("start",entry)+mark("target",target)+mark("peak",peak)+mark("now",current)+'</div>';
  }
  function card(p,view,verified,now){
    const lock=view?.protection?.profitLock,t=Date.parse(lock?.checkedAt),peakAt=Date.parse(lock?.peakAt);
    const recent=verified && Number.isFinite(t) && t>=now-360000 && t<=now+5000;
    const known=recent && view.protection.state==="formula" && Object.hasOwn(labels,lock.state) && typeof lock.shadow==="boolean";
    let label=!verified?"Нужна сверка позиции":!lock?"Нет данных о фиксации":!recent?"Оценка устарела":known?labels[lock.state]:"Оценка недоступна";
    const live=snapshot&&now<=snapshot.until;
    const mode=!live?"Режим исполнения не подтверждён":!snapshot.trade?"Автоторговля выключена":
      snapshot.manual?"Ручное подтверждение":"";
    const disabled=known&&lock.shadow?"Наблюдение без заявок":mode;
    let details="",note="";
    const entry=p.avgPrice;
    const hasPrices=known && ["waiting","armed","below_floor","triggered","manual"].includes(lock.state) &&
      ["bid","M1"].includes(lock.basis) && valid(entry) && valid(lock.price) && valid(lock.peakPrice) &&
      lock.peakPrice>=lock.price && Number.isFinite(peakAt)&&peakAt<=t &&
      Math.abs(lock.peakPrice/entry-1-lock.peak)<1e-7 && Math.abs(lock.price/entry-1-lock.current)<1e-7;
    if(hasPrices){
      const target=entry*(1+arm),gain=(lock.price-entry)*p.qty,drop=lock.price/lock.peakPrice-1;
      const source=lock.basis==="bid"?"Лучшая цена спроса":"Закрытие M1";
      details='<dl class="pw-values">'+
        metric("Вход",rub(entry),p.qty+" шт.")+
        metric(source,rub(lock.price),pct(lock.current)+" от входа")+
        metric(lock.basis==="bid"?"Пик спроса":"Максимум M1",rub(lock.peakPrice),pct(lock.peak)+" · "+time(peakAt,now))+
        metric("Порог +1%",rub(target),lock.state==="waiting"?"До порога "+rub(Math.max(0,target-lock.price)):"Достигнут")+
        metric("От пика",pct(drop),rub(lock.peakPrice-lock.price)+" на акцию")+
        metric("До расходов",num(gain,2,true)+" ₽","Оценка позиции",gain>0?"text-success-emphasis":gain<0?"text-danger-emphasis":"")+
        '</dl>'+scale(entry,lock.price,lock.peakPrice,target);
      note=lock.state==="waiting"?"Отслеживание отката начнётся после роста на 1%. ":
        lock.state==="below_floor"?"Откат уже есть. Продажа по этому правилу не проходит порог прибыли. ":"";
      note+="Условие выхода — откат от пика хотя бы на один шаг цены и от "+pct(floor)+" после расходов по лимиту.";
      if(lock.state==="triggered"&&valid(lock.limit)&&Number.isFinite(lock.projected))
        note+=" Расчётный лимит "+rub(lock.limit)+", ожидаемый результат "+num(lock.projected,2,true)+" ₽.";
    }else if(known&&["armed","waiting","triggered","below_floor"].includes(lock.state))label="Цены требуют сверки";
    if(!hasPrices&&lock){
      const fields=["Вход","Текущая цена","Максимум","Порог","От пика","До расходов"];
      details='<dl class="pw-values">'+fields.map(name=>metric(name,"—","")).join("")+
        '</dl><div class="pw-scale" aria-hidden="true"></div>';
      note="Для оценки позиции и отката нужны подтверждённые цены.";
    }
    const d=lock?.recovery, when=Date.parse(d?.minute);
    const modes={warming:"Накапливаем закрытия M1",watch:"Значимого снижения нет",recovery:"Ждём восстановления",
      weak:"Два снижения подряд, превышен порог убытка",reversal:"Прибыль после восстановления, начался откат"};
    if(lock?.recoveryPolicy){
      const usable=hasPrices && d && Object.hasOwn(modes,d.state) && Number.isFinite(when) && when<=t && now-when<90000 &&
        Number.isFinite(d.net)&&Number.isFinite(d.worst)&&d.worst<=0;
      const active=lock.recoveryTriggered && !disabled && live;
      const text=!hasPrices?"Ждём подтверждения цены":!usable?"Ждём подтверждённую минуту":modes[d.state];
      const action=!usable?"":disabled||!lock.recoveryMode?"Только наблюдение":
        active?"Есть сигнал выхода. Проверьте статус заявки":lock.recoveryMode==="recovery"?"Выход только при восстановлении с прибылью":"Защита при снижении включена";
      const metrics=usable?"Минимум по закрытиям "+pct(d.worst)+" · по лимиту после расходов "+pct(d.net)+" · "+time(when,now)+" МСК":
        "Оценка по закрытиям M1 появится после подтверждения данных.";
      details+='<div class="pw-action pw-recovery"><strong>После снижения · '+esc(text)+'</strong>'+
        '<span class="pw-limits">'+esc(metrics)+'</span>'+
        (action?'<span class="pw-policy">'+esc(action)+'</span>':"")+'</div>';
    }
    const stamp=Number.isFinite(t)&&verified?"Проверка "+time(t,now)+" МСК":"";
    const status=verified?order(p.ticker,view?.exit,now):"Состояние позиции не подтверждено";
    return '<article><div class="pw-head"><strong>'+esc(p.ticker)+'</strong><span class="pw-status'+
      (hasPrices&&!disabled&&lock.state==="armed"?" pw-active":"")+'">'+esc(label)+'</span>'+
      (disabled?'<b>'+esc(disabled)+'</b>':"")+'<small>'+esc(stamp)+'</small></div>'+details+
      '<div class="pw-action">'+esc(status)+'</div>'+(note?'<small>'+esc(note)+'</small>':"")+'</article>';
  }
  // Link by the engine's entry decision and allocation, never just ticker or time.
  function netResult(sale,rows){
    const a=sale.strategyAllocations?.[0];
    if(!a||sale.strategyAllocations.length!==1||a.exit!==true||a.shares!==sale.filledShares||
       !/^[a-f0-9]{64}$/.test(a.entryDecisionID)||!a.strategyRevisionID)return "";
    const matched=rows.filter(r=>Array.isArray(r.strategyAllocations)&&
      r.strategyAllocations.some(v=>v?.entryDecisionID===a.entryDecisionID));
    if(matched.length!==2||!matched.includes(sale))return "";
    const buy=matched.find(r=>r.isBuy===true);
    if(!buy||buy.ticker!==sale.ticker||buy.strategyAllocations.length!==1||
       Date.parse(buy.lastRecordedAt)>=Date.parse(sale.lastRecordedAt)||!Number.isFinite(Date.parse(buy.lastRecordedAt)))return "";
    const b=buy.strategyAllocations[0];
    if(b.exit!==false||a.shares!==b.shares||a.strategyRevisionID!==b.strategyRevisionID||
       !matched.every(r=>r.feeConfirmed===true&&r.state==="full_recorded"&&!r.issue&&
         r.filledShares===a.shares&&r.requestedShares===a.shares&&valid(r.notionalRUB)&&
         Number.isFinite(r.reportedCommissionRUB)&&r.reportedCommissionRUB>=0))return "";
    const pnl=sale.notionalRUB-buy.notionalRUB-sale.reportedCommissionRUB-buy.reportedCommissionRUB;
    return " · "+num(pnl,2,true)+" ₽ после комиссий";
  }
  function render(el,portfolio,available,current,now=Date.now()){
    if(!el)return;
    let body="";
    if(available&&portfolio?.sandbox===true){
      const longs=portfolio.positions.filter(p=>Number.isSafeInteger(p.qty)&&p.qty>0);
      for(const p of longs){
        const view=portfolio.positionReferences?.[p.ticker];
        body+=card(p,view,current(p.ticker,view?.reference,now),now);
      }
      const latest=snapshot&&now<=snapshot.until&&snapshot.rows.filter(r=>
        r.isBuy===false&&r.state==="full_recorded"&&!r.issue&&r.filledShares===r.requestedShares&&
        typeof r.lastFillReason==="string"&&r.lastFillReason.startsWith("Проактивная фиксация ·")&&Date.parse(r.lastRecordedAt)<=now&&
        day.format(Date.parse(r.lastRecordedAt))===day.format(now)).sort((a,b)=>Date.parse(b.lastRecordedAt)-Date.parse(a.lastRecordedAt))[0];
      if(latest)body+='<div class="pw-sale">Последняя исполненная продажа по этому правилу · '+esc(latest.ticker)+
        ' · '+latest.filledShares+' шт. по '+rub(latest.averageFillPrice)+' · '+time(Date.parse(latest.lastRecordedAt),now)+' МСК'+netResult(latest,snapshot.rows)+'</div>';
      if(!body)body='<small data-empty="true">Нет открытых длинных позиций</small>';
    }else if(!available)body='<small>Ждём подтверждения портфеля</small>';
    if(previous===body && el.dataset.loaded)return;
    el.dataset.loaded="1";
    previous=body;
    el.hidden=!body;
    el.innerHTML=body?'<h3>Проактивная фиксация прибыли</h3>'+body:"";
  }
  root.TraderTipProfitWatch=Object.freeze({receive,render});
})(typeof window==="undefined"?globalThis:window);
