'use strict';
(() => {
  const PIN = '68fa06514d49f8dcfd7123a1a76555290e5ef477f7f9a7a40ac40a7a86df4019';
  const el = id => document.getElementById(id), node = (tag, text) => {const n=document.createElement(tag);if(text!==undefined)n.textContent=text;return n;};
  const number = (v,d=0) => Number.isFinite(v)?v.toLocaleString('ru-RU',{maximumFractionDigits:d}):'—';
  const states={TESTED:'Результат сохранён',FAILED:'Ошибка',NOT_RUN:'Не запускалась'};
  const basis={BOUND_PREVIOUS_INPUT_AUDIT:'Связано с прежней проверкой входных времён',CURRENT_SUPPLIED_INPUT_CHECK:'Входные времена проверены при сборке реестра',CURRENT_NATIVE_INPUT_AND_CASH_CHECK:'Проверены native inputs и денежная арифметика',SOURCE_MAP_ONLY_EXACT_TEMPORAL_AUDIT_MISSING:'Точного временного аудита прежней версии нет'};
  let report=null, offset=0, sequence=0, controller=null;
  function clear(){report=null;el('runLedgerContent').hidden=true;el('runLedgerTable').replaceChildren();el('runLedgerCounts').textContent='';el('runLedgerPage').textContent='';el('runLedgerDetail').textContent='Выберите строку: версия, источник и область проверки входных данных.';for(const id of ['runLedgerExport','runLedgerPrevious','runLedgerNext'])el(id).disabled=true;}
  async function pinned(path, hash, signal){
    const response=await fetch(path,{cache:'no-store',signal});if(!response.ok)throw Error('unavailable');
    const raw=await response.arrayBuffer();const actual=Array.from(new Uint8Array(await crypto.subtle.digest('SHA-256',raw)),b=>b.toString(16).padStart(2,'0')).join('');
    if(signal.aborted || actual!==hash)throw Error('changed evidence');return raw;
  }
  function checked(value){
    if(value.schema!=='registered-portfolio-run-ledger-v1'||value.decision!=='NO_TRADE'||value.entireHistoryComplete!==false||
      ['trainingEligible','executionAuthorized','validatedOOS','liveApproved'].some(k=>value[k]!==false)||!Array.isArray(value.rows)||value.rows.length>2000)throw Error('unsupported ledger');
    const seen=new Set(),published=new Set(),counts={TESTED:0,FAILED:0,NOT_RUN:0};let superseded=0,canonical=0;
    for(const r of value.rows){
      if(typeof r.id!=='string'||!r.id||seen.has(r.id)||!states[r.status]||!Array.isArray(r.publishedIDs)||
        ['trainingEligible','executionAuthorized','validatedOOS','liveApproved'].some(k=>r[k]!==false))throw Error('invalid row');
      seen.add(r.id);counts[r.status]++;superseded+=r.superseded===true;canonical+=r.status==='TESTED'&&r.canonicalPortfolio===true;
      for(const id of r.publishedIDs){if(typeof id!=='string'||!id||published.has(id))throw Error('duplicate publication');published.add(id);}
      if(r.status==='TESTED'){if(!r.metrics||!Number.isFinite(r.metrics.netRub)||!Number.isInteger(r.metrics.trades)||r.metrics.trades<0||!basis[r.exposure?.basis])throw Error('invalid result');}
      else if(r.metrics!==null||r.resultSHA256!==null||r.publishedIDs.length)throw Error('unexecuted result');
    }
    const c=value.counts;
    if(!c||c.totalRows!==seen.size||c.completedResults!==counts.TESTED||c.failedTasks!==counts.FAILED||c.notRunTasks!==counts.NOT_RUN||
      c.publishedResults!==published.size||c.unpublishedResults!==counts.TESTED-published.size||c.supersededResults!==superseded||c.canonicalResults!==canonical)throw Error('invalid counts');
    return value;
  }
  function detail(r){
    el('runLedgerDetail').textContent=`${r.candidate||'—'} · ${states[r.status]}${r.superseded?' · прежняя версия':''}\n`+
      `ID строки: ${r.id}\nИсходный native ID: ${r.nativeID||'нет завершённого portfolio attempt'}\nСерия: ${r.cycle}\n`+
      `Период: ${(r.period||[]).join(' — ')||'Не установлен'} (${r.periodBasis})\n`+
      `Входные данные: ${r.exposure?basis[r.exposure.basis]:'Результата нет'}\n`+
      `Код: ${r.codeID||'—'} · ${r.codeIdentityScope||'—'}\nДанные: ${r.dataID||'—'} · ${r.dataIdentityScope||'—'}\n`+
      `Параметры: ${r.parametersID||'—'}\nSHA результата: ${r.resultSHA256||'нет результата'}\nИсточник: ${r.sourcePath}\n`+
      'Нет подтверждённого untouched/OOS-периода или автоматического торгового допуска.';
  }
  function render(){
    if(!report)return;
    const query=el('runLedgerSearch').value.trim().toLocaleLowerCase('ru-RU'),status=el('runLedgerStatus').value,publication=el('runLedgerPublished').value;
    const rows=report.rows.filter(r=>(!status||(status==='SUPERSEDED'?r.superseded:r.status===status))&&
      (!publication||(publication==='yes'?r.publishedIDs.length>0:r.publishedIDs.length===0))&&
      [r.id,r.nativeID,r.candidate,r.cycle].some(v=>String(v||'').toLocaleLowerCase('ru-RU').includes(query)));
    const box=el('runLedgerTable');box.replaceChildren();
    for(const r of rows.slice(offset,offset+25)){
      const tr=node('tr'),cell=node('td'),button=node('button',r.candidate||r.id);button.type='button';button.addEventListener('click',()=>detail(r));cell.append(button);tr.append(cell);
      for(const text of [r.cycle.split('/').pop(),states[r.status]+(r.superseded?' · прежняя версия':''),number(r.metrics?.netRub,2),number(r.metrics?.trades),r.publishedIDs.length?'Да':'Нет'])tr.append(node('td',text));
      tr.dataset.runId=r.id;box.append(tr);
    }
    el('runLedgerPage').textContent=rows.length?`${offset+1}–${Math.min(offset+25,rows.length)} из ${rows.length}`:'Совпадений нет';
    el('runLedgerPrevious').disabled=offset===0;el('runLedgerNext').disabled=offset+25>=rows.length;
  }
  async function load(){
    const current=++sequence;if(controller)controller.abort();controller=new AbortController();const request=controller;
    clear();el('runLedgerRefresh').disabled=true;el('runLedgerNotice').dataset.state='loading';el('runLedgerNotice').textContent='Проверяем закреплённый реестр…';
    const timeout=setTimeout(()=>request.abort(),8000);
    try{
      const raw=await pinned('/assets/portfolio_runs.json',PIN,request.signal);if(current!==sequence)return;
      report=checked(JSON.parse(new TextDecoder().decode(raw)));offset=0;
      const c=report.counts,d=report.nativeAnalysisVersions;
      el('runLedgerCounts').textContent=`${c.completedResults} сохранённых результатов: ${c.canonicalResults} в основном учёте и ${c.supersededResults} прежних версий. Ошибок: ${c.failedTasks}; не запускались: ${c.notRunTasks}. В сводке: ${c.publishedResults}; вне неё: ${c.unpublishedResults}.`;
      el('runLedgerNotice').textContent=`Снимок сводки: ${new Date(report.snapshotGeneratedAt).toLocaleString('ru-RU')}. ${d.observationRows} записей native-анализа относятся к ${d.uniqueNativeResults} результатам; повторных версий анализа: ${d.repeatedAnalysisRows}. У ${c.exactTemporalAuditMissing} результатов прежней версии нет точного временного аудита.`;
      el('runLedgerNotice').dataset.state='ready';el('runLedgerContent').hidden=false;el('runLedgerExport').disabled=false;render();
    }catch(_){if(current!==sequence)return;clear();el('runLedgerNotice').dataset.state='error';el('runLedgerNotice').textContent='Реестр недоступен, изменён или не ответил за 8 секунд. Повторите обновление; старые результаты скрыты.';}
    finally{clearTimeout(timeout);if(current===sequence){controller=null;el('runLedgerRefresh').disabled=false;}}
  }
  async function download(){
    const saved=report;if(!saved)return;el('runLedgerExport').disabled=true;
    const request=new AbortController(),timeout=setTimeout(()=>request.abort(),8000);
    try{
      const raw=await pinned('/assets/portfolio_runs.csv',saved.csvSHA256,request.signal);if(report!==saved)return;
      const url=URL.createObjectURL(new Blob([raw],{type:'text/csv;charset=utf-8'})),link=node('a');link.href=url;link.download='tradertip-registered-runs.csv';link.hidden=true;document.body.append(link);link.click();link.remove();setTimeout(()=>URL.revokeObjectURL(url),1000);
    }catch(_){if(report===saved)el('runLedgerNotice').textContent='Экспорт недоступен или изменён. Данные не скачаны; повторите запрос.';}
    finally{clearTimeout(timeout);if(report===saved)el('runLedgerExport').disabled=false;}
  }
  el('runLedgerRefresh').addEventListener('click',load);el('runLedgerExport').addEventListener('click',download);
  for(const id of ['runLedgerSearch','runLedgerStatus','runLedgerPublished'])el(id).addEventListener(id==='runLedgerSearch'?'input':'change',()=>{offset=0;render();});
  el('runLedgerPrevious').addEventListener('click',()=>{offset=Math.max(0,offset-25);render();});
  el('runLedgerNext').addEventListener('click',()=>{offset+=25;render();});load();
})();
