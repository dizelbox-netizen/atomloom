'use strict';
(() => {
  const el=id=>document.getElementById(id);
  if(!el('publicQuotesHeading'))return;
  const node=(tag,text)=>{const n=document.createElement(tag);if(text!==undefined)n.textContent=text;return n;};
  const symbols=['GAZP','LKOH','SBER'];
  const problems={BBO_MISSING:'Нет цены покупки или продажи',BBO_LOCKED_OR_CROSSED:'Цены пересекаются',SESSION_NOT_CONTINUOUS:'Вне непрерывных торгов',SOURCE_TIME_INVALID:'Неизвестное время источника',QUOTE_DATE_AMBIGUOUS:'Дата котировки неоднозначна',SOURCE_CLOCK_INCONSISTENT:'Часы источника не согласованы'};
  const states={RECORDED:'Ответ сохранён',FAILED:'Последний запрос завершился ошибкой',INTERRUPTED:'Последний запрос был прерван',STARTED:'Последний запрос не завершён'};
  const hash=s=>typeof s==='string'&&/^[a-f0-9]{64}$/.test(s);
  const date=s=>typeof s==='string'&&Number.isFinite(Date.parse(s));
  const price=s=>s===null||(typeof s==='string'&&/^\d{1,13}(\.\d{1,9})?$/.test(s)&&Number(s)>0&&Number(s)<=1e12);
  const show=s=>s===null?'Нет данных':s.replace('.',',');
  let controller,generation=0;
  function clear(){el('publicQuotesTable').replaceChildren();el('publicQuotesProvenance').textContent='';}
  function validate(value){
    if(!value||value.schema!=='public-quote-observation-view-v1'||value.readOnly!==true||value.available!==true||
      ['executionAuthorized','validatedOOS','liveApproved'].some(k=>value[k]!==false)||!Object.hasOwn(states,value.state)||
      !date(value.observedAt)||typeof value.collectionStale!=='boolean'||typeof value.captureStale!=='boolean'||value.staleAfterSeconds!==615||
      !Array.isArray(value.quotes)||!Array.isArray(value.missingSymbols)||!hash(value.policySHA256)||!value.attemptCounts||
      !Object.entries(value.attemptCounts).every(([s,n])=>['RECORDED','FAILED','INTERRUPTED','STARTED'].includes(s)&&Number.isSafeInteger(n)&&n>=0))throw Error('quote contract');
    if(value.state!=='RECORDED'){
      if(value.quotes.length||value.capturedAt!==null||value.sourceSHA256!==undefined||value.requestRoundTripMillis!==null)throw Error('old prices');
      return value;
    }
    if(!date(value.capturedAt)||!hash(value.sourceSHA256)||typeof value.requestRoundTripMillis!=='number'||!Number.isFinite(value.requestRoundTripMillis)||value.requestRoundTripMillis<0||value.quotes.length>3)throw Error('capture');
    const seen=new Set();
    for(const quote of value.quotes){
      if(!symbols.includes(quote.ticker)||seen.has(quote.ticker)||!price(quote.bid)||!price(quote.ask)||
        !price(quote.displayedSpreadRub)||!Array.isArray(quote.problems)||quote.problems.some(p=>!Object.hasOwn(problems,p))||
        !(quote.sourceQuoteAt===null||date(quote.sourceQuoteAt))||!(quote.sourceAgeAtCaptureSeconds===null||typeof quote.sourceAgeAtCaptureSeconds==='number'&&Number.isFinite(quote.sourceAgeAtCaptureSeconds)))throw Error('quote');
      if((quote.bid===null||quote.ask===null)&&(!quote.problems.includes('BBO_MISSING')||quote.displayedSpreadRub!==null))throw Error('missing BBO');
      seen.add(quote.ticker);
    }
    if(JSON.stringify(value.missingSymbols)!==JSON.stringify(symbols.filter(s=>!seen.has(s))))throw Error('coverage');
    return value;
  }
  function render(value){
    clear();
    el('publicQuotesState').textContent=value.collectionStale?'Сбор давно не обновлялся':value.state==='RECORDED'?(value.captureStale?'Ответ устарел':value.quotes.length?'Ответ сохранён':'Пустой ответ'):states[value.state];
    const counts=Object.entries(value.attemptCounts).map(([s,n])=>`${states[s]}: ${n}`).join(' · ');
    el('publicQuotesNote').textContent=`Статус сборщика: ${new Date(value.observedAt).toLocaleString('ru-RU')}. ${counts}.`;
    if(value.state!=='RECORDED'){
      el('publicQuotesNote').textContent+=' Котировки последней попытки неизвестны. Предыдущие цены не подставляются.';return;
    }
    el('publicQuotesNote').textContent+=` Ответ получен ${new Date(value.capturedAt).toLocaleString('ru-RU')}. HTTP RTT: ${value.requestRoundTripMillis.toFixed(1)} мс.`+
      (value.captureStale?' Возраст ответа превысил 10 минут 15 секунд.':'')+
      (value.missingSymbols.length?` Отсутствуют: ${value.missingSymbols.join(', ')}.`:'')+
      (value.collectorStatus==='DAILY_REQUEST_BUDGET_EXHAUSTED'?' Дневной бюджет запросов исчерпан.':'');
    for(const quote of value.quotes){
      const row=node('tr');
      for(const text of [quote.ticker,show(quote.bid),show(quote.ask),show(quote.displayedSpreadRub),quote.sourceAgeAtCaptureSeconds===null?'Неизвестно':quote.sourceAgeAtCaptureSeconds.toFixed(1),quote.problems.length?quote.problems.map(p=>problems[p]).join('; '):'Согласованные цены и часы; исполнимость не проверена'])row.append(node('td',text));
      el('publicQuotesTable').append(row);
    }
    el('publicQuotesProvenance').textContent=`Попытка: ${value.attemptID}. SHA-256 исходного ответа: ${value.sourceSHA256}.`;
  }
  async function load(){
    const ticket=++generation;if(controller)controller.abort();const current=new AbortController();controller=current;
    clear();el('publicQuotesState').textContent='Проверка';el('publicQuotesNote').textContent='Читаем сохранённый ответ MOEX…';
    const timeout=setTimeout(()=>current.abort(),10000);
    try{
      const response=await fetch('/api/research/quotes',{cache:'no-store',signal:current.signal});if(!response.ok)throw Error('HTTP');
      const value=await response.json();if(ticket!==generation)return;render(validate(value));
    }catch(_){if(ticket!==generation)return;clear();el('publicQuotesState').textContent='Неизвестно';el('publicQuotesNote').textContent='Статус или происхождение котировок не подтверждены. Данные не подменяются нулями.';}
    finally{clearTimeout(timeout);}
  }
  el('publicQuotesRefresh').addEventListener('click',load);
  el('refreshResearch').addEventListener('click',load);
  setInterval(load,300000);
  load();
})();
