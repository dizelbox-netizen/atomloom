'use strict';
(() => {
  const el = id => document.getElementById(id);
  const number = (x, digits = 0) => Number.isFinite(x) ? x.toLocaleString('ru-RU', {maximumFractionDigits: digits}) : '—';
  const pct = x => Number.isFinite(x) ? `${number(x * 100, x !== 0 && Math.abs(x) < .001 ? 4 : 2)}%` : '—';
  const node = (tag, text, cls) => { const n = document.createElement(tag); if (text !== undefined) n.textContent = text; if (cls) n.className = cls; return n; };
  let report, nextOffset = null, inspectionScope = 'all', refreshSequence = 0, refreshController = null;
  const eventObservations = new WeakMap();
  async function validateEventDrawdown(row) {
    const e=row.eventDrawdown;if(e===undefined)return;
    const keys=(v,names)=>v&&typeof v==='object'&&!Array.isArray(v)&&Object.keys(v).length===names.length&&names.every(k=>Object.hasOwn(v,k));
    const hash=v=>typeof v==='string'&&/^[a-f0-9]{64}$/.test(v);
    if(!keys(e,['schema','status','observationJSON','observationSHA256','verificationSHA256','artifactSHA256','codeID','dataID','validatedOOS','executionAuthorized','liveApproved'])||
      e.schema!=='research-event-drawdown-v1'||!['ENGINE_RECORDED','SOURCE_CHECK_BOUND'].includes(e.status)||
      e.validatedOOS!==false||e.executionAuthorized!==false||e.liveApproved!==false||
      !hash(e.artifactSHA256)||e.artifactSHA256!==row.artifactSHA256||!hash(e.codeID)||e.codeID!==row.codeID||!hash(e.dataID)||e.dataID!==row.dataID||
      !hash(e.observationSHA256)||typeof e.observationJSON!=='string'||e.observationJSON.length>8192||
      (e.status==='SOURCE_CHECK_BOUND'?!hash(e.verificationSHA256):e.verificationSHA256!==''))throw new Error('drawdown identity');
    const bytes=await crypto.subtle.digest('SHA-256',new TextEncoder().encode(e.observationJSON));
    if(Array.from(new Uint8Array(bytes),x=>x.toString(16).padStart(2,'0')).join('')!==e.observationSHA256)throw new Error('drawdown payload changed');
    const v=JSON.parse(e.observationJSON);
    if(!keys(v,['schema','time_zone','observations','scope','durations','max_drawdown','worst_episode','first_mark_at','last_mark_at','underwater_at_end','current_episode_peak_at','current_underwater_seconds','longest_underwater_seconds'])||
      v.schema!=='event-mark-drawdown-v1'||v.time_zone!=='UTC'||v.scope!=='engine_recorded_marks_not_independently_reconstructed'||v.durations!=='observed_clock_time_not_continuous_market_path'||
      !Number.isSafeInteger(v.observations)||v.observations<1||v.observations>1e9||typeof v.underwater_at_end!=='boolean'||
      ![v.max_drawdown,v.current_underwater_seconds,v.longest_underwater_seconds,row.drawdown].every(Number.isFinite)||v.max_drawdown<0||v.max_drawdown>1||Math.abs(v.max_drawdown-row.drawdown)>1e-12||
      v.current_underwater_seconds<0||v.longest_underwater_seconds<v.current_underwater_seconds)throw new Error('drawdown observation');
    const time=s=>typeof s==='string'&&/(?:Z|\+00:00)$/.test(s)?Date.parse(s):NaN;
    const from=Date.parse(/^\d{4}-\d{2}-\d{2}$/.test(row.period[0])?row.period[0]+'T00:00:00+03:00':row.period[0]);
    const until=Date.parse(/^\d{4}-\d{2}-\d{2}$/.test(row.period[1])?row.period[1]+'T00:00:00+03:00':row.period[1])+(/^\d{4}-\d{2}-\d{2}$/.test(row.period[1])&&!row.periodEndExclusive?864e5:0);
    const first=time(v.first_mark_at),last=time(v.last_mark_at),inside=t=>Number.isFinite(t)&&t>=first&&t<=last;
    const duration=(s,a,b)=>Number.isFinite(s)&&s>=0&&Math.abs(s-(b-a)/1000)<=.001;
    if(![from,until,first,last].every(Number.isFinite)||until<=from||first<from||last>until||last<first||last>Date.now()+60000||v.longest_underwater_seconds>(last-first)/1000+.001)throw new Error('drawdown period');
    if(v.underwater_at_end){if(!inside(time(v.current_episode_peak_at))||!duration(v.current_underwater_seconds,time(v.current_episode_peak_at),last))throw new Error('drawdown open episode');}
    else if(v.current_episode_peak_at!==null||v.current_underwater_seconds!==0)throw new Error('drawdown closed episode');
    const w=v.worst_episode;
    if(w===null){if(v.max_drawdown!==0||v.underwater_at_end||v.longest_underwater_seconds!==0)throw new Error('drawdown missing worst episode');}
    else {
      if(!keys(w,['peak_at','trough_at','peak_mark','trough_mark','peak_equity','trough_equity','peak_to_trough_seconds','recovered_at','recovery_mark','peak_to_recovery_seconds','trough_to_recovery_seconds'])||
        v.max_drawdown<=0||!inside(time(w.peak_at))||!inside(time(w.trough_at))||time(w.trough_at)<time(w.peak_at)||
        !Number.isSafeInteger(w.peak_mark)||!Number.isSafeInteger(w.trough_mark)||w.peak_mark<0||w.trough_mark<=w.peak_mark||w.trough_mark>v.observations||
        !Number.isFinite(w.peak_equity)||!Number.isFinite(w.trough_equity)||w.peak_equity<=0||w.trough_equity<0||Math.abs(1-w.trough_equity/w.peak_equity-v.max_drawdown)>1e-12||
        !duration(w.peak_to_trough_seconds,time(w.peak_at),time(w.trough_at)))throw new Error('drawdown episode');
      if(w.recovered_at===null){if(w.recovery_mark!==null||w.peak_to_recovery_seconds!==null||w.trough_to_recovery_seconds!==null||!v.underwater_at_end||time(v.current_episode_peak_at)!==time(w.peak_at))throw new Error('drawdown recovery');}
      else if(!inside(time(w.recovered_at))||time(w.recovered_at)<time(w.trough_at)||!Number.isSafeInteger(w.recovery_mark)||w.recovery_mark<=w.trough_mark||w.recovery_mark>v.observations||
        !duration(w.peak_to_recovery_seconds,time(w.peak_at),time(w.recovered_at))||!duration(w.trough_to_recovery_seconds,time(w.trough_at),time(w.recovered_at))||w.peak_to_recovery_seconds>v.longest_underwater_seconds+.001)throw new Error('drawdown recovery');
    }
    eventObservations.set(row,v);
  }
  function eventDrawdownText(row) {
    const v=eventObservations.get(row);
    if(!v)return 'Даты полной просадки: не записаны.\n';
    const date=s=>new Date(s).toLocaleString('ru-RU',{timeZone:'Europe/Moscow'})+' МСК';
    const w=v.worst_episode;
    return `Просадка по полным переоценкам: ${pct(v.max_drawdown)}.\n`+
      (w?`Пик: ${date(w.peak_at)}. Дно: ${date(w.trough_at)}.\n`+
        (w.recovered_at?`Восстановление: ${date(w.recovered_at)} · от пика ${number(w.peak_to_recovery_seconds/3600,2)} ч.\n`:'Восстановление к концу наблюдений не зафиксировано.\n'):'Эпизодов просадки нет.\n')+
      `Самый долгий наблюдённый период ниже максимума: ${number(v.longest_underwater_seconds/3600,2)} ч.\n`+
      (row.eventDrawdown.status==='SOURCE_CHECK_BOUND'?'Есть сохранённое подтверждение сверки по исходным данным. При показе отчёта данные заново не пересчитывались.\n':'Записано движком; независимая сверка не подтверждена.\n');
  }
  const reasonLabels = {nonpositive_net_return:'неположительный результат после издержек', nonpositive_year:'есть год без положительного результата',risk_halted:'достигнут лимит риска',insufficient_trades:'мало сделок',insufficient_active_sessions:'мало активных сессий',unclosed_positions:'остались незакрытые позиции',insufficient_multiple_test_adjusted_evidence:'недостаточно доказательств с учётом числа проверок',monte_carlo_gate_unresolved:'статистический порог с учётом погрешности расчёта не пройден'};
  const scenarioLabels = {base:'основной сценарий',double_cost:'двойные издержки',delay_1h:'задержка +1 час',delay_1m:'задержка +1 минута'};
  reasonLabels.diagnostic_only_no_selection='диагностика прежних правил; повторный отбор запрещён';
  reasonLabels.no_calibrated_costed_edge='нет допущенной группы входов после проверки издержек';
  reasonLabels.insufficient_calibration_support='недостаточно наблюдений для проверки';
  reasonLabels.censored_calibration_outcomes='есть незавершённый исход';
  reasonLabels.no_positive_costed_evidence='положительный результат после расходов не подтверждён';
  reasonLabels.positive_costed_evidence='пройдена калибровочная проверка';
  reasonLabels.insufficient_calendar_support='недостаточно наблюдаемых сессий';
  reasonLabels.bootstrap_missing_support='недостаточно данных для оценки неопределённости';
  reasonLabels.strict_signal_reference_failed='не пройдена независимая проверка правил';
  reasonLabels.zero_admitted_orders='нет допущенных входов';
  reasonLabels.rs1_fixed_branch_rejected='выбор относительной силы не подтвердил преимущество';
  reasonLabels.costs_destroy_reference_gain='издержки превысили результат по контрольным ценам тех же исполнений';
  reasonLabels.overnight_position='позиция перенесена через ночь';
  reasonLabels.missing_intraday_evidence='нет полного журнала внутридневных позиций';
  reasonLabels.intraday_ledger_mismatch='журнал позиций не прошёл сверку';
  reasonLabels.unresolved_monte_carlo_uncertainty='погрешность статистической оценки не разрешена';
  const evidenceLabels={NOT_OOS:'Не OOS',FAILED_SIGNAL_REFERENCE:'Ошибка проверки',INSUFFICIENT_EVIDENCE:'Мало доказательств'};
  const scopeLabels={SOFTWARE:'Код и тесты',SIGNALS:'Правила стратегии',LEDGER:'Денежный учёт',DATA:'Данные',OOS:'Новые данные',SANDBOX:'Песочница брокера',ECONOMICS:'Результат после расходов'};
  const checkLabels={PASS:'Проверено',FAIL:'Не пройдено',NOT_RUN:'Не выполнено'};
  const periodText=row=>row.period.join(' — ')+(row.periodEndExclusive?' · правая граница не включена':'');
  function renderContinuous() {
    const panel=el('continuousResearchPanel');if(!panel)return;
    panel.hidden=true;el('continuousResearchMetrics').replaceChildren();
    for(const id of ['continuousResearchOutcome','continuousResearchPeriod','continuousResearchVerification','continuousResearchScope','continuousResearchProvenance'])el(id).textContent='';
    const c=report?.continuousResearch;if(!c)return;
    if(c.schema!=='continuous-diagnostic-dashboard-v1'||c.status!=='COMPLETE_FIXED_DIAGNOSTIC'||
      c.portfolioRuns!==10||!Array.isArray(c.period)||c.period.length!==2||!Array.isArray(c.sourceSymbols)||c.sourceSymbols.length!==3||
      !Array.isArray(c.experimentIDs)||c.experimentIDs.length!==10||new Set(c.experimentIDs).size!==10||
      ['sourceRows','regularBars','fillsChecked','equityPointsChecked','softwareTests','positiveNonCash'].some(k=>!Number.isInteger(c[k])||c[k]<0)||
      c.sourceRows<1||c.regularBars<1||c.regularBars>c.sourceRows||c.positiveNonCash>9||c.capitalRub!==report.capitalRub||
      ['oneCapitalAccount','previouslyInspected','fullJSONVerified','bootstrapRecomputed'].some(k=>c[k]!==true)||
      ['annualResets','historicalMetadataAttested','executionAuthorized','validatedOOS','liveApproved'].some(k=>c[k]!==false)||
      ['dataID','auditSHA256','codeID','protocolSHA256','reviewSHA256','reviewSourceID'].some(k=>!/^[a-f0-9]{64}$/.test(c[k]))||
      !Number.isFinite(c.maximumCashErrorRub)||c.maximumCashErrorRub<0||c.maximumCashErrorRub>1e-6)throw new Error('continuous research evidence');
    const rows=report.experiments.filter(r=>r.cycle===c.cycleID);
    if(rows.length!==10||rows.some(r=>!c.experimentIDs.includes(r.id)||r.dataID!==c.dataID||r.codeID!==c.codeID||r.evidenceState!=='NOT_OOS'))throw new Error('continuous research identity');
    el('continuousResearchOutcome').textContent=c.positiveNonCash===0?'Все 9 торговых вариантов отклонены':'Диагностика завершена · допуска нет';
    el('continuousResearchOutcome').className='lab-pill lab-pill-failed';
    el('continuousResearchPeriod').textContent=c.period.join(' — ')+` · ${c.sourceSymbols.join(', ')} · весь капитал ${number(c.capitalRub)} ₽ на каждый отдельный счёт`;
    for(const [label,value,note] of [
      ['Непрерывных счетов',c.portfolioRuns,'Три семейства × три сценария и CASH'],
      ['Положительных вариантов',c.positiveNonCash,'Из девяти торговых сценариев'],
      ['Минутных строк источника',c.sourceRows,'Отдельный набор данных DCR1'],
      ['Сверено исполнений',c.fillsChecked,'Включая частичные исполнения']]){
      const card=node('article');card.append(node('span',label),node('strong',number(value)),node('small',note));el('continuousResearchMetrics').append(card);
    }
    el('continuousResearchVerification').textContent=`Денежная сверка пройдена: ${number(c.equityPointsChecked)} точек капитала; ${number(c.softwareTests)} программных тестов симулятора. Статистика пересчитана по проверенному дневному ряду.`;
    el('continuousResearchScope').textContent=`Один капитал без ежегодного сброса риска. После расходов, до налогов. Периоды ранее просматривались; исторические лоты, фазы и ликвидность не аттестованы. ${number(report.experimentCount-10)} прежних строк отчёта сохранены отдельно от этого цикла.`;
    el('continuousResearchProvenance').textContent=`Гипотеза: ${c.hypothesisID}\nКод: ${c.codeID}\nДанные: ${c.dataID}\nПротокол: ${c.protocolSHA256}\nНезависимая сверка: ${c.reviewSHA256}\nМаксимальное расхождение денег: ${c.maximumCashErrorRub.toExponential(3)} ₽\nПроверка завершена: ${new Date(c.reviewCompletedAt).toLocaleString('ru-RU')}. Техническая сверка не является OOS или торговым разрешением.`;
    el('continuousResearchShow').onclick=()=>{el('researchCycle').value=c.cycleID;cycleChanged();el('researchScenario').value='base';renderExperiments();el('researchCycle').scrollIntoView({block:'center'});};
    panel.hidden=false;
  }
  function renderChecks() {
    const box=el('researchChecks');box.replaceChildren();
    for(const check of report.checks || []){
      const card=node('article',undefined,'lab-check '+(check.status==='FAIL'?'failed':check.status==='PASS'?'passed':'pending'));
      const header=node('div',undefined,'lab-check-heading');header.append(node('strong',scopeLabels[check.scope] || check.scope),node('span',checkLabels[check.status] || check.status,'lab-pill'));
      card.append(header,node('p',check.summary));box.append(card);
    }
    if(!report.checks?.length)box.append(node('p','Этот снимок не содержит отдельных результатов проверки кода, сигналов и денег.','lab-note'));
    const c=report.coverage;
    el('researchCoverageNote').textContent=c?`В сводке ${number(c.publishedRows)} строк. Счётчик финансовых прогонов: ${number(c.rawPortfolioRuns)}; раскрытая граница поиска: ${number(c.searchUpperBound)}.`+
      (c.archiveFullyIndexed?'':' Полный архив ещё не объединён: число строк сводки и общий счётчик различаются.'):'Полнота общего реестра этим снимком не подтверждена.';
  }
  function explain(reason) { const parts = reason.split(':'); return parts.length === 2 ? `${scenarioLabels[parts[0]] || parts[0]}: ${reasonLabels[parts[1]] || parts[1]}` : (reasonLabels[reason] || reason); }
  function renderStudies() {
    const panel=el('studyResults'),box=el('studyCards');box.replaceChildren();
    const outcomes=report.researchOutcomes || [];
    if(!Array.isArray(outcomes) || outcomes.length>20)throw new Error('study budget');
    panel.hidden=!outcomes.length;
    for(const outcome of outcomes){
      const relativeStudy=outcome.kind==='CROSS_SECTIONAL_RELATIVE_STRENGTH';
      if((!relativeStudy && outcome.kind!=='TECHNICAL_REVERSAL_EXIT') ||
        outcome.testedRule!==(relativeStudy?'rs1_relative_pool_transition':'confirm_next_close'))throw new Error('study method');
      if(outcome.schema!=='registered-study-outcome-v1' || outcome.disposition!=='REJECTED_FIXED_BRANCH' || outcome.decision!=='NO_TRADE' ||
        ['executionAuthorized','trainingEligible','validatedOOS','liveApproved'].some(k=>outcome[k]!==false) ||
        outcome.primaryAttempts!==14 || outcome.replayAttempts!==2 || outcome.historicalPortfolioRuns!==16 || outcome.newFinancialRuns!==0 ||
        outcome.independentObservations!==0 || outcome.findings?.length!==2 || outcome.parentCells?.length!==2)throw new Error('study authority');
      const card=node('article',undefined,'lab-detail');
      card.append(node('h3',relativeStudy?'Относительная сила: проверка не пройдена':'Подтверждение выхода: проверка не пройдена'),
        node('p',relativeStudy?'Выбор сильнейшей акции сравнили с тремя вариантами случайного выбора на тех же событиях. Преимущество после расходов не подтверждено. Проверен один механизм выбора; остальные стратегии требуют своей проверки.':
        'Правило ожидания следующей закрытой свечи не дало положительного результата после расходов. Проверен один вариант выхода; другие стратегии этим не опровергнуты.'));
      const scroll=node('div',undefined,'lab-table-scroll'),table=node('table',undefined,'lab-table'),head=node('thead'),tr=node('tr'),body=node('tbody');
      for(const title of ['Период разработки','Результат после расходов, ₽','Просадка','Сделки'])tr.append(node('th',title));head.append(tr);table.append(head);
      for(let i=0;i<2;i++){
        const finding=outcome.findings[i],parent=outcome.parentCells[i];
        if(finding.window!==parent.Window || !Number.isFinite(finding.netRub) || !Number.isFinite(finding.drawdown))throw new Error('study metrics');
        const row=node('tr');for(const value of [parent.From.slice(0,10)+' — '+parent.Until.slice(0,10)+' (до)',number(finding.netRub,2),pct(finding.drawdown),number(finding.trades)])row.append(node('td',value));body.append(row);
      }
      table.append(body);scroll.append(table);card.append(scroll,
        node('p','14 основных прогонов и 2 точных повтора. Ранее просмотренные периоды, новых независимых наблюдений нет. Расчёт на весь капитал; до налогов.','lab-muted'),
        node('p',relativeStudy?'Ветвь закрыта. Бюджет опытов исчерпан. Ранжирование, окно, пороги, часы, паузы, акции и случайные seeds по этим исходам повторно не подбираются. Следующий шаг — новая обоснованная гипотеза и новые наблюдения.':
        'Ветвь закрыта. Повторный подбор числа свечей, баллов входа, часов, пауз и акций на этих периодах запрещён. Следующий шаг — заранее зарегистрированная новая гипотеза и новые наблюдения.','lab-note'));
      const provenance=node('details'),summary=node('summary','Основание результата');
      provenance.append(summary,node('p',outcome.id+' · '+outcome.testedRule),node('p','SHA-256: '+outcome.evidenceSHA256,'lab-muted'));card.append(provenance);box.append(card);
    }
  }
  function details(row) {
    const reasons = [...new Set((row.reasons || []).map(explain))];
    el('experimentDetail').textContent = `${row.candidate} · ${periodText(row)} · ${scenarioLabels[row.scenario] || row.scenario}\n`+
      (row.trades?`Завершённых сделок: ${number(row.trades)}. Средний результат: ${number(row.expectancyRub,2)} ₽. Profit Factor: ${number(row.profitFactor,2)}.\n`:'Ожидание сделки не оценено: завершённых сделок нет.\n')+
      (row.evidenceState?`Проверка: ${evidenceLabels[row.evidenceState]}.\n`:'')+
      `Комиссии: ${number(row.feesRub,2)} ₽. Спред, проскальзывание и округление: ${number(row.frictionRub,2)} ₽.\n`+
      eventDrawdownText(row)+
      `Основание решения: ${reasons.length ? reasons.join('; ') : row.candidate==='CASH'&&row.trades===0&&row.turnoverRub===0?'контроль без сделок':'причины не записаны'}.\n`+
      `SHA-256 результата: ${row.artifactSHA256}`+
      (row.codeID?`\nКод: ${row.codeID}`:'')+(row.dataID?`\nДанные: ${row.dataID}`:'')+(row.parametersID?`\nПараметры: ${row.parametersID}`:'');
  }
  function renderExperiments() {
    if (!report) return;
    const rows = report.experiments.filter(x => (x.cycle || 'archive') === el('researchCycle').value && x.phase === el('researchPhase').value && x.scenario === el('researchScenario').value);
    el('researchPeriodRange').textContent=rows.length?'Выбранный период: '+periodText(rows[0])+'.':'Для выбранного периода нет сохранённых прогонов.';
    const table = el('researchTable'), chart = el('researchChart'); table.replaceChildren(); chart.replaceChildren();
    const max = Math.max(.0001,...rows.map(x => Math.abs(x.netReturn)));
    for (const row of rows) {
      const tr = node('tr'), td = node('td'), button = node('button',row.candidate);button.type='button';button.addEventListener('click',()=>details(row));td.append(button);tr.append(td);
      const values = [number(row.netRub ?? row.netReturn*report.capitalRub,2),pct(row.netReturn),pct(row.drawdown),number(row.trades),number(row.turnoverRub),number(row.feesRub)];
      values.forEach((value,i)=>tr.append(node('td',value,i<2?(row.netReturn>0?'lab-positive':row.netReturn<0?'lab-negative':''):'')));
      const status=node('td');status.append(node('span',evidenceLabels[row.evidenceState] || row.status,'lab-pill'+(row.evidenceState==='FAILED_SIGNAL_REFERENCE'?' lab-pill-failed':'')));tr.append(status);table.append(tr);
      const bar=node('div',undefined,'lab-bar'),track=node('div',undefined,'lab-bar-track'),fill=node('div',undefined,'lab-bar-fill'+(row.netReturn>0?' positive':''));fill.style.width=`${Math.abs(row.netReturn)/max*100}%`;track.append(fill);bar.append(node('span',row.candidate),track,node('span',pct(row.netReturn),'lab-bar-value'));chart.append(bar);
    }
    el('experimentDetail').textContent='Выберите прогон, чтобы увидеть издержки, ожидание сделки и причины отклонения.';
  }
  function setOptions(id, values, labels) {
    const select=el(id), old=select.value;select.replaceChildren();
    for(const value of values){const option=node('option',labels[value] || value);option.value=value;select.append(option);}
    select.value=values.includes(old)?old:values[values.length-1];
  }
  function cycleChanged() {
    if(!report)return;
    const rows=report.experiments.filter(x=>(x.cycle || 'archive')===el('researchCycle').value);
    const phaseLabels={};
    for(const row of rows){phaseLabels[row.phase]=row.period.map(x=>x.slice(0,10)).join(' — ')+' · '+(row.phase==='continuous_diagnostic'?'Непрерывная диагностика':row.phase.startsWith('development')?'Разработка':row.phase.startsWith('year_')?'Диагностика':'Проверка');}
    setOptions('researchPhase',[...new Set(rows.map(x=>x.phase))],phaseLabels);
    setOptions('researchScenario',[...new Set(rows.map(x=>x.scenario))],scenarioLabels);
    if(!rows.some(x=>x.scenario===el('researchScenario').value))el('researchScenario').value='base';
    renderExperiments();
  }
  const roleLabels={'Supervisor':'Координатор','Market Researcher':'Исследование рынка','Validation Agent':'Проверка данных','Performance Analyst':'Анализ результатов','Strategy Developer':'Разработка стратегий','Risk Agent':'Контроль допуска','Time & Frequency Researcher':'Частота сделок','Strategy Critic':'Критика стратегий','Experiment Evaluator':'Оценка экспериментов'};
  const stateLabels={'BOUNDED_RESUMABLE':'По фиксированному плану','PUBLIC_DATA_CAPTURE':'Сбор открытой истории','SOURCE_AND_DATA_CHECKS':'Контроль качества','PREVIOUS_CYCLE_RETAINED':'Результаты сохранены','WAITING_FOR_VERIFIED_INPUTS':'Ожидание данных','NO_PROMOTION':'Автодопуск запрещён','WAITING_FOR_MINUTE_DATA':'Ожидание минутной истории','BOUNDED_REVIEW_COMPLETE':'Проверка цикла завершена','CERTIFICATION_BLOCKED':'Допуск не получен','NO_UNREVIEWED_CHANGES':'Без непроверенных изменений','MINUTE_CYCLE_TESTED':'Минутный цикл проверен'};
  function renderDaily(data) {
    const v=data.report.dailyObservation;
    if(!v){
      el('dailyObservationDate').textContent='—';el('dailyObservationState').textContent='Неизвестно';el('dailyObservationRows').textContent='—';
      el('dailyObservationJobs').textContent='Нет отдельного отчёта';el('dailyObservationReceipt').textContent='—';
      el('dailyObservationFreshness').textContent='Свежесть не подтверждена';
      el('dailyObservationNote').textContent='Этот снимок не содержит ежедневных наблюдений. Исторический архив ниже не подтверждает получение новых данных.';return;
    }
    const labels={OBSERVED:'Свечи получены',PARTIAL:'Частичные данные',UNAVAILABLE:'Источник без данных',INCOMPLETE:'Сбор не завершён',NOT_REQUESTED:'Сбор не запрошен'};
    const counters=['expectedJobs','observedJobs','unavailableJobs','failedJobs','pendingJobs','rows'];
    if(v.schema!=='daily-observation-view-v1' || !labels[v.collectionStatus] || typeof v.requested!=='boolean' ||
      typeof v.projectedLegacyReport!=='boolean' || counters.some(k=>!Number.isInteger(v[k]) || v[k]<0) ||
      ['sessionCoverageAttested','microstructureAvailable','trainingEligible','executionAuthorized','validatedOOS','liveApproved'].some(k=>v[k]!==false) ||
      !/^\d{4}-\d{2}-\d{2}$/.test(v.asOf) || !/^[a-f0-9]{64}$/.test(v.reportSHA256) ||
      v.expectedJobs!==(v.requested?3:0) || v.observedJobs+v.unavailableJobs+v.failedJobs+v.pendingJobs!==v.expectedJobs ||
      (v.observedJobs>0)!==(v.rows>0) || (v.observedJobs>0 && !v.observedAt))throw new Error('invalid daily evidence');
    el('dailyObservationDate').textContent=v.asOf;el('dailyObservationState').textContent=labels[v.collectionStatus];
    el('dailyObservationRows').textContent=number(v.rows);
    el('dailyObservationJobs').textContent=`Получено: ${v.observedJobs}/${v.expectedJobs} · без данных: ${v.unavailableJobs} · ошибок: ${v.failedJobs} · ожидают: ${v.pendingJobs}`;
    el('dailyObservationReceipt').textContent=v.observedAt?'Проверено: '+new Date(v.observedAt).toLocaleString('ru-RU'):'Нет подтверждённого получения';
    el('dailyObservationFreshness').textContent=(data.dailyObservationStale===true?'Отстаёт от расписания':data.dailyObservationStale===false?'По расписанию сбора':'Свежесть неизвестна')+
      (data.dailyObservationExpectedAsOf?` · ожидается ${data.dailyObservationExpectedAsOf}`:'');
    el('dailyObservationNote').textContent=(v.jobStatus==='COMPLETE'?'Задание завершено. ':'Задание завершено с пробелами данных. ')+
      (v.projectedLegacyReport?'Состояние восстановлено из проверенного архивного отчёта. ':'')+
      'Полученные свечи не подтверждают полноту сессии, спреды или ликвидность. Допуск к обучению, OOS и торговле не получен. SHA-256: '+v.reportSHA256;
  }
  function clearSnapshot() {
    report=null;el('researchContent').hidden=true;
    renderContinuous();
    for(const id of ['experimentCount','researchDecision','captureRows','captureJobs','accountingState',
      'dailyObservationDate','dailyObservationState','dailyObservationRows','dailyObservationJobs','dailyObservationReceipt','dailyObservationFreshness'])el(id).textContent='—';
    for(const id of ['researchTable','researchChart','researchChecks','studyCards','researchRoles'])el(id).replaceChildren();
    for(const id of ['experimentDetail','researchCoverageNote','researchPeriodRange','researchBasis','validationNote',
      'qualityLearningNote','dailyObservationNote','captureCoverage','researchTarget'])el(id).textContent='';
    renderQuality(null);renderWorkflow(null);
  }
  async function refresh() {
    refreshExecutionStatus();
    const sequence=++refreshSequence;
    if(refreshController)refreshController.abort();
    const controller=new AbortController();refreshController=controller;
    el('refreshResearch').disabled=true;clearSnapshot();
    el('researchContent').setAttribute('aria-busy','true');
    el('researchNotice').dataset.state='loading';el('researchNotice').className='lab-notice';
    el('researchNotice').textContent='Обновляем сохранённый отчёт…';el('researchStamp').textContent='Проверяем снимок…';
    let timedOut=false;
    const timeout=setTimeout(()=>{timedOut=true;controller.abort();},8000);
    try {
      const response=await fetch('/api/research',{cache:'no-store',signal:controller.signal});if(!response.ok)throw new Error('unavailable');
      const data=await response.json();
      if(sequence!==refreshSequence)return;
      const selected=data.report?.selected;
      const selectedKnown=selected==='CASH' || (selected && data.report?.experiments?.some(x=>x.id===selected || x.candidate===selected));
      if(data.readOnly!==true || data.report?.decision!=='NO_TRADE' || !selectedKnown || data.report?.validatedOOS!==false || data.report?.liveApproved!==false)throw new Error('unsupported research authority');
      await Promise.all(data.report.experiments.map(validateEventDrawdown));
      if(sequence!==refreshSequence)return;
      if(controller.signal.aborted)throw new Error('expired research response');
      report=data.report;
      renderDaily(data);
      renderQuality(data.dailyQuality);
      renderWorkflow(data.researchWorkflow);
      el('experimentCount').textContent=number(report.experimentCount);
      el('researchDecision').textContent=report.decision==='NO_TRADE'?'Без сделок':report.decision;
      el('captureRows').textContent=number(report.dataCapture.rows);
      el('captureJobs').textContent=`Фрагментов собрано: ${number(report.dataCapture.statuses.CAPTURED || 0)} из ${number(report.dataCapture.jobs)}`;
      el('accountingState').textContent=data.accountingAvailable!==true?'Не проверено':data.checkpointBlocked?'Нужна сверка':data.accountingIssues || data.uncertainOrders?'Есть расхождения':'Нет локальных ошибок';
      el('researchBasis').textContent=`База доходности — весь капитал ${number(report.capitalRub)} ₽. Показана доходность за период, после расходов и до налогов.`;
      el('validationNote').textContent=report.validation;el('researchTarget').textContent=report.target;
      const learning=report.qualityLearning, qualityNote=el('qualityLearningNote');qualityNote.hidden=!learning;
      if(learning)qualityNote.textContent=(learning.archived?'Архивный фильтр качества.':learning.classifierFitted?'Фильтр качества обучен.':learning.reason==='insufficient_training_support'?'Фильтр качества: недостаточно наблюдений для обучения.':'Фильтр качества: обучение не выполнено.')+
        ` Пригодных наблюдений: ${number(learning.trainingRows)} при минимуме ${number(learning.requiredRows)}; сессий: ${number(learning.trainingSessions)}. Допущенных групп входов: ${number(learning.eligibleBins)}.`+
        (learning.controlProbability===0?' Контрольные варианты также без сделок; улучшение отбора этим сравнением не доказано.':'')+(learning.caveat?' '+learning.caveat:'');
      if(learning?.calibrationReasons?.length)qualityNote.textContent+=' Проверка групп: '+learning.calibrationReasons.map(b=>
        `${b.group+1} — ${explain(b.reason)} (${number(b.known)} известных исходов${b.unknown?`, ${number(b.unknown)} неизвестных`:''})`).join('; ')+'.';
      const roles=el('researchRoles');roles.replaceChildren();for(const role of report.dataCapture.agents){const r=node('div',undefined,'lab-role');r.append(node('span',roleLabels[role.role] || role.role),node('span',stateLabels[role.status] || role.status));roles.append(r);}
      el('captureCoverage').textContent=(report.dataCapture.snapshotGeneratedAt?'Сводка сбора из снимка '+new Date(report.dataCapture.snapshotGeneratedAt).toLocaleString('ru-RU')+'. ':'')+'Свечей по годам: '+Object.entries(report.dataCapture.observed_rows_by_year || {}).map(([year,n])=>`${year}: ${number(n)}`).join(' · ')+'. Число строк не доказывает полноту торговых сессий.';
      el('researchStamp').textContent='Снимок: '+new Date(report.generatedAt).toLocaleString('ru-RU');
      renderChecks();renderStudies();renderContinuous();
      const failed=report.checks?.some(x=>x.status==='FAIL');
      el('researchNotice').className='lab-notice'+(data.stale || failed?' error':' warning');
      el('researchNotice').textContent=(data.stale?'Снимок старше 24 часов. Обновите экспорт исследовательского отчёта. ':'')+
        (failed?'В архиве есть непрошедшие проверки. ':'')+'Статистический допуск на новых данных не получен. Текущая исследовательская политика — без сделок.';
      el('researchContent').hidden=false;setOptions('researchCycle',[...new Set(report.experiments.map(x=>x.cycle || 'archive'))],{'intraday-measurement-cycle1-v1':'Цикл 1 · часовые свечи','minute-cycle2-v1':'Цикл 2 · минутные свечи','minute-decade-regime-v1':'Десятилетие · прежние правила','signal-scale-cycle3-v1':'Масштаб сигнала · 15 минут','trade-quality-cycle4-v1':'Качество входа · отказ от торговли','trade-quality-depth-cycle5-v1':'Качество входа · история 2017–2021','vwap-sma-reclaim-vw3':'VWAP/SMA · окна A/B 2023','continuous-decade-fixed-threefamily-v1':'Десятилетие · непрерывный счёт'});cycleChanged();
      el('researchNotice').dataset.state='ready';
    } catch (_) {
      if(sequence!==refreshSequence)return;
      clearSnapshot();el('researchNotice').dataset.state='error';el('researchNotice').className='lab-notice error';
      el('researchNotice').textContent=timedOut?'Не удалось получить отчёт за 8 секунд. Повторите обновление.':
        'Сохранённый отчёт недоступен или не прошёл проверку. Результаты не подменяются нулевыми значениями.';
      el('researchStamp').textContent='Снимок недоступен';
    } finally {
      clearTimeout(timeout);
      if(sequence===refreshSequence){refreshController=null;el('refreshResearch').disabled=false;el('researchContent').setAttribute('aria-busy','false');}
    }
  }
  function renderWorkflow(value) {
    const box=el('workflowTasks');box.replaceChildren();
    if(!value?.available || value.readOnlyTrading!==true || ['executionAuthorized','validatedOOS','liveApproved'].some(k=>value[k]!==false)){
      el('workflowState').textContent='Неизвестно';el('workflowNote').textContent='Проверенного статуса фонового исполнителя нет.';return;
    }
    const labels={OBSERVING:'Наблюдение',WAITING_FOR_INPUTS:'Ожидание данных',FAILED:'Нужен разбор ошибки'};
    const states={COMPLETE:'Результат сохранён',WAITING_FOR_INPUTS:'Ожидание входных данных',QUEUED:'В очереди',RUNNING:'Выполняется',FAILED:'Ошибка сохранена'};
    el('workflowState').textContent=value.stale?'Давно не обновлялся':labels[value.status] || 'Неизвестно';
    el('workflowNote').textContent=`Последняя проверка: ${new Date(value.observedAt).toLocaleString('ru-RU')}. Зарегистрировано гипотез: ${number(value.hypothesisCount)}. Финансовые эксперименты и торговые разрешения не запускаются этим обзором.`;
    if(value.nativeResearch){
      const native=value.nativeResearch;
      if(native.schema!=='finite-native-research-plan-v1' || ['executionAuthorized','validatedOOS','liveApproved'].some(k=>native[k]!==false) ||
        !Number.isInteger(native.nativeTaskAttempts)||!Number.isInteger(native.nativeTaskBudget)||native.nativeTaskAttempts<0||native.nativeTaskAttempts>native.nativeTaskBudget||
        !Array.isArray(native.plans)||native.plans.length>20)throw new Error('native research status');
      el('workflowNote').textContent=`Последняя проверка: ${new Date(value.observedAt).toLocaleString('ru-RU')}. Зарегистрировано гипотез: ${number(value.hypothesisCount)}. Исполнитель обрабатывает зарегистрированные планы бэктестов в отдельной среде.`;
      const card=node('article',undefined,'lab-detail');card.append(node('h3','Исполнение исследовательских планов'),
        node('p',`Использовано попыток: ${number(native.nativeTaskAttempts)} из ${number(native.nativeTaskBudget)}. За последний проход завершено: ${number(native.processedThisTick)}.`),
        node('p',`Портфельных запусков на исторических данных: ${number(native.historicalFinancialRunsTotal)}. Синтетические сценарии проверяют код и учитываются отдельно.`, 'lab-muted'));
      if(native.cohortBudgets){
        const budget=native.cohortBudgets;
        if(!Array.isArray(budget.cohorts)||budget.cohorts.length<2||
          !Number.isInteger(budget.activeNativeTaskAttempts)||!Number.isInteger(budget.activeNativeTaskBudget)||
          !Number.isInteger(budget.activeRemainingNativeSlots)||!Number.isInteger(budget.closedUnusedNativeSlots)||
          budget.activeNativeTaskBudget-budget.activeNativeTaskAttempts!==budget.activeRemainingNativeSlots)throw new Error('cohort budget');
        const active=budget.cohorts[budget.cohorts.length-1];
        card.append(node('p',`Текущий цикл ${active.id}: использовано ${number(budget.activeNativeTaskAttempts)} из ${number(budget.activeNativeTaskBudget)}. Доступно попыток: ${number(budget.activeRemainingNativeSlots)}.`),
          node('p',`Неиспользованные попытки закрытых циклов: ${number(budget.closedUnusedNativeSlots)}. История всех попыток сохранена.`,'lab-muted'));
      }
      const labels={REGISTERED:'В зарегистрированной очереди',COMPLETE:'Расчёты завершены',REVIEW_REQUIRED:'Нужен разбор прерывания или ошибки'};
      for(const plan of native.plans){const row=node('div',undefined,'lab-role');row.append(node('span',plan.id),node('span',labels[plan.state]||'Неизвестно'));card.append(row);}
      if(native.status==='COHORT_BUDGET_EXHAUSTED')card.append(node('p','Бюджет зарегистрированного цикла исчерпан. Новые попытки остановлены.','lab-note'));
      box.append(card);
    }
    if(value.prospectiveCatalog){
      const p=value.prospectiveCatalog;
      const labels={WAITING_FOR_PERIOD_COMPLETION:'Ожидание завершения периода',WAITING_FOR_CAPTURE:'Ожидание исходных захватов',WAITING_FOR_PARENT_REVIEW:'Ожидание актуального разбора',WAITING_FOR_NATIVE_BUDGET:'Недостаточно свободных попыток',INPUT_REVIEW_REQUIRED:'Нужен разбор качества данных',COHORT_REVIEW_REQUIRED:'Исследовательский бюджет изменился',MATERIALIZATION_REVIEW_REQUIRED:'Подготовка требует разбора',READY_FOR_FINITE_FACTORY:'Входы подготовлены для фабрики'};
      if(p.schema!=='prospective-native-catalog-status-v1'||!labels[p.status]||typeof p.stale!=='boolean'||typeof p.allowNativeWork!=='boolean'||
        p.newFinancialRuns!==0||['executionAuthorized','validatedOOS','liveApproved'].some(k=>p[k]!==false))throw new Error('prospective catalog authority');
      const card=node('article',undefined,'lab-detail');card.dataset.prospectiveCatalog='true';
      card.append(node('h3','Подготовка зарегистрированного опыта'),node('p',p.stale?'Статус давно не обновлялся':labels[p.status]));
      if(p.plannedDays!==undefined){
        if(!Number.isInteger(p.plannedDays)||p.plannedDays<2||p.plannedDays>32||p.nativeTaskBudget!==6||!Number.isFinite(Date.parse(p.requiredThrough)))throw new Error('prospective input scope');
        card.append(node('p',`${p.hypothesisID}. Зарегистрированных дат: ${number(p.plannedDays)}. Лимит расчётных попыток: ${number(p.nativeTaskBudget)}. Правая граница данных, исключая её: ${new Date(p.requiredThrough).toLocaleString('ru-RU')}.`));
      }
      card.append(node('p','Даты, инструменты и варианты входа зафиксированы заранее. Фабрика получает план после проверки исходных ответов, метаданных, предыдущего результата и бюджета. Рыночный результат этого опыта пока не является подтверждённым преимуществом.','lab-muted'));
      if(p.allowNativeWork===false)card.append(node('p','Новые расчёты остановлены до разбора подготовки. Автоматического повтора и увеличения бюджета нет.','lab-note'));
      box.append(card);
    }
    if(value.nativeAutomation){
      const automation=value.nativeAutomation;
      const labels={WAITING_FOR_CURRENT_REVIEW:'Ожидание актуального разбора',BLOCKED_BY_ENGINEERING_REVIEW:'Остановлено до разбора сбоя',
        NO_ELIGIBLE_NEW_STUDY:'Нет подходящего нового исследования',AUTOMATION_BUDGET_EXHAUSTED:'Лимит новых исследований исчерпан',
        NATIVE_COHORT_BUDGET_EXHAUSTED:'Недостаточно свободных попыток',REGISTERED_ONE_BOUNDED_STUDY:'План зарегистрирован',
        STUDY_ALREADY_REGISTERED:'План уже зарегистрирован',REGISTRATION_REVIEW_REQUIRED:'Регистрация требует разбора',POLICY_REVIEW_REQUIRED:'Политика исследований не подтверждена'};
      if(automation.schema!=='native-plan-automation-v1'||!labels[automation.status]||
        ['executionAuthorized','validatedOOS','liveApproved'].some(k=>automation[k]!==false)||automation.newFinancialRuns!==0)throw new Error('native automation authority');
      const card=node('article',undefined,'lab-detail');card.dataset.nativeAutomation='true';
      card.append(node('h3','Подготовка новых исследований'),node('p',labels[automation.status]),
        node('p',`Использовано регистраций: ${number(automation.registrations)} из ${number(automation.maxRegistrations)}. Новых планов за проход: ${number(automation.registeredThisTick)}.`));
      card.append(node('p','Исполнитель выбирает исследования из разрешённого каталога. Капитал, риск и расходы зафиксированы; переименование и перезапуск не возвращают использованные попытки.','lab-muted'));
      if(automation.allowNativeWork===false)card.append(node('p','Новые расчёты остановлены. Сначала требуется разбор регистрации или политики.','lab-note'));
      box.append(card);
    }
    if(value.nativeAnalysis){
      const analysis=value.nativeAnalysis;
      if(analysis.schema!=='native-performance-summary-v1'||analysis.decision!=='NO_TRADE'||
        ['trainingEligible','executionAuthorized','validatedOOS','liveApproved'].some(k=>analysis[k]!==false)||
        analysis.independentObservations!==0||analysis.newFinancialRuns!==0||!Array.isArray(analysis.cells)||analysis.cells.length>64)throw new Error('native performance authority');
      const card=node('article',undefined,'lab-detail');card.dataset.nativeAnalysis=analysis.id;
      card.append(node('h3','Разбор результатов исследовательского движка'),node('p',
        `Проверено расчётов: ${number(analysis.completedCells)}. На истории: ${number(analysis.historicalCells)}; синтетических: ${number(analysis.syntheticCells)}.`, 'lab-muted'));
      card.append(node('p','Каждая строка использует свой полный капитал. Доходности альтернативных вариантов не складываются. Синтетика проверяет программу и не доказывает прибыльность.','lab-note'));
      const diagnosis={CENSORED_OPEN_EXPOSURE:'Осталась незакрытая позиция или заявка',CASH_CONTROL:'Контроль без сделок',NO_CLOSED_TRADES:'Нет закрытых сделок',
        COSTS_EXHAUST_REFERENCE_GAIN:'Расходы превысили движение по контрольным ценам',NO_REFERENCE_GAIN_ON_SAME_FILLS:'Нет положительного движения по контрольным ценам',
        POSITIVE_REALIZED_SAMPLE_REQUIRES_INDEPENDENT_EVIDENCE:'Положительный пример; нужны независимые данные',NONPOSITIVE_AFTER_COSTS:'Нет положительного результата после расходов'};
      const scroll=node('div',undefined,'lab-table-scroll'),table=node('table',undefined,'lab-table'),head=node('thead'),row=node('tr'),body=node('tbody');
      for(const title of ['План / задача / данные','Результат, ₽','Капитал, ₽','Комиссия, ₽','Модель цены, ₽','Просадка','Сделки','Диагноз'])row.append(node('th',title));head.append(row);table.append(head);
      for(const c of analysis.cells){
        if(!diagnosis[c.diagnosis]||!['SYNTHETIC','PREVIOUSLY_VIEWED_HISTORY'].includes(c.dataKind))throw new Error('native performance cell');
        const row=node('tr'),identity=node('td');identity.style.whiteSpace='normal';identity.style.minWidth='180px';identity.style.maxWidth='220px';
        identity.append(node('div',c.plan,'lab-muted'),node('div',c.task+' · '+(c.dataKind==='SYNTHETIC'?'Синтетика':'Просмотренная история')));row.append(identity);
        for(const text of [number(c.netRub,2),number(c.capitalRub,2),number(c.paidCommissionRub,4),
          number(c.modeledClosedFrictionRub,4),pct(c.drawdown),number(c.trades),diagnosis[c.diagnosis]])row.append(node('td',text));body.append(row);
      }
      table.append(body);scroll.append(table);card.append(scroll,node('p',
        '«Модель цены» — влияние объявленных спреда, проскальзывания и шага цены на закрытые исполнения. Оно уже включено в результат. Это разбор тех же исполнений, не повторный бэктест без расходов.','lab-muted'));
      box.append(card);
    }
    for(const task of value.tasks || []){const row=node('div',undefined,'lab-role');row.append(node('span',roleLabels[task.role] || task.role),node('span',states[task.state] || 'Неизвестно'));box.append(row);}
    window.ResearchQuestions.render(box,value.diagnostics,roleLabels);
  }
  function renderQuality(value) {
    const table=el('dailyQualityTable');table.replaceChildren();
    const labels={GAPS_REQUIRE_REVIEW:'Есть необъяснённые пропуски',OBSERVED_SCOPE_ONLY:'В наблюдённом интервале разрывов нет',PARTIAL_OBSERVATION:'Часть источников неизвестна',NO_VERIFIED_OBSERVATIONS:'Нет проверенных рядов'};
    const unknown=()=>{el('dailyQualityState').textContent='Неизвестно';el('dailyQualityNote').textContent='Связанный отчёт качества отсутствует или не прошёл проверку. Это не означает отсутствие пропусков.';el('dailyQualityDetail').textContent='Данные не заполняются. Для вывода о торговой сессии требуется отдельный биржевой календарь.';};
    if(!value?.available){unknown();return;}
    try{
      if(value.readOnly!==true || !labels[value.status] || value.sessionCoverage!=='UNKNOWN' ||
        ['trainingEligible','executionAuthorized','validatedOOS','liveApproved'].some(k=>value[k]!==false) ||
        value.asOf!==report?.dailyObservation?.asOf || !/^[a-f0-9]{64}$/.test(value.reportSHA256) ||
        Object.keys(value.symbols || {}).sort().join(',')!=='GAZP,LKOH,SBER')throw new Error('quality binding');
      const jobLabels={CAPTURED:'Получен',DATA_UNAVAILABLE:'Источник без данных',FAILED:'Ошибка',QUEUED:'Ожидает',STARTED:'В работе',INTERRUPTED:'Прерван',NOT_REQUESTED:'Не запрошен'};
      const descriptions=[];
      for(const symbol of ['SBER','GAZP','LKOH']){
        const row=value.symbols[symbol];
        for(const key of ['rows','missing_within_observed_span_minutes','missing_against_observed_union_minutes']){
          if(row[key]!==null && (!Number.isInteger(row[key]) || row[key]<0 || row[key]>1440))throw new Error('quality counts');
        }
        if(!jobLabels[row.job_status])throw new Error('quality state');
        const tr=node('tr');[symbol,number(row.rows),number(row.missing_within_observed_span_minutes),number(row.missing_against_observed_union_minutes),jobLabels[row.job_status]].forEach(text=>tr.append(node('td',text)));table.append(tr);
        for(const gap of row.missing_against_observed_union || []){
          if(gap.cause!=='UNKNOWN')throw new Error('quality cause');
          const from=new Date(gap.start),until=new Date(gap.end_exclusive);
          if(!Number.isFinite(from.getTime()) || !Number.isFinite(until.getTime()) || until<=from)throw new Error('quality interval');
          const time=d=>d.toLocaleTimeString('ru-RU',{timeZone:'Europe/Moscow',hour:'2-digit',minute:'2-digit'});
          descriptions.push(`${symbol}: ${time(from)}–${time(until)} МСК · причина неизвестна`);
        }
      }
      for(const gap of value.commonGaps || []){
        if(gap.cause!=='UNKNOWN')throw new Error('quality cause');
        const time=d=>new Date(d).toLocaleTimeString('ru-RU',{timeZone:'Europe/Moscow',hour:'2-digit',minute:'2-digit'});
        descriptions.push(`Все полученные ряды: ${time(gap.start)}–${time(gap.end_exclusive)} МСК · причина неизвестна`);
      }
      el('dailyQualityState').textContent=labels[value.status];
      el('dailyQualityNote').textContent=`Дата данных: ${value.asOf}. ${value.stale?'Отчёт отстаёт от расписания. ':''}Наблюдаемых минут: ${number(value.unionMinutes)}; общих для трёх акций: ${number(value.overlapMinutes)}. Полнота торговой сессии не подтверждена.`;
      el('dailyQualityDetail').textContent=(descriptions.length?descriptions.slice(0,30).join('\n'):'Различий между полученными рядами не обнаружено. Это не подтверждает полноту сессии.')+
        (descriptions.length>30?`\nЕщё ${descriptions.length-30} интервалов в исходном отчёте.`:'')+`\nSHA-256: ${value.reportSHA256}`;
    }catch(_){table.replaceChildren();unknown();}
  }
  const comparisonLabels={commission_mismatch:'Расхождение комиссии',notional_mismatch:'Расхождение стоимости исполнений',quantities_prices_fees_match_snapshot:'Снимки совпали; допуск не изменён',broker_fee_unavailable:'Комиссия брокера неизвестна',local_fees_unverified:'Локальные комиссии не подтверждены',no_attributed_fill_evidence:'Нет связанных записей исполнения',legacy_fills_unattributed:'Старые записи без связи с заявкой',incomplete_or_disputed_local_history:'История неполна или спорна',broker_ahead_of_local_snapshot:'У брокера больше исполнений',local_ahead_of_broker_observation:'Локально больше исполнений',local_identity_mismatch:'Различается идентификация',not_found_unresolved:'Не найдена; исход неизвестен',identity_mismatch:'Другая заявка в ответе',lookup_failed:'Ошибка получения статуса',lookup_unavailable:'Получение статуса недоступно',not_checked_timeout:'Не проверена: истёк срок',legacy_without_broker_id:'Старое намерение без ID брокера'};
  comparisonLabels.submission_account_mismatch = 'Запись журнала относится к другому счёту';
  comparisonLabels.submission_account_unverified = 'Счёт заявки в журнале не подтверждён';
  async function inspect(offset) {
    el('inspectSubmissions').disabled=true;el('nextSubmissions').disabled=true;el('submissionNotice').textContent='Получаем наблюдения брокера…';
    try {
      const response=await fetch(`/api/reconciliation/submissions?scope=${encodeURIComponent(inspectionScope)}&offset=${offset}`,{cache:'no-store'});
      if(!response.ok)throw new Error('unavailable');const data=await response.json();
      const preflightLabels={not_recorded:'Нет записи',replayed_code_declared:'Расчёты проверены; версия кода указана',replayed_code_unbound:'Расчёты проверены; версия кода неизвестна',invalid_or_incomplete:'Запись неполна или повреждена',identity_mismatch:'Запись относится к другому намерению'};
      const body=el('submissionTable');body.replaceChildren();for(const item of data.items){const tr=node('tr');[item.ticker,item.brokerOrderId || item.intentId,item.completed?'Завершено':'Не завершено',comparisonLabels[item.localFillComparison] || comparisonLabels[item.status] || item.status,preflightLabels[item.preflightStatus] || 'Нет подтверждённых данных'].forEach(v=>tr.append(node('td',v)));body.append(tr);}
      nextOffset=data.nextOffset ?? null;el('nextSubmissions').hidden=nextOffset===null;
      el('submissionNotice').textContent=`Показано ${data.items.length} из ${data.totalMatched}. ${data.requiresReconciliation?'Требуется сверка.':'Прочитанные снимки сопоставлены.'} Торговые разрешения не менялись.`;
    }catch(_){nextOffset=null;el('submissionTable').replaceChildren();el('nextSubmissions').hidden=true;el('submissionNotice').textContent='Сверка недоступна, занята или журнал повреждён. Блокировки остаются в силе.';}
    finally{el('inspectSubmissions').disabled=false;el('nextSubmissions').disabled=false;}
  }
  const dayFindings = {
    ...comparisonLabels,
    no_matching_local_request:'У брокера есть заявка без связанного местного намерения',
    unbound_local_request:'Местная запись не содержит привязки к запросу брокеру',
    broker_details_unverified:'Инструмент или параметры заявки не подтверждены',
    request_terms_differ:'Расходятся тикер, направление или количество акций',
    order_type_unverified:'Источник не подтвердил тип заявки',
    order_type_mismatch:'Тип заявки у брокера отличается от отправленного',
    limit_reference_unconfirmed:'Цена заявки у брокера не подтверждает лимит поручения',
    execution_outside_request_limit:'Цена исполнения выходит за лимит поручения',
    local_completion_missing:'Отсутствует запись о завершении отправки',
    exchange_id_conflict:'Биржевой ID связан с другим намерением или несколькими записями',
    local_observation_after_cutoff:'Местная запись обновилась после границы запроса',
    undated_local_request:'Дата местного намерения неизвестна',
    exchange_id_unconfirmed:'Биржевой ID не совпал или отсутствует в журнале',
    zero_filled_fee_unknown:'Исполнено 0 акций, комиссия неизвестна',
    zero_filled_with_reported_fee:'Исполнено 0 акций, брокер указал комиссию',
    zero_filled_zero_reported_fee:'Исполнено 0 акций, брокер указал нулевую комиссию',
    local_request_not_in_broker_list:'Местное намерение отсутствует в полученном списке',
    local_fill_without_day_order:'Исполнение в журнале без заявки в списке за сегодня'
  };
  const venueStatuses = {
    EXECUTION_REPORT_STATUS_NEW:'В работе', EXECUTION_REPORT_STATUS_PARTIALLYFILL:'Частично исполнена',
    EXECUTION_REPORT_STATUS_FILL:'Исполнена', EXECUTION_REPORT_STATUS_CANCELLED:'Отменена',
    EXECUTION_REPORT_STATUS_REJECTED:'Отклонена'
  };
  const dayLookupLabels = {
    not_found_unresolved:'Адресный запрос не нашёл заявку',
    identity_mismatch:'Адресный ответ не совпал с журналом или счётом',
    not_checked_timeout:'Истекло время адресной проверки',
    not_checked_limit:'Достигнут лимит адресных проверок',
    lookup_failed:'Адресный запрос не дал подтверждённых данных'
  };
  const dayButton = el('inspectDayOrders');
  const dayDetails = el('dayOrdersDetails');
  const dayTable = el('dayOrdersTable');
  const dayNotice = el('dayOrdersNotice');
  const dayMore = el('moreDayOrders');
  let dayRows = [], dayOffset = 0, dayBrokerRows = new Map();
  function appendDayOrders() {
    const labels = ['Инструмент', 'ID заявки', 'Статус брокера', 'Исполнено, шт.', 'Сравнение'];
    const batch = dayRows.slice(dayOffset, dayOffset + 100);
    for (const item of batch) {
      const lookup = item.individualLookup;
      const order = lookup?.order ?? (item.venueStatus ? dayBrokerRows.get(item.id)?.order : null);
      const quantity = order ? number(order.filledShares ?? 0) + ' из ' + number(order.shares) : '—';
      const tr = node('tr');
      let finding = dayFindings[item.finding] || 'Требуется проверка';
      if (item.requestSource === 'local_completion') {
        finding += '. Запрос найден в журнале по сохранённому биржевому ID';
      }
      if (lookup?.observedAt) {
        const at = new Date(lookup.observedAt).toLocaleTimeString('ru-RU', {timeZone:'Europe/Moscow'});
        finding += '. Ответ на запрос по ID в ' + at + ' МСК. ' + (dayFindings[lookup.fillComparison] || 'Требуется сверка');
      } else if (dayLookupLabels[lookup?.status]) {
        finding += '. ' + dayLookupLabels[lookup.status];
      }
      const values = [item.ticker || '—', item.id || order?.id || item.requestId || '—',
        venueStatuses[item.venueStatus] || lookup?.order?.status || '—', quantity, finding];
      values.forEach((value, index) => {
        const cell = node('td', value);
        cell.dataset.label = labels[index];
        tr.append(cell);
      });
      dayTable.append(tr);
    }
    dayOffset += batch.length;
    dayMore.hidden = dayOffset >= dayRows.length;
  }
  function clearDayOrders() {
    dayRows = []; dayOffset = 0; dayBrokerRows.clear();
    dayTable.replaceChildren(); dayDetails.hidden = true; dayMore.hidden = true;
  }
  dayMore?.addEventListener('click', appendDayOrders);
  dayButton?.addEventListener('click', async () => {
    if (dayButton.disabled) return;
    dayButton.disabled = true;
    clearDayOrders();
    dayNotice.textContent = 'Получаем заявки и читаем журнал…';
    try {
      const response = await fetch('/api/reconciliation/day-orders', {cache:'no-store', signal:AbortSignal.timeout(18000)});
      if (response.status === 409) {
        dayNotice.textContent = 'Уже выполняется сверка. Повторите запрос после её завершения.';
        return;
      }
      if (!response.ok) throw new Error();
      const report = await response.json();
      if (report.schema !== 'sandbox-day-order-comparison-v1' || report.budgetVerified !== false ||
          !Array.isArray(report.broker?.rows) || !Array.isArray(report.rows) || !Number.isFinite(Date.parse(report.broker.through))) {
        throw new Error();
      }
      const time = new Date(report.broker.through).toLocaleString('ru-RU', {timeZone:'Europe/Moscow'});
      dayRows = report.rows;
      dayBrokerRows = new Map(report.broker.rows.map(item => [item.id, item]));
      const notes = ['На ' + time + ' МСК в ответе брокера заявок: ' + report.broker.rows.length + '.'];
      if (!report.localSubmissionsAvailable) notes.push('Местный журнал отправок отсутствует.');
      if (!report.localFillsAvailable) notes.push('Местный журнал исполнений отсутствует.');
      if (report.legacyFills) notes.push('Записей без номера заявки: ' + report.legacyFills + '.');
      const budget = report.controllerBudget;
      if (budget?.unknown) notes.push('История дневного бюджета не подтверждена. Новые входы заблокированы.');
      else if (budget) {
        notes.push('По учёту движка за ' + budget.date + ': входов ' + number(budget.entries) + ', результат ' + number(budget.pnl, 2) + ' ₽.');
        if (report.controllerBudgetReason) notes.push('Причина ограничения — ' + report.controllerBudgetReason + '.');
      }
      if (!report.broker.rows.length) notes.push('По пустому ответу нельзя определить число принятых за день заявок.');
      appendDayOrders();
      dayNotice.textContent = notes.join(' ');
      dayDetails.hidden = !dayRows.length;
    } catch {
      clearDayOrders();
      dayNotice.textContent = 'Не удалось получить историю. Проверьте подключение песочницы и доступность журналов.';
    } finally {
      dayButton.disabled = false;
    }
  });
  el('refreshResearch').addEventListener('click',refresh);
  el('researchCycle').addEventListener('change',cycleChanged);
  for(const id of ['researchPhase','researchScenario'])el(id).addEventListener('change',renderExperiments);
  el('inspectSubmissions').addEventListener('click',()=>{inspectionScope=el('submissionScope').value;inspect(0);});
  el('nextSubmissions').addEventListener('click',()=>{if(nextOffset!==null)inspect(nextOffset);});
  let executionSequence=0, executionController=null;
  const restrictionLabels={
    ENTRY_COOLDOWN_ACTIVE:'Пауза между входами ещё не истекла. Закрытие позиции проверяется отдельно.',
    ENTRY_COOLDOWN_UNKNOWN:'Неизвестно время предыдущего входа. Нужна сверка истории исполнений.',
    ENTRY_COOLDOWN_INVALID:'Некорректная настройка паузы между входами. Проверьте конфигурацию.',
    SESSION_SCHEDULE_CLOSED:'Вход закрыт по расписанию TQBR.',
    INTRADAY_WINDOW_CLOSED:'Вход закрыт по внутридневному расписанию.',
    RISK_ENTRY_HALTED:'Блок риска остановил новые входы. Причина указана в разделе «Риски».',
    RISK_MARKET_CLOSED:'Рынок закрыт по торговым часам блока риска.',
    RISK_BLACKOUT_DATE:'В настройках риска запрещены новые входы на эту дату.',
    ENTRY_QUOTA_HISTORY_UNKNOWN:'Дневная история заявок не подтверждена. Движок блокирует новые входы. Сокращение позиции проходит отдельную проверку.',
    ENTRY_QUOTA_EXHAUSTED:'Исчерпан дневной лимит принятых заявок на вход.',
    DAILY_LOSS_CLOCK_BEFORE_HISTORY:'Текущая дата по Москве предшествует дате учёта убыточных сделок.',
    DAILY_LOSING_TRADES_LIMIT:'Достигнут дневной лимит убыточных закрытий.',
    PROACTIVE_BUDGET_BLOCKED:'Дневной бюджет проактивной торговли закрыл новые входы.',
    PORTFOLIO_PROFILE_BLOCKED:'Новые входы закрыты до загрузки проверенного торгового профиля. Версии видны в разделе «Автонастройка».',
    PORTFOLIO_PROFILE_OUTSIDE_APPROVAL_WINDOW:'Допуск загруженного торгового профиля сейчас не действует.',
    INDEPENDENT_EXPERIENCE_PROFILE_REQUIRED:'Для включённой модели опыта нужен проверенный торговый профиль. Новые входы закрыты.',
    INDEPENDENT_BEHAVIOR_PROFILE_REQUIRED:'Для этой бумаги нужен проверенный профиль с допуском поведенческого правила.',
    ENTRY_WINDOW_CLOSED:'Настроенное окно новых входов закрыто. Сокращения позиций проверяются отдельно.',
    ADAPTIVE_REVIEW_REQUIRED:'Нужна независимая проверка финансового состояния адаптивного модуля.',
    CLOSED_TRADE_PUBLICATION_PENDING:'Закрытая сделка ожидает записи в историю.',
    ENTRY_HISTORY_UNVERIFIED:'Не подтверждены история входа и комиссии исходной позиции.',
    ORDER_HISTORY_RECONCILIATION:'Нужно сверить историю заявки, исполнения и позиции.',
    WORKING_ORDER_SYNC_PENDING:'Движок повторит сверку рабочих заявок с брокером.',
    ACCOUNTING_RECONCILIATION:'Есть неразрешённое ограничение учёта; нужна сверка с брокером.',
    ORDER_OUTCOME_UNCERTAIN:'Исход заявки не определён; повторная отправка может создать дубль.',
    FILL_JOURNAL_BLOCKED:'Журнал исполнений не подтверждён; новые заявки запрещены.'
  };
  async function refreshExecutionStatus(){
    if(!el('executionStatusNotice'))return;
    const seq=++executionSequence;
    if(executionController)executionController.abort();
    const controller=new AbortController();executionController=controller;
    const button=el('executionStatusRefresh'), list=el('executionStatusRestrictions');
    const ticker=el('executionStatusTicker').value.trim().toUpperCase();
    el('executionStatusTicker').value=ticker;
    button.disabled=true;list.replaceChildren();
    el('executionStatusNotice').textContent='Проверяем локальное состояние…';
    el('executionStatusEnvironment').textContent='Среда неизвестна.';
    const timeout=setTimeout(()=>controller.abort(),8000);
    try{
      const query=ticker?'?'+new URLSearchParams({ticker}):'';
      const response=await fetch('/api/execution/status'+query,{cache:'no-store',signal:controller.signal});
      if(seq!==executionSequence)return;
      if(response.status===400&&ticker){
        el('executionStatusNotice').textContent='Укажите тикер из рабочего списка.';
        return;
      }
      if(!response.ok)throw new Error('execution state unavailable');
      const d=await response.json();if(seq!==executionSequence)return;
      const env={SANDBOX:'SANDBOX · виртуальный счёт брокера',LIVE:'LIVE · реальный брокерский контур',DISCONNECTED:'Брокер не подключён',UNVERIFIED:'Среда брокера не подтверждена'};
      if(d.schema!=='local-execution-status-v1'||d.readOnly!==true||d.executionAuthorized!==false||!env[d.environment]||
        typeof d.engineAvailable!=='boolean'||typeof d.manual!=='boolean'||(d.ticker??'')!==ticker||!['UNAVAILABLE','BLOCKED','PRECHECK_REQUIRED'].includes(d.status)||
        !Array.isArray(d.restrictions)||d.restrictions.length>100||!Number.isInteger(d.totalRestrictions)||d.totalRestrictions<d.restrictions.length||
        d.truncated!==(d.totalRestrictions>d.restrictions.length)||
        !Number.isFinite(Date.parse(d.at))||Math.abs(Date.now()-Date.parse(d.at))>15000||
        (!d.engineAvailable&&(d.status!=='UNAVAILABLE'||d.totalRestrictions!==0))||
        (d.engineAvailable&&(d.status==='UNAVAILABLE'||(d.status==='BLOCKED')!==(d.totalRestrictions>0))))throw new Error('invalid execution state');
      for(const r of d.restrictions){
        if(!restrictionLabels[r.code]||!(r.scope==='*'||r.scope==='UNKNOWN'||/^[A-Z0-9._-]{1,32}$/.test(r.scope))||
          (ticker&&r.scope!=='*'&&r.scope!==ticker))throw new Error('invalid restriction');
      }
      if(d.engineAvailable&&(!d.entryWindow||!Number.isInteger(d.entryWindow.noEntryFirstMin)||!Number.isInteger(d.entryWindow.lastEntryMinute)||
        typeof d.entryWindow.open!=='boolean'||(!d.entryWindow.open&&!d.restrictions.some(r=>(r.scope==='*'||r.scope===ticker) &&
          ['ENTRY_WINDOW_CLOSED','SESSION_SCHEDULE_CLOSED','INTRADAY_WINDOW_CLOSED'].includes(r.code)))))throw new Error('entry window evidence missing');
      const notice=d.status==='UNAVAILABLE'?'Движок не подключён.':d.status==='BLOCKED'?
        'Ограничений на новые входы — '+number(d.totalRestrictions)+'.':'Локальных запретов не найдено. Для заявки нужна полная предпроверка.';
      el('executionStatusNotice').textContent=ticker?ticker+' · '+notice:notice;
      el('executionStatusEnvironment').textContent=env[d.environment]+' · '+
        (d.engineAvailable?(d.manual?'Подтверждение вручную':'Автоматический режим'):'Нет движка')+
        ' · снимок '+new Date(d.at).toLocaleTimeString('ru-RU');
      if(d.engineAvailable){
        const w=d.entryWindow,minute=x=>String(Math.floor(x/60)).padStart(2,'0')+':'+String(x%60).padStart(2,'0');
        const opening=/^(?:[01]\d|2[0-3]):[0-5]\d$/.test(w.opening||'')?w.opening:'';
        const cutoff=/^(?:[01]\d|2[0-3]):[0-5]\d:[0-5]\d$/.test(w.effectiveCutoff||'')?w.effectiveCutoff.replace(/:00$/,''):'';
        const windowLabel=cutoff?'входы до '+cutoff+' МСК':w.lastEntryMinute>0&&w.lastEntryMinute<1440?
          'предел настроек '+minute(w.lastEntryMinute)+' МСК':w.lastEntryMinute===0?'предел в настройках выключен':'ошибка настройки';
        const pauseLabel=w.noEntryFirstMin>0&&(opening||!w.scheduleReason)?
          'пауза '+w.noEntryFirstMin+' мин после '+(opening?opening+' МСК':'открытия'):'';
        el('executionStatusEnvironment').textContent+=' · '+[pauseLabel,windowLabel].filter(Boolean).join(' · ');
      }
      const needsBehaviorProfile='INDEPENDENT_BEHAVIOR_PROFILE_REQUIRED';
      const behaviorRows=d.restrictions.filter(r=>r.code===needsBehaviorProfile);
      const behaviorCount=Number.isSafeInteger(d.behaviorProfileHeld)&&d.behaviorProfileHeld>=behaviorRows.length
        ?d.behaviorProfileHeld:behaviorRows.length;
      const restrictionDetails={
        ENTRY_WINDOW_CLOSED:d.entryWindow?.configuredReason,
        SESSION_SCHEDULE_CLOSED:d.entryWindow?.scheduleReason,
        INTRADAY_WINDOW_CLOSED:d.entryWindow?.scheduleReason,
        PROACTIVE_BUDGET_BLOCKED:d.proactiveBudgetReason,
      };
      for(const r of d.restrictions){
        if(!ticker&&r.code===needsBehaviorProfile)continue;
        const scope=r.scope==='*'?'Весь счёт':r.scope==='UNKNOWN'?'Неизвестная область':r.scope;
        const detail=restrictionDetails[r.code];
        const message=typeof detail==='string'&&detail.trim()&&detail.length<=250?detail:restrictionLabels[r.code];
        list.append(node('li',scope+' · '+message));
      }
      if(!ticker&&behaviorCount>0){
        const names=behaviorRows.map(r=>r.scope).join(', ');
        const item=node('li',`Ждут допуска поведенческого профиля · бумаг: ${number(behaviorCount)}.`);
        if(names){
          const details=node('details',undefined,'small text-body-secondary');
          details.append(node('summary','Тикеры'),node('div',names));
          item.append(details);
        }
        list.append(item);
      }
      if(d.truncated)list.append(node('li','Показаны первые '+d.restrictions.length+' ограничений из '+number(d.totalRestrictions)+'.'));
    }catch(_){
      if(seq!==executionSequence)return;
      list.replaceChildren();el('executionStatusNotice').textContent='Состояние исполнения не проверено. Допуск к торговле неизвестен.';
      el('executionStatusEnvironment').textContent='Среда неизвестна.';
    }finally{clearTimeout(timeout);if(seq===executionSequence)button.disabled=false;}
  }
  async function refreshRejectedEntries(){
    const button=el('rejectedEntryRefresh');
    if(!button||button.disabled)return;
    button.disabled=true;
    const notice=el('rejectedEntryNotice'),table=el('rejectedEntryTable'),rows=el('rejectedEntryRows');
    const learning=el('rejectedEntryLearning');
    const filterTable=el('rejectedFilterTable'),filterRows=el('rejectedFilterRows');
    const filters={'режим':'Боковик','min-score':'Слабый сигнал','конфликт':'Конфликт стратегий',
      'обороты':'Низкий оборот','фильтр-тренд':'Цена ниже средней',RVOL:'Низкий относительный объём'};
    const controller=new AbortController(),timeout=setTimeout(()=>controller.abort(),8000);
    const labels={closed:'Модельная сделка закрыта',entry_limit_exceeded:'Цена продавца выше лимита',
      exit_unobserved_legacy:'Цена продавца в пределах лимита. Стакан на выходе не записан',
      entry_limit_unverified_legacy:'В старой записи нет цены продавца. Проверить лимит по этой записи нельзя',
      insufficient_entry_size:'Объём входа ниже минимума',entry_unavailable:'Нет пригодного стакана на входе',
      exit_unavailable:'Нет пригодного стакана на выходе',insufficient_exit_depth:'Стакана не хватило для выхода',
      invalid_origin:'Не подтверждён исходный сигнал'};
    const receiptIssues={book_identity_mismatch:'Ответ по другому инструменту или запросу',
      book_request_before_target:'Запрос ушёл раньше времени наблюдения',
      book_receipt_clock_inconsistent:'Время запроса и ответа не согласуется',
      book_response_after_deadline:'Ответ пришёл после срока наблюдения',
      book_receipt_too_large:'Ответ превысил допустимый размер',
      book_metadata_unavailable:'Не подтверждены лот или шаг цены'};
    function appendExitProgress(cell, result){
      const progress=result?.exitProgress;
      if(!progress)return;
      const fills=progress.fills??[];
      if(!Number.isSafeInteger(progress.remainingShares)||progress.remainingShares<0||
        !Number.isSafeInteger(result.shares)||result.shares<=0||!Array.isArray(fills)||fills.length>2||
        fills.some(fill=>![300,600].includes(fill?.horizonSeconds)||!Number.isSafeInteger(fill.shares)||
          fill.shares<=0||!Number.isFinite(fill.priceRub)||fill.priceRub<=0)||
        fills.reduce((sum,fill)=>sum+fill.shares,progress.remainingShares)!==result.shares||
        (progress.remainingShares===0)!==(result.status==='closed'))return;
      for(const fill of fills){
        cell.append(node('div',`Через ${fill.horizonSeconds/60} мин · продано ${number(fill.shares)} шт. по ${number(fill.priceRub,6)} ₽`,'lab-muted'));
      }
      if(progress.remainingShares>0){
        cell.append(node('div',`Осталось закрыть ${number(progress.remainingShares)} шт.`,'lab-muted'));
      }
    }
    function renderPairedBreadth(data){
      const panel=el('rejectedBreadth');
      if(!panel)return;
      panel.hidden=!data;
      if(!data)return;
      if(!Array.isArray(data.rows)||data.rows.length>64||!Number.isSafeInteger(data.pending)||data.pending<0)
        throw new Error('invalid paired observations');
      const content=document.createDocumentFragment();
      for(const row of data.rows){
        const out=row.outcome,origin=out?.origin,at=Date.parse(origin?.DecisionAt),limit=row.pairReplay;
        if(row.schema!=='sandbox-rejected-breadth-outcome-v1'||row.secondFilter!=='широта'||
          row.firstReplay?.status!=='no_buy_decision'||limit?.status!=='buy_decision'||
          !/^[A-Z0-9._-]{1,32}$/.test(origin?.Ticker||'')||!Number.isFinite(at)||
          !Number.isFinite(limit.buyLimit)||limit.buyLimit<=0||!Number.isSafeInteger(limit.shares)||limit.shares<=0||
          !Object.hasOwn(labels,out.status)||(out.status==='closed')!==Number.isFinite(out.netRub))
          throw new Error('invalid paired outcome');
        const tr=node('tr'),conditions=node('td',origin.Reason);
        conditions.append(node('div',row.firstReplay.nextReason,'lab-muted'));
        const outcome=node('td',out.status==='closed'?`${number(out.netRub,2)} ₽ после расходов`:labels[out.status]);
        if(Number.isFinite(out.observedAskRub))outcome.append(node('div',`Цена продавца ${number(out.observedAskRub,6)} ₽`,'lab-muted'));
        appendExitProgress(outcome,out);
        tr.append(node('td',new Date(at).toLocaleString('ru-RU',{timeZone:'Europe/Moscow'})),node('td',origin.Ticker),
          conditions,node('td',`${number(limit.shares)} шт. по ${number(limit.buyLimit,6)} ₽`),outcome);
        content.append(tr);
      }
      el('rejectedBreadthRows').replaceChildren(content);
      el('rejectedBreadthTable').hidden=!data.rows.length;
      const count=data.rows.length;
      el('rejectedBreadthNotice').textContent=(count?`Модельных исходов с запуска ${number(count)}.`:
        'Ждём сигнал, который проходит при совместном снятии порога широты и фильтра оборота или силы сигнала.')+
        (data.pending?` В работе ${number(data.pending)}.`:'');
    }
    try{
      const response=await fetch('/api/research/rejected-entry-outcomes',{cache:'no-store',signal:controller.signal});
      if(!response.ok)throw new Error('rejected entry outcomes unavailable');
      const report=await response.json();
      if(report.schema!=='sandbox-rejected-entry-outcomes-v1'||report.readOnly!==true||
        report.executionAuthorized!==false||!Array.isArray(report.rows)||report.rows.length>64)
        throw new Error('invalid report');
      const fragment=document.createDocumentFragment();
      let blocked=0,unverified=0,proposals=0,closed=0,profitable=0,losing=0,net=0,unfilled=0;
      for(const row of report.rows){
        const at=Date.parse(row?.origin?.DecisionAt),ticker=row?.origin?.Ticker;
        if(!Object.hasOwn(labels,row.status)||!/^[A-Z0-9._-]{1,32}$/.test(ticker||'')||!Number.isFinite(at)||
          (row.status==='closed')!==Number.isFinite(row.netRub))throw new Error('invalid outcome');
        const outcome=node('td',labels[row.status]);
        if(row.status==='entry_unavailable'||row.status==='exit_unavailable'||row.status==='insufficient_exit_depth'){
          const issue=row.status==='entry_unavailable'?row.entryIssue:row.followupIssue||row.exitIssue;
          if(Object.hasOwn(receiptIssues,issue))outcome.append(node('div',receiptIssues[issue],'lab-muted'));
        }
        if(Number.isFinite(row.observedAskRub)&&Number.isFinite(row.origin.BuyLimit)){
          const modeled=row.status!=='exit_unobserved_legacy'&&row.status!=='entry_limit_exceeded'&&Number.isFinite(row.modeledBuyRub)
            ?` · покупка по модели ${number(row.modeledBuyRub,6)} ₽`:'';
          outcome.append(node('div',`Цена продавца ${number(row.observedAskRub,6)} ₽ · лимит ${number(row.origin.BuyLimit,6)} ₽${modeled}`,'lab-muted'));
        }
        appendExitProgress(outcome,row);
        const reason=node('td',row.origin.Reason||filters[row.origin.Tag]||'—');
        const replay=row.decisionReplay;
        if(replay?.status==='buy_decision'){
          proposals++;
          reason.append(node('div',`Без фильтра движок предложил бы покупку · до ${number(replay.shares)} шт. по ${number(replay.buyLimit,6)} ₽`,'lab-muted'));
          const fill=row.replayFill;
          if(fill&&Object.hasOwn(labels,fill.status)){
            const complete=fill.status==='closed'&&Number.isFinite(fill.netRub);
            if(complete){
              closed++;
              if(fill.netRub>0)profitable++;
              if(fill.netRub<0)losing++;
              net+=fill.netRub;
            }else if(fill.status==='entry_limit_exceeded'||fill.status==='insufficient_entry_size'){
              unfilled++;
            }
            const text=complete
              ?`${number(fill.shares)} шт. · ${number(fill.netRub,2)} ₽ после расходов`:labels[fill.status];
            if(fill.status!=='closed'||complete)reason.append(node('div',`Исход заявки по стаканам · ${text}`,'lab-muted'));
            appendExitProgress(reason,fill);
          }
        }else if(replay?.status==='no_buy_decision'){
          blocked++;
          reason.append(node('div',replay.nextReason?`Следующий отказ: ${replay.nextReason}`:'Без фильтра покупки всё равно нет.','lab-muted'));
        }else{
          unverified++;
          reason.append(node('div','Повтор решения не подтверждён.','lab-muted'));
        }
        const tr=node('tr');
        tr.append(node('td',new Date(at).toLocaleString('ru-RU',{timeZone:'Europe/Moscow'})),node('td',ticker),
          node('td',row.origin.Strategy||'—'),reason,
          outcome,node('td',row.status==='closed'?number(row.netRub,2)+' ₽':'—'));
        fragment.append(tr);
      }
      rows.replaceChildren(fragment);
      table.hidden=report.rows.length===0;
      const summary=report.rows.length
        ?`После снятия исходного фильтра другие условия остановили ${blocked} из ${report.rows.length} сигналов. Предложения покупки · ${proposals}.`+
          (unverified?` Повтор решения без подтверждения · ${unverified}.`:'')+
          (proposals?` Без исполнения · ${unfilled}. Исход неизвестен · ${proposals-closed-unfilled}.`:'')+
          (closed?` Закрытия по стаканам · ${closed}, прибыльных ${profitable}, убыточных ${losing}. Сумма закрытий после расходов ${number(net,2)} ₽.`:'')
        :'Исходы появятся после наблюдений в Sandbox.';
      notice.textContent=Number.isSafeInteger(report.pending)&&report.pending>0
        ?`${summary} В работе ${number(report.pending)}.`:summary;
      const learningLabels={collecting:'Идёт сбор наблюдений',archive_unavailable:'Архив наблюдений недоступен',
        incomplete_test:'В проверке есть входы без подтверждённого исхода',
        outperformed_by_cash:'Пропуск входов показал не худший результат по критериям проверки',
        no_current_candidate:'Подходящего порога пока нет',
        candidate_collecting:'Для этого порога пока мало проверочных данных',
        candidate_outperformed_by_cash:'Этот порог уступил пропуску входов по критериям проверки',
        positive_diagnostic:'Этот порог прошёл проверку на наблюдениях'};
      const candidateLabels={score_080:'Сила сигнала от 0,80',score_065:'Сила сигнала от 0,65',
        score_055:'Сила сигнала от 0,55',score_045:'Сила сигнала от 0,45',all_sampled:'Все входы в выборке'};
      const vetoLabels={
        'режим':{'hard-sideways':'Запрет входа в боковике','range-score':'Сила сигнала в боковике'},
        'min-score':{'min-score':'Минимальная сила сигнала','pilot-score':'Сила сигнала для пробного входа'}
      };
      const stats=report.learning?.filters;
      const comparison=document.createDocumentFragment();
      const counts=value=>Number.isSafeInteger(value)&&value>=0;
      if(Array.isArray(stats)&&stats.length===Object.keys(filters).length){
        const seen=new Set();
        const checks=stats.flatMap(stat=>{
          const tag=stat?.tag, names=Object.hasOwn(vetoLabels,tag)?vetoLabels[tag]:null;
          if(!Object.hasOwn(filters,tag)||seen.has(tag))throw new Error('invalid filter group');
          seen.add(tag);
          if(stat.vetoes===undefined)return [{stat,label:filters[tag]}];
          if(!names||!Array.isArray(stat.vetoes)||stat.vetoes.length!==Object.keys(names).length||
            new Set(stat.vetoes.map(veto=>veto?.veto)).size!==stat.vetoes.length)throw new Error('invalid veto group');
          return stat.vetoes.map(veto=>{
            if(!Object.hasOwn(names,veto?.veto))throw new Error('unknown veto');
            return {stat:veto,label:names[veto.veto]};
          });
        });
        for(const {stat,label} of checks){
          const check=stat?.candidate?stat.candidateWalkForward:stat?.walkForward,observed=stat?.observed;
          const hasTraining=stat?.requiredTrainingDays!==undefined;
          const trainingUnverified=stat?.trainingUnverifiedReplays??0;
          const testUnverified=stat?.walkForward?.unverifiedReplays??0;
          if(!Object.hasOwn(learningLabels,stat.status)||
            ![stat.samples,stat.closed,stat.requiredTestClosures,stat.requiredTestDays,check?.closed,check?.days,
              check?.unresolved,trainingUnverified,testUnverified].every(counts)||
            !Number.isFinite(check.netRub)||stat.candidate&&!Object.hasOwn(candidateLabels,stat.candidate)||
            hasTraining&&![stat.trainingClosures,stat.trainingDays,stat.requiredTrainingClosures,stat.requiredTrainingDays].every(counts)||
            observed&&(![observed.positive,observed.negative,observed.noEntry,observed.unresolved].every(counts)||
              ![observed.gainRub,observed.lossRub].every(Number.isFinite)))throw new Error('invalid filter evaluation');
          const outcome=node('td',`Модельных закрытий · ${number(stat.closed)}`);
          if(observed&&stat.samples){
            outcome.append(node('div',`Без входа ${number(observed.noEntry)} · исход неизвестен ${number(observed.unresolved)}`,'lab-muted'));
            if(stat.closed){
              outcome.append(node('div',`Прибыль в модели ${number(observed.gainRub,2)} ₽ · убыток в модели ${number(observed.lossRub,2)} ₽`,'lab-muted'));
            }
          }
          const result=node('td',learningLabels[stat.status]);
          if(stat.status!=='archive_unavailable'){
            if(hasTraining)result.append(node('div',`Подбор · закрытия ${number(stat.trainingClosures)}/${number(stat.requiredTrainingClosures)} · дни ${number(stat.trainingDays)}/${number(stat.requiredTrainingDays)}`,'lab-muted'));
            if(trainingUnverified>0)result.append(node('div',`Без подтверждённого повтора при подборе · ${number(trainingUnverified)}`,'lab-muted'));
            if(stat.candidate)result.append(node('div',candidateLabels[stat.candidate]));
            result.append(node('div',`Проверка · закрытия ${number(check.closed)}/${number(stat.requiredTestClosures)} · дни ${number(check.days)}/${number(stat.requiredTestDays)}`,'lab-muted'));
            if(testUnverified>0)result.append(node('div',`Без подтверждённого повтора при проверке · ${number(testUnverified)}`,'lab-muted'));
            if(stat.candidate&&check.closed>0&&check.unresolved===0&&stat.status!=='incomplete_test'){
              result.append(node('div',`После расходов ${number(check.netRub,2)} ₽`,'lab-muted'));
            }
          }
          const tr=node('tr');
          tr.append(node('td',label),node('td',number(stat.samples)),outcome,result);
          comparison.append(tr);
        }
      }
      filterRows.replaceChildren(comparison);
      filterTable.hidden=filterRows.childElementCount===0;
      learning.hidden=filterTable.hidden;
      const portfolio=node('a','Портфельный расчёт в «Автонастройке»');
      portfolio.href='/auto-tune#rejectedEntries';
      learning.replaceChildren('Подбор порога по журналу движка использует записи с подтверждённым биржевым шагом цены. Сессии с подтверждёнными отказами учитываются без сделок. ',portfolio);
      renderPairedBreadth(report.pairedBreadth);
    }catch(_){
      rows.replaceChildren();
      table.hidden=true;
      filterRows.replaceChildren();
      filterTable.hidden=true;
      learning.hidden=true;
      if(el('rejectedBreadth'))el('rejectedBreadth').hidden=true;
      notice.textContent='Исходы отклонённых входов сейчас недоступны.';
    }finally{clearTimeout(timeout);button.disabled=false;}
  }
  el('executionStatusFilter')?.addEventListener('submit',event=>{event.preventDefault();refreshExecutionStatus();});
  el('rejectedEntryRefresh')?.addEventListener('click',refreshRejectedEntries);
  refreshRejectedEntries();
  refresh();
  if(typeof window!=='undefined')window.setInterval(()=>{if(!document.hidden&&!el('refreshResearch').disabled){refresh();refreshRejectedEntries();}},60000);
})();
