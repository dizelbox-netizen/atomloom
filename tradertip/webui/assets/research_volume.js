'use strict';
(() => {
  const hash = value => typeof value === 'string' && /^[a-f0-9]{64}$/.test(value);
  const integer = value => Number.isSafeInteger(value) && value >= 0;
  const validDay = value => typeof value === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(value) &&
    Number.isFinite(Date.parse(value+'T00:00:00Z')) && new Date(value+'T00:00:00Z').toISOString().slice(0,10) === value;
  const quantity = value => typeof value === 'string' && /^(0|[1-9]\d{0,20})$/.test(value);
  const signedQuantity = value => typeof value === 'string' && /^-?(0|[1-9]\d{0,20})$/.test(value);
  const permissions = ['trainingEligible', 'executionAuthorized', 'validatedOOS', 'liveApproved'];
  const casePermissions = ['HistoricalAvailabilityVerified', 'HistoricalCompletenessVerified', 'LegacyVolumeUnitsVerified',
    'CalendarVerified', 'LiquidityVerified', 'EconomicsValidated', 'ExecutionAuthorized', 'LiveAuthorized'];
  const labels = Object.freeze({
    MATCHED_OBSERVED_TOTALS: 'Суммы совпали',
    DIFFERENT_OBSERVED_TOTALS: 'Суммы различаются',
    ZERO_TOTALS_NO_UNIT_EVIDENCE: 'Нулей недостаточно для вывода'
  });
  const reasons = Object.freeze({
    HISTORICAL_AVAILABILITY_UNVERIFIED: 'Время исторической доступности не подтверждено.',
    LEGACY_UNITS_UNVERIFIED: 'Единицы старых локальных файлов не подтверждены.',
    CALENDAR_LIQUIDITY_UNVERIFIED: 'Календарь и доступная ликвидность не подтверждены.',
    INDEPENDENT_EDGE_UNVALIDATED: 'Независимая проверка торгового преимущества не пройдена.',
    OBSERVED_TOTALS_DIFFER: 'Есть расхождение наблюдаемых объёмов.',
    INSUFFICIENT_NONZERO_VOLUME: 'Ненулевых наблюдений недостаточно.'
  });

  function validate(study) {
    if (!study || study.method !== 'MINUTE_DAILY_OBSERVED_TOTALS' || study.decision !== 'NO_TRADE' ||
        !['SAMPLE_MATCHES_REQUIRE_PROVENANCE', 'VOLUME_REVIEW_REQUIRED'].includes(study.status) ||
        !hash(study.configurationID) || permissions.some(key => study[key] !== false) ||
        ![study.rows, study.matched, study.different, study.insufficient].every(integer) ||
        !Array.isArray(study.cases) || !study.cases.length || study.cases.length > 16 ||
        !Array.isArray(study.gateReasons)) throw Error('volume review contract');
    let rows = 0, matched = 0, different = 0, insufficient = 0;
    const seen = new Set();
    for (const row of study.cases) {
      if (!row) throw Error('missing volume case');
      const key = `${row.Ticker}/${row.Day}`;
      if (typeof row.Ticker !== 'string' || !/^[A-Z0-9_-]{1,32}$/.test(row.Ticker) || !validDay(row.Day) ||
          seen.has(key) || row.Schema !== 'observed-minute-daily-volume-comparison-v1' ||
          row.Scope !== 'retrospective_observed_totals_only' || row.Board !== 'TQBR' || row.Session !== 3 ||
          !Object.hasOwn(labels, row.Status) || !integer(row.Rows) || row.Rows > 1440 ||
          !integer(row.Pages) || row.Pages < 1 || row.Pages > 16 || row.Rows > (row.Pages-1)*500 ||
          !integer(row.UnobservedMinuteSlots) || row.UnobservedMinuteSlots > 1440 ||
          !quantity(row.CandleVolume) || !quantity(row.DailyVolume) || !signedQuantity(row.Difference) ||
          typeof row.Ratio !== 'string' || row.ObservedTerminal !== true ||
          !hash(row.DefinitionSHA256) || !hash(row.DailySHA256) || !Array.isArray(row.PageSHA256) ||
          row.PageSHA256.length !== row.Pages || !row.PageSHA256.every(hash) ||
          casePermissions.some(key => row[key] !== false)) throw Error('volume case contract');
      seen.add(key);
      const candles = BigInt(row.CandleVolume), daily = BigInt(row.DailyVolume);
      if (candles - daily !== BigInt(row.Difference) ||
          (row.Status === 'MATCHED_OBSERVED_TOTALS' && (daily <= 0n || candles !== daily || row.Ratio !== '1')) ||
          (row.Status === 'DIFFERENT_OBSERVED_TOTALS' && candles === daily) ||
          (row.Status === 'ZERO_TOTALS_NO_UNIT_EVIDENCE' && (candles !== 0n || daily !== 0n || row.Ratio !== ''))) throw Error('volume exact values');
      if (row.Ratio !== '' && !/^\d{1,21}(\/[1-9]\d{0,16})?$/.test(row.Ratio)) throw Error('volume ratio');
      if (daily === 0n) { if (row.Ratio !== '') throw Error('undefined volume ratio'); }
      else { const [numerator, denominator='1'] = row.Ratio.split('/');
        if (!numerator || BigInt(numerator)*daily !== candles*BigInt(denominator)) throw Error('inconsistent volume ratio'); }
      if (daily > 9007199254740992n || candles > BigInt(row.Rows)*9007199254740992n) throw Error('volume count range');
      rows += row.Rows;
      if (row.Status === 'MATCHED_OBSERVED_TOTALS') matched++;
      else if (row.Status === 'DIFFERENT_OBSERVED_TOTALS') different++;
      else insufficient++;
    }
    const expected = ['HISTORICAL_AVAILABILITY_UNVERIFIED', 'LEGACY_UNITS_UNVERIFIED',
      'CALENDAR_LIQUIDITY_UNVERIFIED', 'INDEPENDENT_EDGE_UNVALIDATED'];
    if (different) expected.push('OBSERVED_TOTALS_DIFFER');
    if (insufficient) expected.push('INSUFFICIENT_NONZERO_VOLUME');
    if (rows !== study.rows || matched !== study.matched || different !== study.different || insufficient !== study.insufficient ||
        study.status !== (different || insufficient ? 'VOLUME_REVIEW_REQUIRED' : 'SAMPLE_MATCHES_REQUIRE_PROVENANCE') ||
        JSON.stringify(study.gateReasons) !== JSON.stringify(expected)) throw Error('volume totals or gate reasons');
    return study;
  }

  function element(tag, text, className) {
    const node = document.createElement(tag);
    if (text !== undefined) node.textContent = text;
    if (className) node.className = className;
    return node;
  }
  const formatCount = value => BigInt(value).toLocaleString('ru-RU');

  function render(value) {
    const study = validate(value), fragment = document.createDocumentFragment();
    fragment.append(element('p', 'Сверка объёмов · NO_TRADE', 'activity-result'));
    fragment.append(element('p', `Образцов: ${study.cases.length}. Совпали: ${study.matched}; различаются: ${study.different}; без достаточных данных: ${study.insufficient}. Это наблюдения источника, а не торговые прогоны.`, 'lab-note'));
    const scroll = element('div', undefined, 'lab-table-scroll');
    const table = element('table', undefined, 'lab-table'), head = element('thead'), headings = element('tr'), body = element('tbody');
    for (const title of ['Акция / дата', 'Минутных строк', 'Сумма volume', 'Дневной объём, шт.', 'Разница', 'Отношение', 'Результат']) headings.append(element('th', title));
    head.append(headings); table.append(head);
    for (const row of study.cases) {
      const cells = [`${row.Ticker} · ${row.Day}`, String(row.Rows), formatCount(row.CandleVolume),
        formatCount(row.DailyVolume), formatCount(row.Difference), row.Ratio || 'Не определено', labels[row.Status]];
      const tr = element('tr');
      for (const text of cells) tr.append(element('td', text));
      body.append(tr);
    }
    table.append(body); scroll.append(table); fragment.append(scroll);
    fragment.append(element('p', 'Причины сохранения NO_TRADE:', 'lab-note'));
    const list = element('ul', undefined, 'lab-limitations');
    for (const reason of study.gateReasons) list.append(element('li', reasons[reason]));
    fragment.append(list, element('p', 'Совпадение суммы относится только к указанным ответам. Оно не подтверждает всю историю, объём каждой минуты или исполнимость заявки. Разрывы между минутами не объявляются потерянными сделками.', 'lab-muted'));
    fragment.append(element('p', `Версия конфигурации: ${study.configurationID}`, 'activity-identity'));
    return fragment;
  }

  window.TraderTipVolumeReview = Object.freeze({ validate, render });
})();
