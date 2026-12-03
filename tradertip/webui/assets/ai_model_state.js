(() => {
  'use strict';
  const escape = value => String(value ?? '').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
  const state = (code, label, tone, message, extra = {}) => ({code, label, tone, message, blocked: true, ...extra});

  function describe(metadata) {
    if (metadata?.enabled === false) {
      return state('DISABLED', 'выключен', 'secondary', 'Модуль рекомендаций выключен. Для включения добавьте --ai-strategy при следующем контролируемом запуске.');
    }
    const info = metadata?.info;
    if (metadata?.enabled !== true || !info || typeof info.trained !== 'boolean') {
      return unavailable();
    }
    for (const key of ['storage_error', 'forecast_storage_error', 'shape_history_error', 'accuracy_storage_error']) {
      if (Object.prototype.hasOwnProperty.call(info, key) && typeof info[key] !== 'string') {
        return unavailable();
      }
    }
    if (typeof info.storage_error === 'string' && info.storage_error.trim()) {
      return state('STORAGE_ERROR', 'ошибка хранилища', 'danger',
        'Рекомендации и публикация модели остановлены. Восстановите проверенные данные или выполните полную переразметку в исследовательской среде.',
        {detail: info.storage_error});
    }
    if (info.forecast_storage_error?.trim()) {
      return state('FORECAST_STORAGE_ERROR', 'прогноз недоступен', 'danger',
        'Не удалось подтвердить согласованность прогнозных моделей. Прежние прогнозы и рекомендации скрыты до проверенного восстановления.',
        {detail: info.forecast_storage_error});
    }
    if (info.accuracy_storage_error?.trim()) {
      return state('ACCURACY_STORAGE_ERROR', 'ошибка статистики точности', 'danger',
        'Статистика точности не прошла проверку. Новые ИИ-входы остановлены; восстановите проверенные данные в исследовательской среде.',
        {detail: info.accuracy_storage_error});
    }
    if (info.shape_history_error?.trim()) {
      return state('SHAPE_HISTORY_ERROR', 'ошибка исторических данных', 'danger',
        'История для прогноза не прошла проверку. Прогнозы и прежние рекомендации скрыты до успешной проверки данных.',
        {detail: info.shape_history_error});
    }
    if (!info.trained) {
      return state('COLLECTING', 'сбор данных', 'secondary',
        'Модель ещё не обучена. Наличие данных само по себе не означает успешное обучение.');
    }
    if (info.feature_input_ready !== true) {
      return state('FEATURES_UNCONFIRMED', 'нужна переразметка', 'warning',
        'Схема признаков не подтверждена. Нужны плотная история и повторное обучение в исследовательской среде.');
    }
    return state('TRAINED_RESEARCH', 'обучена · исследование', 'info',
      'Результат исследования. Для заявок необходим отдельный допуск торгового профиля.',
      {blocked: false, artifact: /^[a-f0-9]{64}$/.test(info.model_artifact_id || '') ? info.model_artifact_id : ''});
  }

  function unavailable() {
    return state('UNAVAILABLE', 'состояние недоступно', 'warning',
      'Сервер не подтвердил состояние модели. Прежние рекомендации скрыты до успешного обновления.');
  }

  function noticeHTML(value) {
    const block = value.blocked && value.code !== 'DISABLED' ? '<span class="badge text-bg-secondary me-2">NO_TRADE</span>' : '';
    const detail = value.detail ? `<details class="small mt-2"><summary>Причина отказа</summary><div class="text-break mt-1">${escape(value.detail)}</div></details>` : '';
    const artifact = value.artifact ? `<div class="small mt-1">Снимок модели рекомендаций: <code class="text-break" title="${escape(value.artifact)}">${escape(value.artifact.slice(0, 16))}</code></div>` : '';
    return `<div class="alert alert-${value.tone} mb-0 text-break" data-ai-status="${value.code}" role="status">`+
      `<div>${block}<strong>Модель рекомендаций: ${escape(value.label)}</strong></div>`+
      `<div class="small mt-1">${escape(value.message)}</div>${artifact}${detail}</div>`;
  }

  function render(host, value) {
    if (host) host.innerHTML = noticeHTML(value);
  }

  function trainingHTML(info) {
    if (!info || typeof info.trained !== 'boolean') return '';
    const count = Number.isSafeInteger;
    const formatCount = n => n.toLocaleString('ru-RU');
    const date = value => typeof value === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(value);
    const formatDate = value => value.split('-').reverse().join('.');
    const classifierSpan = sample => date(sample?.from) && date(sample.through) && sample.from <= sample.through
      && count(sample.tickers) && sample.tickers > 0 && sample.tickers <= sample.examples;
    const dates = sample => sample.from === sample.through ? formatDate(sample.from)
      : `${formatDate(sample.from)}–${formatDate(sample.through)}`;
    const sampleText = sample => {
      const tickers = sample.tickers === 1 && typeof sample.ticker === 'string' && sample.ticker
        ? escape(sample.ticker) : `бумаг в выборке — ${formatCount(sample.tickers)}`;
      return `${formatCount(sample.examples)} примеров · ${dates(sample)} · ${tickers}`;
    };
    const fit = info.classifier_training;
    const network = info.forecast_training;
    let html = '';
    if (info.trained && !info.storage_error) {
      const hasFit = count(fit?.examples) && fit.examples > 0 && date(fit.labels_through);
      const validation = fit?.validation;
      const hasValidation = count(validation?.examples) && validation.examples > 0 && classifierSpan(validation);
      html += `<div class="small mt-2" data-classifier-training="${hasFit ? 'recorded' : 'unknown'}"><strong>Обучение ИИ-модуля</strong> · ${hasFit
        ? `${classifierSpan(fit) ? sampleText(fit) : `${formatCount(fit.examples)} примеров · даты примеров не записаны`} · последняя метка стала известна ${formatDate(fit.labels_through)}`
        : 'в артефакте нет сведений об обучающей выборке'}</div>`;
      if (hasFit) {
        html += `<div class="small" data-classifier-validation="${hasValidation ? 'recorded' : 'unknown'}"><strong>Отложенная проверка</strong> · ${hasValidation
          ? sampleText(validation)
          : 'состав проверочной выборки не подтверждён'}</div>`;
      }
    }
    if (info.forecast_network === true && !info.forecast_storage_error) {
      const hasFit = count(network?.examples) && network.examples > 0 && count(network.validation_examples) && network.validation_examples >= 0 &&
        date(network.from) && date(network.through) && network.from <= network.through;
      html += `<div class="small mt-2" data-network-training="${hasFit ? 'recorded' : 'unknown'}"><strong>Обучение нейросети ИИ-прогноза</strong> · ${hasFit
        ? `${formatCount(network.examples)} примеров за ${dates(network)} · ${formatCount(network.validation_examples)} отложенных примеров`
        : 'в артефакте нет сведений об обучающей выборке'}</div>`;
      if (info.forecast_network_issue === 'forecast_network_failed_price_check') {
        html += '<div class="small text-warning-emphasis" data-network-availability="failed-price-check">Версия сети отключена. На свечах FESH её ошибка оказалась выше, чем у прогноза по последней цене.</div>';
      }
    }
    const shape = info.shape_history_quality;
    if (shape?.status === 'NO_ELIGIBLE_DAYS' && count(shape.selectedFiles) && shape.selectedFiles > 0 &&
        shape.acceptedTickerDays === 0 && [shape.excludedIncomplete, shape.excludedGaps, shape.excludedShort].every(n => count(n) && n >= 0)) {
      const causes = [[shape.excludedIncomplete, 'неполные свечи'], [shape.excludedGaps, 'разрывы'], [shape.excludedShort, 'короткая история']]
        .filter(([n]) => n > 0).map(([n, label]) => label + ' ' + formatCount(n));
      html += `<div class="small mt-2 text-warning-emphasis" data-shape-training="no-eligible-days"><strong>Исторический профиль недоступен</strong> · пригодных файлов 0 из ${formatCount(shape.selectedFiles)}${causes.length ? ' · ' + causes.join(', ') : ''}.</div>`;
    }
    return html;
  }

  function classificationHTML(info) {
    const evaluation = info?.last_eval;
    if (!evaluation || !Number.isSafeInteger(evaluation.N) || evaluation.N < 1) return '';
    const training = info.classifier_training;
    if (!['artifact', 'replayed'].includes(training?.evaluation_source)
        || training.validation?.examples !== evaluation.N || evaluation.scope !== 'classification_labels_only') {
      return '<div class="small text-secondary mt-2" data-classifier-evaluation="archived">Архивная оценка. Состав выборки для этих метрик не подтверждён.</div>';
    }
    const rate = value => Number.isFinite(value) && value >= 0 && value <= 1
      ? value.toLocaleString('ru-RU', {style: 'percent', maximumFractionDigits: 1}) : '—';
    return `<div class="small text-secondary mt-2" data-classifier-evaluation="${training.evaluation_source}">
      <div>Сигналы покупки · точность ${rate(evaluation.PrecisionBuy)} · полнота ${rate(evaluation.RecallBuy)} · F1 ${rate(evaluation.F1Buy)}</div>
      <div>Сигналы продажи · точность ${rate(evaluation.PrecisionSell)} · полнота ${rate(evaluation.RecallSell)} · F1 ${rate(evaluation.F1Sell)}</div>
      <div>Метрики показывают совпадение с разметкой. Доходность проверяется по исполненным сделкам с учётом расходов.</div>
    </div>`;
  }

  function forecastReviewHTML(review) {
    const labels = {
      insufficient_validation: 'мало отложенных данных',
      invalid_forecast: 'кандидат не рассчитал корректный прогноз',
      baseline_not_beaten: 'кандидат не достиг нужной точности',
    };
    if (!['closed_price_holdout_v1', 'closed_price_holdout_v2'].includes(review?.policy)) return '';
    const published = review.decision === 'published';
    if (!published && !Object.hasOwn(labels, review.decision)) return '';
    if (![review.dates, review.targets].every(n => Number.isSafeInteger(n) && n >= 0)) return '';
    const count = n => n.toLocaleString('ru-RU');
    const result = published ? 'Новая модель сохранена после проверки'
      : `${review.retained ? 'Сохранена прежняя модель' : 'Модель не опубликована'} · ${labels[review.decision]}`;
    let html = `<div class="mt-2" data-forecast-review="${review.decision}"><strong>Проверка ИИ-прогноза</strong> · ${result}. Отложенных дат ${count(review.dates)}, прогнозных окон ${count(review.targets)}.</div>`;
    const scores = review.scores;
    if (Array.isArray(scores) && scores.length && scores.every(row =>
      Number.isSafeInteger(row?.minutes) && row.minutes > 0 &&
      [row.modelRMSE, row.flatRMSE].every(n => Number.isFinite(n) && n >= 0))) {
      const bp = n => (n * 10000).toLocaleString('ru-RU', {maximumFractionDigits: 2});
      const lines = scores.map(row => `<li>${row.minutes} мин · ${bp(row.modelRMSE)} против ${bp(row.flatRMSE)} б. п.</li>`);
      html += `<details class="mt-1"><summary>Ошибка кандидата и прогноза по последней цене</summary><ul class="mb-0">${lines.join('')}</ul></details>`;
    }
    return html;
  }

  function workHTML(work) {
    if(!work)return '';
    const names={not_started:'ещё не запускалось',running:'выполняется',pending:'ожидает продолжения',deferred:'отложено по лимиту ресурсов',interrupted:'нужна проверка ошибки',acknowledged:'фазы подтверждены',unavailable:'статус недоступен'};
    if(work.schema!=='ai-work-status-v1'||work.readOnly!==true||!Object.hasOwn(names,work.state))return '<div class="small text-warning-emphasis mt-2">Статус фонового обучения не подтверждён.</div>';
    const limits=work.limits,usage=work.usage;
    const valid=limits&&usage&&['max_input_bytes','max_input_files','max_rows','max_days','timeout_seconds'].every(k=>Number.isSafeInteger(limits[k])&&limits[k]>0)&&['bytes','files','rows'].every(k=>Number.isSafeInteger(usage[k])&&usage[k]>=0)&&Number.isSafeInteger(work.remainingDays)&&work.remainingDays>=0;
    if(!valid)return '<div class="small text-warning-emphasis mt-2">Лимиты фонового обучения недоступны.</div>';
    const number=v=>v.toLocaleString('ru-RU'),tone=['interrupted','unavailable'].includes(work.state)?'warning':'secondary';
    let html=`<div class="border rounded-3 p-3 mt-3 small text-break" data-ai-work-state="${work.state}" role="status"><div class="d-flex flex-wrap gap-2 align-items-center"><strong>Сверка обучения</strong><span class="badge text-bg-${tone}">${escape(names[work.state])}</span></div>`;
    html+=`<div class="mt-2">Данные: ${number(usage.bytes/1048576)} / ${number(limits.max_input_bytes/1048576)} МиБ · файлов ${number(usage.files)} / ${number(limits.max_input_files)} · строк ${number(usage.rows)} / ${number(limits.max_rows)}.</div>`;
    html+=`<div>Пакет: до ${number(limits.max_days)} дней · время до ${number(limits.timeout_seconds)} с · осталось дней ${number(work.remainingDays)}.</div>`;
    if(work.forecastPending||work.shapesPending)html+=`<div class="mt-1">Ожидают: ${[work.forecastPending?'обучение прогноза':'',work.shapesPending?'профили рынка':''].filter(Boolean).join(', ')}.</div>`;
    html += forecastReviewHTML(work.forecastReview);
    if(work.lastError)html+=`<details class="mt-2"><summary>Причина остановки</summary><div class="mt-1">${escape(work.lastError)}</div></details>`;
    const at=new Date(work.updatedAt);
    if(Number.isFinite(at.getTime())&&at.getFullYear()>2000)html+=`<div class="text-secondary mt-2">Последняя запись сверки от ${escape(at.toLocaleString('ru-RU',{timeZone:'Europe/Moscow'}))} МСК.</div>`;
    return html+'</div>';
  }

  function rawHTML(raw) {
    if(!raw)return '';
    const unavailable='<div class="small text-warning-emphasis mt-2" data-raw-recording="unavailable">Состояние записи рыночных данных не подтверждено.</div>';
    if(raw.read_only!==true||typeof raw.available!=='boolean')return unavailable;
    if(!raw.available)return unavailable;
    if(typeof raw.running!=='boolean'||typeof raw.persisted!=='boolean'||!Number.isSafeInteger(raw.pending_rows)||raw.pending_rows<0||!Number.isSafeInteger(raw.pending_bytes)||raw.pending_bytes<0||raw.issue!==undefined&&typeof raw.issue!=='string')return unavailable;
    const pending=raw.pending_rows>0,kind=pending?(raw.persisted?'pending':'memory'):(raw.issue?'attention':raw.running?'recording':'stopped');
    const labels={pending:'очередь сохранена',memory:'сохранение не подтверждено',attention:'нужна проверка',recording:'сбор включён',stopped:'сбор остановлен'};
    const messages={pending:'Отложенные свечи сохранены на диск. Обучение по этой истории ожидает восстановления записи.',memory:'Нельзя подтвердить сохранность всей очереди. Обучение по этой истории остановлено.',attention:'Часть данных не была принята. Проверьте состояние хранилища и лимиты записи.',recording:'Отложенных свечей нет.',stopped:'Отложенных свечей нет. Это статус сбора данных, а не разрешение торговли.'};
    const tone=kind==='memory'?'danger':pending||kind==='attention'?'warning':'secondary';
    return `<div class="border rounded-3 p-3 mt-3 small text-break" data-raw-recording="${kind}" role="status"><div class="d-flex flex-wrap gap-2 align-items-center"><strong>Запись рыночных данных</strong><span class="badge text-bg-${tone}">${escape(labels[kind])}</span></div><div class="mt-2">${escape(messages[kind])}</div><div>Отложено: ${raw.pending_rows.toLocaleString('ru-RU')} свечей · ${(raw.pending_bytes/1048576).toLocaleString('ru-RU')} МиБ.</div>${raw.issue?`<details class="mt-2"><summary>Причина остановки записи</summary><div>${escape(raw.issue)}</div></details>`:''}</div>`;
  }

  function finalizationHTML(v) {
    if(!v)return '';
    const names={not_started:'ещё не запускалось',disabled:'выключено',invalid_policy:'ошибка настроек',waiting_poll:'ожидает опроса',waiting_archive:'ожидает архив',waiting_raw:'ожидает записи',waiting_quiet:'ожидает стабильных данных',waiting_startup:'ожидает стартовой обработки',ready:'ожидает запуска',running:'выполняется',canceling:'останавливается',acknowledged:'этапы подтверждены',review_required:'нужна проверка изменений'};
    const unavailable='<div class="small text-warning-emphasis mt-2" data-finalization="unavailable">Статус дневного исследования не подтверждён.</div>';
    if(v.schema!=='civil-day-research-status-v1'||v.read_only!==true||v.exchange_session_verified!==false||!Object.hasOwn(names,v.state))return unavailable;
    const p=v.policy;
    if(v.state!=='invalid_policy'&&(!p||!['off','previous_civil_day'].includes(p.mode)||!Number.isSafeInteger(p.quiet_seconds)||p.quiet_seconds<1||!Number.isSafeInteger(p.successful_polls)||p.successful_polls<2||!Number.isSafeInteger(v.successful_polls)||v.successful_polls<0))return unavailable;
    const tone=['review_required','invalid_policy','canceling'].includes(v.state)?'warning':'secondary';
    const reasons={configuration_or_artifact_changed:'Изменилась версия программы или настройки исследования.',input_evidence_unavailable:'Не удалось подтвердить сохранённые входы исследования.',source_changed:'Изменились входные данные исследования.',model_reference_changed:'Изменились сохранённые модели.',unfinished_attempt:'У предыдущего запуска нет подтверждённого результата.',journal_unavailable:'Не удалось проверить журнал исследования.',incomplete_source_poll:'Источник не подтвердил полный опрос инструментов.',raw_archive_empty:'За выбранную дату нет записанных свечей.',raw_archive_unavailable:'Не удалось прочитать файлы за выбранную дату.',raw_archive_invalid:'В архиве есть файл с недопустимым именем или типом.',raw_archive_changing:'Архив менялся во время сверки.',clock_moved_backwards:'Время изменилось; ожидание начато заново.',raw_changed_after_or_during_research:'Записи архива изменились. Нужна проверка исходных данных.',recording_changed_after_research:'Запись переоткрыта или архив изменился после исследования.',source_changed_or_unavailable:'Источник или архив изменился во время обработки.',raw_stopped_pending_or_unavailable:'Запись недоступна или есть отложенные свечи.',invalid_finalization_policy:'Проверьте параметры дневной обработки.'};
    let html=`<div class="border rounded-3 p-3 mt-3 small text-break" data-finalization="${v.state}" role="status"><div class="d-flex flex-wrap gap-2 align-items-center"><strong>Исследование архива</strong><span class="badge text-bg-${tone}">${escape(names[v.state])}</span></div>`;
    if(v.target_day)html+=`<div class="mt-2">Дата архива: ${escape(v.target_day)} МСК.</div>`;
    if(Number.isSafeInteger(v.archive_files)&&v.archive_files>0)html+=`<div>Файлов свечей: ${v.archive_files.toLocaleString('ru-RU')}.</div>`;
    if(p&&p.mode==='previous_civil_day')html+=['waiting_quiet','ready','waiting_startup'].includes(v.state)?`<div>Сверки архива: ${v.successful_polls} / ${p.successful_polls} · период стабильности ${p.quiet_seconds.toLocaleString('ru-RU')} с.</div>`:`<div>Условия старта: ${p.successful_polls} успешных сверки · период стабильности ${p.quiet_seconds.toLocaleString('ru-RU')} с.</div>`;
    const next=new Date(v.not_before);if(Number.isFinite(next.getTime())&&next.getFullYear()>2000)html+=`<div>Повторная оценка не раньше ${escape(next.toLocaleTimeString('ru-RU',{timeZone:'Europe/Moscow'}))} МСК.</div>`;
    if(v.issue)html+=`<div class="mt-2">${escape(reasons[v.issue]||v.issue)}</div>`;
    return html+'<div class="text-secondary mt-2">Граница календарной даты не подтверждает полноту биржевой сессии. Допуск модели оценивается отдельно.</div></div>';
  }

  function dailyHTML(v) {
    if(!v)return '';
    const names={not_started:'попыток нет',unresolved:'исход запуска не записан',completed:'исследование завершено',abandoned:'попытка оставлена после разбора',failed:'исследование завершилось ошибкой',canceled:'попытка отменена',deferred:'отложено по лимиту ресурсов',review_required:'нужна проверка',unavailable:'журнал недоступен'};
    const unavailable='<div class="small text-warning-emphasis mt-2" data-daily-job="unavailable">Журнал исследования не подтверждён.</div>';
    if(v.schema!=='daily-research-evidence-v1'||v.read_only!==true||!['DAILY_WORKFLOW_ONLY','PUBLIC_WORKER_INVOCATION_ONLY'].includes(v.scope)||v.history_verified!==false||v.worker_liveness_attested!==false||v.runtime_image_attested!==false||v.execution_authorized!==false||v.live_approved!==false||!Object.hasOwn(names,v.state)||!Number.isSafeInteger(v.events)||v.events<0||v.events>2048)return unavailable;
    if(v.state==='abandoned'&&!v.review_decision_id)return unavailable;
    if(v.review_decision_id&&(!/^[a-f0-9]{64}$/.test(v.review_decision_id)||v.review_history_verified!==false||v.review_original_success_inferred!==false))return unavailable;
    const modes={startup_open:'запуск и загрузка модели',legacy_open:'открытие дня и профили',startup_profiles:'обновление профилей при запуске',startup_catchup:'дообучение при запуске',catchup:'дообучение моделей',classifier:'дообучение классификатора',offline_backfill:'обучение из снимка памяти',offline_backfill_net:'обучение и диагностика сигналов',offline_disk:'обучение из сохранённого датасета',offline_disk_offlock:'фоновое обучение из датасета',offline_forecast:'обучение сети прогноза',offline_forecast_live:'обновление сети прогноза',calibration_network:'walk-forward сети и её калибровки',calibration_shape:'walk-forward и калибровка профиля',full_relabel:'полная переразметка и обучение',maintenance_save:'сохранение исследовательской модели',maintenance_reset:'сброс обучающего снимка',maintenance_invalidate:'изменение покрытия истории',import_backfill:'импорт и разметка истории',relabel_retire:'архивация прерванной переразметки',dataset_append:'добавление размеченных данных',dataset_replace:'замена размеченного датасета',research_reload:'загрузка сохранённого исследовательского снимка',civil_day:'дневное исследование',legacy_close:'завершение дня'};
    if(v.scope==='PUBLIC_WORKER_INVOCATION_ONLY'&&!['startup_open','legacy_open','startup_profiles','startup_catchup','catchup','classifier','offline_backfill','offline_backfill_net','offline_disk','offline_disk_offlock','offline_forecast','offline_forecast_live','calibration_network','calibration_shape','full_relabel','maintenance_save','maintenance_reset','maintenance_invalidate','import_backfill','relabel_retire','dataset_append','dataset_replace','research_reload'].includes(v.mode))return unavailable;
    if(v.calibration_published&&(!['network','shape'].includes(v.calibration_published)||v.mode!=='calibration_'+v.calibration_published))return unavailable;
    if(v.scope==='PUBLIC_WORKER_INVOCATION_ONLY')names.completed='задача завершена';
    const tone=['unresolved','review_required','unavailable','failed','deferred'].includes(v.state)?'warning':'secondary';
    let html=`<div class="border rounded-3 p-3 mt-3 small text-break" data-daily-job="${v.state}" role="status"><div class="d-flex flex-wrap gap-2 align-items-center"><strong>${v.scope==='DAILY_WORKFLOW_ONLY'?'Журнал дневного исследования':'Журнал исследования'}</strong><span class="badge text-bg-${tone}">${escape(names[v.state])}</span></div><div class="mt-2">Дата: ${escape(v.day||'—')} МСК · записей ${v.events.toLocaleString('ru-RU')}.</div>`;
    if(v.review_decision_id)html+=`<div class="mt-2" data-research-review="declared">Разбор незавершённой попытки: <code>${escape(v.review_decision_id.slice(0,16))}</code>.<div class="text-secondary">Исходная попытка не объявлена успешной. Показаны метаданные решения; полная история и полномочия владельца здесь не подтверждаются.</div></div>`;
    if(Object.hasOwn(modes,v.mode))html+=`<div>Задача: ${escape(modes[v.mode])}.</div>`;
    if(v.state==='deferred'&&v.issue==='resource_deferred'){
      const usage=v.resource_usage,limits=v.resource_limits;
      if(usage&&limits&&[['rows','max_rows'],['files','max_input_files'],['bytes','max_input_bytes']].every(
        ([used,max])=>Number.isSafeInteger(usage[used])&&usage[used]>=0&&Number.isSafeInteger(limits[max])&&limits[max]>0&&usage[used]<=limits[max])){
        const number=n=>n.toLocaleString('ru-RU',{maximumFractionDigits:1});
        html+=`<div class="mt-2" data-research-resources>Обработано ${number(usage.rows)} из ${number(limits.max_rows)} строк · ${number(usage.files)} из ${number(limits.max_input_files)} файлов и каталогов · ${number(usage.bytes/1048576)} из ${number(limits.max_input_bytes/1048576)} МиБ.</div>`;
      }
    }
    if(v.relabel_stage_id){
      if(v.mode!=='full_relabel'||!/^[a-f0-9]{64}$/.test(v.relabel_stage_id)||!Number.isSafeInteger(v.relabel_completed_days)||!Number.isSafeInteger(v.relabel_total_days)||v.relabel_completed_days<0||v.relabel_total_days<1||v.relabel_completed_days>v.relabel_total_days)return unavailable;
      if(v.relabel_total_files!==undefined&&(!Number.isSafeInteger(v.relabel_total_files)||!Number.isSafeInteger(v.relabel_completed_files)||v.relabel_total_files<1||v.relabel_completed_files<0||v.relabel_completed_files>v.relabel_total_files))return unavailable;
      html+=`<div class="mt-2" data-relabel-progress="saved">Сохранённый прогресс переразметки: ${v.relabel_completed_days} из ${v.relabel_total_days} дней · <code>${escape(v.relabel_stage_id.slice(0,16))}</code>.<div class="text-secondary">Промежуточные данные хранятся отдельно от опубликованной модели.</div></div>`;
      if(v.relabel_total_files>0)html+=`<div class="mt-1" data-relabel-files="saved">Подтверждено источников: ${v.relabel_completed_files} из ${v.relabel_total_files}.</div>`;
    }
    if(v.calibration_published)html+=`<div class="mt-2" data-calibration-published="${escape(v.calibration_published)}">${v.calibration_published==='network'?'Сохранены сеть и её калибровка.':'Сохранена калибровка профиля.'}<div class="text-secondary">Это результат исследования; выбранная торговая модель определяется отдельно.</div></div>`;
    const reasons={input_evidence_unavailable:'Не удалось подтвердить сохранённые входы исследования. Нужна проверка архива.',earlier_daily_attempt_unresolved:'Для другой даты ещё нет подтверждённого исхода попытки. По журналу нельзя определить, работает ли процесс.',workflow_failed:'Исследование не завершило все этапы. Проверьте результат попытки.',context_canceled:'Попытка отменена. Её результат сохранён; повтор проверяется отдельно.',resource_deferred:'Достигнут лимит времени или объёма работы.',evidence_incomplete:'Не удалось подтвердить все сведения о результате.',source_changed:'Исходные данные изменились после начала исследования.',unfinished_attempt:'Предыдущий запуск не оставил подтверждённого результата.',configuration_or_artifact_changed:'Изменилась версия программы или параметры исследования.',model_reference_changed:'Изменились сохранённые модели.',terminal_not_recorded:'Завершение попытки ещё не записано. По журналу нельзя определить, работает ли процесс.',journal_unavailable:'Не удалось прочитать или проверить журнал.'};
    if(/^[a-f0-9]{64}$/.test(v.input_receipt_sha256||''))html+=`<div class="mt-2" data-research-inputs="${v.input_receipt_complete===true?'captured':'incomplete'}">Прочитанные входы: ${v.input_receipt_complete===true?'зафиксированы':'зафиксированы частично'} · <code class="text-break">${escape(v.input_receipt_sha256.slice(0,16))}</code>.</div>`;
    if(v.input_checkpoint_state){
      const checkpoints={declared_open:'открыт',declared_sealed:'запись завершена',unavailable:'недоступен'};
      if(!Object.hasOwn(checkpoints,v.input_checkpoint_state)||v.input_checkpoint_chain_verified!==false||!Number.isSafeInteger(v.input_checkpoint_reads)||v.input_checkpoint_reads<0)return unavailable;
      html+=`<div class="mt-2" data-input-checkpoint="${v.input_checkpoint_state}">Журнал входов: ${escape(checkpoints[v.input_checkpoint_state])} · записей чтения ${v.input_checkpoint_reads.toLocaleString('ru-RU')}.<div class="text-secondary">Показаны метаданные. Полная цепочка и сохранённые данные здесь не проверяются.</div></div>`;
    }
    if(v.blocked_by_day)html+=`<div>Проверяемая дата: ${escape(v.blocked_by_day)} МСК.</div>`;
    if(v.issue)html+=`<details class="mt-2"><summary>Состояние попытки</summary><div>${escape(reasons[v.issue]||v.issue)}</div></details>`;
    if(/^[a-f0-9]{64}$/.test(v.event_sha256||''))html+=`<div class="text-secondary mt-1">Свидетельство: <code class="text-break">${escape(v.event_sha256.slice(0,16))}</code></div>`;
    return html+'<div class="text-secondary mt-2">Записи сохраняются после перезапуска. Они не подтверждают работу процесса, независимую проверку стратегии или допуск к торговле.</div></div>';
  }

  function relabelHTML(v) {
    const bad='<span class="warn" data-relabel-outcome="unavailable">Результат переразметки не подтверждён. Проверьте журнал исследования.</span>';
    if(!v||typeof v.modelUpdated!=='boolean'||typeof v.datasetUpdated!=='boolean'||typeof v.workflowComplete!=='boolean'||v.modelUpdated&&!v.datasetUpdated||v.workflowComplete&&!v.datasetUpdated)return bad;
    if(!['points','days','processedDays','remainingDays','train','val'].every(k=>Number.isSafeInteger(v[k])&&v[k]>=0))return bad;
    if(v.processedDays>v.days||v.remainingDays!==v.days-v.processedDays||v.train+v.val>v.points||v.modelUpdated&&v.train===0)return bad;
    if(v.datasetUpdated&&(v.remainingDays!==0||v.points===0))return bad;
    if(v.error!==undefined&&typeof v.error!=='string')return bad;
    const saved=v.datasetUpdated===true, complete=v.workflowComplete===true&&!v.error;
    const outcome=complete?'complete':saved?'committed':v.resourceDeferred===true?'deferred':'refused';
    let html=`<div data-relabel-outcome="${outcome}" role="status">`;
    if(saved)html+=`<div class="${v.modelUpdated?'gbadge ok':'theme-muted'}">${v.modelUpdated?'Модель и датасет сохранены.':'Датасет сохранён. Модель не обучалась.'}</div>`;
    if(v.stagingSaved===true){
      if(!/^[a-f0-9]{64}$/.test(v.stageId||''))return bad;
      html+=saved?`<div class="small mt-1" data-relabel-stage="saved">Контрольная точка опубликованной переразметки: <code>${escape(v.stageId.slice(0,16))}</code>. Новый запуск создаст новое исследование.</div>`:`<div class="small mt-1" data-relabel-stage="saved">Прогресс переразметки сохранён: <code>${escape(v.stageId.slice(0,16))}</code>. Следующий запуск продолжит незавершённую обработку.</div>`;
    }
    if(v.error)html+=`<div class="warn">${saved?'Последующий этап не завершён':'Переразметка не завершена'}: ${escape(v.error)}</div>`;
    if(!saved&&!v.error)html+='<div class="warn">Публикация результата не подтверждена.</div>';
    html+=`<div class="small mt-1">Обработано дней: ${v.processedDays} из ${v.days} · точек ${v.points} · train=${v.train} val=${v.val}.</div>`;
    if(v.remainingDays>0)html+=`<div class="small">Осталось дней: ${v.remainingDays}. Полная переразметка не завершена.</div>`;
    if(v.totalFiles!==undefined){
      if(!Number.isSafeInteger(v.totalFiles)||!Number.isSafeInteger(v.processedFiles)||!Number.isSafeInteger(v.remainingFiles)||v.totalFiles<0||v.processedFiles<0||v.processedFiles>v.totalFiles||v.remainingFiles!==v.totalFiles-v.processedFiles)return bad;
      if(saved&&v.remainingFiles!==0)return bad;
      if(v.totalFiles>0)html+=`<div class="small" data-relabel-files="saved">Источников: ${v.processedFiles} из ${v.totalFiles}.</div>`;
    }
    if(v.totalSources!==undefined){
      const verified=v.verifiedSources??0;
      if(!Number.isSafeInteger(v.totalSources)||v.totalSources<=0||!Number.isSafeInteger(verified)||verified<0||verified>v.totalSources||saved&&verified!==v.totalSources)return bad;
      html+=`<div class="small" data-relabel-verified-sources>Сверено ${verified} из ${v.totalSources} путей к исходникам.</div>`;
    }
    if(v.eval)html+='<div class="small text-secondary">Проверка меток классификации. Доходность требует отдельного бэктеста исполнений.</div>';
    if(saved)html+='<div class="small text-secondary">Это результат исследования. Выбранное поколение для торговли определяется отдельно.</div>';
    return html+'</div>';
  }

  function admissionHTML(v) {
    const bad='<div class="border rounded-3 p-3 mt-3 small" data-sandbox-admission="unavailable" role="status">Поколение ИИ для песочницы не подтверждено. Исследования доступны отдельно.</div>';
    const names={not_selected:'поколение не выбрано',unavailable:'состояние недоступно',selected_for_next_start:'выбрано для следующего запуска',bound_for_sandbox_observation:'подключено для наблюдения в песочнице'};
    if(!v||v.schema!=='ai-sandbox-admission-status-v1'||v.scope!=='BROKER_SANDBOX_OBSERVATION_ONLY'||v.technical_review_only!==true||v.validated_oos!==false||v.execution_authorized!==false||v.live_approved!==false||!Object.hasOwn(names,v.state))return bad;
    const bound=['selected_for_next_start','bound_for_sandbox_observation'].includes(v.state);
    if(bound&&![v.generation_id,v.candidate_id,v.parameters_id].every(x=>typeof x==='string'&&/^[a-f0-9]{64}$/.test(x)))return bad;
    let html=`<div class="border rounded-3 p-3 mt-3 small text-break" data-sandbox-admission="${v.state}" role="status"><div class="d-flex flex-wrap gap-2 align-items-center"><strong>ИИ · песочница брокера</strong><span class="badge text-bg-secondary">${escape(names[v.state])}</span></div>`;
    if(bound)html+=`<div class="mt-2">Поколение: <code>${escape(v.generation_id.slice(0,16))}</code> · параметры: <code>${escape(v.parameters_id.slice(0,16))}</code>.</div>`;
    html+='<div class="text-secondary mt-2">Исследовательские веса обновляются отдельно. Техническая проверка не подтверждает прибыльность и не разрешает реальные заявки.</div>';
    return html+'</div>';
  }

  window.TraderTipAIState = Object.freeze({describe, unavailable, noticeHTML, render,trainingHTML,classificationHTML,workHTML,rawHTML,finalizationHTML,dailyHTML,admissionHTML,relabelHTML});
})();
