// auto_tune.js — страница «Автонастройка» (/auto-tune): состояние контура
// самонастройки, таблица политик, журнал изменений и кнопки офлайн-инструментов
// (аналоги консольных флагов --tune-*). Никаких зависимостей, только fetch.
(function () {
  'use strict';

  var $ = function (id) { return document.getElementById(id); };

  function simUnavailable(message) {
    var line = $('simLine');
    if (!line) return;
    line.style.display = '';
    line.classList.remove('theme-muted');
    line.classList.add('text-danger');
    line.textContent = message;
  }

  // ── Состояние ──
  var portfolioRequest = 0;

  function showPortfolioVersion(id, version, fallback) {
    var node = $(id);
    var label = version ? version.slice(0, 12) : fallback;
    if (node.textContent !== label) node.textContent = label;
    node.title = version || '';
  }

  var portfolioMoney = new Intl.NumberFormat('ru-RU', {style: 'currency', currency: 'RUB'});
  var portfolioPercent = new Intl.NumberFormat('ru-RU', {style: 'percent', maximumFractionDigits: 2});
  var portfolioSeconds = new Intl.NumberFormat('ru-RU', {maximumFractionDigits: 3});

  function renderPortfolioPerformance(p) {
    var panel = $('portfolioPerformance');
    panel.hidden = !p;
    var coverage = p && p.marketCoverage;
    var coverageNode = $('portfolioQuoteCoverage');
    if (coverageNode) {
      coverageNode.hidden = !coverage || !Number.isFinite(coverage.bookObservations) || !Number.isFinite(coverage.unpricedPositionSeconds);
      if (!coverageNode.hidden) {
        var uncovered = coverage.unpricedPositionSeconds;
        var clock = uncovered > 0 && uncovered < 0.001 ? 'менее 0,001' : portfolioSeconds.format(uncovered);
        var coverageText = 'Снимков стакана ' + portfolioSeconds.format(coverage.bookObservations) +
          '. Без свежей цены суммарно по открытым позициям ' + clock + ' с.';
        if (coverageNode.textContent !== coverageText) coverageNode.textContent = coverageText;
      }
    }
    if (!p) return;
    var money = function (v) { return Number.isFinite(v) ? portfolioMoney.format(v) : '—'; };
    var percent = function (v) { return Number.isFinite(v) ? portfolioPercent.format(v) : '—'; };
    var worst = function (v) { return v && v.period ? v.period + ' · ' + money(v.pnl) : '—'; };
    var fields = {
      portfolioPeriod: simTime(p.from) + ' — ' + simTime(p.until) + ' МСК. Стартовый капитал ' + money(p.initialEquity) + '.',
      portfolioNetPnL: money(p.netPnL),
      portfolioReturn: percent(p.return),
      portfolioAnnualized: percent(p.annualizedReturn),
      portfolioDrawdown: percent(p.maxDrawdown),
      portfolioCosts: money(p.tradingCosts),
      portfolioWorstDay: worst(p.worstDay),
      portfolioWorstMonth: worst(p.worstMonth)
    };
    Object.keys(fields).forEach(function (id) {
      var node = $(id);
      if (node.textContent !== fields[id]) node.textContent = fields[id];
    });
  }

  function renderPortfolioProfile(data) {
    var selection = data.selection || {};
    var loaded = data.portfolio || {};
    var state = selection.state;
    var known = state && state !== 'unavailable';
    var start = 'Запустите песочницу с флагами --portfolio-profile и --portfolio-profile-key и укажите счёт.';
    var notes = {
      unselected: 'Торговый профиль пока не выбран. Для новых входов в песочнице нужен проверенный профиль.',
      startup_required: 'Выбранный профиль ещё не загружен. Новые входы в песочнице закрыты. ' + start,
      restart_required: 'Выбор изменился после запуска. Новые входы по загруженному профилю заблокированы. ' + start,
      recovery_only: 'Срок допуска профиля истёк. Доступны сверка счёта и сокращение позиций. Новые входы закрыты.',
      verification_failed: loaded.issue || 'Проверка загруженного профиля не завершена.',
      active: 'Загруженный профиль совпадает с выбранной версией.'
    };
    showPortfolioVersion('portfolioLoaded', loaded.id, known ? 'Пакет не загружен' : 'Недоступно');
    showPortfolioVersion('portfolioSelected', known ? selection.selected : '', known ? 'Пакет не выбран' : 'Недоступно');
    showPortfolioVersion('portfolioPrevious', known ? selection.previous : '', known ? 'Нет предыдущей версии' : 'Недоступно');
    var note = notes[state] || 'Не удалось проверить состояние торгового профиля.';
    if (selection.generation) note += ' Поколение выбора ' + selection.generation + '.';
    var noteNode = $('portfolioProfileNote');
    if (noteNode.textContent !== note) noteNode.textContent = note;
    renderPortfolioPerformance(loaded.id ? loaded.performance : null);
  }

  function loadPortfolioProfile() {
    var request = ++portfolioRequest;
    fetch('/api/execution/profile', { cache: 'no-store', signal: AbortSignal.timeout(5000) })
      .then(function (r) {
        if (!r.ok && r.status !== 503) throw new Error('profile API unavailable');
        return r.json();
      })
      .then(function (data) { if (request === portfolioRequest) renderPortfolioProfile(data || {}); })
      .catch(function () { if (request === portfolioRequest) renderPortfolioProfile({}); });
  }

  var rejectedPolicyRequest = 0;
  var rejectedPolicyVersion = '';
  var rejectedPolicyDay = '';
  var rejectedPolicyTicker = '';
  var rejectedPolicyOffset = 0;

  function partialExitText(exit) {
    return 'Продано ' + exit.soldShares + ' шт. · ' + portfolioMoney.format(exit.netRub) +
      ' по продаже · осталось ' + exit.remainingShares + ' шт.';
  }

  function rejectedPolicyOptions(select, allLabel, values, selected, label) {
    var options = [''].concat(values);
    if (!options.includes(selected)) options.push(selected);
    if (select.options.length !== options.length ||
        options.some(function (value, i) { return select.options[i].value !== value; })) {
      select.replaceChildren(...options.map(function (value) {
        return new Option(value ? label(value) : allLabel, value);
      }));
    }
    select.value = selected;
  }

  function renderRejectedPolicy(data) {
    var status = data.status;
    var note = {
      awaiting_report: 'Ждём первый расчёт по расписанию Sandbox.',
      unverified_report: 'Не удалось сверить сохранённую версию отчёта.',
      sandbox_unavailable: 'Для отчёта нужен подключённый счёт Sandbox.',
      different_account: 'Отчёт записан для другого счёта Sandbox.',
      collecting_development_dates: 'Собираем сессии для подбора правила.',
      no_rule_with_complete_positive_development_portfolio: 'На сессиях подбора подходящего правила пока нет.',
      collecting_dates_for_current_rule: 'Правило подобрано. Собираем проверочные сессии.',
      insufficient_prospective_evidence: 'Срок проверки истёк. Для оценки не хватило сессий или модельных закрытий.',
      missing_book_evidence: 'Для оценки результата не хватает подтверждённых стаканов.',
      missing_replay_evidence: 'Итог проверки пока неизвестен. Есть сигналы без подтверждённого повтора.',
      outperformed_by_cash: 'На проверочной выборке выбранное правило уступило сохранению денег.',
      positive_sampled_portfolio_diagnostic: 'На выборке результат положительный. Для применения нужна независимая проверка.'
    }[status] || 'Отчёт автоподбора недоступен.';
    var available = /^[a-f0-9]{64}$/.test(data.reportID || '');
    var page = data.decisionOutcomes?.page;
    var version = available ? [data.reportID, page?.day, page?.ticker, page?.offset].join(':') : status || 'unavailable';
    if (version === rejectedPolicyVersion) return;
    rejectedPolicyVersion = version;
    $('rejectedPolicyStatus').textContent = note;
    $('rejectedPolicyContents').hidden = !available;
    if (!available) return;

    var modes = Array.isArray(data.modes) ? data.modes : [];
    var adaptive = modes.find(function (mode) { return mode.mode === 'adaptive'; });
    $('rejectedPolicySamples').textContent = data.observations + ' · с парой стаканов ' + data.verifiedBookPairs;
    $('rejectedPolicyDevelopment').textContent = data.developmentDays + ' из ' + data.requiredDevelopmentDays;
    var training = $('rejectedPolicyTraining');
    var trainingEvidence = data.developmentEvidence;
    training.hidden = !trainingEvidence;
    if (trainingEvidence) {
      training.textContent = 'После снятия одного фильтра получено предложений покупки — ' + trainingEvidence.confirmedOrders +
        '. Максимум модельных закрытий по одному правилу — ' + trainingEvidence.maxClosed + ' из ' + trainingEvidence.requiredClosures + '.';
      if (trainingEvidence.unverifiedReplays > 0) {
        training.textContent += ' Без подтверждённого повтора на сессиях подбора — ' + trainingEvidence.unverifiedReplays + '.';
      }
    }
    var unverified = data.testUnverifiedReplays || 0;
    $('rejectedPolicyTest').textContent = data.currentRule ? data.testDays + ' из ' + data.requiredTestDays +
      ' · закрытий ' + (adaptive ? adaptive.closed : 0) + ' из ' + data.requiredTestCloses +
      (unverified > 0 ? ' · без подтверждённого повтора ' + unverified : '') : 'После подбора';
    $('rejectedPolicyCapital').textContent = portfolioMoney.format(data.capitalRub);
    $('rejectedPolicyCaptured').textContent = 'Снимок ' + simTime(data.capturedAt) + ' МСК · версия ' + data.reportID.slice(0, 12);

    var rule = data.currentRule;
    var filters = {'режим': 'Боковик', 'min-score': 'Слабый сигнал', 'конфликт': 'Конфликт стратегий',
      'обороты': 'Низкий оборот', 'фильтр-тренд': 'Цена ниже средней', RVOL: 'Низкий относительный объём'};
    var nextFilters = Object.assign({}, filters, {'боковик-тренд': 'Запрет стратегии в боковике',
      'режим': 'Повышенный порог в боковике'});
    var verified = data.decisionOutcomes;
    $('rejectedPolicyDecisionOutcomes').hidden = !verified;
    if (verified) {
      var summary = page?.summary || verified;
      var counts = summary.counts;
      $('rejectedPolicyVerdict').textContent = page?.total === 0 ? 'По выбранным условиям нет сигналов.'
        : counts.missed_gain + counts.avoided_loss + counts.flat === 0
        ? 'После снятия одного фильтра модельных закрытий не было.'
        : 'Модельная прибыль — ' + portfolioMoney.format(summary.gainRub) + ' (' + counts.missed_gain +
          '). Модельный убыток — ' + portfolioMoney.format(summary.lossRub) + ' (' + counts.avoided_loss + ').';
      $('rejectedPolicyEvidence').textContent = page?.total === 0 ? '' : 'Другой фильтр остановил бы ' + counts.other_block +
        ' входов. Без повтора — ' + counts.replay_unknown + ', без исполнения по лимиту или объёму — ' +
        counts.no_fill + ', без подтверждённого исхода по стакану — ' + counts.execution_unknown +
        ', в ноль после расходов — ' + counts.flat + '.';
      var states = {missed_gain: 'Модельный вход с прибылью', avoided_loss: 'Модельный вход с убытком',
        flat: 'В ноль после расходов', no_fill: 'Заявка не исполнилась бы', execution_unknown: 'Исход по стакану неизвестен',
        other_block: 'Другой фильтр', replay_unknown: 'Повтор не подтверждён'};
      var reasons = {ask_above_limit: 'цена продавца выше лимита', below_minimum: 'объём ниже минимума',
        entry_book_unavailable: 'нет стакана на вход', exit_book_unavailable: 'нет стакана на выход',
        exit_depth_insufficient: 'недостаточно объёма на выход'};
      var decisionRows = $('rejectedPolicyDecisionRows');
      rejectedPolicyOptions($('rejectedPolicyDay'), 'Все дни', page?.days || [], rejectedPolicyDay, function (day) {
        return day.split('-').reverse().join('.');
      });
      rejectedPolicyOptions($('rejectedPolicyTicker'), 'Все акции', page?.tickers || [], rejectedPolicyTicker, function (ticker) {
        return ticker;
      });
      rejectedPolicyOffset = page?.offset || 0;
      var count = $('rejectedPolicyDecisionCount');
      count.textContent = page?.total ? (page.offset + 1) + '–' + (page.offset + verified.decisions.length) +
        ' из ' + page.total : 'Нет записей.';
      $('rejectedPolicyPagination').hidden = !page || page.total <= page.limit;
      var previous = $('rejectedPolicyPrev');
      previous.disabled = !page || page.offset === 0;
      previous.dataset.offset = previous.disabled ? 0 : page.offset - page.limit;
      var next = $('rejectedPolicyNext');
      next.disabled = !page || page.offset + page.limit >= page.total;
      next.dataset.offset = next.disabled ? 0 : page.offset + page.limit;
      var bookModels = verified.decisions.some(function (item) { return item.bookModel; });
      $('rejectedPolicyBookModelHeading').hidden = !bookModels;
      decisionRows.replaceChildren();
      verified.decisions.forEach(function (item) {
        var row = decisionRows.insertRow();
        var statusText = states[item.status];
        if (item.reason) statusText += ' · ' + (reasons[item.reason] || nextFilters[item.reason] || item.reason);
        if (item.partialExit) statusText += ' · ' + partialExitText(item.partialExit);
        var cells = [simTime(item.at), item.ticker, filters[item.filter], statusText,
          item.shares || '—', typeof item.netRub === 'number' ? portfolioMoney.format(item.netRub) : '—'];
        if (bookModels) {
          var model = item.bookModel;
          var modelText = '—';
          if (model?.status === 'closed') {
            modelText = portfolioMoney.format(model.netRub) + ' · ' + model.shares + ' шт.';
          } else if (model?.partialExit) {
            modelText = partialExitText(model.partialExit);
          } else if (model) {
            modelText = reasons[model.reason] || model.reason;
          }
          cells.push(modelText);
        }
        cells.forEach(function (value, i) {
          var cell = row.insertCell();
          if (i >= 4) cell.className = 'text-end';
          cell.textContent = value;
          if (i === 2 && item.originalReason) {
            var reason = document.createElement('span');
            reason.className = 'd-block text-body-secondary';
            reason.textContent = item.originalReason;
            cell.appendChild(reason);
          }
        });
      });
    }
    var outcomes = Array.isArray(data.filters) ? data.filters : [];
    var filterRows = $('rejectedPolicyFilterRows');
    filterRows.replaceChildren();
    $('rejectedPolicyFilters').hidden = outcomes.length === 0;
    outcomes.forEach(function (item) {
      var row = filterRows.insertRow();
      var hasClosures = item.positive + item.negative + item.flat > 0;
      var cells = [filters[item.filter], item.observations, [item.positive, item.negative, item.flat].join(' · '),
        hasClosures ? portfolioMoney.format(item.gainRub) : '—', hasClosures ? portfolioMoney.format(-item.lossRub || 0) : '—',
        item.noEntry, item.unresolved];
      cells.forEach(function (value, i) {
        var cell = row.insertCell();
        if (i) cell.className = 'text-end';
        cell.textContent = value;
      });
    });
    var costs = data.sampledCostComparison;
    $('rejectedPolicyCosts').hidden = !costs;
    var costRows = $('rejectedPolicyCostRows');
    costRows.replaceChildren();
    if (costs) {
      $('rejectedPolicyCostSample').textContent = costs.fromDateMSK + ' — ' + costs.throughDateMSK + ' · ' +
        costs.quotePairs + ' пар стаканов · адаптивный размер. Диагностика отклонённых сигналов без остальных проверок входа.';
      var costNames = {observed: 'Обычные', double_fee_and_slippage: 'Удвоенные комиссия и проскальзывание'};
      costs.scenarios.forEach(function (scenario) {
        var row = costRows.insertRow();
        var partial = scenario.partialExits;
        var partialText = '—';
        if (partial) {
          partialText = partial.positions ? portfolioMoney.format(partial.netRub) + ' · ' +
            partial.positions + ' поз. · ' + partial.shares + ' шт.' : 'Продаж не было';
        }
        var cells = [costNames[scenario.mode], scenario.closed + ' из ' + scenario.entries,
          portfolioMoney.format(scenario.realizedNetRub), partialText,
          scenario.netRub === null ? 'Есть незакрытые позиции' : portfolioMoney.format(scenario.netRub),
          portfolioSeconds.format(scenario.drawdownPct) + '%'];
        cells.forEach(function (value, i) {
          var cell = row.insertCell();
          if (i) cell.className = 'text-end';
          cell.textContent = value;
        });
      });
    }
    var coverage = data.decisionReplayCoverage;
    var coverageNote = $('rejectedPolicyCoverage');
    coverageNote.hidden = !coverage || !!verified;
    if (coverage && !verified) {
      coverageNote.textContent = 'После снятия одного фильтра: сигнал на покупку в ' + coverage.buyDecisions +
        ' случаях, повторный отказ в ' + coverage.otherBlocks + '. Без подтверждённого повтора ' +
        coverage.unverified + '. Используем предложения, воспроизведённые в том же цикле.';
    }
    var replay = data.sidewaysReplay;
    var replayNote = $('rejectedPolicyReplay');
    replayNote.hidden = !replay;
    if (replay) {
      var breakdown = Object.entries(replay.excludedByNextFilter || {}).map(function (entry) {
        return (nextFilters[entry[0]] || entry[0]) + ' · ' + entry[1];
      });
      replayNote.textContent = 'При повторе сняли запрет покупки в боковике. Другие условия всё равно остановили ' +
        replay.excluded + ' из ' + replay.observations + ' входов.' +
        (breakdown.length ? ' ' + breakdown.join(', ') + '. Эти входы исключены из подбора послабления.' : '');
    }
    var candidate = $('rejectedPolicyCandidate');
    candidate.hidden = !rule;
    var vetoNames = {'hard-sideways': 'Запрет покупок в боковике', 'range-score': 'Повышенный порог в боковике',
      'min-score': 'Минимальная сила сигнала', 'pilot-score': 'Порог силы пилотного входа'};
    candidate.textContent = rule ? 'Проверяем фильтр «' + (vetoNames[rule.veto] || filters[rule.filter]) + '». ' +
      (rule.minimumScore === null ? 'Все сигналы этого фильтра.' : 'Сила сигнала от ' + rule.minimumScore.replace('.', ',') + '.') : '';

    var sizes = {ordinary: 'Обычный', adaptive: 'Адаптивный', fixed_2_percent: 'Постоянные 2%'};
    var table = $('rejectedPolicyModes');
    table.replaceChildren();
    $('rejectedPolicyComparison').hidden = modes.length === 0;
    modes.forEach(function (mode) {
      var row = table.insertRow();
      var cells = [sizes[mode.mode], mode.closed + ' из ' + mode.entries,
        mode.netRub === null ? 'Исход неизвестен' : portfolioMoney.format(mode.netRub),
        unverified > 0 ? 'Не подтверждена' : portfolioSeconds.format(mode.drawdownPct) + '%'];
      cells.forEach(function (value, i) {
        var cell = row.insertCell();
        if (i) cell.className = 'text-end';
        cell.textContent = value;
      });
    });
  }

  function loadRejectedPolicy() {
    var request = ++rejectedPolicyRequest;
    var params = new URLSearchParams();
    if (rejectedPolicyDay) params.set('day', rejectedPolicyDay);
    if (rejectedPolicyTicker) params.set('ticker', rejectedPolicyTicker);
    if (rejectedPolicyOffset) params.set('offset', rejectedPolicyOffset);
    fetch('/api/tune/rejected-policy?' + params.toString(), {cache: 'no-store', signal: AbortSignal.timeout(5000)})
      .then(function (r) { if (!r.ok) throw new Error('rejection portfolio unavailable'); return r.json(); })
      .then(function (data) {
        if (data.schema !== 'sandbox-rejected-policy-view-v1' || data.readOnly !== true || data.executionAuthorized !== false) {
          throw new Error('invalid rejection portfolio');
        }
        if (request === rejectedPolicyRequest) renderRejectedPolicy(data);
      })
      .catch(function () { if (request === rejectedPolicyRequest) renderRejectedPolicy({}); });
  }

  function selectRejectedDecisions(day, ticker, offset) {
    rejectedPolicyDay = day;
    rejectedPolicyTicker = ticker;
    rejectedPolicyOffset = offset;
    rejectedPolicyVersion = '';
    $('rejectedPolicyDecisionRows').replaceChildren();
    $('rejectedPolicyDecisionCount').textContent = 'Загружаем сигналы.';
    $('rejectedPolicyVerdict').textContent = '';
    $('rejectedPolicyEvidence').textContent = '';
    $('rejectedPolicyPrev').disabled = true;
    $('rejectedPolicyNext').disabled = true;
    loadRejectedPolicy();
  }

  var tuneStateRequest = 0;
  function loadState() {
    var request = ++tuneStateRequest;
    loadPortfolioProfile();
    loadRejectedPolicy();
    fetch('/api/tune/state', { cache: 'no-store', signal: AbortSignal.timeout(8000) })
      .then(function (r) { if (!r.ok) throw new Error("state API unavailable"); return r.json(); })
      .then(function (state) { if (request === tuneStateRequest) renderState(state); })
      .catch(function () {
        if (request !== tuneStateRequest) return;
        renderFinancialIntake({});
        $('profileVersion').textContent = 'недоступна'; $('modeNote').textContent = 'Таблица автонастройки недоступна.'; $('modeBadge').textContent = 'API недоступен'; simUnavailable('Результат симуляции неизвестен: нет связи с API.'); $('canaryLine').textContent = 'нет связи'; $('canaryNote').textContent = 'Текущее состояние кандидата неизвестно. Дождитесь восстановления API.'; var line=$('policyReviewLine');if(line)line.textContent='Состояние исследовательских предложений недоступно.';var evidence=$('banditEvidenceLine');if(evidence)evidence.textContent='Источник статистики обучения недоступен.';var hold=$('policyEntryHold');if(hold){hold.hidden=false;$('policyEntryReason').textContent='Статус безопасности недоступен. Дождитесь восстановления связи.';}document.querySelectorAll('.btn-mode[data-mode="apply"]').forEach(function(b){b.disabled=true;});
      });
  }

  function fmtRub(v) {
    if (v === undefined || v === null || isNaN(v)) return '—';
    return (v >= 0 ? '+' : '') + Math.round(v).toLocaleString('ru-RU') + ' ₽';
  }
  function fmtNum(v, d) {
    if (v === undefined || v === null || isNaN(v)) return '—';
    return Number(v).toFixed(d === undefined ? 2 : d);
  }

  var financialRubles = new Intl.NumberFormat('ru-RU', {
    style: 'currency', currency: 'RUB', minimumFractionDigits: 2, maximumFractionDigits: 4
  });

  function renderFinancialIntake(st) {
    var view = st.financialIntake;
    var metrics = st.rolling || {};
    $('sustainLine').textContent = 'Финансовый расчёт недоступен';
    $('sustainMetrics').textContent = '';
    $('sustainReason').textContent = st.sustain?.reason || '';
    $('financialIntakeSummary').textContent = '';
    $('financialIntakeIssues').textContent = '';
    if (!view) return;
    if (view.status === 'history_unavailable') {
      $('financialIntakeIssues').textContent = 'История выбранного счёта недоступна.';
      return;
    }

    var issues = [];
    if (view.excluded > 0) issues.push('Исключено ' + view.excluded + ' · ' + (view.exclusionReasons || []).join(' · '));
    if (view.outsideLedger > 0) issues.push('Подтверждено вне финансового журнала · ' + view.outsideLedger);
    if (view.unmatchedInLedger > 0) issues.push('Расхождения журнала с историей счёта · ' + view.unmatchedInLedger);
    $('financialIntakeIssues').textContent = issues.join('. ');
    var summary = 'История счёта · ' + view.historyRecords + ' · учтено в журнале ' + view.countedInLedger;
    if (view.status !== 'verified') {
      $('sustainLine').textContent = 'Финансовый журнал требует сверки';
      $('financialIntakeSummary').textContent = summary;
      return;
    }

    $('financialIntakeSummary').textContent = summary + '. Дней с учтёнными закрытиями · ' + view.observedDays + ' из ' + view.requiredDays;
    $('sustainLine').textContent = metrics.N ? 'Результат по принятым сделкам' : 'В финансовом расчёте пока нет сделок';
    if (metrics.N) {
      $('sustainMetrics').textContent = 'Сделок ' + metrics.N + ' · чистый итог ' + financialRubles.format(metrics.PnL) +
        ' · PF ' + fmtNum(metrics.PF) + ' · прибыльных ' + Math.round(100 * metrics.Wins / metrics.N) + '% · Sharpe ' + fmtNum(metrics.Sharpe) +
        ' · просадка ' + financialRubles.format(metrics.MaxDD || 0) + ' · Rср ' + fmtNum(st.avgR);
    }
  }
  function simTime(value) {
    var at = new Date(value);
    return isNaN(at.getTime()) ? '—' : at.toLocaleString('ru-RU', { timeZone: 'Europe/Moscow', dateStyle: 'short', timeStyle: 'short' });
  }
  function esc(s) {
    return String(s === undefined || s === null ? '' : s)
      .replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
  }

  function renderState(st) {
    // Режим и бейдж
    var modeNames = { off: 'выключена', observe: 'наблюдение', apply: 'предложения' };
    $('modeBadge').textContent = modeNames[st.mode] || st.mode;
    document.querySelectorAll('.btn-mode').forEach(function (b) {
      b.disabled = b.dataset.mode === 'apply' && !!(st.entryBlocked || (st.sustain && st.sustain.degraded));
      b.title = b.disabled ? 'После ухудшения результатов нужна независимая повторная проверка стратегии.' : '';
      b.setAttribute('aria-pressed', String(b.dataset.mode === st.mode));
      b.classList.remove('btn-success', 'btn-warning', 'btn-secondary', 'active');
      if (b.dataset.mode === st.mode) {
        b.classList.add('active');
        b.classList.add(st.mode === 'apply' ? 'btn-success' : (st.mode === 'observe' ? 'btn-warning' : 'btn-secondary'));
      }
    });
    var profile=st.executionProfile;
    $('profileVersion').textContent = 'v' + st.version + (profile && profile.id ? ' · ID '+profile.id.slice(0,12) : '') + (st.available ? '' : ' (провайдер не подключён — режим только с диска)');
    var notes = {
      off: 'Сбор предложений выключен.',
      observe: 'Собирает статистику по закрытым сделкам.',
      apply: 'Сохраняет предложения для независимой проверки.'
    };
    $('modeNote').textContent = notes[st.mode] || '—';
    if(profile && profile.bases){var b=profile.bases;$('modeNote').textContent+=' Пороги входа · оценка '+fmtNum(b.MinScore)+' · относительный объём '+fmtNum(b.RVOLMin)+' · оборот '+fmtNum(b.MinTurnover,0)+' ₽/мин.';}
    var evidenceLine=$('banditEvidenceLine'), evidence=st.banditEvidence;
    if(evidenceLine){
      if(st.banditEvidenceUnavailable)evidenceLine.textContent=st.banditEvidenceUnavailable;
      else if(!evidence)evidenceLine.textContent='Источник статистики обучения ещё не проверен.';
      else if(evidence.status!=='diagnostic_only')evidenceLine.textContent='Статистика не допущена: требуется сверка финансового журнала и checkpoint.';
      else {
        var excluded=Object.keys(evidence.excluded||{}).reduce(function(n,k){return n+evidence.excluded[k];},0);
        evidenceLine.textContent='Контекстная статистика: '+evidence.eligible+' уникальных сделок с исходным решением; исключено из обучения '+excluded+
          '. Net '+fmtRub(evidence.netPnL)+', комиссии '+fmtRub(evidence.recordedCommission)+
          ', до комиссии '+fmtRub(evidence.beforeCommissionPnL)+'. SHA256 '+(evidence.ledgerSHA256||'').slice(0,12)+
          '. Финансовые результаты исключённых записей сохраняются отдельно. Спред и проскальзывание остаются в ценах исполнения. Диагностика не подтверждает независимость наблюдений или торговое преимущество.';
      }
    }
    var hold=$('policyEntryHold');
    if(hold){hold.hidden=!st.entryBlocked;$('policyEntryReason').textContent=st.entryBlockReason||'';}

    var review=st.policyReview;
    var policyLine=$('policyReviewLine');
    if(policyLine){
      if (review && review.source === 'optimizer-report' && review.id && !review.error) {
        policyLine.textContent = 'Сохранён результат подбора ' + review.id + '. Допуск к независимой проверке указан в отчёте подбора.';
      } else if (review && review.source === 'optimizer-archive' && review.id && !review.error) {
        policyLine.textContent = 'Сохранена исследовательская версия ' + review.id + '.';
      } else {
        policyLine.textContent = review
          ? ((review.error ? 'Ошибка сохранения: '+review.error : review.reason || 'Нужна независимая проверка')+(review.id ? ' · ID '+review.id.slice(0,12) : ''))
          : 'Для смены торгового профиля нужна независимая проверка.';
      }
    }


    renderFinancialIntake(st);
    // Diagnostic historical results; observed days are not a certified calendar.
    var sim = st.sim;
    if (sim && sim.error) {
      simUnavailable('Результат симуляции недоступен: ' + sim.error + '. Предыдущий отчёт не подставляется.');
    } else if (sim) {
      var sl = $('simLine');
      sl.classList.remove('text-danger');
      sl.classList.add('theme-muted');
      sl.style.display = '';
      var pf = sim.pfState === 'no_losses' ? 'нет убыточных сделок' :
        (sim.pfState === 'no_closed_trades' ? 'нет закрытых сделок' :
        (sim.pfState === 'no_nonzero_outcomes' ? 'нет ненулевых результатов' : fmtNum(sim.pf)));
      var scope = sim.window && sim.window.evaluation || sim.evaluation && sim.evaluation.Window;
      sl.innerHTML = 'Историческая симуляция · ' + esc((sim.from || '?').slice(0, 10)) + '…' + esc((sim.to || '?').slice(0, 10)) +
        (scope ? ' · период оценки: ' + esc(simTime(scope.From)) + ' — ' + esc(simTime(scope.Until)) + ' МСК' : '') +
        (sim.window ? ' · запрошено полных календарных дней: ' + sim.window.requestedDays : '') +
        ' · ' + (sim.days || 0) + ' наблюдаемых дней · закрытых сделок ' + (sim.trades || 0) +
        (sim.evaluation ? ' · прогрев: ' + sim.evaluation.WarmupRows + ' баров, исключён из оценки' : '') +
        ' · P/L закрытых <b>' + fmtRub(sim.pnl) + '</b> · PF ' + pf +
        ' · win ' + Math.round(sim.win || 0) + '%' +
        (sim.accounting ? ' · капитал ' + fmtRub(sim.finalCapital) + ' из ' + fmtRub(sim.initialCapital) +
          ' · результат всего капитала ' + fmtNum(sim.equityReturnPct) + '%' +
          ' · P/L открытых с переоценкой ' + fmtRub(sim.accounting.OpenMarkedNetPnL) +
          ' · комиссии ' + fmtRub(sim.accounting.PaidCommission) +
          ' · сделок без полного контекста ' + (sim.contextMissing || 0) : ' · прежний формат отчёта, нужна повторная проверка расчётов') +
        (sim.windowsN ? ' · окон по 20 наблюдаемым дням: ' + sim.windowsN + ', положительных ' + Math.round(sim.okPct || 0) + '%' +
          ', медиана ' + fmtRub(sim.median || 0) + ', худшее ' + fmtRub(sim.worstPnl || 0) : '') +
        (sim.publicationId ? ' · отчёт ' + esc(sim.publicationId.slice(0, 12)) : '') +
        (sim.publicationState === 'legacy_unattested' ? ' · прежний набор файлов без подтверждения целостности' : '') +
        ' · Диагностика; независимая проверка вне настройки не подтверждена.';
    } else {
      $('simLine').style.display = 'none';
    }

    // Diagnostic observation is distinct from a release to trading.
    var c = st.candidate;
    var line = $('canaryLine');
    if (c && c.status === 'shadow') {
      line.textContent = 'диагностическое наблюдение · дней с исходами ' + (c.days || []).length +
        ', требуется завершённых ' + (st.shadowDays || 1) +
        ' · min-score +' + fmtNum(c.minScoreAdd) + ', rvol +' + fmtNum(c.rvolAdd) + ', обороты ×' + fmtNum(c.turnMult);
      $('canaryNote').textContent = 'С ' + (c.started || '').slice(0, 10) + '. Оценка подмножества сделок. Автоприменения нет.';
    } else if (c && c.status === 'review_required') {
      line.textContent = 'требуется независимая проверка';
      $('canaryNote').textContent = c.reason || 'Диагностическое сравнение завершено. Торговый профиль не изменён.';
    } else if (c && c.status === 'applied') {
      line.textContent = 'применение в прежней версии';
      $('canaryNote').textContent = 'Сохранённый статус не подтверждает независимую проверку. Требуется проверка происхождения профиля.';
    } else if (c && c.status === 'rejected') {
      line.textContent = 'кандидат отклонён';
      $('canaryNote').textContent = c.reason || 'Диагностическое сравнение не пройдено. Торговый профиль не изменён.';
    } else {
      line.textContent = 'нет кандидата';
      $('canaryNote').textContent = 'Ночной подбор создаёт исследовательский кандидат. Положительная оценка не разрешает автоматическое применение.';
    }

    // Статусы таблицы «Инструменты»: свежесть обогащения, версия таблицы политик.
    var enr = st.enriched;
    var eSt = $('toolStEnrich');
    if (eSt) eSt.textContent = enr && enr.error ? ('ошибка архива: ' + enr.error) : ((enr && enr.files) ? ('архив: ' + enr.files + ' файлов, ' + enr.trades + ' сделок · SHA256 ' + (enr.sha256 || '').slice(0, 12)) : 'не запускалось');
    var rb = $('toolStRollback');
    if (rb) rb.textContent = 'текущая версия таблицы политик: v' + st.version + ', режим ' + (st.mode || '—');
    renderPolicies(st);
    renderStockTune(st);
    loadJournal();
  }

  // ── Таблица политик ──
  // gateDesc — человекочитаемая сводка добавок расширенной лестницы гейтов
  // (--tune-gates, 05.10.2026); пустая строка — гейты не ужесточались.
  function gateDesc(g, activeOnly) {
    if (!g) return '';
    var parts = [];
    function add(txt) { parts.push(txt); }
    if (g.MinScoreAdd > 0) add('min-score +' + fmtGate(g.MinScoreAdd));
    if (g.RVOLAdd > 0) add('RVOL +' + fmtGate(g.RVOLAdd));
    if (g.TurnMult > 1) add('оборот ×' + fmtGate(g.TurnMult));
    if (g.CompositeGateSub > 0) add('композит-гейт −' + fmtGate(g.CompositeGateSub));
    if (g.ConflictSub > 0) add('конфликт −' + fmtGate(g.ConflictSub));
    if (g.BreadthAdd > 0) add('охват +' + fmtGate(g.BreadthAdd));
    if (g.MaxVolSub > 0) add('max-vol −' + fmtGate(g.MaxVolSub));
    if (g.PeakSub > 0) add('пик −' + fmtGate(g.PeakSub));
    if (g.KnifeSub > 0) add('нож −' + fmtGate(g.KnifeSub));
    if (g.MinPriceMult > 1) add('мин.цена ×' + fmtGate(g.MinPriceMult));
    if (g.NoEntryAdd > 0) add('без-входов +' + g.NoEntryAdd + 'м');
    if (g.EntriesDaySub > 0) add('входов/день −' + g.EntriesDaySub);
    if (g.CooldownMult > 1) add('кулдаун ×' + fmtGate(g.CooldownMult));
    if (g.WeakRvolAdd > 0) add('rvol-слаб +' + fmtGate(g.WeakRvolAdd));
    if (g.WeakCompAdd > 0) add('комп-слаб +' + fmtGate(g.WeakCompAdd));
    if (g.AIMinCompAdd > 0) add('ИИ-композит +' + fmtGate(g.AIMinCompAdd));
    if (g.AIMinRvolAdd > 0) add('ИИ-rvol +' + fmtGate(g.AIMinRvolAdd));
    if (g.AIMaxVolSub > 0) add('ИИ-max-vol −' + fmtGate(g.AIMaxVolSub));
    if (g.AIConfirmAdd > 0) add('ИИ-серия +' + g.AIConfirmAdd);
    if (g.AIGateVetoSub > 0) add('ИИ-вето −' + g.AIGateVetoSub);
    if (!activeOnly && g.StopVetoAdd > 0) add('стоп-вето: устаревшее, не применяется');
    return parts.join('; ');
  }

  function fmtGate(value) {
    return Number(value).toLocaleString('ru-RU', {maximumSignificantDigits:12});
  }

  function policyRow(key, p, level) {
    var rawGates=p && (p.gates || p.Gates);
    var gates=gateDesc(rawGates);
    var forbidden=!!(p && (p.forbidden || (rawGates && rawGates.Forbidden)));
    var tight = (p && (forbidden || p.minScoreSteps > 0 || p.rvolSteps > 0 || p.turnSteps > 0 || gateDesc(rawGates, true)));
    var cls = tight ? 'table-warning' : '';
    var changed = p && p.lastChange ? p.lastChange.slice(0, 16).replace('T', ' ') : '—';
    var win = p && p.n ? Math.round(100 * (p.wins || 0) / p.n) + '%' : '—';
    return '<tr class="' + cls + '">' +
      '<td class="font-monospace small">' + esc(key) + '</td>' +
      '<td class="small">' + level + '</td>' +
      '<td>' + (p.minScoreSteps ? '+' + fmtNum(p.minScoreSteps * 0.05) : '<span class="theme-muted">0</span>') + '</td>' +
      '<td>' + (p.rvolSteps ? '+' + fmtNum(p.rvolSteps * 0.1) : '<span class="theme-muted">0</span>') + '</td>' +
      '<td>' + (p.turnSteps ? '×' + fmtNum(Math.min(4,Math.pow(1.5, p.turnSteps))) : '<span class="theme-muted">×1</span>') + '</td>' +
      '<td class="small">' + (gates ? esc(gates) : '<span class="theme-muted">—</span>') + '</td>' +
      '<td>' + (forbidden ? '<span class="badge text-bg-danger">запрет</span>' : '<span class="theme-muted">—</span>') + '</td>' +
      '<td>' + (p.n || '—') + '</td><td>' + win + '</td>' +
      '<td>' + (p.n ? fmtRub(p.pnl) : '—') + '</td>' +
      '<td class="small theme-muted">' + changed + '</td></tr>';
  }

  function renderPolicies(st) {
    var body = $('policyBody');
    var rows = [];
    if (st.global) rows.push(policyRow('глобально (контур 2)', st.global, 'глобальная линия'));
    (st.cells || []).forEach(function (r) { rows.push(policyRow(r.key, r.policy, 'ячейка')); });
    (st.axes || []).forEach(function (r) { rows.push(policyRow(r.key, r.policy, 'ось')); });
    if (!rows.length) {
      body.innerHTML = '<tr><td colspan="11" class="text-center theme-muted py-3">Движок использует базовые настройки</td></tr>';
      return;
    }
    body.innerHTML = rows.join('');
  }

  // ── Индивидуальная настройка бумаг (stock-tune) ──
  function renderStockTune(st) {
    var body = $('stockTuneBody');
    if (!body) return;
    var list = st.stockTune || [];
    if(st.stockTuneError){body.innerHTML='<tr><td colspan="7" class="text-danger">'+esc(st.stockTuneError)+'</td></tr>';return;}
    if (!list.length) {
      body.innerHTML = '<tr><td colspan="7" class="text-center theme-muted py-3">Пока нет результатов подбора по акциям</td></tr>';
      return;
    }
    body.innerHTML = list.map(function (r) {
      var ms = r.minScoreSteps ? '+' + (r.minScoreSteps * 0.05).toFixed(2) : '—';
      var rv = r.rvolSteps ? '+' + (r.rvolSteps * 0.10).toFixed(2) : '—';
      var cg = r.compGateSteps ? '−' + (r.compGateSteps * 0.05).toFixed(2) : '—';
      var diagnostic = r.diagnostic;
      var labels = diagnostic && diagnostic.Windows ? diagnostic.Windows.map(function (w) {
        return fmtNum(w.Baseline.Mean, 2) + '% → ' + fmtNum(w.Selected.Mean, 2) + '%';
      }).join(' · ') : 'нет проверяемой диагностики';
      var counts = diagnostic && diagnostic.Windows ? diagnostic.Windows.map(function (w) {
        return w.Baseline.N + '/' + w.Selected.N;
      }).join(' · ') : '—';
      var scope = r.measurementScope ? 'Гипотеза development; ' + (diagnostic ? diagnostic.Status : 'проверка не проведена') : 'Архивная гипотеза; независимый допуск отсутствует';
      if (r.portfolioAttempt) scope += ' · портфельное сравнение сохранено, допуска нет';
      return '<tr><td><b>' + esc(r.ticker) + '</b>' + (r.forbid ? ' <span class="badge text-bg-secondary">NO_TRADE?</span>' : '') + '<div class="small theme-muted">' + esc(scope) + '</div></td><td>' + esc(r.character || '—') + '</td>' +
        '<td>' + ms + '</td><td>' + rv + '</td><td>' + cg + '</td>' +
        '<td>' + esc(labels) + '</td><td>' + esc(counts) + '</td></tr>';
    }).join('');
  }

  // ── Журнал ──
  function loadJournal() {
    fetch('/api/tune/journal?limit=50', { cache: 'no-store' })
      .then(function (r) { return r.json(); })
      .then(function (j) {
        var body = $('journalBody');
        var list = j.journal || [];
        if (!list.length) {
          body.innerHTML = '<tr><td colspan="6" class="text-center theme-muted py-3">журнал пуст — изменений ещё не было</td></tr>';
          return;
        }
        body.innerHTML = list.map(function (e) {
          var badge = e.status === 'applied' ? 'text-bg-success' :
            (e.status === 'proposed' ? 'text-bg-secondary' :
              (e.status === 'rolled-back' ? 'text-bg-danger' : 'text-bg-info'));
          var oldNew = (e.old || e.new) ? (fmtNum(e.old) + ' → ' + fmtNum(e.new)) : '—';
          return '<tr><td class="small">' + esc((e.ts || '').slice(0, 19).replace('T', ' ')) + '</td>' +
            '<td><span class="badge ' + badge + '">' + esc(e.status || '') + '</span></td>' +
            '<td class="small">' + esc(e.param || '') + '</td>' +
            '<td class="font-monospace small">' + esc(e.cell || '') + '</td>' +
            '<td class="small">' + oldNew + '</td>' +
            '<td class="small text-wrap" style="max-width:420px">' + esc(e.reason || '') + '</td></tr>';
        }).join('');
      });
  }

  // confirmBtn — подтверждение опасного действия БЕЗ window.confirm: браузер
  // после «запретить этой странице дополнительные диалоги» возвращает false из
  // confirm() молча, и кнопки (Закрепить/Запустить/Отменить) перестают работать.
  // Первое нажатие ставит кнопку в режим «Подтвердить?», второе (в течение 5 с) —
  // выполняет. Подписка — ровно одна на кнопку (метка confirmBound): вызов
  // confirmBtn внутри внешнего addEventListener плодил по слушателю на каждый
  // клик, первый клик «пропадал» (слушатель, добавленный во время обработки
  // события, этим событием не вызывается), и фаза армирования съезжала.
  function confirmBtn(btn, fn) {
    if (!btn) return;
    if (btn.dataset.confirmBound) return; // повторная подписка на ту же кнопку запрещена
    btn.dataset.confirmBound = '1';
    btn.addEventListener('click', function (ev) {
      if (ev.__confirmHandled) return; // защита от повторных подписок
      if (btn.dataset.armed) {
        ev.__confirmHandled = true;
        btn.dataset.armed = '';
        btn.textContent = btn.dataset.label || btn.textContent;
        fn();
        return;
      }
      ev.__confirmHandled = true;
      btn.dataset.armed = '1';
      btn.dataset.label = btn.textContent;
      btn.textContent = 'Подтвердить?';
      setTimeout(function () {
        if (btn.dataset.armed) {
          btn.dataset.armed = '';
          btn.textContent = btn.dataset.label;
        }
      }, 5000);
    });
  }
  // applyBtnFlash — итог операции прямо на кнопке: баннер вверху страницы и
  // мелкая подпись легко пропускаются, взгляд остаётся на кнопке. На 4 с
  // кнопка показывает итог, затем возвращает исходную подпись. Случай «база
  // не менялась» (лучший конфиг не сильнее текущей) — отдельная подпись:
  // это штатный итог, а не сбой.
  function applyBtnFlash(btn, ok, msg) {
    if (!btn) return;
    var label = btn.dataset.label || btn.textContent;
    var txt;
    if (!ok) {
      txt = '✗ ' + String(msg || 'ошибка').slice(0, 60);
    } else if (msg && msg.indexOf('не менялась') >= 0) {
      txt = '✓ Без изменений (не сильнее базы)';
    } else {
      txt = '✓ ' + label;
    }
    btn.textContent = txt;
    btn.disabled = true;
    setTimeout(function () {
      btn.textContent = label;
      btn.disabled = false;
    }, 4000);
  }
  // showNote — вывод результата/ошибки прямо на страницу (alert тоже глушится).
  // Повторяем результат в общем статусе, сохраняя позицию прокрутки.
  function showNote(id, text, isErr) {
    var el = $(id.charAt(0) === '#' ? id.slice(1) : id);
    if (el) {
      el.textContent = text;
      el.style.overflowWrap = 'anywhere';
      el.style.color = isErr ? 'var(--bs-danger)' : '';
      if (el.id === 'toolOutput') {
        el.style.display = 'block';
        var det = el.closest('details');
        if (det) det.open = true;
      }
    }
    var flash = $('tuneFlash');
    if (flash) {
      flash.textContent = text;
      flash.style.overflowWrap = 'anywhere';
      flash.className = 'alert py-2 small mb-3 ' + (isErr ? 'alert-danger' : 'alert-success');
      flash.style.display = 'block';
    }
  }

  // ── Кнопки-инструменты ──
  // setToolStatus — статус в таблице «Инструменты» (колонка «Статус»).
  function setToolStatus(id, text, cls) {
    var el = $(id);
    if (!el) return;
    el.textContent = text;
    el.className = 'small ' + (cls || '');
  }
  function toolTime(d) {
    return ('0' + d.getHours()).slice(-2) + ':' + ('0' + d.getMinutes()).slice(-2);
  }
  // runTool(url, statusId, done) — POST + вывод отчёта в свёрнутый блок под
  // таблицей; statusId — ячейка «Статус / последний результат» в таблице.
  function runTool(url, statusId, done) {
    var out = $('toolOutput');
    if (out) {
      var det = out.closest('details');
      if (det) det.open = true;
      out.style.display = 'block';
      out.textContent = 'выполняется…';
    }
    var started = new Date();
    if (statusId) setToolStatus(statusId, 'выполняется…', 'text-warning');
    fetch(url, { method: 'POST' })
      .then(function (r) {
        return r.text().then(function(text){
          var result;
          try { result=JSON.parse(text); } catch(e) { throw new Error(text||('HTTP '+r.status)); }
          if(!r.ok)throw new Error(result.error||result.message||('HTTP '+r.status));
          if(!result||result.error)throw new Error(result&&result.error||'Сервер не подтвердил результат');
          return result;
        });
      })
      .then(function (j) {
        if (out) out.textContent = (j && j.text) ? j.text : JSON.stringify(j, null, 2);
        if (statusId) setToolStatus(statusId, toolTime(started) + ' — готово (подробности в выводе ниже)', 'text-success');
        if (done) done(j);
        loadState();
      })
      .catch(function (err) {
        if (out) out.textContent = 'Ошибка: ' + err.message;
        if (statusId) setToolStatus(statusId, toolTime(started) + ' — ошибка: ' + err.message, 'text-danger');
      });
  }

  function switchMode(mode) {
    fetch('/api/tune/mode', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ mode: mode })
    }).then(function (r) {
      if (!r.ok) return r.text().then(function (t) { throw new Error(t); });
      return r.json();
    }).then(function () { loadState(); })
      .catch(function (err) { showNote('#toolOutput', 'Не удалось переключить режим: ' + err.message, true); });
  }

  function init() {
    $('btnRefresh').addEventListener('click', loadState);
    // Копирование строки флагов для применения конфигурации перебора рестартом.
    var copyBtn = $('btnCopyFlags');
    if (copyBtn) {
      copyBtn.addEventListener('click', function () {
        var flags = copyBtn.dataset.flags || '';
        if (!flags) return;
        var done = function () { applyBtnFlash(copyBtn, true, ''); showNote('#tuneFlash', 'Флаги скопированы: добавьте их к своему запуску и перезапустите программу'); };
        if (navigator.clipboard && navigator.clipboard.writeText) {
          navigator.clipboard.writeText(flags).then(done).catch(function () { window.prompt('Скопируйте флаги:', flags); });
        } else {
          window.prompt('Скопируйте флаги:', flags);
        }
      });
    }
    // confirmBtn регистрируется ОДИН раз на кнопку, без внешнего addEventListener:
    // обёртка добавляла по слушателю на каждый клик, первый клик «пропадал».
    document.querySelectorAll('.btn-mode').forEach(function (b) {
      confirmBtn(b, function () { switchMode(b.dataset.mode); });
    });
    $('btnEnrich').addEventListener('click', function () {
      runTool('/api/tune/enrich', 'toolStEnrich');
    });
    $('btnReport').addEventListener('click', function () {
      runTool('/api/tune/report', 'toolStReport');
    });
    $('btnReplay').addEventListener('click', function () {
      runTool('/api/tune/replay', 'toolStReplay');
    });
    // «Майнинг ячеек» — фоновый поиск прибыльных ячеек контекста (шаг 0 оптимизатора).
    // Прогресс опрашивается как у грида, результат — текст отчёта в toolOutput.
    confirmBtn($('btnMine'), function () {
      var out = $('toolOutput');
      out.style.display = 'block';
      out.textContent = 'майнинг запускается… (минуты: загрузка raw + сбор кандидатов + перебор ячеек)';
      setToolStatus('toolStMine', 'запускается…', 'text-warning');
      fetch('/api/tune/mine', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ days: 30, top: 12, horizon: 30 })
      }).then(function (r) {
        if (!r.ok) return r.text().then(function (t) { throw new Error(t); });
        var polls = 0;
        var timer = setInterval(function () {
          fetch('/api/tune/mine/state', { cache: 'no-store' }).then(function (r) { return r.json(); }).then(function (st) {
            if (st.text) {
              out.textContent = st.text + (st.builtAt ? '\n\n(отчёт от ' + st.builtAt + ')' : '');
              setToolStatus('toolStMine', toolTime(new Date()) + ' — готово (отчёт в выводе ниже)', 'text-success');
            } else if (st.error) {
              out.textContent = 'Ошибка майнинга: ' + st.error;
              setToolStatus('toolStMine', toolTime(new Date()) + ' — ошибка: ' + st.error, 'text-danger');
            } else {
              var ph = 'фаза: ' + (st.phase || '—') + (st.note ? ' — ' + st.note : '');
              out.textContent = ph + '…';
              setToolStatus('toolStMine', ph, 'text-warning');
            }
            if (!st.running) {
              clearInterval(timer);
            }
          }).catch(function () {});
        }, 3000);
      }).catch(function (err) {
        out.textContent = 'Ошибка: ' + err.message;
        setToolStatus('toolStMine', toolTime(new Date()) + ' — ошибка: ' + err.message, 'text-danger');
      });
    });
    // «Подобрать сейчас» — фоновый грид-перебор параметров (эмуляция на live-данных).
    // Регистрация confirmBtn — одна (ниже, у карточки грида), без внешнего
    // addEventListener: двойная регистрация ломала метку кнопки и фазу армирования.
    confirmBtn($('btnNightSweep'), function () {
      runTool('/api/tune/night', 'toolStNight');
    });
    $('btnMeta').addEventListener('click', function () {
      runTool('/api/tune/meta', 'toolStMeta');
    });
    $('btnBranch').addEventListener('click', function () {
      runTool('/api/tune/branchmine', 'toolStBranch');
    });
    confirmBtn($('btnRollback'), function () {
      runTool('/api/tune/rollback', 'toolStRollback');
    });
    // ── Грид-перебор «Подобрать сейчас» ──
    var gridTimer = null;
    // В этом файле нет общего api(): POST с JSON-телом вручную.
    function postJSON(url, body) {
      return fetch(url, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body || {}) })
        .then(function (r) {
          if (!r.ok) return r.text().then(function (t) { throw new Error(t || r.status); });
          return r.json();
        });
    }
    function startGrid() {
      var body = {
        days: parseInt($('gridDays').value, 10) || 30,
        top: parseInt($('gridTop').value, 10) || 20,
        workers: parseInt($('gridWorkers').value, 10) || 0,
        mode: ($('gridMode') && $('gridMode').value) || 'fast'
      };
      postJSON('/api/tune/grid', body)
        .then(function () { pollGrid(); })
        .catch(function (e) { alert('Не запущено: ' + e.message); });
    }
    // ── Таблицы конфигурации: «найдено vs применено» ──
    // CFG_PARAMS — человекочитаемые параметры комбинации (gridCombo); fmt —
    // число знаков | 'bool' | 'pct' | 'hhmm' | 'min5' (бары 5м → минуты).
    var CFG_PARAMS = [
      ['Мин. балл входа (min-score)', 'minScore', 2],
      ['Мин. RVOL', 'rvolMin', 2],
      ['Композит-гейт', 'compGate', 2],
      ['Тренд SMA', 'trendBars', 0],
      ['Рыночная широта (min)', 'breadthMin', 2],
      ['Кап волатильности', 'maxVol', 2],
      ['Страж пика', 'peakPct', 2],
      ['Страж ножа', 'knifePct', 2],
      ['Конфликт-вето', 'contradictThr', 2],
      ['Обороты ленты, ₽/мин', 'minTurnover', 0],
      ['Утренний гейт, мин', 'noEntryFirstMin', 0],
      ['Дедлайн входов', 'lastEntryMinute', 'hhmm'],
      ['Мин. цена бумаги, ₽', 'minEntryPrice', 2],
      ['Моментум-гейт', 'momentumGate', 'bool'],
      ['VWAP-фильтр', 'vwapFilter', 'bool'],
      ['RVOL-композит-гейт', 'rvolCompGate', 'bool'],
      ['Тейк-профит', 'takeProfit', 'bool'],
      ['Трейлинг-стоп', 'trailing', 'bool'],
      ['Мин. стоп', 'minStopPct', 'pct'],
      ['Контроль прибыли', 'manageWinners', 'bool'],
      ['Допуск контроля прибыли', 'manageWinPct', 'pct'],
      ['Каскадный тейк', 'scaleOut', 'bool'],
      ['Первый тейк', 'scaleFirst', 'pct'],
      ['Сползание (grind)', 'grindPct', 'pct'],
      ['Окно сползания, мин', 'grindMins', 0],
      ['Мин. прибыль выхода', 'minExitProfit', 'pct'],
      ['Ранний убыток выхода', 'earlyExitLoss', 'pct'],
      ['Кулдаун после убытка, мин', 'lossCooldown', 'min5'],
      ['Стоп-вето (устаревшее, не применяется)', 'stopVetoComp', 2],
      ['Макс. позиций', 'maxPositions', 0],
      ['Ребаланс', 'rebalance', 'bool'],
      ['Риск на сделку', 'perTradeRisk', 'pct'],
      ['Дневной лимит убытка', 'maxDailyLoss', 'pct'],
      ['Кап позиции', 'maxPosShare', 'pct'],
      ['Панический стоп', 'panicStopPct', 'pct'],
      ['Вол-стоп', 'useVolStop', 'bool'],
      ['Серия убытков (адаптация)', 'advStreak', 0],
      ['Масштаб входа (адаптация)', 'advScale', 2],
      ['Блокировка по WR (адаптация)', 'advBlockWR', 2],
      ['Пробный вход, балл', 'advTrialScore', 2],
      ['ИИ: мин. RVOL', 'aiMinRvol', 2],
      ['ИИ-early: мин. RVOL', 'aiMinRvolEarly', 2],
      ['Стоп ×ATR', 'atrStopK', 2],
      ['Тейк ×ATR', 'atrTakeK', 2],
      ['Трейл ×ATR', 'atrTrailK', 2],
      ['Гейт режима рынка', 'marketRegimeGate', 0],
      ['Противофоновые входы (размер)', 'aiEarlyRelaxSize', 2],
      ['Выход по сильному сигналу', 'exitSignalStrong', 2],
      ['Внутридневка', 'intraday', 'bool']
    ];
    function fmtCfgVal(fmt, v) {
      if (v === undefined || v === null) return '—';
      if (fmt === 'bool') return v ? 'вкл' : 'выкл';
      if (fmt === 'pct') return fmtNum(v * 100, 2) + '%';
      if (fmt === 'hhmm') { var h = Math.floor(v / 60), m = v % 60; return (h < 10 ? '0' : '') + h + ':' + (m < 10 ? '0' : '') + m; }
      if (fmt === 'min5') return v ? (v * 5) + ' мин' : '—';
      return fmtNum(v, fmt);
    }
    // diffCount — число различающихся параметров двух конфигураций (для
    // статуса «отличается в N параметрах»).
    function diffCount(a, b) {
      if (!a || !b) return 0;
      var n = 0;
      CFG_PARAMS.forEach(function (p) {
        var va = a[p[1]], vb = b[p[1]];
        if (va !== vb && !(typeof va === 'number' && typeof vb === 'number' && Math.abs(va - vb) < 1e-9)) n++;
      });
      return n;
    }
    // cfgParamRows — строки сравнения двух конфигураций; различия — жёлтая
    // строка и бейдж «≠», совпадения — серое «=».
    function cfgParamRows(a, b) {
      return CFG_PARAMS.map(function (p) {
        var va = a ? a[p[1]] : undefined, vb = b ? b[p[1]] : undefined;
        var diff = (a && b) && (va !== vb) &&
          !(typeof va === 'number' && typeof vb === 'number' && Math.abs(va - vb) < 1e-9);
        return '<tr' + (diff ? ' class="table-warning"' : '') + '>' +
          '<td class="small">' + esc(p[0]) + '</td>' +
          '<td class="text-end font-monospace small">' + esc(fmtCfgVal(p[2], va)) + '</td>' +
          '<td class="text-end font-monospace small">' + esc(vb !== undefined ? fmtCfgVal(p[2], vb) : '—') + '</td>' +
          '<td class="text-end">' + (diff ? '<span class="badge text-bg-warning">≠</span>' : '<span class="theme-muted small">=</span>') + '</td></tr>';
      }).join('');
    }
    function fmtEta(sec) {
      if (!sec || sec <= 0) return '—';
      if (sec < 90) return Math.round(sec) + ' с';
      if (sec < 5400) return Math.round(sec / 60) + ' мин';
      return (sec / 3600).toFixed(1) + ' ч';
    }
    function comboRow(i, c) {
      var pnlCls = c.pnl >= 0 ? 'text-success' : 'text-danger';
      return '<tr>' +
        '<td>' + (i + 1) + '</td>' +
        '<td class="font-monospace small" style="max-width:520px;white-space:normal">' + esc(c.desc || '') + (c.error ? '<div class="text-danger">' + esc(c.error) + '</div>' : '') + '</td>' +
        '<td class="text-end">' + (c.n || 0) + '</td>' +
        '<td class="text-end ' + pnlCls + '">' + fmtRub(c.pnl) + '</td>' +
        '<td class="text-end">' + fmtNum(c.pf, 2) + '</td>' +
        '<td class="text-end">' + fmtNum(c.winPct || 0, 0) + '%</td>' +
        '<td class="text-end">' + fmtRub(-(c.maxDD || 0)) + '</td>' +
        '<td class="text-end">' + (c.testN !== null && c.testN !== undefined ? fmtRub(c.testPnl) + ' (n=' + c.testN + ')' : '—') + '</td>' +
        '<td class="text-end">' + (c.aiEntries || 0) + '</td>' +
        '</tr>';
    }
    function dailyChart(days, pnl) {
      if (!days || !days.length) return '';
      var w = 900, h = 120, n = days.length, bw = Math.max(2, Math.floor(w / n) - 1);
      var max = 0, min = 0;
      for (var i = 0; i < n; i++) { if (pnl[i] > max) max = pnl[i]; if (pnl[i] < min) min = pnl[i]; }
      if (max === 0 && min === 0) return '<div class="small theme-muted">нет сделок</div>';
      var span = (max - min) || 1;
      var zero = 20 + (max / span) * (h - 40);
      var svg = '<svg viewBox="0 0 ' + w + ' ' + h + '" style="width:100%;height:' + h + 'px">';
      svg += '<line x1="0" y1="' + zero + '" x2="' + w + '" y2="' + zero + '" stroke="var(--bs-border-color)" stroke-dasharray="3,3"/>';
      for (var i = 0; i < n; i++) {
        if (!pnl[i]) continue;
        var x = i * (w / n);
        var yv = zero - (pnl[i] / span) * (h - 40);
        var col = pnl[i] >= 0 ? 'var(--bs-success)' : 'var(--bs-danger)';
        svg += '<rect x="' + x.toFixed(1) + '" y="' + Math.min(yv, zero).toFixed(1) + '" width="' + bw + '" height="' + Math.abs(zero - yv).toFixed(1) + '" fill="' + col + '"><title>' + days[i] + ': ' + Math.round(pnl[i]) + ' ₽</title></rect>';
      }
      svg += '</svg>';
      return svg;
    }
    function renderGrid(st) {
      var running = !!st.running;
      $('gridProgressWrap').style.display = st.phase && st.phase !== 'готово' ? '' : 'none';
      $('btnGridCancel').style.display = running ? '' : 'none';
      $('btnGridStart').disabled = running;
      // «Закреплять нечего» (лучший конфиг не сильнее базы, применимых ячеек нет):
      // кнопки скрыты, причина — рядом; вместо закрепления — готовая строка
      // флагов запуска с копированием (путь применения ослабляющей конфигурации).
      // После закрепления (appliedFor — маркер этого отчёта) кнопки тоже скрыты:
      // повторное закрепление бессмысленно и дублировало бы журнал ячеек.
      var canPropose = !!st.best;
      var showApply = (!running && canPropose) ? '' : 'none';
      var ap1 = $('btnGridApply'); if (ap1) ap1.style.display = showApply;
      var ap2 = $('btnGridApply2'); if (ap2) ap2.style.display = showApply;
      var cf = $('btnCopyFlags');
      if (cf) {
        cf.style.display = 'none';
        if (st.applyFlags) cf.dataset.flags = st.applyFlags;
      }
      if (st.best && !running && st.applyBlocked) {
        var tn = $('gridApplyNoteTop');
        if (tn) { tn.textContent = st.applyBlocked; tn.style.color = 'var(--bs-danger)'; }
      }
      if (st.phase && st.phase !== 'готово') {
        $('gridPhase').textContent = 'Фаза: ' + st.phase + (st.error ? ' — ' + st.error : '');
        $('gridBar').style.width = (st.pct || 0) + '%';
        var isCombos = st.phase.indexOf('перебор') >= 0 || st.phase.indexOf('уточнение') >= 0;
        var line;
        if (isCombos) {
          line = 'Готово ' + (st.done || 0) + ' из ' + (st.total || 0) + ' комбинаций (' + Math.round(st.pct || 0) + '%)' +
            ' · осталось ~' + fmtEta(st.etaSec) + ' · идёт ' + fmtEta(st.elapsed);
          if (st.avgSec) line += ' · ср. ' + fmtEta(st.avgSec) + '/комбинацию';
          if (st.current) line += '\nСейчас: ' + st.current;
          if (st.lastDone) line += '\nЗавершена: ' + st.lastDone;
        } else {
          line = 'Обработано ' + (st.done || 0) + ' из ' + (st.total || 0) + ' тикеров (' + Math.round(st.pct || 0) + '%)' +
            ' · идёт ' + fmtEta(st.elapsed);
          if (st.phaseNote) line += '\n' + st.phaseNote;
        }
        $('gridCounts').innerHTML = esc(line).replace(/\n/g, '<br>');
      }
      $('gridAI').textContent = st.aiEnabled ? 'нейросеть участвует в симуляции' : (st.phase ? 'нейросеть не обучена — симуляция по технабору' : '');
      // Результат
      if (!st.best) { $('gridResult').style.display = 'none'; return; }
      $('gridResult').style.display = '';
      var b = st.best;
      var cards = [
        ['P/L (NET)', fmtRub(b.pnl) + ' ₽', b.pnl >= 0 ? 'var(--bs-success)' : 'var(--bs-danger)'],
        ['Profit factor', fmtNum(b.pf, 2), ''],
        ['Сделок', String(b.n || 0), ''],
        ['Win rate', fmtNum(b.winPct || 0, 1) + '%', ''],
        ['Просадка', fmtRub(-(b.maxDD || 0)) + ' ₽', ''],
        ['ИИ-сделок', String(b.aiEntries || 0), '']
      ];
      $('gridBestCards').innerHTML = cards.map(function (c) {
        return '<div class="col-6 col-md-2"><div class="border rounded p-2"><div class="small text-secondary text-uppercase" style="font-size:.72rem">' + c[0] + '</div><div class="mval" style="color:' + (c[2] || 'inherit') + '">' + c[1] + '</div></div></div>';
      }).join('');
      // Таблица «Параметр | найдено | сейчас применено» — конкретика найденной
      // комбинации и её отличие от работающей конфигурации.
      $('gridBestParams').innerHTML = cfgParamRows(b.cfg, st.base) || '<tr><td colspan="4" class="text-center theme-muted py-3">нет данных</td></tr>';
      $('gridBestCfg').textContent = 'Период подбора: ' + (st.builtAt || '').slice(0, 16).replace('T', ' ') +
        (st.base ? ' · от текущей отличается ' + diffCount(b.cfg, st.base) + ' параметр(ов)' : '');
      // Статус закрепления — постоянный бейдж: «применена или нет» видно без нажатий.
      var stEl = $('gridApplyStatus');
      if (stEl) {
        var vn = diffCount(b.cfg, st.base);
        if (st.appliedFor) {
          stEl.className = 'alert alert-warning py-2 small mb-2';
          stEl.innerHTML = '<span class="badge text-bg-warning me-1">ПРЕЖНИЙ СТАТУС</span>' +
            'В прежней версии отмечено закрепление ' + esc(st.appliedFor) + '; актуальность и независимый допуск не подтверждены' +
            (vn ? ' · от флагов запуска отличается в ' + vn + ' параметр(ах)' : '');
        } else if (st.applyBlocked) {
          stEl.className = 'alert alert-danger py-2 small mb-2';
          stEl.innerHTML = '<span class="badge text-bg-danger me-1">НЕ ПРИМЕНЕНА</span>' + esc(st.applyBlocked);
        } else {
          stEl.className = 'alert alert-warning py-2 small mb-2';
          stEl.innerHTML = '<span class="badge text-bg-warning me-1">НЕ ПРИМЕНЕНА</span>' +
            'Результат поиска не является независимым подтверждением. Сохраните кандидата для следующего исследования.' +
            (vn ? ' · от текущей отличается в ' + vn + ' параметр(ах) (см. таблицу)' : '');
        }
        stEl.style.display = '';
      }
      $('gridChart').innerHTML = '<div class="small theme-muted mb-1">' + (b.development ? 'P/L закрытых сделок по дате исхода; переоценка открытых позиций сюда не входит.' : 'Архивная диагностика; методика дневной атрибуции не подтверждена.') + '</div>' + dailyChart(b.dailyDays, b.dailyPnl);
      var rows = (st.combos || []).map(function (c, i) { return comboRow(i, c); }).join('');
      $('gridCombos').innerHTML = rows || '<tr><td colspan="13" class="text-center theme-muted py-3">нет данных</td></tr>';
      var cells = (st.cells || []);
      var cellRows = cells.map(function (c) {
        var pnlCls = c.pnl >= 0 ? 'text-success' : 'text-danger';
        return '<tr><td class="font-monospace small">' + esc(c.key) + '</td>' +
          '<td class="text-end">' + c.n + '</td>' +
          '<td class="text-end ' + pnlCls + '">' + fmtRub(c.pnl) + '</td>' +
          '<td class="text-end">' + (c.bestTh > 0 ? fmtNum(c.bestTh, 2) : '—') + '</td>' +
          '<td class="text-end">' + (c.bestTh > 0 ? c.keptN : '—') + '</td>' +
          '<td class="text-end">' + (c.bestTh > 0 ? fmtRub(c.keptPnl) : '—') + '</td>' +
          '<td>' + (c.apply ? '<span class="badge text-bg-success">да</span>' : '<span class="theme-muted">—</span>') + '</td></tr>';
      }).join('');
      $('gridCells').innerHTML = cellRows || '<tr><td colspan="7" class="text-center theme-muted py-3">нет данных</td></tr>';
    }
    function pollGrid() {
      fetch('/api/tune/grid/state', { cache: 'no-store' })
        .then(function (r) { return r.json(); })
        .then(function (st) {
          renderGrid(st);
          if (st.running && !gridTimer) gridTimer = setInterval(pollGrid, 2000);
          if (!st.running && gridTimer) { clearInterval(gridTimer); gridTimer = null; }
        })
        .catch(function () {});
    }
    confirmBtn($('btnGridStart'), function () { startGrid(); });
    confirmBtn($('btnGridCancel'), function () {
      postJSON('/api/tune/grid/cancel').then(pollGrid).catch(function () {});
    });
    var applyGrid = function (btn) {
      postJSON('/api/tune/grid/apply').then(function (r) {
        var msg = (r && r.text) || 'Кандидат сохранён';
        showNote('#gridApplyNote', msg);
        showNote('#gridApplyNoteTop', msg);
        showNote('#tuneFlash', msg);
        applyBtnFlash(btn, true, msg);
        loadState();
      }).catch(function (e) {
        var m = 'Не закреплено: ' + (e.message || 'ошибка');
        showNote('#gridApplyNote', m, true);
        showNote('#gridApplyNoteTop', m, true);
        showNote('#tuneFlash', m, true);
        applyBtnFlash(btn, false, e.message || 'ошибка');
      });
    };
    confirmBtn($('btnGridApply'), function () { applyGrid($('btnGridApply')); });
    confirmBtn($('btnGridApply2'), function () { applyGrid($('btnGridApply2')); });

    // ── Проверка текущей применённой конфигурации (эмуляция) ──
    var checkTimer = null;
    function pollCheck() {
      fetch('/api/tune/check/state', { cache: 'no-store' })
        .then(function (r) { return r.json(); })
        .then(function (st) {
          renderCheck(st);
          if (st.running && !checkTimer) checkTimer = setInterval(pollCheck, 2000);
          if (!st.running && checkTimer) { clearInterval(checkTimer); checkTimer = null; }
        })
        .catch(function () {});
    }
    function renderCheck(st) {
      var running = !!st.running;
      $('btnCheckCancel').style.display = running ? '' : 'none';
      $('btnCheckStart').disabled = running;
      $('checkProgressWrap').style.display = running ? '' : 'none';
      $('checkPhase').textContent = st.phase ? (st.phase + (st.phaseNote ? ' — ' + st.phaseNote : '')) : '—';
      var rep = st.report;
      if (!rep) { $('checkResult').style.display = 'none'; return; }
      $('checkResult').style.display = '';
      var cards = [
        ['P/L капитала (NET)', fmtRub(rep.pnl) + ' ₽', rep.pnl >= 0 ? 'text-success' : 'text-danger'],
        ['Profit factor', fmtNum(rep.pf, 2), ''],
        ['Сделок', String(rep.trades || 0), ''],
        ['Win rate', fmtNum(rep.winPct || 0, 1) + '%', ''],
        ['Ожидание', fmtRub(rep.expect || 0) + ' ₽/сд', (rep.expect || 0) >= 0 ? 'text-success' : 'text-danger'],
        ['Просадка', fmtRub(-(rep.maxDD || 0)) + ' ₽', ''],
        ['Цены до расходов', fmtNum(rep.buyHold, 1) + (rep.buyHold === null || rep.buyHold === undefined ? '' : '%'), '']
      ];
      $('checkCards').innerHTML = cards.map(function (c) {
        return '<div class="col-6 col-md-2"><div class="border rounded p-2"><div class="small text-secondary text-uppercase" style="font-size:.72rem">' + c[0] + '</div><div class="mval" style="color:' + (c[2] || 'inherit') + '">' + c[1] + '</div></div></div>';
      }).join('');
      // Таблица «Параметр | сейчас применено | лучший грид» — конкретика
      // текущей конфигурации по каждому параметру.
      $('checkParams').innerHTML = cfgParamRows(rep.cfg, rep.gridBest ? rep.gridBest.cfg : null) || '<tr><td colspan="4" class="text-center theme-muted py-3">нет данных</td></tr>';
      // Сравнение с лучшим отчётом грида — сразу видно, где текущая конфигурация.
      var cmp = $('checkCompare');
      if (rep.gridBest && rep.gridBest.cfg) {
        var dPnl = (rep.pnl || 0) - (rep.gridBest.pnl || 0);
        cmp.innerHTML = 'Отчёт от ' + esc((rep.builtAt || '').slice(0, 16).replace('T', ' ')) + ' · Лучший отчёт грида: <b>' + fmtRub(rep.gridBest.pnl || 0) + '</b> (' + (rep.gridBest.n || 0) + ' сделок) — текущая конфигурация ' +
          (dPnl >= 0 ? 'лучше на ' : 'хуже на ') + '<span class="' + (dPnl >= 0 ? 'text-success' : 'text-danger') + '">' + fmtRub(Math.abs(dPnl)) + '</span>';
        cmp.style.display = '';
      } else {
        cmp.style.display = 'none';
      }
      $('checkChart').innerHTML = '<div class="small theme-muted mb-1">' + (rep.measurement ? 'P/L закрытых сделок по дате исхода; переоценка открытых позиций сюда не входит.' : 'Архивная диагностика; методика дневной атрибуции не подтверждена.') + '</div>' + dailyChart(rep.dailyDays, rep.dailyPnl || []);
      var wn = $('checkWarn');
      if (rep.warn && rep.warn.length) {
        wn.textContent = 'Примечания: ' + rep.warn.join('; ') + (rep.aiEnabled ? '' : ' · нейросеть не загружена — эмуляция по технабору');
        wn.style.display = '';
      } else if (!rep.aiEnabled) {
        wn.textContent = 'Нейросеть не загружена — эмуляция по технабору';
        wn.style.display = '';
      } else {
        wn.style.display = 'none';
      }
    }
    confirmBtn($('btnCheckStart'), function () {
      postJSON('/api/tune/check', { days: parseInt($('checkDays').value, 10) || 30, top: parseInt($('checkTop').value, 10) || 20 })
        .then(function () { if (!checkTimer) checkTimer = setInterval(pollCheck, 2000); pollCheck(); })
        .catch(function (e) {
          var m = 'Не запущено: ' + (e.message || 'ошибка');
          showNote('#checkPhase', m, true);
          showNote('#tuneFlash', m, true);
        });
    });
    confirmBtn($('btnCheckCancel'), function () {
      postJSON('/api/tune/check/cancel').then(pollCheck).catch(function () {});
    });
    pollCheck(); // последний отчёт (если был)

    // ── Слоёный оптимизатор (06.10.2026) ──
    var optTimer = null;
    var optReadBusy = false;
    var optStateConfirmed = false;
    var optLatest = null;
    var optArchiveRun = '';
    var optArchiveReport = null;
    var optSaveBusy = false;
    var optArchiveBefore = '';
    var optArchiveLoading = false;
    var optArchiveSequence = 0;

    async function readOptArchiveJSON(path) {
      var controller = new AbortController();
      var timeout = setTimeout(function () { controller.abort(); }, 15000);
      try {
        var response = await fetch(path, {cache: 'no-store', signal: controller.signal});
        if (!response.ok) throw new Error('optimizer archive unavailable');
        return await response.json();
      } finally {
        clearTimeout(timeout);
      }
    }

    async function loadOptArchive(before) {
      if (optArchiveLoading) return;
      optArchiveLoading = true;
      var select = $('optArchiveRun'), more = $('optArchiveMore'), notice = $('optArchiveStatus');
      more.disabled = true;
      if (!optArchiveRun) notice.textContent = 'Загружаем историю запусков…';
      try {
        var result = await readOptArchiveJSON('/api/tune/opt/runs' + (before ? '?before=' + encodeURIComponent(before) : ''));
        if (!Array.isArray(result?.runs) || result.runs.length > 20) throw new Error('invalid optimizer archive');
        var ids = new Set();
        var options = result.runs.map(function (row) {
          var started = Date.parse(row.startedAt);
          if (!/^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/.test(row.runId) ||
              !Number.isFinite(started) || ids.has(row.runId)) throw new Error('invalid optimizer archive entry');
          ids.add(row.runId);
          var date = new Date(started).toLocaleString('ru-RU', {timeZone: 'Europe/Moscow', dateStyle: 'short', timeStyle: 'short'});
          return new Option(date + ' МСК · ' + row.runId.slice(0, 8), row.runId);
        });
        if (result.nextBefore && result.nextBefore !== result.runs.at(-1)?.runId) throw new Error('invalid optimizer archive cursor');
        if (!before) {
          var selected = Array.from(select.options).find(function (option) { return option.value === optArchiveRun; });
          select.replaceChildren(new Option('Последний запуск', ''), ...(optArchiveRun && !ids.has(optArchiveRun) && selected ? [selected] : []));
        }
        for (var option of options) {
          if (!Array.from(select.options).some(function (existing) { return existing.value === option.value; })) select.append(option);
        }
        select.value = optArchiveRun;
        optArchiveBefore = result.nextBefore || '';
        more.hidden = !optArchiveBefore;
        if (!optArchiveRun) notice.textContent = select.options.length > 1 ? '' : 'Сохранённых запусков пока нет.';
      } catch {
        if (!optArchiveRun) notice.textContent = 'История запусков недоступна.';
      } finally {
        optArchiveLoading = false;
        more.disabled = false;
      }
    }

    async function selectOptArchive(runId) {
      optArchiveRun = runId;
      optArchiveReport = null;
      var seq = ++optArchiveSequence, notice = $('optArchiveStatus');
      renderOptSave();
      $('btnOptRetry').hidden = true;
      $('optApplyNote').textContent = '';
      if (!runId) {
        notice.textContent = '';
        if (optLatest && optStateConfirmed) renderOpt(optLatest);
        else pollOpt();
        return;
      }
      renderOptReport({});
      notice.textContent = 'Открываем сохранённую версию…';
      try {
        var report = await readOptArchiveJSON('/api/tune/opt/state?runId=' + encodeURIComponent(runId));
        if (seq !== optArchiveSequence) return;
        if (report?.runId !== runId || typeof report.phase !== 'string') throw new Error('unexpected optimizer version');
        var checksum = /^[a-f0-9]{64}$/.test(report.reportSha256);
        notice.textContent = 'Версия ' + runId.slice(0, 8) + ' · ' + (report.error || report.phase || 'Отчёт отсутствует') +
          (checksum ? ' · отчёт проверен по контрольной сумме' : '');
        if (checksum) {
          optArchiveReport = report;
          renderOptReport(report);
          renderOptSave();
        }
      } catch {
        if (seq === optArchiveSequence) notice.textContent = 'Сохранённый отчёт недоступен или повреждён.';
      }
    }
    $('optArchive').addEventListener('toggle', function () { if (this.open) void loadOptArchive(''); });
    $('optArchiveRun').addEventListener('change', function () { void selectOptArchive(this.value); });
    $('optArchiveMore').addEventListener('click', function () { if (optArchiveBefore) void loadOptArchive(optArchiveBefore); });

    function pollOpt() {
      if(optReadBusy)return;
      optReadBusy=true;
      return readOptArchiveJSON('/api/tune/opt/state').then(function (st) {
        if(!st||typeof st.running!=='boolean'||typeof st.phase!=='string')throw new Error('invalid optimizer state');
        if(!optStateConfirmed && !optArchiveRun){$('optApplyNote').textContent='';optLastError='';}
        optStateConfirmed=true;optLatest=st;$('btnOptStart').disabled=false;
        renderOpt(st);
        if(st.running&&!optTimer)optTimer=setInterval(pollOpt,2000);
        if(!st.running&&optTimer){clearInterval(optTimer);optTimer=null;}
      }).catch(function () {
        optStateConfirmed=false;
        $('optPhase').textContent='Состояние оптимизатора не подтверждено. Обновите данные.';
        $('optVersion').textContent='';
        $('optVersion').title='';
        $('optPhase').style.color='var(--bs-danger)';
        $('optProgressWrap').style.display='none';if(!optArchiveRun)$('optResult').style.display='none';
        $('optCounts').textContent='';$('optEta').textContent='';
        $('btnOptStart').disabled=true;renderOptSave();
        $('btnOptRetry').hidden=true;
        $('btnOptCancel').style.display='none';
        if (!optArchiveRun) showNote('#optApplyNote','Отчёт недоступен. Сохранённый результат не подтверждает текущее состояние.',true);
      }).finally(function(){optReadBusy=false;});
    }
    $('btnRefresh').addEventListener('click',function () {
      pollOpt();
      if ($('optArchive').open) void loadOptArchive('');
    });
    function optCard(label, val, cls) {
      return '<div class="col-auto"><div class="card"><div class="card-body py-2 px-3">' +
        '<div class="small theme-muted">' + label + '</div>' +
        '<div class="h5 mb-0 ' + (cls || '') + '">' + val + '</div></div></div></div>';
    }
    var optCapitalMoney = new Intl.NumberFormat('ru-RU', {style: 'currency', currency: 'RUB', minimumFractionDigits: 2});
    var optCapitalDelta = new Intl.NumberFormat('ru-RU', {style: 'currency', currency: 'RUB', signDisplay: 'exceptZero', minimumFractionDigits: 2});
    var optCapitalPercent = new Intl.NumberFormat('ru-RU', {style: 'percent', maximumFractionDigits: 3});
    function optCapitalDate(period) {
      return period.from && period.through ? period.from + ' – ' + period.through : 'Даты недоступны';
    }
    var optEntryReason = {
      adaptive_block: 'Бумага заблокирована адаптацией', adaptive_ticker_block: 'Бумага заблокирована адаптацией',
      available_cash: 'Нет свободных средств', insufficient_cash: 'Не хватает денег с учётом комиссии',
      breadth: 'Слабая широта рынка', composite: 'Слабый совокупный сигнал', conflict: 'Стратегии расходятся',
      daily_accepted_entry_limit: 'Дневная квота заявок', daily_losing_closes_limit: 'Лимит убыточных закрытий',
      daily_loss_halt: 'Дневной лимит убытка', maximum_drawdown_halt: 'Лимит просадки', risk_halted: 'Риск приостановил входы',
      entry_cooldown: 'Пауза после входа', loss_cooldown: 'Пауза после убытка',
      loss_price_not_recovered: 'Цена ещё не восстановилась после убытка', pending_risk_reduction: 'Ожидается сокращение позиции',
      first_minutes: 'Пауза после открытия сессии', last_entry: 'Окно новых входов закрыто',
      intraday_clock: 'Вход вне внутридневного окна', execution_outside_entry_window: 'Окно закрылось до исполнения',
      no_subsequent_instrument_open: 'Нет следующей свечи для исполнения', missing_or_invalid_open: 'Нет цены открытия свечи',
      intraday_signal_expired: 'Сигнал предыдущей сессии истёк',
      intraday_signal_stale: 'К открытию следующей свечи срок сигнала истёк',
      calendar_signal_phase_changed: 'Сигнал относится к предыдущей фазе торгов',
      falling_knife: 'Резкое падение цены', peak: 'Цена у пика', sideways: 'Фильтр боковика', range_score: 'Слабый сигнал в боковике',
      market_regime: 'Фильтр рыночного режима', max_volatility: 'Слишком высокая волатильность', min_price: 'Цена ниже минимума',
      min_score: 'Сигнал ниже порога', warmup: 'Недостаточно свечей для расчёта', trend_sma: 'Цена против тренда', momentum: 'Импульс не подтверждён',
      rvol: 'Низкий относительный объём', rvol_composite: 'Объём и совокупный сигнал ниже порога',
      min_turnover: 'Оборот ниже минимума', order_turnover_share: 'Заявка слишком велика для оборота бумаги',
      entry_price_bound_not_met: 'Цена вышла за лимит заявки', window_capacity_exhausted: 'Не хватило доступного объёма',
      liquidity_prior_capacity_or_reserved_risk: 'Лимит объёма или резерва не позволяет выставить заявку',
      min_position_value: 'Позиция ниже минимальной суммы', minimum_position: 'Заявка ниже минимальной суммы',
      zero_risk_or_lot_size: 'Размер меньше одного лота', risk_cash_or_lot_limit: 'Лимит риска или денег не позволяет купить лот',
      position_count_limit: 'Лимит числа позиций', position_not_flat: 'Позиция уже открыта', ticker_day_entry_limit: 'Лимит входов по бумаге',
      session_calendar: 'Календарь не подтвердил окно входа', vwap_unavailable: 'Средневзвешенная цена недоступна',
      vwap_direction: 'Цена по другую сторону от средневзвешенной'
    };
    var optEntryCount = new Intl.NumberFormat('ru-RU');
    function optEntryReasons(label, reasons) {
      var rows = Object.entries(reasons || {}).sort(function (a, b) {
        return b[1] - a[1] || a[0].localeCompare(b[0]);
      });
      if (!rows.length) return '';
      return '<div><strong>' + label + '</strong><ul class="list-unstyled mb-1">' + rows.map(function (item) {
        var name = Object.hasOwn(optEntryReason, item[0]) ? optEntryReason[item[0]] : item[0];
        return '<li>' + esc(name) + ' · ' + optEntryCount.format(item[1]) + '</li>';
      }).join('') + '</ul></div>';
    }
    function renderOptEntryDecisions(periods) {
      var measured = periods.filter(function (period) { return period.metrics?.entryDecisions; });
      $('optEntryDecisions').hidden = !measured.length;
      var rows = measured.map(function (period) {
        var d = period.metrics.entryDecisions;
        var counts = [d.evaluated, d.scheduled, d.opened, period.metrics.trades];
        var name = period.scope === 'development' ? 'Подбор' : 'Проверочное окно';
        var reasons = optEntryReasons('До допуска', d.admissionRefused) + optEntryReasons('После допуска', d.executionRefused);
        return '<tr><th scope="row">' + name + '<div class="small text-body-secondary fw-normal">' +
          esc(optCapitalDate(period)) + '</div></th>' + counts.map(function (count) {
            return '<td class="text-end">' + optEntryCount.format(count) + '</td>';
          }).join('') + '<td class="small">' + (reasons || 'Нет отказов') + '</td></tr>';
      }).join('');
      var body = $('optEntryDecisionRows');
      if (body.innerHTML !== rows) body.innerHTML = rows;
    }
    function renderOptCapital(comparison) {
      var periods = comparison?.periods || [];
      $('optCapital').hidden = !periods.length;
      renderOptEntryDecisions(periods);
      var statuses = {REJECTED: 'Отклонено', CANCELLED: 'Расчёт отменён', UNAVAILABLE: 'Результат не подтверждён'};
      $('optCapitalRows').innerHTML = periods.map(function (period) {
        var name = period.scope === 'development' ? 'Подбор' : 'Проверочное окно';
        var status = Object.hasOwn(statuses, period.status) ? statuses[period.status] : '';
        var m = period.metrics;
        var dates = optCapitalDate(period);
        var detail = m?.sessions ? dates + ' · наблюдаемые сессии: ' + m.sessions : dates;
        var worst = [['Худшая сессия', m?.worstSession], ['Худший месяц', m?.worstMonth]].map(function (item) {
          var period = item[1];
          if (!period?.period || !Number.isFinite(period.net)) return '';
          return '<div class="small text-body-secondary fw-normal">' + item[0] + ' · ' +
            esc(period.period) + ' · ' + esc(optCapitalDelta.format(period.net)) + '</div>';
        }).join('');
        var cells = '<tr data-capital-scope="' + esc(period.scope) + '"><th scope="row">' + name +
          '<div class="small text-body-secondary fw-normal">' + esc(detail) +
          (status ? ' · ' + esc(status) : '') + '</div>' +
          (period.reason ? '<div class="small text-body-secondary fw-normal">' + esc(period.reason) + '</div>' : '') +
          worst + '</th>';
        if (!m) return cells + '<td class="text-body-secondary" colspan="5">—</td></tr>';
        var fmtPct = function (value) { return Number.isFinite(value) ? optCapitalPercent.format(value / 100) : '—'; };
        var mark = m.net < 0 ? 'text-danger' : m.net > 0 ? 'text-success' : '';
        return cells + '<td class="text-end text-nowrap">' + optCapitalMoney.format(m.ending) + '</td>' +
          '<td class="text-end text-nowrap">' + optCapitalMoney.format(m.noTrades) + '</td>' +
          '<td class="text-end text-nowrap ' + mark + '">' + optCapitalDelta.format(m.net) + '</td>' +
          '<td class="text-end">' + fmtPct(m.annualizedPct) + '</td><td class="text-end">' + fmtPct(m.drawdownPct) + '</td></tr>';
      }).join('');
      var worst = comparison?.worstValidation;
      var note = $('optWorstValidation');
      note.textContent = worst?.metrics ? 'Худшее проверочное окно · ' + optCapitalDate(worst) + ' · ' +
        optCapitalDelta.format(worst.metrics.net) + (worst.status === 'REJECTED' ? ' · отклонено' : '') : '';
      note.hidden = !note.textContent;
      var withExecution = periods.filter(function (period) {
        var e = period.metrics?.execution;
        return e && ['entryNotional', 'turnover', 'priceMove', 'adjustment', 'commission'].every(function (name) {
          return Number.isFinite(e[name]);
        });
      });
      $('optExecution').hidden = !withExecution.length;
      $('optExecutionRows').innerHTML = withExecution.map(function (period) {
        var e = period.metrics.execution;
        var name = period.scope === 'development' ? 'Подбор' : 'Проверочное окно';
        var row = [optCapitalMoney.format(e.entryNotional), optCapitalMoney.format(e.turnover),
          optCapitalDelta.format(e.priceMove), optCapitalMoney.format(e.adjustment), optCapitalMoney.format(e.commission)];
        return '<tr><th scope="row">' + name + '<div class="small text-body-secondary fw-normal">' +
          esc(optCapitalDate(period)) + '</div></th>' + row.map(function (amount) {
          return '<td class="text-end text-nowrap">' + esc(amount) + '</td>';
        }).join('') + '</tr>';
      }).join('');
    }
    var optLastError = '';
    var optSourceKey = '';
    var optTechnicalNames = [];
    function renderOpt(st) {
      var running = !!st.running;
      var selector = $('optStrategy');
      var available = st.technicalStrategies;
      if (Array.isArray(available) && available.join() !== optTechnicalNames.join()) {
        var previous = selector.value;
        optTechnicalNames = available;
        selector.replaceChildren(new Option('Из настроек подбора', ''), new Option('Все свечные', 'all'));
        for (var name of available) selector.add(new Option(name, name));
        selector.value = previous === 'all' || available.includes(previous) ? previous : '';
      }
      selector.disabled = running || !optTechnicalNames.length;
      var source = st.startSource, sourceLabel = $('optSource'), startNote = $('optStartNote');
      if (source && Array.isArray(source.tickers) && source.tickers.length && Number.isSafeInteger(source.calendarDays)) {
        var dateLabel = function (value) { return String(value).split('-').reverse().join('.'); };
        var key = JSON.stringify(source);
        sourceLabel.textContent = 'Архив свечей ' + dateLabel(source.from) + ' – ' + dateLabel(source.through) +
          ' · ' + source.tickers.join(', ') + ' · технические стратегии';
        sourceLabel.hidden = false;
        if (key !== optSourceKey) {
          $('optDays').min = '1';
          $('optDays').max = $('optDays').value = String(source.calendarDays);
          $('optTop').min = '1';
          $('optTop').max = $('optTop').value = String(source.tickers.length);
          optSourceKey = key;
        }
      }
      if (st.startError) {
        startNote.hidden = false;
        showNote('#optStartNote', st.startError, true);
      }
      var optReportRunID = typeof st.runId === 'string' ? st.runId : '';
      $('btnOptCancel').style.display = running && !st.externalRun ? '' : 'none';
      $('btnOptStart').disabled = running || !!st.startError;
      $('btnOptRetry').hidden = running || !!optArchiveRun || !st.canRetry;
      $('optProgressWrap').style.display = running ? '' : 'none';
      $('optPhase').textContent = st.phase || 'Готов к запуску';
      if (st.phaseNote) $('optPhase').textContent += ' — ' + st.phaseNote;
      // Ошибка запуска — на карточке и в баннере (раньше текст ошибки не
      // рендерился вообще: пользователь видел только «Фаза: ошибка»).
      if (st.error) {
        $('optPhase').textContent = st.interrupted ? st.error : 'Ошибка: ' + st.error;
        $('optPhase').style.color = 'var(--bs-danger)';
        if (optLastError !== st.error) {
          optLastError = st.error;
          if (!optArchiveRun) showNote('#optApplyNote', st.error, true);
          showNote('#tuneFlash', 'Оптимизатор: ' + st.error, true);
        }
      } else {
        $('optPhase').style.color = '';
        if (optLastError) {
          var note = $('optApplyNote'), flash = $('tuneFlash');
          if (note.textContent === optLastError) {
            note.textContent = '';
            note.style.color = '';
          }
          if (flash.textContent === 'Оптимизатор: ' + optLastError) {
            flash.textContent = '';
            flash.style.display = 'none';
          }
          optLastError = '';
        }
      }
      $('optVersion').title = optReportRunID;
      $('optVersion').textContent = optReportRunID ? '· версия ' + optReportRunID.slice(0, 8) +
        (st.retryOf ? ' · повтор ' + st.retryOf.slice(0, 8) : '') : '';
      $('optEta').textContent = st.etaSec > 0 ? 'ETA ' + fmtEta(st.etaSec) : '';
      $('optBar').style.width = (st.pct || 0) + '%';
      $('optCounts').textContent = st.total ? ('наборов ' + st.done + '/' + st.total + ' · прогонов ' + (st.runs || 0) + (st.skipped ? ' (дублей пропущено ' + st.skipped + ')' : '')) : '';
      var budget=st.researchBudget;
      if(budget){
        var plan=budget.plan,until=Date.parse(budget.deadline);
        if(!plan||!['total','development','validation','final','profiles'].every(function(k){return Number.isSafeInteger(plan[k])&&plan[k]>=0;})||
          plan.total<1||plan.development+plan.validation+plan.final+plan.profiles!==plan.total||
          !Number.isSafeInteger(budget.admitted)||!Number.isSafeInteger(budget.started)||budget.started<0||budget.started>budget.admitted||budget.admitted>plan.total||
          !Number.isFinite(until)||typeof budget.randomSeed!=='string'||!/^(-?[0-9]+)$/.test(budget.randomSeed))throw new Error('invalid optimizer budget');
        $('optCounts').textContent+=' · портфельных расчётов '+budget.started+'/'+plan.total+' · допусков '+budget.admitted+
          ' · seed '+budget.randomSeed+' · дедлайн '+new Date(until).toLocaleTimeString('ru-RU',{timeZone:'Europe/Moscow'})+' МСК';
      }
      renderOptSave();
      if (!optArchiveRun) renderOptReport(st);
    }
    function optReviewedReport() {
      var report = optArchiveRun ? optArchiveReport : optStateConfirmed ? optLatest : null;
      if (!['eligible', 'legacy'].includes(report?.candidateReview?.status) || report.running) return null;
      return report;
    }
    function renderOptSave() {
      var report = optReviewedReport();
      var button = $('btnOptApply');
      button.style.display = report ? '' : 'none';
      button.disabled = optSaveBusy || (optStateConfirmed && !!optLatest?.running);
      var reviewed = report ? [optArchiveRun, report.runId, report.reportSha256, report.candidateReview.status].join('/') : '';
      if (button.dataset.reviewed !== reviewed) {
        button.dataset.reviewed = reviewed;
        button.dataset.armed = '';
        button.textContent = report?.candidateReview.status === 'legacy' ? 'Сохранить исследовательскую версию' : 'Сохранить кандидата';
      }
    }
    function renderOptReport(st) {
      var hasRes = st.verdict || st.best;
      $('optResult').style.display = hasRes ? '' : 'none';
      if (!hasRes) return;
      var v = $('optVerdict');
      v.textContent = st.verdict || '';
      var admission = $('optAdmission'), reason = st.candidateReview?.reason || '';
      admission.hidden = !reason;
      if (admission.textContent !== reason) admission.textContent = reason;
      var strategyNote = $('optReportStrategies');
      var names = st.configuration?.strategies;
      var strategyText = Array.isArray(names) && names.length ? 'Свечные стратегии · ' + names.join(', ') : '';
      if (strategyNote.textContent !== strategyText) strategyNote.textContent = strategyText;
      strategyNote.hidden = !strategyText;
      var objective = $('optReportObjective');
      var netSearch = st.configuration?.search_objective === 'net_capital';
      objective.hidden = !st.configuration;
      objective.textContent = netSearch ? 'Цель поиска · результат всего капитала после расходов с учётом просадки' :
        'Цель поиска · результат сделок до расходов с учётом просадки';
      var exploration = st.exploration;
      objective.title = typeof exploration?.desc === 'string' ? exploration.desc : '';
      if (exploration && Number.isFinite(exploration.netRub) && Number.isFinite(exploration.drawdown) &&
          Number.isSafeInteger(exploration.closed) && Number.isSafeInteger(exploration.required) &&
          exploration.closed > 0 && exploration.closed < exploration.required) {
        objective.textContent += ' · Вариант для дальнейшего поиска ' + optCapitalDelta.format(exploration.netRub) +
          ' после расходов, закрыто ' + exploration.closed + ' из ' + exploration.required +
          ', просадка ' + fmtNum(exploration.drawdown * 100, 2) + '%';
      }
      var exitNote = $('optExitTiming');
      var exitChecks = Array.isArray(st.exitTiming) ? st.exitTiming : [];
      var exitText = exitChecks.length ? 'Обязательный выход до закрытия · ' + exitChecks.map(function (check) {
        var net = Number.isFinite(check.netRub) ? optCapitalDelta.format(check.netRub) : (check.reason || 'результат неизвестен');
        return check.minutesBeforeClose + ' мин, ' + net + ', переносов ' + check.overnightCarries;
      }).join(' · ') : '';
      if (exitNote.textContent !== exitText) exitNote.textContent = exitText;
      exitNote.hidden = !exitText;
      var stress = st.best?.costStress;
      var stressNote = $('optCostStress');
      var stressText = '';
      if (stress?.multiplier === 2) {
        stressText = 'Двойные расходы · ' + (Number.isFinite(stress.netRub) ?
          'сумма чистых результатов проверочных окон ' + optCapitalDelta.format(stress.netRub) : stress.reason || 'результат недоступен');
      }
      if (stressNote.textContent !== stressText) stressNote.textContent = stressText;
      stressNote.hidden = !stressText;
      var loss = st.capitalComparison?.periods?.some(function (period) { return period.metrics?.net < 0; });
      v.className = st.best && st.best.valid && !loss ? 'alert alert-info py-2 small' : 'alert alert-warning py-2 small';
      renderOptCapital(st.capitalComparison);
      var limits = st.sandboxLimits;
      var limitNote = $('optSandboxLimits');
      limitNote.hidden = !limits;
      if (limits) {
        var parts = [];
        var percent = new Intl.NumberFormat('ru-RU', {style: 'percent', maximumFractionDigits: 2});
        if (limits.orderCapitalShare > 0) parts.push('заявка до ' + percent.format(limits.orderCapitalShare) + ' капитала');
        if (limits.minOrderRub > 0) parts.push('минимум ' + limits.minOrderRub.toLocaleString('ru-RU') + ' ₽');
        if (limits.entriesPerDay > 0) parts.push('до ' + limits.entriesPerDay + ' принятых входов в день');
        if (limits.maxDailyLosingCloses > 0) parts.push('новые входы закрываются после ' + limits.maxDailyLosingCloses + ' убыточных сделок за день');
        if (limits.adaptiveStreak > 0 && limits.adaptiveScale < 1) {
          parts.push('после ' + limits.adaptiveStreak + ' убытков подряд размер ' + percent.format(limits.adaptiveScale) + ' от обычного');
        }
        limitNote.textContent = parts.length ? 'Лимиты этого подбора · ' + parts.join(' · ') : '';
        limitNote.hidden = !parts.length;
      }
      var b = st.best || {};
      var capital = st.configuration?.initial_capital || b.validation?.find(function (row) { return row.metrics; })?.metrics?.Initial;
      $('optBestCards').innerHTML =
        (Number.isFinite(capital) && capital > 0 ? optCard('Начальный капитал, ₽', fmtRub(capital)) : '') +
        optCard(netSearch ? 'Оценка поиска, ₽' : 'Фитнес', b.valid ? fmtNum(b.fitness, 0) : '—') +
        optCard('Expectancy, ₽/сделку', fmtNum(b.expect, 0), b.expect >= 0 ? 'text-success' : 'text-danger') +
        optCard('t-статистика', fmtNum(b.tStat, 2)) +
        optCard('Сделок', b.n || 0) +
        optCard('Сделок проверки', b.nTest || 0) +
        optCard('DD, %', fmtNum((b.dd || 0) * 100, 1), 'text-danger') +
        optCard('PF', fmtNum(b.pf, 2)) +
        optCard('Сумма P/L отдельных окон, ₽', b.wfInsufficient || !b.validation ? '—' : fmtRub(b.testPnl || 0), b.wfInsufficient ? 'theme-muted' : ((b.testPnl || 0) >= 0 ? 'text-success' : 'text-danger'));
      $('optBestCfg').textContent = b.desc || '';
      var folds = st.folds || [];
      $('optFolds').innerHTML = folds.length ? folds.map(function (f, i) {
        return '<tr><td>' + (i + 1) + '</td><td>' + esc(f.optStart) + ' … ' + esc(f.optEnd) + '</td><td>' + esc(f.valStart) + ' … ' + esc(f.valEnd) + '</td></tr>';
      }).join('') : '<tr><td colspan="3" class="text-center theme-muted py-2">нет данных</td></tr>';
      var layers = st.layers || [];
      $('optLayers').innerHTML = layers.length ? layers.map(function (l) {
        return '<tr><td>' + l.layer + '.' + l.chunk + '</td><td class="small">' + esc(l.names || '') + '</td>' +
          '<td class="text-end">' + (l.runs || 0) + '</td><td class="small">' + esc(l.best || '—') + '</td>' +
          '<td class="small">' + esc((l.detail || '') + (l.stop ? ' · ' + l.stop : '')) + '</td></tr>';
      }).join('') : '<tr><td colspan="5" class="text-center theme-muted py-2">нет данных</td></tr>';
      var profs = st.profiles || [];
      $('optProfiles').innerHTML = profs.length ? profs.map(function (p) {
        var th = Object.keys(p.th || {}).map(function (k) { return esc(k) + ' ' + fmtNum(p.th[k], 2); }).join(', ');
        return '<tr><td>' + esc(p.name) + '</td><td class="small">' + esc((p.tickers || []).join(', ')) + '</td><td class="small font-monospace">' + th + '</td></tr>';
      }).join('') : '<tr><td colspan="3" class="text-center theme-muted py-2">нет данных</td></tr>';
      var top = st.top || [];
      $('optTopTable').innerHTML = top.length ? top.map(function (r, i) {
        var fitCls = r.valid ? '' : 'text-danger';
        return '<tr><td>' + (i + 1) + '</td>' +
          '<td class="font-monospace small" style="max-width:460px;white-space:normal">' + esc(r.desc || '') + '</td>' +
          '<td class="text-end ' + fitCls + '">' + (r.valid ? fmtNum(r.fitness, 0) : '—') + '</td>' +
          '<td class="text-end">' + fmtNum(r.expect, 0) + '</td>' +
          '<td class="text-end">' + fmtNum(r.tStat, 2) + '</td>' +
          '<td class="text-end">' + (r.n || 0) + '</td>' +
          '<td class="text-end">' + (r.nTest || 0) + '</td>' +
          '<td class="text-end ' + ((r.pnl || 0) >= 0 ? 'text-success' : 'text-danger') + '">' + fmtRub(r.pnl) + '</td>' +
          '<td class="text-end">' + fmtNum(r.pf, 2) + '</td>' +
          '<td class="text-end">' + fmtNum((r.dd || 0) * 100, 1) + '%</td>' +
          '<td class="small">' + esc((r.sens || []).join(', ')) + '</td>' +
          '<td class="small text-danger">' + esc(r.reason || '') + '</td></tr>';
      }).join('') : '<tr><td colspan="12" class="text-center theme-muted py-3">нет данных</td></tr>';
    }
    function requestOptStart(path, body) {
      $('optStartNote').hidden = true;
      return postJSON(path, body)
        .then(function (response) {
          if (response?.recovered === true) {
            $('optStartNote').hidden = false;
            showNote('#optStartNote', 'Отчёт восстановлен.', false);
          }
          if (optArchiveRun) void selectOptArchive('');
          $('optArchiveRun').value = '';
          if (!optTimer) optTimer = setInterval(pollOpt, 2000);
          pollOpt();
          if ($('optArchive').open) void loadOptArchive('');
        })
        .catch(function (e) {
          $('optStartNote').hidden = false;
          showNote('#optStartNote', 'Не запущено. ' + (e.message || 'Ошибка запроса.'), true);
        });
    }
    confirmBtn($('btnOptStart'), function () {
      if (!$('optDays').reportValidity() || !$('optTop').reportValidity()) return;
      var body = {days: parseInt($('optDays').value, 10) || 90, top: parseInt($('optTop').value, 10) || 12};
      var picked = $('optStrategy').value;
      if (picked) body.strategies = picked === 'all' ? optTechnicalNames : [picked];
      requestOptStart('/api/tune/opt', body);
    });
    confirmBtn($('btnOptRetry'), function () {
      if (!optStateConfirmed || optArchiveRun || !optLatest?.canRetry) return;
      var button = $('btnOptRetry');
      button.disabled = true;
      requestOptStart('/api/tune/opt/retry', {runId: optLatest.runId}).finally(function () { button.disabled = false; });
    });
    confirmBtn($('btnOptCancel'), function () {
      postJSON('/api/tune/opt/cancel').then(pollOpt).catch(function () {});
    });
    confirmBtn($('btnOptApply'), function () {
      var report = optReviewedReport();
      var button = $('btnOptApply');
      if (!report || button.disabled) return;
      var reviewed = button.dataset.reviewed;
      optSaveBusy = true;
      renderOptSave();
      postJSON('/api/tune/opt/apply', {runId: report.runId || '', reportSha256: report.reportSha256 || ''}).then(function (r) {
        var msg = (r && r.text) || 'Результат сохранён';
        if (button.dataset.reviewed === reviewed) showNote('#optApplyNote', msg);
        showNote('#tuneFlash', msg);
        loadState();
      }).catch(function (e) {
        var m = 'Не закреплено: ' + (e.message || 'ошибка');
        if (button.dataset.reviewed === reviewed) showNote('#optApplyNote', m, true);
        showNote('#tuneFlash', m, true);
      }).finally(function () {
        optSaveBusy = false;
        renderOptSave();
      });
    });
    pollOpt(); // последний отчёт (если был)
    pollGrid(); // последний отчёт (если был)
    $('rejectedPolicyDay').addEventListener('change', function (event) {
      selectRejectedDecisions(event.target.value, rejectedPolicyTicker, 0);
    });
    $('rejectedPolicyTicker').addEventListener('change', function (event) {
      selectRejectedDecisions(rejectedPolicyDay, event.target.value, 0);
    });
    ['rejectedPolicyPrev', 'rejectedPolicyNext'].forEach(function (id) {
      $(id).addEventListener('click', function (event) {
        selectRejectedDecisions(rejectedPolicyDay, rejectedPolicyTicker, Number(event.currentTarget.dataset.offset));
      });
    });
    loadState();
    setInterval(loadState, 30000); // автообновление раз в 30 с
  }

  document.addEventListener('DOMContentLoaded', init);
})();
