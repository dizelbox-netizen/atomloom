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

  function loadState() {
    loadPortfolioProfile();
    fetch('/api/tune/state', { cache: 'no-store' })
      .then(function (r) { if (!r.ok) throw new Error("state API unavailable"); return r.json(); })
      .then(renderState)
      .catch(function () { $('profileVersion').textContent = 'недоступна'; $('modeNote').textContent = 'Таблица автонастройки недоступна.'; $('modeBadge').textContent = 'API недоступен'; simUnavailable('Результат симуляции неизвестен: нет связи с API.'); $('canaryLine').textContent = 'нет связи'; $('canaryNote').textContent = 'Текущее состояние кандидата неизвестно. Дождитесь восстановления API.'; var line=$('policyReviewLine');if(line)line.textContent='Состояние исследовательских предложений недоступно.';var evidence=$('banditEvidenceLine');if(evidence)evidence.textContent='Источник статистики обучения недоступен.';var hold=$('policyEntryHold');if(hold){hold.hidden=false;$('policyEntryReason').textContent='Статус безопасности недоступен. Дождитесь восстановления связи.';}document.querySelectorAll('.btn-mode[data-mode="apply"]').forEach(function(b){b.disabled=true;}); });
  }

  function fmtRub(v) {
    if (v === undefined || v === null || isNaN(v)) return '—';
    return (v >= 0 ? '+' : '') + Math.round(v).toLocaleString('ru-RU') + ' ₽';
  }
  function fmtNum(v, d) {
    if (v === undefined || v === null || isNaN(v)) return '—';
    return Number(v).toFixed(d === undefined ? 2 : d);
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


    // Самоокупаемость
    var sus = st.sustain;
    var m = st.rolling || {};
    if (m.N) {
      var ok = m.PnL >= 0 && m.PF >= 1;
      $('sustainLine').innerHTML = ok
        ? '<span class="text-success">окупается</span>'
        : '<span class="text-danger">не окупается</span>' + (sus && sus.degraded ? ' · контур в observe' : '');
      $('sustainMetrics').textContent = 'сделок ' + m.N + ' · P/L ' + fmtRub(m.PnL) + ' · PF ' + fmtNum(m.PF) +
        ' · win ' + (m.N ? Math.round(100 * (m.Wins || 0) / m.N) : 0) + '% · Sharpe ' + fmtNum(m.Sharpe) +
        ' · DD ' + fmtRub(-(m.MaxDD || 0)) + ' · Rср ' + fmtNum(st.avgR);
      $('sustainReason').textContent = (sus && sus.reason) ? sus.reason : '';
    } else {
      $('sustainLine').textContent = 'Пока нет закрытых сделок';
      $('sustainMetrics').textContent = '';
      $('sustainReason').textContent = '';
    }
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
    var optReportRunID = '';
    var optLatest = null;
    var optArchiveRun = '';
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
      var seq = ++optArchiveSequence, notice = $('optArchiveStatus');
      $('btnOptApply').style.display = 'none';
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
        if (checksum) renderOptReport(report);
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
        if(!optStateConfirmed){$('optApplyNote').textContent='';optLastError='';}
        optStateConfirmed=true;optLatest=st;$('btnOptStart').disabled=false;$('btnOptApply').disabled=false;
        renderOpt(st);
        if(st.running&&!optTimer)optTimer=setInterval(pollOpt,2000);
        if(!st.running&&optTimer){clearInterval(optTimer);optTimer=null;}
      }).catch(function () {
        optStateConfirmed=false;
        optReportRunID='';
        $('optPhase').textContent='Состояние оптимизатора не подтверждено. Обновите данные.';
        $('optVersion').textContent='';
        $('optVersion').title='';
        $('optPhase').style.color='var(--bs-danger)';
        $('optProgressWrap').style.display='none';if(!optArchiveRun)$('optResult').style.display='none';
        $('optCounts').textContent='';$('optEta').textContent='';
        $('btnOptStart').disabled=true;$('btnOptApply').disabled=true;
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
    function renderOptCapital(comparison) {
      var periods = comparison?.periods || [];
      $('optCapital').hidden = !periods.length;
      var statuses = {REJECTED: 'Отклонено', CANCELLED: 'Расчёт отменён', UNAVAILABLE: 'Результат не подтверждён'};
      $('optCapitalRows').innerHTML = periods.map(function (period) {
        var name = period.scope === 'development' ? 'Подбор' : 'Проверочное окно';
        var status = Object.hasOwn(statuses, period.status) ? statuses[period.status] : '';
        var m = period.metrics;
        var dates = optCapitalDate(period);
        var detail = m?.sessions ? dates + ' · ' + m.sessions + ' сесс.' : dates;
        var cells = '<tr data-capital-scope="' + esc(period.scope) + '"><th scope="row">' + name +
          '<div class="small text-body-secondary fw-normal">' + esc(detail) +
          (status ? ' · ' + esc(status) : '') + '</div></th>';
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
      note.textContent = worst?.metrics ? 'Худшее проверочное окно · ' + optCapitalDate(worst) + ' · ' + optCapitalDelta.format(worst.metrics.net) : '';
      note.hidden = !note.textContent;
    }
    var optLastError = '';
    var optSourceKey = '';
    function renderOpt(st) {
      var running = !!st.running;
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
      optReportRunID = typeof st.runId === 'string' ? st.runId : '';
      $('btnOptCancel').style.display = running && !st.externalRun ? '' : 'none';
      $('btnOptStart').disabled = running || !!st.startError;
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
      $('optVersion').textContent = optReportRunID ? '· версия ' + optReportRunID.slice(0, 8) : '';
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
      var review = st.candidateReview;
      var canSave = !optArchiveRun && (review?.status === 'eligible' || review?.status === 'legacy');
      var button = $('btnOptApply');
      button.style.display = canSave ? '' : 'none';
      var reviewed = canSave ? [optReportRunID, st.reportSha256, review.status].join('/') : '';
      if (button.dataset.reviewed !== reviewed) {
        button.dataset.reviewed = reviewed;
        button.dataset.armed = '';
        button.textContent = review?.status === 'legacy' ? 'Сохранить исследовательскую версию' : 'Сохранить кандидата';
      }
      if (!optArchiveRun) renderOptReport(st);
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
        optCard('Фитнес', fmtNum(b.fitness, 0)) +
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
    confirmBtn($('btnOptStart'), function () {
      if (!$('optDays').reportValidity() || !$('optTop').reportValidity()) return;
      $('optStartNote').hidden = true;
      postJSON('/api/tune/opt', { days: parseInt($('optDays').value, 10) || 90, top: parseInt($('optTop').value, 10) || 12 })
        .then(function () {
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
    });
    confirmBtn($('btnOptCancel'), function () {
      postJSON('/api/tune/opt/cancel').then(pollOpt).catch(function () {});
    });
    confirmBtn($('btnOptApply'), function () {
      if (!optStateConfirmed || optArchiveRun || !['eligible', 'legacy'].includes(optLatest?.candidateReview?.status)) return;
      postJSON('/api/tune/opt/apply', {runId: optReportRunID}).then(function (r) {
        var msg = (r && r.text) || 'Результат сохранён';
        showNote('#optApplyNote', msg);
        showNote('#tuneFlash', msg);
        applyBtnFlash($('btnOptApply'), true, msg);
        loadState();
      }).catch(function (e) {
        var m = 'Не закреплено: ' + (e.message || 'ошибка');
        showNote('#optApplyNote', m, true);
        showNote('#tuneFlash', m, true);
        applyBtnFlash($('btnOptApply'), false, e.message || 'ошибка');
      });
    });
    pollOpt(); // последний отчёт (если был)
    pollGrid(); // последний отчёт (если был)
    loadState();
    setInterval(loadState, 30000); // автообновление раз в 30 с
  }

  document.addEventListener('DOMContentLoaded', init);
})();
