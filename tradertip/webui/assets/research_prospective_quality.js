'use strict';
(() => {
  const el=id=>document.getElementById(id);
  if(!el('prospectiveQualityHeading'))return;
  const flags=['sessionCoverageAttested','microstructureAvailable','trainingEligible','executionAuthorized','validatedOOS','liveApproved'];
  const states={WAITING_FOR_CAPTURE:'Ожидаются свечи',CAPTURE_IN_PROGRESS:'Сбор не завершён',DATA_REVIEW_REQUIRED:'Нужна проверка данных',INPUT_REVIEW_REQUIRED:'Источник не подтверждён',OBSERVED_WINDOW_ONLY:'Окно наблюдалось',NOT_CHECKED_YET:'Дата ещё не проверена'};
  const hash=s=>typeof s==='string'&&/^[a-f0-9]{64}$/.test(s);
  const integer=(n,max)=>Number.isSafeInteger(n)&&n>=0&&n<=max;
  const instant=s=>typeof s==='string'&&Number.isFinite(Date.parse(s))&&Date.parse(s)<=Date.now();
  const reportURL='/api/research/prospective-quality?window=orb-current';
  const registeredDate=s=>typeof s==='string'&&/^\d{4}-\d{2}-\d{2}$/.test(s)&&
    (s>='2026-11-30'&&s<='2026-12-25'||s>='2027-01-11'&&s<='2027-01-22');
  const moscow=new Intl.DateTimeFormat('ru-RU',{timeZone:'Europe/Moscow',dateStyle:'short',timeStyle:'medium'});
  const node=(tag,text)=>{const n=document.createElement(tag);n.textContent=text;return n;};
  let generation=0,controller;
  function clear(){el('prospectiveQualityContent').hidden=true;el('prospectiveQualityTable').replaceChildren();el('prospectiveQualityProvenance').textContent='';for(const k of ['Eligible','Checked','Review','Pending'])el('prospectiveQuality'+k).textContent='—';}
  function validate(value){
    const p=value&&value.report;
    if(!value||value.schema!=='prospective-quality-view-v1'||value.readOnly!==true||value.available!==true||typeof value.stale!=='boolean'||value.staleAfterSeconds!==615||!hash(value.reportSHA256)||
      !p||p.schema!=='prospective-data-quality-v1'||p.status!==value.status||!['WAITING_FOR_COMPLETED_DATE','OBSERVING_REGISTERED_DATES','DATA_REVIEW_REQUIRED'].includes(p.status)||p.decision!=='NO_TRADE'||!instant(p.observedAt)||
      flags.some(k=>p[k]!==false)||p.newHTTPRequests!==0||p.newFinancialRuns!==0||p.imputedRows!==0||p.plannedDays!==30||
      p.capturePolicySHA256!=='8ca01686efc248b6510c168f54c4aab9c4b34ca3c4fd8b2e792268b97e9401c3'||p.quotePolicySHA256!=='f4e7b1e2804e6b6ce66c3996146dac6776210f14f1a958ed5774e3fac0127371'||
      p.protocolSHA256!=='e2097a9612630d570227bd1375f2dd69dea75ad7debd3092c141c4ee63419f0f'||p.firstDeclaredDay!=='2026-11-30'||p.lastDeclaredDay!=='2027-01-22'||
      p.inputSetScope!=='CURRENT_PROCESSED_DATE_ONLY'||p.cachedSummariesIncluded!==true||p.maximumDatesReplayedPerPass!==1||!hash(p.evidenceID)||!hash(p.inputSetID)||
      !['eligibleDays','checkedDays','reviewDays','pendingDays'].every(k=>integer(p[k],30))||p.checkedDays+p.reviewDays+p.pendingDays!==p.eligibleDays||!Array.isArray(p.days)||p.days.length!==p.eligibleDays)throw Error('quality contract');
    const seen=new Set();let checked=0,review=0,pending=0;
    for(const row of p.days){
      if(!row||!registeredDate(row.day)||seen.has(row.day)||!Object.hasOwn(states,row.status)||flags.some(k=>row[k]!==false)||!Array.isArray(row.symbols)||row.symbols.length>3)throw Error('day contract');
      seen.add(row.day);
      if(row.status==='NOT_CHECKED_YET'){
        if(row.checkedAt!==null||row.evidenceID!==null||row.inputSetID!==null||row.sourceID!==null||row.jobs!==null||row.symbols.length)throw Error('unchecked date');
      }else if(!instant(row.checkedAt)||Date.parse(row.checkedAt)>Date.parse(p.observedAt)||!hash(row.evidenceID)||!hash(row.inputSetID)||row.sourceID!=='4e10eecab8b4a57a7ebd4a34f842f6c16615e09a3da7a0436cd82a55bde70696')throw Error('cached evidence');
      if(row.reason!==null&&(typeof row.reason!=='string'||!/^[A-Z][A-Z0-9_]{0,95}$/.test(row.reason)))throw Error('reason');
      const tickers=new Set();
      for(const s of row.symbols){
        if(!['SBER','GAZP','LKOH'].includes(s.ticker)||tickers.has(s.ticker)||s.declaredWindowMinutes!==520||!integer(s.observedDeclaredMinutes,520)||!integer(s.missingDeclaredMinutes,520)||s.observedDeclaredMinutes+s.missingDeclaredMinutes!==520||
          !integer(s.rows,1440)||s.rows<s.observedDeclaredMinutes||!integer(s.missingOutsideDeclaredMinutes,1440)||!integer(s.missingRawEnvelopeMinutes,1440)||s.missingOutsideDeclaredMinutes>s.missingRawEnvelopeMinutes||s.declaredWindowObserved!==(s.missingDeclaredMinutes===0))throw Error('minute contract');
        tickers.add(s.ticker);
      }
      if(row.status==='OBSERVED_WINDOW_ONLY'){
        if(row.symbols.length!==3||row.symbols.some(s=>s.missingDeclaredMinutes)||row.preopenMetadata!=='OBSERVED_PREOPEN')throw Error('observed coverage');checked++;
      }else if(['DATA_REVIEW_REQUIRED','INPUT_REVIEW_REQUIRED'].includes(row.status))review++;
      else pending++;
    }
    if(checked!==p.checkedDays||review!==p.reviewDays||pending!==p.pendingDays||(p.eligibleDays===0)!==(p.status==='WAITING_FOR_COMPLETED_DATE')||(review>0)!==(p.status==='DATA_REVIEW_REQUIRED'))throw Error('totals');
    return value;
  }
  function render(value){
    const p=value.report,stale=value.stale||Date.now()-Date.parse(p.observedAt)>615000;
    el('prospectiveQualityNotice').dataset.state=stale?'stale':'ready';
    el('prospectiveQualityNotice').textContent=(stale?'Наблюдатель давно не обновлялся. ':'')+(p.status==='WAITING_FOR_COMPLETED_DATE'?'Ожидаем первую завершённую дату, 30 ноября.':p.status==='DATA_REVIEW_REQUIRED'?'Есть даты, требующие проверки источника или данных.':'Проверяем завершённые даты по очереди.')+` Статус на ${moscow.format(new Date(p.observedAt))} МСК.`;
    for(const [key,field] of [['Eligible','eligibleDays'],['Checked','checkedDays'],['Review','reviewDays'],['Pending','pendingDays']])el('prospectiveQuality'+key).textContent=String(p[field]);
    for(const row of p.days){
      const tr=node('tr','');
      const coverage=row.symbols.length?row.symbols.map(s=>`${s.ticker}: ${s.observedDeclaredMinutes}/520`).join(' · '):'Неизвестно';
      const outside=row.symbols.length?row.symbols.map(s=>`${s.ticker}: ${s.missingOutsideDeclaredMinutes}`).join(' · '):'Неизвестно';
      for(const text of [row.day,states[row.status]+(row.reason?` · ${row.reason}`:''),coverage,outside,row.checkedAt?moscow.format(new Date(row.checkedAt))+' МСК':'Ещё не проверена'])tr.append(node('td',text));
      el('prospectiveQualityTable').append(tr);
    }
    el('prospectiveQualityProvenance').textContent=`SHA-256 отчёта: ${value.reportSHA256}. Текущий набор входов относится к ${p.processedDay||'проверке политики без чтения будущих дат'}; остальные строки — сохранённые проверки.`;
    el('prospectiveQualityContent').hidden=false;
  }
  async function load(){
    const ticket=++generation;if(controller)controller.abort();const current=new AbortController();controller=current;
    clear();el('prospectiveQualityNotice').dataset.state='loading';el('prospectiveQualityNotice').textContent='Читаем отчёт независимого наблюдателя…';
    let timeout;
    try{
      const value=await Promise.race([(async()=>{const response=await fetch(reportURL,{cache:'no-store',signal:current.signal});if(!response.ok)throw Error('HTTP');return response.json();})(),new Promise((_,reject)=>{timeout=setTimeout(()=>{current.abort();reject(Error('timeout'));},8000);})]);
      if(ticket!==generation||current.signal.aborted)return;render(validate(value));
    }catch(_){if(ticket!==generation)return;clear();el('prospectiveQualityNotice').dataset.state='error';el('prospectiveQualityNotice').textContent='Проверенный отчёт недоступен. Свежесть и показатели неизвестны; повторите проверку.';}
    finally{clearTimeout(timeout);}
  }
  el('prospectiveQualityRefresh').addEventListener('click',load);
  el('refreshResearch').addEventListener('click',load);
  setInterval(load,300000);load();
})();
