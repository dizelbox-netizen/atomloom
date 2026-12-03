(() => {
  'use strict';
  const escape = value => String(value ?? '').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
  const sources = new Set(['ИИ-модуль', 'ИИ-прогноз', 'ИИ2-модуль', 'ИИ2-прогноз']);
  const messages = Object.freeze({
    provider_inputs_after_request: 'Данные модели доступны позже момента сигнала',
    provider_source_unavailable: 'Источник прогноза не прошёл проверку доступности',
    provider_failure: 'Сбой источника сигнала',
    provider_result_invalid: 'Источник вернул некорректный результат',
    provider_direction_invalid: 'Направление и сила сигнала не согласованы',
    provider_state_invalid: 'Направление и состояние сигнала не согласованы',
  });

  // Render only the controlled status vocabulary. Arbitrary server Detail and
  // unknown code/source values are never interpreted as HTML or error evidence.
  function describe(issues) {
    if (!Array.isArray(issues)) return [];
    return issues.slice(0, 4).map(issue => {
      const known = typeof issue?.code === 'string' && Object.hasOwn(messages, issue.code);
      return {
        source: sources.has(issue?.source) ? issue.source : 'Источник сигнала',
        code: known ? issue.code : 'unconfirmed',
        detail: known ? messages[issue.code] : 'Состояние источника не подтверждено',
      };
    });
  }

  function chipHTML(issues) {
    const rows = describe(issues);
    if (!rows.length) return '';
    const title = rows.map(row => `${row.source}: ${row.detail}`).join(' · ');
    return `<span class="chip-ai hold-ai ms-1" data-provider-status title="${escape(title)}">Источник недоступен${rows.length > 1 ? ' · ' + rows.length : ''}</span>`;
  }

  function noticeHTML(issues) {
    return describe(issues).map(row => `<div class="provider-notice mt-2" data-provider-code="${row.code}" role="status">`+
      `<span class="gbadge warn">NO_TRADE · ${escape(row.source)}</span>`+
      `<div class="text-secondary small mt-1">${escape(row.detail)}</div></div>`).join('');
  }

  window.TraderTipProviders = Object.freeze({describe, chipHTML, noticeHTML});
})();
