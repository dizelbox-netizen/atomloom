'use strict';
(() => {
  const el = id => document.getElementById(id);
  const node = (tag, text) => { const n = document.createElement(tag); if (text !== undefined) n.textContent = text; return n; };
  const kinds = {
    PY_PORTFOLIO_ATTEMPT:'Портфельный прогон Python', GO_BASKET:'Портфельный прогон Go',
    GO_BASKET_DIAGNOSTIC:'Диагностика портфеля', GO_EXECUTION_PORTFOLIO:'Проверка исполнения',
    GO_ENTRY_ECONOMICS:'Экономика входа', GO_SIGNAL_CACHE:'Расчёт сигналов',
    GO_LABEL_EVALUATION:'Проверка целевых значений', GO_STOCK_SELECTION:'Отбор инструментов',
    GO_STOCK_RESEARCH:'Исследование инструментов', GO_OFFLINE_STOCK_RESEARCH:'Исследование без брокера',
    GO_STOCK_POLICY_REPLAY:'Повтор правил отбора', LEGACY_PORTFOLIO:'Прежний внутридневной портфель',
    LEGACY_PORTFOLIO_DAILY_NOT_INTRADAY:'Прежний дневной портфель',
    LEGACY_TRAINING_FOLD_SUMMARY:'Обучающий срез: только сводка',
    LEGACY_EVENT_STUDY_NOT_PORTFOLIO:'Исследование событий, без портфеля'
  };
  const statuses = {
    TESTED:'Прогон сохранён', FAILED:'Ошибка прогона', REJECTED:'Отклонён',
    NO_TERMINAL:'Нет записи о завершении', EXPLORATORY:'Разведочное исследование',
    SAVED_LABEL_EVALUATION:'Сохранена проверка целей', SAVED_METRICS_ONLY:'Только сводные метрики',
    TESTED_LEGACY_NOT_CERTIFIED:'Прежний прогон без аттестации'
  };
  const reviewLabels = {
    REVIEW_REQUIRED:'Требует пересмотра', CLOCK_EVIDENCE_INCOMPLETE:'Неполный журнал исполнений',
    NO_MATCH_IN_REVIEW_SCOPE:'Совпадений в области проверки нет', NO_COMPLETED_RESULT:'Нет завершённого результата',
    SUMMARY_WITHOUT_FILL_LEDGER:'Сводка без журнала исполнений', NOT_AN_INTRADAY_PORTFOLIO:'Другой тип исследования',
    ANCILLARY_NOT_AN_INDEPENDENT_PORTFOLIO:'Вспомогательная запись', UNKNOWN:'Неизвестно'
  };
  const lotLabels = {
    LOT_REVIEW_REQUIRED:'Количество требует пересмотра', CLOCK_OR_LEDGER_EVIDENCE_INCOMPLETE:'Неполный журнал',
    LOT_REFERENCE_WINDOW_AMBIGUOUS:'Смена лота внутри окна', DAILY_REFERENCE_PARTIAL_COVERAGE:'Частичное покрытие дат',
    NO_QUANTITY_MISMATCH_IN_REVIEW_SCOPE:'Несоответствий в области проверки нет', NO_SAVED_EXECUTIONS:'Нет сохранённых исполнений',
    NO_COMPARABLE_DAILY_OBSERVATIONS:'Нет параметров на эти даты', NO_COMPLETED_RESULT:'Нет завершённого результата',
    SUMMARY_WITHOUT_FILL_LEDGER:'Сводка без журнала', NOT_AN_INTRADAY_PORTFOLIO:'Другой тип исследования',
    ANCILLARY_NOT_AN_INDEPENDENT_PORTFOLIO:'Вспомогательная запись', UNKNOWN:'Неизвестно'
  };
  function lotAvailable(data) {
    const meta=data.lotReview;
    if(meta===undefined && data.lotReviews===undefined)return false;
    if(!meta || meta.readOnly!==true || meta.conditionalComparisonOnly!==true || meta.trainingEligible!==false || meta.executionAuthorized!==false || meta.validatedOOS!==false || meta.liveApproved!==false || meta.independentlyAttested!==false || meta.newFinancialRuns!==0)throw new Error('invalid lot authority');
    if(meta.available===false)return false;
    if(meta.available!==true || meta.schema!=='archive-lot-review-v1' || meta.scope!=='conditional_saved_quantities_vs_observed_calendar_days_only' || meta.indexSHA256!==data.indexSHA256 || meta.referenceDataID!=='abe9742cf936111082e37d0473b31fa8019326dbf236bfdf03ac9371e305abec' || !/^[a-f0-9]{64}$/.test(meta.sha256 || '') || !/^[a-f0-9]{64}$/.test(meta.referenceSHA256 || ''))throw new Error('invalid lot provenance');
    const numbers=[meta.completedPortfolioRecords,meta.affectedPortfolioRecords,meta.comparedFillEvents,meta.comparedLegacyEndpoints,meta.comparedRecords,meta.findings,...Object.values(meta.counts || {}),...Object.values(meta.statuses || {})];
    if(meta.recordCount!==data.totalRecords || !meta.counts || !meta.statuses || numbers.some(n=>!Number.isInteger(n) || n<0) || (meta.counts.quantity_compared_events || 0)!==meta.comparedFillEvents+meta.comparedLegacyEndpoints)throw new Error('invalid lot totals');
    return true;
  }
  function lotFor(data,row) {
    const unknown={id:row.id,status:'UNKNOWN',conditional_comparison_only:true,training_eligible:false,execution_authorized:false,validated_oos:false,live_authorized:false};
    if(!lotAvailable(data))return unknown;
    const value=data.lotReviews?.[row.id];
    if(!value || value.id!==row.id || value.kind!==row.kind || value.original_status!==row.status || value.original_record_sha256!==row.record_sha256 || value.canonical_portfolio!==row.canonical_portfolio || value.conditional_comparison_only!==true || value.training_eligible!==false || value.execution_authorized!==false || value.validated_oos!==false || value.live_authorized!==false || !Object.hasOwn(lotLabels,value.status) || value.status==='UNKNOWN')throw new Error('invalid lot binding');
    if(value.counts){
      const c=value.counts;
      if(Object.keys(c).length!==7 || Object.values(c).some(n=>!Number.isInteger(n) || n<0) || c.resolved_events>c.saved_events || c.resolved_events!==c.quantity_compared_events+c.outside_ticker_scope+c.no_daily_reference_events+c.partial_reference_windows+c.different_lot_windows)throw new Error('invalid lot accounting');
      const status=(value.findings || []).length?'LOT_REVIEW_REQUIRED':(value.gaps || []).length?'CLOCK_OR_LEDGER_EVIDENCE_INCOMPLETE':c.different_lot_windows?'LOT_REFERENCE_WINDOW_AMBIGUOUS':c.partial_reference_windows || (c.quantity_compared_events && c.no_daily_reference_events)?'DAILY_REFERENCE_PARTIAL_COVERAGE':c.quantity_compared_events?'NO_QUANTITY_MISMATCH_IN_REVIEW_SCOPE':!c.saved_events?'NO_SAVED_EXECUTIONS':'NO_COMPARABLE_DAILY_OBSERVATIONS';
      if(value.status!==status)throw new Error('invalid lot status');
    }else if(['LOT_REVIEW_REQUIRED','CLOCK_OR_LEDGER_EVIDENCE_INCOMPLETE','LOT_REFERENCE_WINDOW_AMBIGUOUS','DAILY_REFERENCE_PARTIAL_COVERAGE','NO_QUANTITY_MISMATCH_IN_REVIEW_SCOPE','NO_SAVED_EXECUTIONS','NO_COMPARABLE_DAILY_OBSERVATIONS'].includes(value.status))throw new Error('missing lot counts');
    return value;
  }
  function showLotSummary(data) {
    const meta=data.lotReview;
    if(!meta || meta.available!==true){
      el('archiveLotSummary').textContent='Проверка исторических лотов неизвестна: файл недоступен. Это не означает отсутствия ошибок.';
      options('archiveLotStatus',{UNKNOWN:data.totalRecords},lotLabels,'Все результаты проверки');return;
    }
    options('archiveLotStatus',{...meta.statuses,UNKNOWN:0},lotLabels,'Все результаты проверки');
    el('archiveLotSummary').textContent=`Лоты ALR25: сопоставлены ${meta.comparedFillEvents} записи исполнений и ${meta.comparedLegacyEndpoints} конечных количеств legacy-сделок; ${meta.findings} несоответствий. Частичная область: SBER, GAZP, LKOH, 78 календарных дат января, июля и августа 2025. Другие даты, режим исполнения и полная применимость параметров внутри дня не подтверждены. Это не допуск к обучению или торговле.`;
  }
  const priceLabels = {
    PRICE_REVIEW_REQUIRED:'Цена вне шага — пересмотр', PRICE_EVIDENCE_INCOMPLETE:'Неполные данные о ценах',
    PRICE_BASIS_UNATTESTED:'Тип цены не подтверждён', DAILY_PRICE_REFERENCE_PARTIAL_COVERAGE:'Частичное покрытие дат',
    BINARY64_REPRESENTATION_UNCERTAIN:'Неопределённость числового представления',
    NO_PRICE_MISMATCH_IN_REVIEW_SCOPE:'Несоответствий в области проверки нет', NO_SAVED_PRICE_EVENTS:'Нет сохранённых цен',
    NO_COMPARABLE_DAILY_OBSERVATIONS:'Нет параметров на эти даты', NO_COMPLETED_RESULT:'Нет завершённого результата',
    SUMMARY_WITHOUT_FILL_LEDGER:'Сводка без журнала', NOT_AN_INTRADAY_PORTFOLIO:'Другой тип исследования',
    ANCILLARY_NOT_AN_INDEPENDENT_PORTFOLIO:'Вспомогательная запись', UNKNOWN:'Неизвестно'
  };
  function priceAvailable(data) {
    const meta=data.priceReview;
    if(meta===undefined && data.priceReviews===undefined)return false;
    if(!meta || meta.readOnly!==true || meta.conditionalComparisonOnly!==true || meta.trainingEligible!==false || meta.executionAuthorized!==false || meta.validatedOOS!==false || meta.liveApproved!==false || meta.independentlyAttested!==false || meta.newFinancialRuns!==0)throw new Error('invalid price authority');
    if(meta.available===false)return false;
    if(meta.available!==true || meta.schema!=='archive-price-parameter-review-v1' || meta.scope!=='conditional_single_scenario_prices_vs_observed_calendar_day_ticks_only' || meta.indexSHA256!==data.indexSHA256 || meta.referenceDataID!=='fae4ece6dba691cfbe5ef9fbe145adc02a7e35a76c811ca7ffdd404cd4ddcb7b' || meta.sha256!=='ec8982e245cfa5e011d31df1f06a42b519325ecd0cc4fccaec3df277fbbaa629' || meta.pricePolicySHA256!=='3ab3938e0a9b82ecdf3d54a2f40628607ac57ffad89da68c66edcb4b8a6e2e7a' || meta.referenceSHA256!=='ef65b17e043bc97a24d9c8d471533818c64b3460a76c22b5b8ea2f2dd3462dab')throw new Error('invalid price provenance');
    if(meta.recordCount!==data.totalRecords || [meta.comparedFillEvents,meta.comparedLegacyEndpoints,meta.findings,meta.affectedPortfolioRecords].some(n=>!Number.isInteger(n) || n<0) || !meta.counts || meta.comparedFillEvents+meta.comparedLegacyEndpoints!==meta.counts.compared_price_events || meta.findings!==meta.counts.off_grid_literal_events || !meta.statuses || Object.values(meta.statuses).some(n=>!Number.isInteger(n) || n<0) || Object.values(meta.statuses).reduce((a,b)=>a+b,0)!==data.totalRecords)throw new Error('invalid price totals');
    return true;
  }
  function priceFor(data,row) {
    if(!priceAvailable(data))return {id:row.id,status:'UNKNOWN'};
    const value=data.priceReviews?.[row.id];
    if(!value || value.id!==row.id || value.kind!==row.kind || value.original_status!==row.status || value.original_record_sha256!==row.record_sha256 || value.canonical_portfolio!==row.canonical_portfolio || value.conditional_comparison_only!==true || ['training_eligible','execution_authorized','validated_oos','live_authorized'].some(k=>value[k]!==false) || !Object.hasOwn(priceLabels,value.status) || value.status==='UNKNOWN')throw new Error('invalid price binding');
    if(value.counts){
      const c=value.counts;
      if(Object.values(c).some(n=>!Number.isInteger(n) || n<0) || !Array.isArray(value.findings) || !Array.isArray(value.gaps) || value.findings.length!==c.off_grid_literal_events || c.compared_price_events!==c.on_grid_literal_events+c.off_grid_literal_events+c.binary64_representation_uncertain_events)throw new Error('invalid price counters');
      const expected=value.findings.length?'PRICE_REVIEW_REQUIRED':value.gaps.length || c.missing_or_invalid_price_events?'PRICE_EVIDENCE_INCOMPLETE':c.unknown_price_basis_events?'PRICE_BASIS_UNATTESTED':c.partial_reference_windows || c.different_tick_windows || c.compared_price_events && c.no_daily_reference_events?'DAILY_PRICE_REFERENCE_PARTIAL_COVERAGE':c.binary64_representation_uncertain_events?'BINARY64_REPRESENTATION_UNCERTAIN':c.compared_price_events?'NO_PRICE_MISMATCH_IN_REVIEW_SCOPE':c.saved_events?'NO_COMPARABLE_DAILY_OBSERVATIONS':'NO_SAVED_PRICE_EVENTS';
      if(value.status!==expected)throw new Error('invalid price status');
    }else if(['PRICE_REVIEW_REQUIRED','PRICE_EVIDENCE_INCOMPLETE','PRICE_BASIS_UNATTESTED','DAILY_PRICE_REFERENCE_PARTIAL_COVERAGE','BINARY64_REPRESENTATION_UNCERTAIN','NO_PRICE_MISMATCH_IN_REVIEW_SCOPE','NO_SAVED_PRICE_EVENTS','NO_COMPARABLE_DAILY_OBSERVATIONS'].includes(value.status))throw new Error('missing price counters');
    return value;
  }
  function showPriceSummary(data) {
    const meta=data.priceReview;
    if(!meta || meta.available!==true){
      el('archivePriceSummary').textContent='Проверка шага архивных цен неизвестна: отчёт недоступен. Это не означает отсутствия ошибок.';
      options('archivePriceStatus',{UNKNOWN:data.totalRecords},priceLabels,'Все результаты проверки');return;
    }
    options('archivePriceStatus',{...meta.statuses,UNKNOWN:0},priceLabels,'Все результаты проверки');
    el('archivePriceSummary').textContent=`Шаг цен EPR25: ${meta.findings} несоответствий в ${meta.affectedPortfolioRecords} результатах. Сопоставлены ${meta.comparedFillEvents} сохранённых цен моделируемых исполнений и ${meta.comparedLegacyEndpoints} конечных цен legacy-сделок. Область: SBER, GAZP, LKOH, 319 наблюдённых календарных дат 2025 года; 46 дат не покрыто. Режим и применимость параметров внутри дня не подтверждены. Денежный результат не пересчитывался; допуска к торговле нет.`;
  }
  function reviewAvailable(data) {
    const meta=data.executionReview;
    if(meta===undefined && data.executionReviews===undefined)return false; // Older read-only API.
    if(!meta || meta.readOnly!==true || meta.trainingEligible!==false || meta.validatedOOS!==false || meta.liveApproved!==false || meta.independentlyAttested!==false || meta.newFinancialRuns!==0)throw new Error('invalid review authority');
    if(meta.available===false)return false;
    if(meta.available!==true || meta.schema!=='archive-execution-review-v1' || meta.scope!=='saved_execution_clocks_in_four_declared_2024_main_sessions_only' || meta.indexSHA256!==data.indexSHA256 || !/^[a-f0-9]{64}$/.test(meta.sha256 || ''))throw new Error('invalid review provenance');
    if(meta.recordCount!==data.totalRecords || !Number.isInteger(meta.completedPortfolioRecords) || !Number.isInteger(meta.affectedPortfolioRecords) || !meta.statuses || Object.values(meta.statuses).some(n=>!Number.isInteger(n) || n<0))throw new Error('invalid review totals');
    return true;
  }
  function reviewFor(data,row) {
    const unknown={id:row.id,status:'UNKNOWN',training_eligible:false,validated_oos:false,live_authorized:false};
    if(!reviewAvailable(data))return unknown;
    const value=data.executionReviews?.[row.id];
    if(!value || value.id!==row.id || value.kind!==row.kind || value.original_status!==row.status || value.original_record_sha256!==row.record_sha256 || value.canonical_portfolio!==row.canonical_portfolio || value.training_eligible!==false || value.validated_oos!==false || value.live_authorized!==false || !Object.hasOwn(reviewLabels,value.status) || value.status==='UNKNOWN')throw new Error('invalid review binding');
    if(value.status==='REVIEW_REQUIRED' && (!Array.isArray(value.findings) || value.findings.length===0))throw new Error('missing review findings');
    if(value.status==='NO_MATCH_IN_REVIEW_SCOPE' && ((value.findings || []).length || (value.gaps || []).length))throw new Error('inconsistent review status');
    if(value.status==='CLOCK_EVIDENCE_INCOMPLETE' && (!Array.isArray(value.gaps) || value.gaps.length===0 || (value.findings || []).length))throw new Error('missing review limitation');
    return value;
  }
  function showReviewSummary(data) {
    const meta=data.executionReview;
    if(!meta || meta.available!==true){
      el('archiveReviewSummary').textContent='Проверка исполнений неизвестна: отдельный проверенный файл недоступен. Это не означает, что ошибок исполнения нет.';
      options('archiveExecutionStatus',{UNKNOWN:data.totalRecords},reviewLabels,'Все результаты проверки');return;
    }
    options('archiveExecutionStatus',{...meta.statuses,UNKNOWN:0},reviewLabels,'Все результаты проверки');
    el('archiveReviewSummary').textContent=`Проверка AER24: ${meta.completedPortfolioRecords} портфельных результатов; ${meta.affectedPortfolioRecords} требуют пересмотра, ${meta.statuses.CLOCK_EVIDENCE_INCOMPLETE || 0} — без полного журнала. Область: 10:00–18:00 МСК, 13 и 14 февраля, 14 августа и 7 ноября 2024 года. Отсутствие совпадений не подтверждает качество стратегии или допуск к торговле.`;
  }
  let offset = 0, nextOffset = null, request = 0;
  const pageSize = 25;
  function options(id, values, labels, title) {
    const select = el(id), selected = select.value;
    select.replaceChildren(); const first = node('option',title);first.value='';select.append(first);
    for (const key of Object.keys(values).sort()) {
      const item = node('option',`${labels[key] || key} · ${values[key]}`);item.value=key;select.append(item);
    }
    select.value=selected;
  }
  function detail(row,review,meta,lot,lotMeta,price,priceMeta) {
    const parts = [row.candidate || row.native_id, kinds[row.kind] || row.kind, statuses[row.status] || row.status,
      `Источник: ${row.source}`, `Исследование: ${row.cycle}`, `ID: ${row.id}`,
      'Дата исходного запуска не выводится из имени файла. Период данных указан отдельно.',
      row.canonical_portfolio ? 'Основной портфельный прогон; независимость и качество исполнения требуют отдельной проверки.' : 'Дополнительная или прежняя запись; не считать новым независимым портфельным прогоном.',
      row.status === 'NO_TERMINAL' ? 'Журнал не доказывает, работает ли процесс сейчас. Итог этой попытки неизвестен.' : '',
      ...(row.reasons || []).map(x=>`Причина: ${x}`), ...(row.gaps || []).map(x=>`Ограничение: ${x}`),
      row.parameter_binding?.differences?.length ? 'Исходные и применённые параметры сохранены раздельно; преобразование не аттестовано каталогом.' : '',
      'Нет автоматического допуска к обучению, независимой валидации или торговле.'];
    parts.push('',`Проверка исполнений: ${reviewLabels[review.status]}.`);
    if(meta?.available===true){
      parts.push('Область: четыре объявленные основные сессии 2024 года, 10:00–18:00 МСК. Другие дни и ликвидность не аттестованы.',
        'Точечная отметка старого формата не доказывает точное время исполнения. Денежный результат не пересчитывался.',
        `Версия проверки: ${meta.sha256}`,`Календарь: ${meta.calendarSHA256}`);
      if(review.saved_events!==undefined)parts.push(`Сохранено отметок/окон: ${review.saved_events}; разобрано: ${review.resolved_events}.`);
      for(const gap of review.gaps || [])parts.push(`Ограничение журнала: ${gap}`);
      for(const finding of review.findings || []){
        parts.push(`Совпадение: ${finding.ticker} · ${finding.action} · ${finding.shares} акций · ${finding.begin}${finding.end ? ' → '+finding.end : ' (только отметка)'}`,
          `Источник: ${finding.pointer}; тип доказательства: ${finding.clock_evidence}.`);
        for(const block of finding.restrictions || [])parts.push(`Режим ${block.mode}: ${block.from_time} → ${block.until_time}.`);
      }
    }else parts.push('Отдельная проверка недоступна. Исходное состояние эксперимента сохранено; результат проверки неизвестен.');
    parts.push('',`Исторические лоты: ${lotLabels[lot.status]}.`);
    if(lotMeta?.available===true){
      parts.push('Сопоставление только с суточными наблюдениями января, июля и августа 2025. Неизвестные дни не заполнялись.',
        'Режим исполнения, полная применимость внутри дня и заблаговременная доступность параметров не аттестованы. P/L не пересчитывался.',
        `Версия проверки лотов: ${lotMeta.sha256}`,`Версия суточных параметров: ${lotMeta.referenceDataID}`);
      if(lot.counts){
        const c=lot.counts;
        parts.push(`Сопоставлено количеств: ${c.quantity_compared_events}; нет параметров на дату: ${c.no_daily_reference_events}; другие бумаги: ${c.outside_ticker_scope}.`);
        if(row.kind==='LEGACY_PORTFOLIO')parts.push('Только конечные количества закрытых сделок; полный журнал исполнений и открытых остатков не восстановлен.');
      }
      for(const gap of lot.gaps || [])parts.push(`Ограничение проверки лотов: ${gap}`);
      for(const f of lot.findings || [])parts.push(`Количество: ${f.shares}; наблюдённый лот: ${f.observed_lot}; остаток: ${f.remainder}; ${f.ticker}; источник: ${f.pointer}.`);
      for(const w of lot.uncertain_windows || [])parts.push(`Неопределённое окно: ${w.begin} → ${w.end}; ${w.reason}; источник: ${w.pointer}.`);
    }else parts.push('Проверка лотов недоступна; её результат неизвестен.');
    parts.push('',`Шаг архивных цен: ${priceLabels[price.status]}.`);
    if(priceMeta?.available===true){
      parts.push('Сравнение с наблюдениями 2025 года; неизвестные даты не заполнялись. Это модельные цены, а не аттестация реальных исполнений.',
        'Историческая доступность параметров и режим исполнения не подтверждены. P/L не пересчитывался.',
        `Версия проверки цен: ${priceMeta.sha256}`,`Версия параметров: ${priceMeta.referenceDataID}`);
      if(price.counts)parts.push(`Сопоставлено цен: ${price.counts.compared_price_events}; вне наблюдённого шага: ${price.counts.off_grid_literal_events}; без дневных параметров: ${price.counts.no_daily_reference_events}.`);
      for(const gap of price.gaps || [])parts.push(`Ограничение проверки цен: ${gap}`);
      for(const f of price.findings || [])parts.push(`Цена ${f.price_literal}; наблюдённый шаг ${f.observed_tick}; цена в шагах ${f.price_in_tick_units}; ${f.ticker} · ${f.action} · ${f.begin}; источник ${f.pointer}.`);
    }else parts.push('Проверка цен недоступна; её результат неизвестен.');
    el('archiveDetail').replaceChildren(node('div',parts.filter(Boolean).join('\n')));
    const disclosure=node('details'), summary=node('summary','Исходная запись и контрольные суммы');
    const raw=node('pre',JSON.stringify(row,null,2));disclosure.append(summary,raw);el('archiveDetail').append(disclosure);
    if(meta?.available===true){const evidence=node('details');evidence.append(node('summary','Отдельная запись проверки исполнений'),node('pre',JSON.stringify(review,null,2)));el('archiveDetail').append(evidence);}
    if(lotMeta?.available===true){const evidence=node('details');evidence.append(node('summary','Отдельная запись проверки исторических лотов'),node('pre',JSON.stringify(lot,null,2)));el('archiveDetail').append(evidence);}
    if(priceMeta?.available===true){const evidence=node('details');evidence.append(node('summary','Отдельная запись проверки шага цен'),node('pre',JSON.stringify(price,null,2)));el('archiveDetail').append(evidence);}
  }
  async function load(start = 0) {
    const mine = ++request;
    el('archiveSearch').disabled=true;el('archivePrevious').disabled=true;el('archiveNext').disabled=true;
    el('archiveNotice').textContent='Читаем сохранённый каталог…';
    const query=new URLSearchParams({offset:String(start),limit:String(pageSize),q:el('archiveQuery').value,
      kind:el('archiveKind').value,status:el('archiveStatus').value,view:el('archiveView').value,review:el('archiveExecutionStatus').value,lotReview:el('archiveLotStatus').value,priceReview:el('archivePriceStatus').value});
    try {
      const response=await fetch(`/api/research/archive?${query}`,{cache:'no-store'});
      if(!response.ok){const failure=typeof response.json==='function'?await response.json():null;throw new Error(failure?.errorCode==='PRICE_REVIEW_UNAVAILABLE'?'price review unavailable':failure?.errorCode==='LOT_REVIEW_UNAVAILABLE'?'lot review unavailable':failure?.errorCode==='REVIEW_UNAVAILABLE'?'review unavailable':'unavailable');}
      const data=await response.json();if(mine!==request)return;
      if(data.version!=='research-archive-view-v1' || data.readOnly!==true || data.decision!=='NO_TRADE' || data.trainingEligible!==false || data.validatedOOS!==false || data.liveApproved!==false || !Array.isArray(data.items) || data.items.length>pageSize || !Number.isInteger(data.totalMatched) || data.offset!==start || data.limit!==pageSize)throw new Error('invalid evidence');
      offset=start;nextOffset=data.nextOffset;
      options('archiveKind',data.kinds,kinds,'Все типы');options('archiveStatus',data.statuses,statuses,'Все состояния');
      const checked=data.items.map(row=>({row,review:reviewFor(data,row),lot:lotFor(data,row),price:priceFor(data,row)}));
      reviewAvailable(data);
      showReviewSummary(data);
      lotAvailable(data);showLotSummary(data);
      priceAvailable(data);showPriceSummary(data);
      const c=data.coverage;
      el('archiveSummary').textContent=`Индекс от ${data.snapshotDate}: ${data.totalRecords} записей разных типов; ${c.canonical_portfolio_runs} основных портфельных прогонов, ${c.mapped_published} связаны с прежним отчётом, ${c.canonical_not_published_ids.length} — вне него. Это учёт сохранённых доказательств, без повторного финансового расчёта.`;
      el('archiveNotice').textContent=data.totalMatched?`Найдено записей: ${data.totalMatched}.`:'По этим условиям записей нет.';
      const body=el('archiveTable');body.replaceChildren();
      for(const {row,review,lot,price} of checked){
        if(row.validated_oos!==false || row.live_authorized!==false)throw new Error('unearned authority');
        const tr=node('tr'),cell=node('td'),button=node('button',row.candidate || row.native_id);button.type='button';button.addEventListener('click',()=>detail(row,review,data.executionReview,lot,data.lotReview,price,data.priceReview));cell.append(button);tr.append(cell);
        [kinds[row.kind] || row.kind,Array.isArray(row.period)?row.period.join(' → '):'Не указан в записи',statuses[row.status] || row.status].forEach(text=>tr.append(node('td',text)));
        const statusCell=node('td'),badge=node('span',reviewLabels[review.status]);badge.className='lab-review-badge'+(review.status==='REVIEW_REQUIRED'?' needs-review':review.status==='UNKNOWN' || review.status==='CLOCK_EVIDENCE_INCOMPLETE'?' incomplete':'');statusCell.append(badge);tr.append(statusCell);
        const lotCell=node('td'),lotBadge=node('span',lotLabels[lot.status]);lotBadge.className='lab-review-badge'+(lot.status==='LOT_REVIEW_REQUIRED'?' needs-review':lot.status==='UNKNOWN' || lot.status==='CLOCK_OR_LEDGER_EVIDENCE_INCOMPLETE' || lot.status==='DAILY_REFERENCE_PARTIAL_COVERAGE' || lot.status==='LOT_REFERENCE_WINDOW_AMBIGUOUS'?' incomplete':'');lotCell.append(lotBadge);tr.append(lotCell);
        const priceCell=node('td'),priceBadge=node('span',priceLabels[price.status]);priceBadge.className='lab-review-badge'+(price.status==='PRICE_REVIEW_REQUIRED'?' needs-review':price.status==='NO_PRICE_MISMATCH_IN_REVIEW_SCOPE'?'':' incomplete');priceCell.append(priceBadge);tr.append(priceCell,node('td',row.published_ids?.length?'Связана':'Нет'));body.append(tr);
      }
      el('archiveDetail').textContent='Выберите запись: источник, исходные причины отклонения и доступные доказательства.';
      el('archivePage').textContent=data.items.length?`${start+1}–${start+data.items.length} из ${data.totalMatched}`:'0 записей';
      el('archivePrevious').disabled=offset===0;el('archiveNext').disabled=nextOffset===null;
    } catch (error) {
      if(mine!==request)return;
      offset=0;nextOffset=null;el('archiveTable').replaceChildren();el('archivePage').textContent='';
      const lotUnavailable=error.message==='lot review unavailable';
      const priceUnavailable=error.message==='price review unavailable';
      const reviewUnavailable=error.message==='review unavailable' || lotUnavailable || priceUnavailable;
      el('archiveSummary').textContent=priceUnavailable?'Каталог доступен; отбор по шагу цен пока невозможен.':lotUnavailable?'Каталог доступен; отбор по историческим лотам пока невозможен.':reviewUnavailable?'Каталог доступен; отбор по проверке исполнений пока невозможен.':'Проверенный каталог недоступен.';
      el('archiveReviewSummary').textContent='Проверка исполнений неизвестна. Ранее показанные результаты проверки очищены.';
      el('archiveLotSummary').textContent='Проверка исторических лотов неизвестна. Ранее показанные результаты проверки очищены.';
      el('archivePriceSummary').textContent='Проверка шага цен неизвестна. Ранее показанные результаты проверки очищены.';
      el('archiveDetail').textContent=priceUnavailable?'Снимите фильтр шага цен, чтобы посмотреть исходные записи.':lotUnavailable?'Снимите фильтр исторических лотов, чтобы посмотреть исходные записи.':reviewUnavailable?'Снимите фильтр проверки исполнений, чтобы посмотреть исходные записи.':'Записи не показаны. Допуски к обучению и торговле не изменялись.';
      el('archiveNotice').textContent=reviewUnavailable?'Файл проверки недоступен. Нельзя считать, что по выбранному состоянию найдено ноль записей.':'Не удалось прочитать каталог или подтвердить его версию. Повторите запрос после проверки архива.';
      el('archivePrevious').disabled=true;el('archiveNext').disabled=true;
    } finally {if(mine===request)el('archiveSearch').disabled=false;}
  }
  el('archiveFilters').addEventListener('submit',event=>{event.preventDefault();load(0);});
  for(const id of ['archiveKind','archiveStatus','archiveView','archiveExecutionStatus','archiveLotStatus','archivePriceStatus'])el(id).addEventListener('change',()=>load(0));
  el('archivePrevious').addEventListener('click',()=>load(Math.max(0,offset-pageSize)));
  el('archiveNext').addEventListener('click',()=>{if(nextOffset!==null)load(nextOffset);});
  el('refreshResearch').addEventListener('click',()=>load(0));
  load();
})();
