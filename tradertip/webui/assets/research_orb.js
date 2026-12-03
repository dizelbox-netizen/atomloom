'use strict';
(() => {
  const panel = document.getElementById('sandboxORBPanel');
  const note = document.getElementById('sandboxORBNote');
  const rows = document.getElementById('sandboxORBRows');
  const evaluationNote = document.getElementById('sandboxORBEvaluationNote');
  const evaluationResults = document.getElementById('sandboxORBEvaluationResults');
  const developmentRows = document.getElementById('sandboxORBDevelopmentRows');
  const evaluationRows = document.getElementById('sandboxORBEvaluationRows');
  const archiveForm = document.getElementById('sandboxORBArchiveForm');
  const archiveNote = document.getElementById('sandboxORBArchiveNote');
  const archiveResult = document.getElementById('sandboxORBArchiveResult');
  if (!panel || !note || !rows || !archiveForm || !archiveNote || !archiveResult) return;

  const variants = {
    ORB_IMMEDIATE: 'На пробое',
    ORB_DELAY_ONE_BAR: 'Через свечу',
    ORB_HOLD_ONE_BAR: 'С подтверждением цены'
  };
  const labels = {
    outside_window: 'Ожидается окно 10:30–16:40 МСК',
    waiting: 'Ожидается закрытая свеча',
    calendar_unconfirmed: 'Непрерывная сессия TQBR не подтверждена',
    minute_source_unavailable: 'Не удалось получить минуты Sandbox',
    minute_observation_expired: 'Наступило следующее закрытие',
    minute_evidence_unavailable: 'Не удалось сохранить доказательства сигнала',
    minute_signal_already_recorded: 'Сигнал этой минуты уже сохранён',
    minute_receipt_invalid: 'Квитанция минутных свечей не прошла проверку',
    minute_series_incomplete: 'В минутном ряду есть пропуск',
    minute_prefix_changed: 'Цены или источник изменились. Ожидается повторная сверка с открытия',
    minute_volume_unconfirmed: 'Объём минуты не подтверждён',
    entry_source_lot_unconfirmed: 'Нет подтверждённого размера лота на дату сессии',
    entry_source_exchange_unverified: 'Биржа источника минутных свечей не подтверждена',
    entry_source_volume_receipt_unavailable: 'Квитанция объёма недоступна',
    entry_source_volume_receipt_capacity: 'Достигнут лимит журнала квитанций',
    entry_source_volume_receipt_deadline: 'Квитанция не записана в срок',
    entry_source_candle_read_deadline: 'Источник не ответил в срок',
    orb_range_ready: 'Диапазон открытия рассчитан',
    orb_outside_entry_window: 'Ожидается окно входа',
    orb_no_fresh_breakout: 'Свежего пробоя нет',
    orb_range_outside_bounds: 'Ширина диапазона вне допустимых границ',
    orb_waiting_confirmation: 'Ожидается следующая свеча после пробоя',
    orb_persistence_failed: 'Продолжение пробоя не подтвердилось',
    orb_already_signalled: 'Первый пробой за сессию уже рассмотрен',
    orb_anomalous_signal_bar: 'Резкий скачок цены у пробоя',
    orb_nonbullish_breakout: 'Свеча пробоя закрылась ниже открытия или на его уровне',
    orb_volume_unconfirmed: 'Объём пробоя ниже порога',
    orb_vwap_unconfirmed: 'Цена пробоя не поднялась выше VWAP',
    orb_invalid_or_illiquid_bar: 'Повреждённая свеча или нулевой объём'
  };
  const time = new Intl.DateTimeFormat('ru-RU', {
    timeZone: 'Europe/Moscow', hour: '2-digit', minute: '2-digit'
  });
  const dateTime = new Intl.DateTimeFormat('ru-RU', {
    timeZone: 'Europe/Moscow', dateStyle: 'short', timeStyle: 'short'
  });
  const dateOnly = new Intl.DateTimeFormat('ru-RU', {timeZone: 'Europe/Moscow', dateStyle: 'medium'});
  const percent = new Intl.NumberFormat('ru-RU', {style: 'percent', maximumFractionDigits: 3});
  const rejectionReasons = {
    unresolved_position_or_order: 'осталась открытая позиция или заявка',
    insufficient_net_after_costs: 'результат после расходов не положительный',
    drawdown_above_registered_screen: 'просадка превысила 10%',
    profit_factor_below_registered_screen: 'отношение прибыли к убытку ниже 1,1',
    UNSETTLED_PORTFOLIO: 'итог портфеля не сверён',
    CARRIED_OVER_SESSION: 'позиция перенесена между сессиями'
  };
  const archiveMessages = {
    missing: 'За выбранную дату или минуту решения нет. Архив сохраняет первое решение за день и изменения сигнала или причины отказа.',
    unavailable: 'Журнал свечей или архив решений сейчас недоступен.',
    busy: 'Проверяется другое решение. Повторите запрос через несколько секунд.',
    invalid_selection: 'Выберите акцию, дату и минуту в окне 10:30–16:40 МСК.',
    invalid_evidence: 'Решение не прошло сверку с журналом минутных свечей.'
  };
  const bookMessages = {
    read_failed: 'Стакан на момент сигнала недоступен',
    deadline_elapsed: 'Истекло время снимка стакана',
    invalid_receipt: 'Квитанция стакана не прошла проверку',
    archive_unavailable: 'Не удалось записать снимок стакана'
  };
  const exitBookMessages = {
    pending: 'Ожидается снимок через 5 минут',
    unobserved: 'Снимок через 5 минут отсутствует',
    outside_phase: 'Через 5 минут торговая фаза уже завершилась',
    calendar_unconfirmed: 'Торговая фаза на выходе не подтверждена',
    read_failed: 'Стакан через 5 минут недоступен',
    deadline_elapsed: 'Истекло время снимка на выходе',
    invalid_receipt: 'Квитанция стакана на выходе не прошла проверку'
  };
  const price = new Intl.NumberFormat('ru-RU', {maximumFractionDigits: 6});
  const basisPoints = new Intl.NumberFormat('ru-RU', {maximumFractionDigits: 2});
  const rubles = new Intl.NumberFormat('ru-RU', {maximumFractionDigits: 2, signDisplay: 'exceptZero'});
  let last = '';

  function renderSignals(target, signals) {
    for (const signal of signals) {
      const line = document.createElement('div');
      line.textContent = variants[signal.variant] + ' · ' +
        (signal.buy ? 'Сигнал на покупку' : labels[signal.reason] || 'Вход пропущен');
      target.append(line);
    }
  }

  function renderDigest(target, id) {
    if (!/^[a-f0-9]{64}$/.test(id || '')) return;
    const details = document.createElement('details');
    const summary = document.createElement('summary');
    summary.textContent = 'Хеш сохранённого решения';
    const digest = document.createElement('code');
    digest.className = 'text-break';
    digest.textContent = id;
    details.append(summary, digest);
    target.append(details);
  }

  function renderEntryBook(target, book) {
    if (!book) return;
    const line = document.createElement('div');
    if (book.status === 'received' && [book.bidRub, book.askRub, book.bidLots, book.askLots, book.spreadBP].every(Number.isFinite)) {
      line.textContent = `Спрос ${price.format(book.bidRub)} ₽ · ${price.format(book.bidLots)} лот. ` +
        `Предложение ${price.format(book.askRub)} ₽ · ${price.format(book.askLots)} лот. ` +
        `Спред ${basisPoints.format(book.spreadBP)} б. п.`;
    } else {
      line.textContent = bookMessages[book.status] || 'Стакан на момент сигнала недоступен';
    }
    target.append(line);
  }

  function renderExitBook(target, book) {
    if (!book) return;
    const line = document.createElement('div');
    if (book.status === 'received' && [book.bidRub, book.bidLots, book.estimatedNetPerLotRub].every(Number.isFinite)) {
      line.textContent = `Спрос через 5 минут ${price.format(book.bidRub)} ₽ · ${price.format(book.bidLots)} лот. ` +
        `Расчёт на один лот после расходов ${rubles.format(book.estimatedNetPerLotRub)} ₽`;
    } else {
      line.textContent = exitBookMessages[book.status] || 'Снимок на выходе недоступен';
    }
    target.append(line);
  }

  const evaluationRejection = (code, minTrades) => code === 'insufficient_trades'
    ? `закрыто меньше ${minTrades} сделок`
    : rejectionReasons[code] || 'причина требует сверки';

  function renderEvaluation(view) {
    if (!evaluationNote || !evaluationResults || !developmentRows || !evaluationRows || !view) return;
    const selected = variants[view.selected];
    const date = value => dateOnly.format(new Date(value + 'T00:00:00+03:00'));
    const range = (from, through) => `${date(from)} — ${date(through)}`;
    const phase = view.phase === 'independent' ? 'независимой проверки' : 'подбора';
    const messages = {
      WAITING_FOR_DEVELOPMENT_DATES: `Подбор ждёт завершения сессий ${range(view.developmentFrom, view.developmentThrough)}.`,
      EVALUATING_DEVELOPMENT: 'Сравниваем три правила входа и деньги без сделок.',
      DEVELOPMENT_REJECTED: 'Подбор завершён. Ни один вариант входа не прошёл условия отбора.',
      SELECTION_WINDOW_MISSED: 'Выбор стратегии не был зафиксирован до начала независимого периода.',
      WAITING_FOR_INDEPENDENT_DATES: `Выбран вариант «${selected}». Ждём завершения сессий ${range(view.independentFrom, view.independentThrough)}.`,
      EVALUATING_INDEPENDENT: `Считаем результат варианта «${selected}» на независимых данных.`,
      WAITING_FOR_CAPTURE: `Ждём подтверждённых минутных данных для ${phase}.`,
      INPUT_REVIEW_REQUIRED: `Исходные данные ${phase} требуют сверки.`,
      EVALUATION_REVIEW_REQUIRED: `Расчёт ${phase} требует сверки.`,
      INVALID_REPORT: 'Сохранённый отчёт не прошёл проверку.',
      UNAVAILABLE: 'Отчёт о проверке доходности временно недоступен.'
    };
    const development = view.developmentResults?.length === 4 ? view.developmentResults : [];
    const results = view.status === 'INDEPENDENT_EVALUATION_COMPLETE' && view.results?.length === 3 ? view.results : [];
    let message = messages[view.status] || messages.UNAVAILABLE;
    if (results.length) {
      if (!view.passesScreen) {
        message = 'Стратегия не прошла независимую проверку.';
      } else if (results[1].metrics.status !== 'SETTLED') message = 'Основной вариант прошёл проверку. Итог для постоянного размера 2% требует сверки.';
      else message = 'Стратегия прошла независимую проверку. Для торговли требуется отдельная брокерская сверка.';
    }
    const comparison = results[0] || development[0];
    if (comparison) message += ' Начальный капитал каждого варианта — ' + rubles.format(comparison.metrics.initialRub) + ' ₽.';
    if (view.stale && view.observedAt) message += ' Последнее обновление ' + dateTime.format(new Date(view.observedAt)) + ' МСК.';
    if (evaluationNote.textContent !== message) evaluationNote.textContent = message;
    renderEvaluationRows(developmentRows, development, 'Подбор · ' + range(view.developmentFrom, view.developmentThrough), date, 30);
    renderEvaluationRows(evaluationRows, results, 'Независимая проверка · ' + range(view.independentFrom, view.independentThrough), date, 15);
    evaluationResults.hidden = development.length === 0 && results.length === 0;
  }

  function renderEvaluationRows(target, results, heading, date, minTrades) {
    const body = document.createDocumentFragment();
    if (results.length) {
      const tr = document.createElement('tr');
      const label = document.createElement('th');
      label.scope = 'rowgroup';
      label.colSpan = 7;
      label.textContent = heading;
      tr.append(label);
      body.append(tr);
    }
    const money = value => Number.isFinite(value) ? rubles.format(value) + ' ₽' : '—';
    const rate = value => Number.isFinite(value) ? percent.format(value) : '—';
    for (const result of results) {
      const m = result.metrics;
      const label = variants[result.candidate] || (result.candidate === 'CASH' ? 'Деньги без сделок' : 'Постоянный размер 2%');
      const net = m.status === 'SETTLED' ? money(m.netRub) : 'Итог требует сверки';
      const tr = document.createElement('tr');
      const variant = tr.insertCell();
      variant.textContent = label;
      if (result.rejections.length) {
        const reasons = document.createElement('small');
        reasons.className = 'text-body-secondary d-block';
        reasons.textContent = result.rejections.map(code => evaluationRejection(code, minTrades)).join(', ');
        variant.append(reasons);
      }
      for (const value of [net, rate(m.annualizedNetReturn), rate(m.maxDrawdown), m.completedTrades,
        m.worstSession ? date(m.worstSession.date) + ' · ' + money(m.worstSession.netRub) : '—',
        m.worstMonth ? m.worstMonth.month + ' · ' + money(m.worstMonth.netRub) : '—']) {
        tr.insertCell().textContent = value;
      }
      body.append(tr);
    }
    target.replaceChildren(body);
  }

  function render(data) {
    if (data.schema !== 'sandbox-orb-observation-v1' || data.readOnly !== true ||
        data.executionAuthorized !== false || !Array.isArray(data.rows)) return;
    const next = JSON.stringify(data);
    if (last === next) return;
    last = next;
    panel.hidden = data.state === 'unavailable' && !data.evaluation;
    renderEvaluation(data.evaluation);
    const archive = archiveForm.closest('details');
    if (archive) archive.hidden = data.rows.length === 0;
    const observationTable = rows.closest('.lab-table-scroll');
    if (observationTable) observationTable.hidden = data.rows.length === 0;
    const interval = data.signalMinutes === 5 ? 'M5' : 'M1';
    note.textContent = data.state === 'unavailable' ? 'Наблюдение за сигналами недоступно.' : data.state === 'outside_window'
      ? 'Сигналы по ' + interval + '. Диапазон считается с 10:00 МСК, входы проверяются с 11:00 МСК.'
      : 'Сигналы по закрытым ' + interval + '. Таблица показывает количество подтверждённых M1 с 10:00 МСК.';
    const tickers = data.rows.map(row => row.ticker);
    const select = archiveForm.elements.namedItem('ticker');
    if (tickers.join(',') !== Array.from(select.options, option => option.value).join(',')) {
      const selected = select.value;
      select.replaceChildren(...tickers.map(ticker => new Option(ticker, ticker, false, ticker === selected)));
    }
    const nextRows = document.createDocumentFragment();
    for (const row of data.rows) {
      const tr = document.createElement('tr');
      const date = new Date(row.through);
      for (const value of [row.ticker, row.expected > 0 ? row.confirmed + ' из ' + row.expected : '—',
        row.through && Number.isFinite(date.getTime()) ? time.format(date) : '—']) {
        tr.insertCell().textContent = value;
      }
      const state = tr.insertCell();
      if (row.status === 'ready' && Array.isArray(row.signals)) {
        renderSignals(state, row.signals);
        renderEntryBook(state, row.entryBook);
        renderDigest(state, row.observationID);
      } else {
        state.textContent = labels[row.status] || 'Минутные данные пока недоступны';
      }
      nextRows.append(tr);
    }
    rows.replaceChildren(nextRows);
  }

  archiveForm.addEventListener('submit', async event => {
    event.preventDefault();
    const button = archiveForm.querySelector('button[type="submit"]');
    if (button.disabled) return;
    const query = new URLSearchParams(new FormData(archiveForm));
    button.disabled = true;
    archiveResult.hidden = true;
    archiveNote.textContent = 'Сверяем решение с журналом свечей…';
    try {
      const response = await fetch('/api/research/sandbox-orb/archive?' + query, {
        cache: 'no-store', signal: AbortSignal.timeout(14000)
      });
      const data = await response.json();
      if (data.schema !== 'sandbox-orb-archive-v1' || data.readOnly !== true || data.executionAuthorized !== false) {
        throw new Error('Invalid ORB archive response');
      }
      if (!response.ok || data.state !== 'verified') {
        archiveNote.textContent = archiveMessages[data.state] || archiveMessages.unavailable;
        return;
      }
      const title = document.createElement('strong');
      title.textContent = data.ticker + ' · ' + dateTime.format(new Date(data.through)) + ' МСК · ' +
        (data.signalMinutes === 5 ? 'M5' : 'M1');
      archiveResult.replaceChildren(title);
      renderSignals(archiveResult, data.signals);
      renderEntryBook(archiveResult, data.entryBook);
      renderExitBook(archiveResult, data.exitBook5m);
      renderDigest(archiveResult, data.observationID);
      archiveResult.hidden = false;
      archiveNote.textContent = 'Решение сверено с журналом свечей. Это результат наблюдения за стратегией.';
    } catch (_) {
      archiveNote.textContent = archiveMessages.unavailable;
    } finally {
      button.disabled = false;
    }
  });

  async function refresh() {
    try {
      const response = await fetch('/api/research/sandbox-orb', {cache: 'no-store', signal: AbortSignal.timeout(4000)});
      if (!response.ok) throw new Error('ORB status unavailable');
      render(await response.json());
    } catch (_) {
      if (!panel.hidden) {
        last = '';
        note.textContent = 'Связь с наблюдением ORB временно недоступна.';
        rows.replaceChildren();
      }
    }
    setTimeout(refresh, 10000);
  }
  refresh();
})();
