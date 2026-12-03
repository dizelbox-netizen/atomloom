'use strict';
(() => {
 const el=id=>document.getElementById(id);
 if(!el('activityHeading'))return;
 const node=(tag,text,cls)=>{const n=document.createElement(tag);if(text!==undefined)n.textContent=text;if(cls)n.className=cls;return n;};
 const hash=s=>typeof s==='string'&&/^[a-f0-9]{64}$/.test(s);
 const integer=n=>Number.isSafeInteger(n)&&n>=0;
 const kinds={ENGINEERING:'Программные проверки',DIAGNOSTIC:'Исследовательская диагностика',BACKTEST:'Финансовые прогоны'};
 const money=s=>typeof s==='string'&&/^-?\d{1,15}(\.\d{1,50})?$/.test(s);
 const number=s=>new Intl.NumberFormat('ru-RU',{maximumFractionDigits:2}).format(Number(s));
 const priceMetrics={request_minus_signal:'Request − сигнал',open_minus_request:'Open − Request',high_minus_open:'High − Open',paid_minus_high:'Покупка − High',terminal_minus_paid:'Цель − покупка',terminal_minus_signal:'Цель − сигнал',paid_minus_close:'Покупка − Close исполнения',high_minus_close:'High − Close исполнения',terminal_minus_fill_close:'Цель − Close исполнения',paid_minus_signal:'Покупка − сигнал'};
 const signalGroups={all_logged_admissions:'Все зарегистрированные',scheduled:'Допущены к scheduling',rejected_before_schedule:'Отклонены до scheduling',scheduled_without_request:'Scheduling без заявки',requested_with_fill:'Заявка с исполнением',requested_without_fill:'Заявка без исполнения'};
 const finite=n=>typeof n==='number'&&Number.isFinite(n)&&Math.abs(n)<=1e8;
 const price=n=>n===null?'Нет данных':number(n);
 let generation=0,controller,offset=0,next=null;
 function clear(){el('activityCards').replaceChildren();el('activityCoverage').textContent='';el('activityPage').textContent='';el('activityPrevious').disabled=true;el('activityNext').disabled=true;next=null;}
 function validate(data){
  if(!data||data.schema!=='research-activity-v1'||data.readOnly!==true||data.validatedOOS!==false||data.executionAuthorized!==false||data.liveApproved!==false||!['RECORDED','EMPTY','PARTIAL'].includes(data.state)||!integer(data.records)||!integer(data.offset)||!integer(data.limit)||data.limit<1||data.limit>50||!integer(data.issues)||!integer(data.duplicateBindings)||!Array.isArray(data.items)||data.items.length>data.limit||data.offset!==offset||typeof data.completePageCoverage!=='boolean'||(data.nextOffset!==null&&(!integer(data.nextOffset)||data.nextOffset!==offset+data.items.length||data.nextOffset>=data.records)))throw Error('contract');
  const ids=new Set();
  for(const item of data.items){
   if(!item||!hash(item.id)||!hash(item.bindingID)||ids.has(item.bindingID)||!Object.hasOwn(kinds,item.kind)||typeof item.title!=='string'||!Number.isFinite(Date.parse(item.importedAt)))throw Error('entry');ids.add(item.bindingID);
   if(item.state==='UNAVAILABLE'){if(item.facts!==undefined)throw Error('stale facts');continue;}
   const f=item.facts;if(!f||!hash(f.sourceID))throw Error('facts');
   if(item.kind==='ENGINEERING'){
    const e=f.engineering;if(f.scope!=='PROGRAM_CHECKS'||!['RECORDED_PASS','RECORDED_FAILURE'].includes(item.state)||!e||![e.commands,e.failedCommands,e.packages].every(integer)||e.failedCommands>e.commands||typeof e.race!=='boolean'||[e.selectedTests,e.selectedSkipped,e.browserChecks].some(v=>v!==null&&v!==undefined&&!integer(v))||[e.vet,e.build].some(v=>v!==null&&typeof v!=='boolean')||(e.failedCommands>0)!==(item.state==='RECORDED_FAILURE'))throw Error('checks');
   }else if(item.kind==='BACKTEST'){
    if(f.scope!=='DEVELOPMENT_BACKTEST'||item.state!=='RECORDED_RESEARCH'||f.outcome!=='REJECTED_DIAGNOSTIC'||!Array.isArray(f.runs)||!hash(f.codeID))throw Error('runs');
    for(const r of f.runs)if(!r||typeof r.id!=='string'||!money(r.netRub)||!money(r.capitalRub)||Number(r.capitalRub)<=0||!money(r.returnPct)||!integer(r.trades)||typeof r.replay!=='boolean'||![r.dataID,r.parametersID,r.resultID,r.codeID].every(hash)||!Number.isFinite(r.drawdownPct)||r.drawdownPct<0||r.drawdownPct>100||!Number.isFinite(Date.parse(r.from))||!(Date.parse(r.until)>Date.parse(r.from)))throw Error('run');
   }else if(f.scope==='OBSERVED_VOLUME_SOURCE_DIAGNOSTICS'){
    if(item.state!=='RECORDED_DIAGNOSTIC'||f.outcome!=='NO_TRADE'||!hash(f.codeID))throw Error('volume study');
    window.TraderTipVolumeReview.validate(f.volumeStudy);
   }else if(f.scope==='SAVED_ENTRY_PRICE_DIAGNOSTICS'){
    const d=f.priceStudy;if(item.state!=='RECORDED_DIAGNOSTIC'||!d||!integer(d.cycles)||!hash(f.codeID))throw Error('price study');
    if(d.method==='POST_FILL_MARKOUT'){
     if(!Array.isArray(d.markouts)||d.markouts.length===0||d.markouts.length>1600)throw Error('markouts');
     for(const r of d.markouts){
      if(!r||typeof r.window!=='string'||!integer(r.horizonMinutes)||r.horizonMinutes<1||r.horizonMinutes>60||!integer(r.eligible)||!integer(r.censored))throw Error('markout counts');
      if(r.eligible>0?(![r.rawBps,r.controlBps,r.excessBps].every(finite)||Math.abs(r.rawBps-r.controlBps-r.excessBps)>1e-9):[r.rawBps,r.controlBps,r.excessBps].some(v=>v!==null))throw Error('markout means');
      if(!r.intervalIssue?(!finite(r.lowBps)||!finite(r.highBps)||r.lowBps>r.highBps):(!['insufficient_dates','empty_resample'].includes(r.intervalIssue)||r.lowBps!==null||r.highBps!==null))throw Error('markout interval');
     }
    }else if(d.method==='SIGNAL_REQUEST_FILL_ATTRIBUTION'){
     if(!Array.isArray(d.stages)||d.stages.length===0||d.stages.length>100)throw Error('stages');
     for(const r of d.stages){
      if(!r||typeof r.window!=='string'||!integer(r.eligible)||!integer(r.censored)||!Number.isFinite(Date.parse(r.from))||!(Date.parse(r.until)>Date.parse(r.from))||!r.metrics)throw Error('stage');
      if(r.eligible>0){if(Object.keys(r.metrics).length!==Object.keys(priceMetrics).length)throw Error('stage metric count');for(const key of Object.keys(priceMetrics)){const m=r.metrics[key];if(!m||!money(m.mean_bps)||!money(m.median_bps))throw Error('stage metric');}}
      else if(Object.keys(r.metrics).length!==0)throw Error('empty stage');
     }
    }else if(d.method==='SIGNAL_COHORT_MARKOUT'){
     if(!integer(d.signals)||!Array.isArray(d.signalWindows)||d.signalWindows.length===0||d.signalWindows.length>100)throw Error('signal windows');
     let signals=0;
     for(const r of d.signalWindows){
      if(!r||typeof r.window!=='string'||!Number.isFinite(Date.parse(r.from))||!(Date.parse(r.until)>Date.parse(r.from))||!r.groups||Object.keys(r.groups).length!==6)throw Error('signal window');
      for(const key of Object.keys(signalGroups)){
       const g=r.groups[key];if(!g||![g.observations,g.eligible,g.censored,g.dates_with_observations].every(integer)||g.eligible+g.censored!==g.observations||g.actual_portfolio_return!==null)throw Error('signal group');
       if(g.eligible>0?(![g.mean_raw_bps,g.median_raw_bps,g.mean_control_bps,g.mean_excess_bps,g.raw_above_declared_hurdle_fraction].every(finite)||Math.abs(g.mean_raw_bps-g.mean_control_bps-g.mean_excess_bps)>1e-9):[g.mean_raw_bps,g.median_raw_bps,g.mean_control_bps,g.mean_excess_bps,g.raw_above_declared_hurdle_fraction].some(v=>v!==null))throw Error('signal means');
      }
      for(const key of ['observations','eligible','censored'])if(r.groups.all_logged_admissions[key]!==r.groups.scheduled[key]+r.groups.rejected_before_schedule[key]||r.groups.scheduled[key]!==r.groups.scheduled_without_request[key]+r.groups.requested_with_fill[key]+r.groups.requested_without_fill[key])throw Error('signal partition');
      const c=r.confidence;
      if(!c||c.method!=='circular-moving-date-block-percentile'||c.family_tests!==2||c.block_dates!==5||c.replicates!==4096||!integer(c.seed)||c.nominal_family_coverage!==.95||!integer(c.dates_with_entries)||c.dates_with_entries!==r.groups.all_logged_admissions.dates_with_observations)throw Error('signal interval');
      if(!c.issue?(!finite(c.low_bps)||!finite(c.high_bps)||c.low_bps>c.high_bps||c.dates_with_entries<30):(!['insufficient_dates','empty_resample'].includes(c.issue)||c.low_bps!==null||c.high_bps!==null))throw Error('signal interval values');
      signals+=r.groups.all_logged_admissions.observations;
     }
     if(signals!==d.signals)throw Error('signal total');
    }else throw Error('price study method');
   }else{
    const d=f.diagnosis;if(f.scope!=='SAVED_FILL_DIAGNOSTICS'||item.state!=='RECORDED_DIAGNOSTIC'||!d||!integer(d.sourceCells)||!integer(d.closedCycles)||!Array.isArray(d.rows)||d.rows.length!==d.sourceCells)throw Error('diagnosis');
    for(const r of d.rows)if(![r.netRub,r.openGrossRub,r.minuteAdverseRub,r.modeledPenaltyRub,r.commissionRub,r.capitalRub].every(money)||!integer(r.cycles))throw Error('decomposition');
   }
  }
  const a=data.archive;
  if(!a||typeof a.available!=='boolean'||a.entireArchiveComplete!==false||typeof a.completeActivityCoverage!=='boolean')throw Error('archive');
  if(a.available&&(![a.canonicalRuns,a.observedActivityRuns,a.primary,a.replays,a.overlap,a.added,a.knownUniqueRuns,a.conflicts].every(integer)||a.primary+a.replays!==a.observedActivityRuns||a.overlap+a.added!==a.observedActivityRuns||a.knownUniqueRuns!==a.canonicalRuns+a.added||!hash(a.indexSHA256)))throw Error('join');
  return data;
 }
 function detail(card,title,text){const d=node('details'),s=node('summary',title);d.append(s,node('p',text,'activity-identity'));card.append(d);}
 function table(card,headers,rows){const wrap=node('div',undefined,'lab-table-scroll'),t=node('table',undefined,'lab-table'),head=node('thead'),tr=node('tr');for(const h of headers)tr.append(node('th',h));head.append(tr);t.append(head);const body=node('tbody');for(const row of rows){const tr=node('tr');for(const text of row)tr.append(node('td',String(text)));body.append(tr);}t.append(body);wrap.append(t);card.append(wrap);}
 const date=s=>new Date(s).toLocaleString('ru-RU',{timeZone:'Europe/Moscow'});
 const period=r=>`${date(r.from)} → ${date(r.until)} (конец исключён)`;
 function render(data){
  const fragment=document.createDocumentFragment();
  for(const item of data.items){
   const card=node('article',undefined,'activity-card');card.dataset.kind=item.kind;
   card.append(node('span',kinds[item.kind],'lab-eyebrow'),node('h3',item.title),node('p',`Импорт: ${date(item.importedAt)} МСК`,'lab-muted'));
   if(item.state==='UNAVAILABLE'){card.append(node('p','Источник недоступен или повреждён. Результат неизвестен.','lab-note'));fragment.append(card);continue;}
   const f=item.facts;
   if(item.kind==='ENGINEERING'){
    const e=f.engineering;card.append(node('p',item.state==='RECORDED_FAILURE'?'Сохранены ошибки проверки':'Сохранены успешные программные проверки','activity-result'));
    table(card,['Пакеты Go','Выбранные тесты','Проверки браузера','Ошибки команд'],[[e.packages,e.selectedTests??'Не указано',e.browserChecks??'Не указано',e.failedCommands]]);
    card.append(node('p',`Race: ${e.race?'включён':'не подтверждён'} · Vet: ${e.vet===null?'не указан':e.vet?'пройден':'ошибка'} · Build: ${e.build===null?'не указан':e.build?'пройден':'ошибка'}`,'lab-muted'));
   }else if(item.kind==='BACKTEST'){
    const primary=f.runs.filter(r=>!r.replay).length;card.append(node('p',`Отклонённое исследование: ${primary} основных прогонов, ${f.runs.length-primary} точных повторов. Проверка вне настройки не подтверждена.`,'activity-result'));
    table(card,['Окно / вариант','Тип','Капитал, ₽','Net, ₽','Доходность периода, %','Просадка, %','Сделки'],f.runs.map(r=>[`${r.window} · ${r.arm}`,r.replay?'Повтор':'Основной',number(r.capitalRub),number(r.netRub),number(r.returnPct),number(r.drawdownPct),r.trades]));
    card.append(node('p','Доходность рассчитана на весь выделенный капитал, после модельных издержек, до налогов. Доходности отдельных прогонов не складываются.','lab-muted'));
    for(const r of f.runs)detail(card,`${r.window} · ${r.arm} · ${r.replay?'повтор':'основной'} · период и идентичности`,`${period(r)}\nAttempt: ${r.id}\nCode: ${r.codeID}\nData: ${r.dataID}\nParameters: ${r.parametersID}\nResult: ${r.resultID}`);
   }else if(f.scope==='OBSERVED_VOLUME_SOURCE_DIAGNOSTICS'){
    card.dataset.study='volume-source';card.append(window.TraderTipVolumeReview.render(f.volumeStudy));
   }else if(f.scope==='SAVED_ENTRY_PRICE_DIAGNOSTICS'){
    const d=f.priceStudy;
    card.append(node('p',d.method==='SIGNAL_COHORT_MARKOUT'?`${d.signals} прежних предложений входа. Ценовая диагностика; новых финансовых прогонов нет.`:`${d.cycles} прежних закрытых циклов. Ценовая диагностика; новых финансовых прогонов нет.`,'activity-result'));
    if(d.method==='POST_FILL_MARKOUT'){
     table(card,['Окно','Горизонт, мин','Входы / исключены','Движение, б.п.','Контроль, б.п.','Разница, б.п.','Номинальный интервал, б.п.'],d.markouts.map(r=>[r.window,r.horizonMinutes,`${r.eligible} / ${r.censored}`,price(r.rawBps),price(r.controlBps),price(r.excessBps),r.intervalIssue?'Недостаточно данных':`[${price(r.lowBps)}; ${price(r.highBps)}]`]));
     card.append(node('p','Отсчёт — Close минуты первого подтверждённого исполнения. Контроль: тот же инструмент, дата и 30-минутное окно. Интервал учитывает блоки дат и поправку на сравнения этого исследования; вся предыдущая история поиска им не покрыта.','lab-muted'));
    }else if(d.method==='SIGNAL_REQUEST_FILL_ATTRIBUTION'){
     for(const r of d.stages){
      card.append(node('p',`Окно ${r.window}: ${period(r)} · входов ${r.eligible}, исключено ${r.censored}`,'lab-muted'));
      table(card,['Участок','Среднее, б.п.','Медиана, б.п.'],Object.entries(priceMetrics).map(([key,label])=>[label,r.metrics[key]?number(r.metrics[key].mean_bps):'Нет данных',r.metrics[key]?number(r.metrics[key].median_bps):'Нет данных']));
     }
     card.append(node('p','Знаменатель — закрытие исходной сигнальной свечи. Цель — через 15 минут после первого исполнения. Модель покупки: High плюс объявленные издержки и округление. Сумма средних пяти участков равна «Цель − сигнал»; медианы не складываются. Это часы симулятора, а не задержка API брокера.','lab-muted'));
    }else{
     for(const r of d.signalWindows){
      card.append(node('p',`Окно ${r.window}: ${period(r)}`,'lab-muted'));
      table(card,['Группа','Предложения','Пригодны','Исключены','Движение, б.п.','Контроль, б.п.','Разница, б.п.'],Object.entries(signalGroups).map(([key,label])=>{const g=r.groups[key];return[label,g.observations,g.eligible,g.censored,price(g.mean_raw_bps),price(g.mean_control_bps),price(g.mean_excess_bps)];}));
      const c=r.confidence;
      card.append(node('p',c.issue?'Основной интервал неизвестен: недостаточно наблюдений.':`Все − контроль: [${price(c.low_bps)}; ${price(c.high_bps)}] б.п. Номинальный семейный уровень 95% для двух сравнений; ${c.dates_with_entries} дат, блоки по пяти датам.`,'lab-muted'));
     }
     card.append(node('p','Общий горизонт — 15 минут от закрытия сигнальной свечи, включая отказы и неисполненные заявки. Группы вложены: их нельзя складывать как независимые сделки. Контроль: тот же инструмент, дата и 30-минутное окно. Интервалы относятся только к двум основным сравнениям этого опыта, а не ко всей истории поиска.','lab-muted'));
    }
    card.append(node('p',(d.method==='SIGNAL_COHORT_MARKOUT'?'Ранее просмотренные данные. Журнал потенциальных входов при отсутствии позиции; это не все оценки BUY/HOLD/SELL. ':'Ранее просмотренные данные и отбор исполненных входов. ')+'Это не исполнимые сделки, чистая прибыль, годовая доходность или независимая проверка стратегии. Комиссии и моделирование продажи здесь не рассчитаны.','lab-note'));
   }else{
    const d=f.diagnosis;card.append(node('p',`${d.sourceCells} вариантов · ${d.closedCycles} закрытых циклов. Это разбор прежних исполнений; новых независимых наблюдений нет.`,'activity-result'));
    table(card,['Окно / вариант','Циклы','Net, ₽','Проекция Open, ₽','Минутная поправка, ₽','Модельные потери цены, ₽','Комиссия, ₽'],d.rows.map(r=>[`${r.window} · ${r.arm}`,r.cycles,number(r.netRub),number(r.openGrossRub),number(r.minuteAdverseRub),number(r.modeledPenaltyRub),number(r.commissionRub)]));
    card.append(node('p','Точное равенство: Net = проекция Open − минутная поправка − модельные потери цены − комиссия. Проекция Open использует те же сохранённые исполнения и не является альтернативным исполнимым бэктестом. Циклы коррелированы.','lab-muted'));
   }
   detail(card,'Источник и сохранённые доказательства',`Source: ${f.sourceID}${f.codeID?'\nCode: '+f.codeID:''}\nRecord: ${item.id}\n`+Object.entries(item.sources||{}).map(([role,ref])=>`${role}: ${ref.path}\nSHA256: ${ref.sha256}`).join('\n'));
   fragment.append(card);
  }
  el('activityCards').replaceChildren(fragment);
  el('activityNotice').textContent=data.state==='PARTIAL'?`Неполные данные: ${data.issues} проблем. Недоступные результаты не считаются успешными.`:data.state==='EMPTY'?'Опубликованных результатов этого типа нет.':`Записей в выборке: ${data.records}. Показано: ${data.items.length}.`;
  const a=data.archive;
  el('activityCoverage').textContent=!a.available?'Старый каталог недоступен: объединённый финансовый счётчик неизвестен.':a.conflicts?'Есть конфликт идентичностей прогонов; общий счётчик требует проверки.':`${a.canonicalRuns} основных записей прежнего каталога + ${a.added} новых ID из этой страницы = ${a.completeActivityCoverage?'известно':'не менее'} ${a.knownUniqueRuns} портфельных прогонов. Совпадений ID: ${a.overlap}; в показанных записях ${a.primary} основных попыток и ${a.replays} повторов. ${a.completeActivityCoverage?'Охвачены опубликованный журнал и закреплённый каталог.':'Охват страницы ограничен фильтром или пагинацией.'} Полнота всей истории и независимость попыток не подтверждены.`;
  next=data.nextOffset;el('activityPrevious').disabled=offset===0;el('activityNext').disabled=next===null;el('activityPage').textContent=data.records?`${offset+1}–${offset+data.items.length} из ${data.records}`:'0 записей';
 }
 async function load(){
  const ticket=++generation;if(controller)controller.abort();const local=new AbortController();controller=local;clear();el('activityNotice').textContent='Проверяем сохранённые источники…';
  const timeout=setTimeout(()=>local.abort(),10000);
  try{
   const query=new URLSearchParams({offset:String(offset),limit:'10'});if(el('activityKind').value)query.set('kind',el('activityKind').value);
   const response=await fetch('/api/research/activity?'+query,{cache:'no-store',signal:local.signal});if(!response.ok)throw Error('HTTP');const data=await response.json();if(ticket!==generation)return;render(validate(data));
  }catch(e){if(ticket!==generation)return;clear();el('activityNotice').textContent='Журнал недоступен или ответ не прошёл проверку. Результаты неизвестны; обновите журнал.';}
  finally{clearTimeout(timeout);}
 }
 el('activityRefresh').addEventListener('click',load);
 el('activityKind').addEventListener('change',()=>{offset=0;load();});
 el('activityPrevious').addEventListener('click',()=>{offset=Math.max(0,offset-10);load();});
 el('activityNext').addEventListener('click',()=>{if(next!==null){offset=next;load();}});
 load();
})();
