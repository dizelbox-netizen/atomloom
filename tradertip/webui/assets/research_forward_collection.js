(() => {
  const el = id => document.getElementById(id);
  const date = new Intl.DateTimeFormat('ru-RU', {dateStyle: 'medium', timeZone: 'Europe/Moscow'});
  const dateTime = new Intl.DateTimeFormat('ru-RU', {
    dateStyle: 'short', timeStyle: 'short', timeZone: 'Europe/Moscow'
  });
  const phases = {
    'awaiting-start': 'До начала сбора',
    collecting: 'Идёт сбор',
    'ready-for-validation': 'Период завершён'
  };
  const collectors = {
    available: 'Последний отчёт сборщика',
    stale: 'Сборщик не обновлял статус больше 15 минут. Последний отчёт',
    missing: 'Сборщик ещё не записал статус.',
    invalid: 'Файл статуса сборщика не прошёл проверку.',
    unavailable: 'Файл статуса сборщика недоступен.'
  };
  const indexIssues = {
    missing: 'Индекс подтверждённых дат пока отсутствует.',
    invalid: 'Индекс подтверждённых дат не прошёл проверку.',
    unavailable: 'Индекс подтверждённых дат недоступен.'
  };
  const reasons = {
    official_publication_missing: 'нет публикации календаря Мосбиржи',
    official_evidence_unverified: 'публикация Мосбиржи не прошла сверку',
    session_missing_inputs: 'комплект данных сессии неполный',
    evidence_unavailable: 'сборщик не смог проверить данные'
  };
  const inputs = {
    daily: 'дневная история', terms: 'размеры лотов и шаги цены',
    minutes: 'свечи первого часа', decision: 'утреннее решение', tape: 'минутная лента сессии'
  };
  const formatDate = value => date.format(new Date(value + 'T00:00:00+03:00'));
  let last = '';
  let inFlight = false;

  function text(id, value) {
    const node = el(id);
    if (node.textContent !== value) node.textContent = value;
  }

  function render(view) {
    const phase = phases[view.phase] || 'Статус недоступен';
    text('forwardCollectionPhase', phase);
    if (view.firstDate && view.lastDate && view.evaluateAt) {
      const range = `${formatDate(view.firstDate)} — ${formatDate(view.lastDate)}.`;
      const evaluation = dateTime.format(new Date(view.evaluateAt));
      const details = view.phase === 'ready-for-validation'
        ? 'Расчёт доходности требует полного комплекта данных за период.'
        : `Расчёт доходности возможен с ${evaluation} МСК при полном комплекте данных.`;
      text('forwardCollectionPeriod', range + ' ' + details);
    }
    const {coverage} = view;
    text('forwardCollectionSessions', coverage ? String(coverage.sessions) : '—');
    text('forwardCollectionClosed', coverage ? String(coverage.closed) : '—');
    text('forwardCollectionCoverage', coverage ? `${coverage.sessions + coverage.closed} из ${view.calendarDays}` : '—');
    const heartbeat = view.observedAt ? ` · ${dateTime.format(new Date(view.observedAt))} МСК` : '';
    text('forwardCollectionHeartbeat', (collectors[view.collector] || 'Статус сбора недоступен.') + heartbeat);
    const issue = indexIssues[view.index] || '';
    text('forwardCollectionIndex', issue);
    el('forwardCollectionIndex').hidden = !issue;

    const days = (view.diagnostics || []).map(day => {
      const details = [];
      if (reasons[day.classification]) details.push(reasons[day.classification]);
      if (Number.isInteger(day.publications)) details.push(`публикаций календаря сохранено ${day.publications}`);
      const missing = (day.missingInputs || []).map(key => inputs[key]).filter(Boolean);
      const retrying = (day.retrying || []).map(key => inputs[key]).filter(Boolean);
      if (missing.length) details.push('не хватает данных — ' + missing.join(', '));
      if (retrying.length) details.push('нужно повторить загрузку — ' + retrying.join(', '));
      const row = document.createElement('li');
      row.textContent = `${formatDate(day.date)} · ${details.join(' · ') || 'идёт проверка'}`;
      return row;
    });
    el('forwardCollectionDays').replaceChildren(...days);
    el('forwardCollectionDiagnostics').hidden = !days.length;
  }

  async function load() {
    if (inFlight) return;
    inFlight = true;
    try {
      const response = await fetch('/api/research/forward-collection', {
        cache: 'no-store', signal: AbortSignal.timeout(5000)
      });
      if (!response.ok) throw new Error('status unavailable');
      const raw = await response.text();
      if (last !== raw) {
        render(JSON.parse(raw));
        last = raw;
      }
    } catch {
      text('forwardCollectionHeartbeat', 'Не удалось обновить статус сбора.');
      last = '';
    } finally {
      inFlight = false;
    }
  }

  el('refreshResearch').addEventListener('click', load);
  setInterval(() => { if (!document.hidden) load(); }, 60000);
  load();
})();
