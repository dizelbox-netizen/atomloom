'use strict';
(() => {
  const hash = value => typeof value === 'string' && /^[a-f0-9]{64}$/.test(value);
  const text = (value, limit) => typeof value === 'string' && value.length > 0 && value.length <= limit;
  const node = (tag, value, className) => {
    const item = document.createElement(tag);
    if (value !== undefined) item.textContent = value;
    if (className) item.className = className;
    return item;
  };
  const roles = new Set(['Market Researcher', 'Performance Analyst', 'Strategy Developer',
    'Time & Frequency Researcher', 'Strategy Critic', 'Experiment Evaluator']);
  const topics = {
    legacy_volume_provenance: ['Происхождение исторических объёмов',
      'Связать единицы старых файлов с исходным источником. Совпадение сумм не подтверждает единицы всей базы.'],
    historical_availability_calendar_liquidity: ['Доступность данных, календарь и ликвидность',
      'Получить независимые сведения о доступности данных в прошлом, торговых сессиях и ликвидности.'],
    volume_source_disagreement: ['Расхождение объёмов источников',
      'Объяснить расхождение дневной и минутной суммы по сохранённым источникам и сессиям.'],
    volume_nonzero_observation: ['Недостаточно ненулевых наблюдений',
      'Заранее зарегистрировать проверку ненулевого объёма: равенство нулей не подтверждает единицы.']
  };
  function validate(value) {
    if (value === undefined || value === null) return null;
    if (value.schema !== 'research-work-diagnostic-view-v1' || typeof value.available !== 'boolean' ||
      ['trainingEligible', 'executionAuthorized', 'validatedOOS', 'liveApproved'].some(key => value[key] !== false) ||
      !Array.isArray(value.questions) || value.questions.length > 32) throw Error('unverified question view');
    if (!value.available) {
      if (value.questions.length) throw Error('unavailable question payload');
      return value;
    }
    if (!hash(value.contextSHA256) || !hash(value.receiptSHA256) || !value.questions.length ||
      !Array.isArray(value.references) || !value.references.length || value.references.length > 32) throw Error('question source missing');
    const references = new Set();
    for (const ref of value.references) {
      if (!/^[A-Za-z0-9_-]{1,160}$/.test(ref.id) || references.has(ref.id) || !hash(ref.evidence_sha256) ||
        !/^DR-[a-f0-9]{64}$/.test(ref.review_id)) throw Error('question reference');
      references.add(ref.id);
    }
    const ids = new Set();
    for (const question of value.questions) {
      if (!/^H-[a-f0-9]{24}$/.test(question.id) || ids.has(question.id) || !references.has(question.diagnosticID) ||
        !text(question.kind, 80) || !text(question.statement, 1024) || !text(question.nextAction, 4096) ||
        !text(question.stopRule, 4096) || !hash(question.sourceContextID) || !Array.isArray(question.roles) ||
        !question.roles.length || question.roles.length > 100) throw Error('question details');
      ids.add(question.id);
      const jobs = new Set();
      for (const role of question.roles) {
        if (!/^JOB-[a-f0-9]{24}$/.test(role.jobID) || jobs.has(role.jobID) || !roles.has(role.role) ||
          !hash(role.reportSHA256)) throw Error('question role provenance');
        jobs.add(role.jobID);
      }
    }
    return value;
  }
  function render(container, input, labels = {}) {
    let value;
    try { value = validate(input); } catch (_) {
      value = {available: false};
    }
    if (value === null) return;
    const panel = node('section', undefined, 'lab-detail');
    panel.dataset.researchQuestions = 'true';
    panel.style.marginTop = '16px';
    panel.append(node('h3', 'Открытые вопросы по данным'));
    if (!value.available) {
      panel.dataset.state = 'unavailable';
      panel.append(node('p', 'Вопросы недоступны: связь с публикацией или отчётами ролей не прошла проверку. Прежние значения скрыты.', 'lab-note'));
      container.append(panel);
      return;
    }
    panel.dataset.state = 'verified';
    panel.append(node('p', 'Вопросы связаны с сохранёнными отчётами. Допуск к обучению и торговле остаётся закрытым.', 'lab-note'));
    for (const question of value.questions) {
      const topic = topics[question.kind];
      const card = node('article');
      card.dataset.researchQuestion = question.id;
      card.append(node('h4', topic ? topic[0] : question.kind), node('p', topic ? topic[1] : question.statement));
      const usedBy = [...new Set(question.roles.map(role => labels[role.role] || role.role))];
      card.append(node('p', 'Используют: ' + usedBy.join(', '), 'lab-muted'));
      const details = node('details');
      details.append(node('summary', 'Источник и следующий шаг'));
      details.append(node('p', 'Вопрос: ' + question.id + ' · диагностика ' + question.diagnosticID),
        node('p', 'Формулировка источника: ' + question.statement), node('p', 'Следующий шаг: ' + question.nextAction),
        node('p', 'Ограничения проверки: ' + question.stopRule),
        node('p', 'Контекст публикации SHA-256: ' + value.contextSHA256),
        node('p', 'Квитанция публикации SHA-256: ' + value.receiptSHA256));
      for (const role of question.roles) details.append(node('p', (labels[role.role] || role.role) + ' · ' + role.jobID + '\nОтчёт SHA-256: ' + role.reportSHA256));
      card.append(details);
      panel.append(card);
    }
    container.append(panel);
  }
  window.ResearchQuestions = Object.freeze({validate, render});
})();
