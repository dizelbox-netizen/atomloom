// auto_tune.js — страница «Автонастройка» (/auto-tune): состояние контура
// самонастройки, таблица политик, журнал изменений и кнопки офлайн-инструментов
// (аналоги консольных флагов --tune-*). Никаких зависимостей, только fetch.
(function () {
  'use strict';

  var $ = function (id) { return document.getElementById(id); };

  // ── Состояние ──
  function loadState() {
    fetch('/api/tune/state', { cache: 'no-store' })
      .then(function (r) { return r.json(); })
      .then(renderState)
      .catch(function () { $('modeBadge').textContent = 'API недоступен'; });
  }

  function fmtRub(v) {
    if (v === undefined || v === null || isNaN(v)) return '—';
    return (v >= 0 ? '+' : '') + Math.round(v).toLocaleString('ru-RU') + ' ₽';
  }
  function fmtNum(v, d) {
    if (v === undefined || v === null || isNaN(v)) return '—';
    return Number(v).toFixed(d === undefined ? 2 : d);
  }
  function esc(s) {
    return String(s === undefined || s === null ? '' : s)
      .replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
  }

  function renderState(st) {
    // Режим и бейдж
    var modeNames = { off: 'off — выключено', observe: 'observe — наблюдение', apply: 'apply — боевое применение' };
    $('modeBadge').textContent = modeNames[st.mode] || st.mode;
    document.querySelectorAll('.btn-mode').forEach(function (b) {
      b.classList.remove('btn-success', 'btn-warning', 'btn-secondary', 'active');
      if (b.dataset.mode === st.mode) {
        b.classList.add('active');
        b.classList.add(st.mode === 'apply' ? 'btn-success' : (st.mode === 'observe' ? 'btn-warning' : 'btn-secondary'));
      }
    });
    $('profileVersion').textContent = 'v' + st.version + (st.available ? '' : ' (провайдер не подключён — режим только с диска)');
    var notes = {
      off: 'Контур выключен: движок торгует строго по флагам запуска. Статистика сделок копится, офлайн-инструменты доступны.',
      observe: 'Наблюдение: бандит копит статистику и пишет ПРЕДЛОЖЕНИЯ в журнал; пороги не трогаются. Безопасный режим.',
      apply: 'Боевое применение: бандит меняет пороги (один шаг за раз, окно наблюдения 72ч), ночами работает автоподбор, кандидаты проходят 5-дневную канарейку. При потере самоокупаемости система сама спустится в observe и откатит пакет.'
    };
    $('modeNote').textContent = notes[st.mode] || '—';

    // Самоокупаемость
    var sus = st.sustain;
    var m = st.rolling || {};
    if (m.N) {
      var ok = m.PnL >= 0 && m.PF >= 1;
      $('sustainLine').innerHTML = ok
        ? '<span class="text-success">окупается</span>'
        : '<span class="text-danger">не окупается</span>' + (sus && sus.Degraded ? ' · контур в observe' : '');
      $('sustainMetrics').textContent = 'сделок ' + m.N + ' · P/L ' + fmtRub(m.PnL) + ' · PF ' + fmtNum(m.PF) +
        ' · win ' + (m.N ? Math.round(100 * (m.Wins || 0) / m.N) : 0) + '% · Sharpe ' + fmtNum(m.Sharpe) +
        ' · DD ' + fmtRub(-(m.MaxDD || 0)) + ' · Rср ' + fmtNum(st.avgR);
      $('sustainReason').textContent = (sus && sus.Reason) ? sus.Reason : '';
    } else {
      $('sustainLine').textContent = 'данных мало';
      $('sustainMetrics').textContent = 'Сделки появятся по мере закрытия позиций (движок пишет их в контур автоматически).';
      $('sustainReason').textContent = '';
    }
    // По истории (симуляция, --tune-sim-days): год P/L/PF + скользящие окна.
    var sim = st.sim;
    if (sim && sim.trades) {
      var sl = $('simLine');
      sl.style.display = '';
      sl.innerHTML = 'год ' + (sim.from || '?').slice(0, 10) + '…' + (sim.to || '?').slice(0, 10) +
        ' · ' + (sim.days || 0) + ' торг. дней · сделок ' + sim.trades +
        ' · P/L <b>' + fmtRub(sim.pnl) + '</b> · PF ' + fmtNum(sim.pf) +
        ' · win ' + Math.round(sim.win || 0) + '%' +
        (sim.windowsN ? ' · окон 20д: ' + sim.windowsN + ', окупается ' + Math.round(sim.okPct || 0) + '%' +
          ', медиана ' + fmtRub(sim.median || 0) + ', худшее ' + fmtRub(sim.worstPnl || 0) : '');
    }

    // Канарейка
    var c = st.candidate;
    if (c && c.Status === 'shadow') {
      var days = (c.Days || []).length;
      $('canaryLine').innerHTML = '<span class="text-warning">на проверке</span> · день ' + days + ' из 5' +
        ' · min-score +' + fmtNum(c.MinScoreAdd) + ', rvol +' + fmtNum(c.RVOLAdd) + ', обороты ×' + fmtNum(c.TurnMult);
      $('canaryNote').textContent = 'Ставится ' + (c.Started || '').slice(0, 10) + '; применение — только если кандидат лучше живого профиля.';
    } else if (c && c.Status === 'applied') {
      $('canaryLine').innerHTML = '<span class="text-success">кандидат применён</span>';
      $('canaryNote').textContent = 'Профиль контура 2 стал глобальной линией (см. таблицу политик).';
    } else if (c && c.Status === 'rejected') {
      $('canaryLine').innerHTML = '<span class="text-secondary">кандидат отклонён</span>';
      $('canaryNote').textContent = 'Кандидат был хуже живого профиля в окне канарейки и не применён.';
    } else {
      $('canaryLine').textContent = 'нет кандидата';
      $('canaryNote').textContent = 'Кандидат появляется после «Подобрать сейчас» или ночного автоподбора (режим apply).';
    }

    renderPolicies(st);
    loadJournal();
  }

  // ── Таблица политик ──
  // gateDesc — человекочитаемая сводка добавок расширенной лестницы гейтов
  // (--tune-gates, 05.10.2026); пустая строка — гейты не ужесточались.
  function gateDesc(g) {
    if (!g) return '';
    var parts = [];
    function add(txt) { parts.push(txt); }
    if (g.CompositeGateSub > 0) add('композит-гейт −' + fmtNum(g.CompositeGateSub));
    if (g.ConflictSub > 0) add('конфликт −' + fmtNum(g.ConflictSub));
    if (g.BreadthAdd > 0) add('охват +' + fmtNum(g.BreadthAdd));
    if (g.MaxVolSub > 0) add('max-vol −' + fmtNum(g.MaxVolSub));
    if (g.PeakSub > 0) add('пик −' + fmtNum(g.PeakSub));
    if (g.KnifeSub > 0) add('нож −' + fmtNum(g.KnifeSub));
    if (g.MinPriceMult > 0) add('мин.цена ×' + (1 + g.MinPriceMult).toFixed(2));
    if (g.NoEntryAdd > 0) add('без-входов +' + g.NoEntryAdd + 'м');
    if (g.EntriesDaySub > 0) add('входов/день −' + g.EntriesDaySub);
    if (g.CooldownMult > 0) add('кулдаун ×' + g.CooldownMult.toFixed(1));
    if (g.WeakRvolAdd > 0) add('rvol-слаб +' + fmtNum(g.WeakRvolAdd));
    if (g.WeakCompAdd > 0) add('комп-слаб +' + fmtNum(g.WeakCompAdd));
    if (g.AIMinCompAdd > 0) add('ИИ-композит +' + fmtNum(g.AIMinCompAdd));
    if (g.AIMinRvolAdd > 0) add('ИИ-rvol +' + fmtNum(g.AIMinRvolAdd));
    if (g.AIMaxVolSub > 0) add('ИИ-max-vol −' + fmtNum(g.AIMaxVolSub));
    if (g.AIConfirmAdd > 0) add('ИИ-серия +' + g.AIConfirmAdd);
    if (g.AIGateVetoSub > 0) add('ИИ-вето −' + g.AIGateVetoSub);
    if (g.StopVetoAdd > 0) add('стоп-вето +' + fmtNum(g.StopVetoAdd));
    return parts.join('; ');
  }

  function policyRow(key, p, level) {
    var tight = (p && (p.Forbidden || p.MinScoreSteps > 0 || p.RVOLSteps > 0 || p.TurnSteps > 0 || p.ExtraSteps > 0));
    var cls = tight ? 'table-warning' : '';
    var changed = p && p.LastChange ? p.LastChange.slice(0, 16).replace('T', ' ') : '—';
    var win = p && p.N ? Math.round(100 * (p.Wins || 0) / p.N) + '%' : '—';
    var gates = gateDesc(p && p.Gates);
    return '<tr class="' + cls + '">' +
      '<td class="font-monospace small">' + esc(key) + '</td>' +
      '<td class="small">' + level + '</td>' +
      '<td>' + (p.MinScoreSteps ? '+' + fmtNum(p.MinScoreSteps * 0.05) : '<span class="theme-muted">0</span>') + '</td>' +
      '<td>' + (p.RVOLSteps ? '+' + fmtNum(p.RVOLSteps * 0.1) : '<span class="theme-muted">0</span>') + '</td>' +
      '<td>' + (p.TurnSteps ? '×' + fmtNum(Math.pow(1.5, p.TurnSteps)) : '<span class="theme-muted">×1</span>') + '</td>' +
      '<td class="small">' + (gates ? esc(gates) : '<span class="theme-muted">—</span>') + '</td>' +
      '<td>' + (p.Forbidden ? '<span class="badge text-bg-danger">запрет</span>' : '<span class="theme-muted">—</span>') + '</td>' +
      '<td>' + (p.N || '—') + '</td><td>' + win + '</td>' +
      '<td>' + (p.N ? fmtRub(p.PnL) : '—') + '</td>' +
      '<td class="small theme-muted">' + changed + '</td></tr>';
  }

  function renderPolicies(st) {
    var body = $('policyBody');
    var rows = [];
    if (st.global) rows.push(policyRow('глобально (контур 2)', st.global, 'глобальная линия'));
    (st.cells || []).forEach(function (r) { rows.push(policyRow(r.Key, r.Policy, 'ячейка')); });
    (st.axes || []).forEach(function (r) { rows.push(policyRow(r.Key, r.Policy, 'ось')); });
    if (!rows.length) {
      body.innerHTML = '<tr><td colspan="10" class="text-center theme-muted py-3">политик нет — движок работает на флаговых дефолтах</td></tr>';
      return;
    }
    body.innerHTML = rows.join('');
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
          var badge = e.Status === 'applied' ? 'text-bg-success' :
            (e.Status === 'proposed' ? 'text-bg-secondary' :
              (e.Status === 'rolled-back' ? 'text-bg-danger' : 'text-bg-info'));
          var oldNew = (e.Old || e.New) ? (fmtNum(e.Old) + ' → ' + fmtNum(e.New)) : '—';
          return '<tr><td class="small">' + esc((e.Ts || '').slice(0, 19).replace('T', ' ')) + '</td>' +
            '<td><span class="badge ' + badge + '">' + esc(e.Status || '') + '</span></td>' +
            '<td class="small">' + esc(e.Param || '') + '</td>' +
            '<td class="font-monospace small">' + esc(e.Cell || '') + '</td>' +
            '<td class="small">' + oldNew + '</td>' +
            '<td class="small text-wrap" style="max-width:420px">' + esc(e.Reason || '') + '</td></tr>';
        }).join('');
      });
  }

  // ── Кнопки-инструменты ──
  function runTool(url, confirmText, done) {
    if (confirmText && !window.confirm(confirmText)) return;
    var out = $('toolOutput');
    out.style.display = 'block';
    out.textContent = 'выполняется…';
    fetch(url, { method: 'POST' })
      .then(function (r) {
        return r.json().catch(function () { return r.text().then(function (t) { throw new Error(t); }); });
      })
      .then(function (j) {
        out.textContent = (j && j.text) ? j.text : JSON.stringify(j, null, 2);
        if (done) done(j);
        loadState();
      })
      .catch(function (err) {
        out.textContent = 'Ошибка: ' + err.message;
      });
  }

  function switchMode(mode) {
    var warns = {
      apply: 'Переключить контур в режим APPLY?\n\nБандит начнёт менять пороги входа в бою (по одному шагу с окном наблюдения), ночной автоподбор включится. Риск-параметры не трогаются; при потере самоокупаемости система вернётся в observe сама.',
      observe: 'Переключить контур в режим OBSERVE?\n\nСтатистика и предложения продолжат копиться, пороги трогаться не будут.',
      off: 'Переключить контур в режим OFF?\n\nКонтур полностью замрёт (статистика сделок продолжит копиться для страницы).'
    };
    if (!window.confirm(warns[mode] || ('Переключить в ' + mode + '?'))) return;
    fetch('/api/tune/mode', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ mode: mode })
    }).then(function (r) {
      if (!r.ok) return r.text().then(function (t) { throw new Error(t); });
      return r.json();
    }).then(function () { loadState(); })
      .catch(function (err) { window.alert('Не удалось переключить режим: ' + err.message); });
  }

  function init() {
    $('btnRefresh').addEventListener('click', loadState);
    document.querySelectorAll('.btn-mode').forEach(function (b) {
      b.addEventListener('click', function () { switchMode(b.dataset.mode); });
    });
    $('btnEnrich').addEventListener('click', function () {
      runTool('/api/tune/enrich', null);
    });
    $('btnReport').addEventListener('click', function () {
      runTool('/api/tune/report', null);
    });
    $('btnReplay').addEventListener('click', function () {
      runTool('/api/tune/replay', null);
    });
    // «Подобрать сейчас» — фоновый грид-перебор параметров (эмуляция на live-данных).
    $('btnNight').addEventListener('click', function () {
      if (!confirm('Запустить перебор комбинаций параметров?\n\nФоновая эмуляция торговли на raw-данных live-торгов (портфель 10 000 000 ₽) с реплеем нейросети. Числовые параметры — шаг 0.1 с уточнением 0.01 вокруг лучшей, флаги — true/false. Может идти часы — прогресс виден ниже, есть отмена.'))
        return;
      startGrid();
    });
    $('btnNightSweep').addEventListener('click', function () {
      runTool('/api/tune/night', 'Запустить ночной автоподбор (канарейка)?\n\nКандидат после walk-forward-гейта будет поставлен на канарейку (применится только если окажется лучше живого профиля).');
    });
    $('btnMeta').addEventListener('click', function () {
      runTool('/api/tune/meta', null);
    });
    $('btnRollback').addEventListener('click', function () {
      runTool('/api/tune/rollback', 'Откатить последний применённый пакет корректировок?\n\nПрофиль вернётся к состоянию до последнего изменения (запись появится в журнале).');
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
        '<td class="font-monospace small" style="max-width:520px;white-space:normal">' + esc(c.desc || '') + '</td>' +
        '<td class="text-end">' + (c.n || 0) + '</td>' +
        '<td class="text-end ' + pnlCls + '">' + fmtRub(c.pnl) + '</td>' +
        '<td class="text-end">' + fmtNum(c.pf, 2) + '</td>' +
        '<td class="text-end">' + fmtNum(c.winPct || 0, 0) + '%</td>' +
        '<td class="text-end">' + fmtRub(-(c.maxDD || 0)) + '</td>' +
        '<td class="text-end">' + (c.testN ? fmtRub(c.testPnl) + ' (n=' + c.testN + ')' : '—') + '</td>' +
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
      var showApply = (!running && st.best) ? '' : 'none';
      var ap1 = $('btnGridApply'); if (ap1) ap1.style.display = showApply;
      var ap2 = $('btnGridApply2'); if (ap2) ap2.style.display = showApply;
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
      $('gridBestCfg').textContent = 'Конфигурация: min-score ' + fmtNum(b.cfg.minScore, 2) + ' · rvol ' + fmtNum(b.cfg.rvolMin, 2) +
        ' · композит-гейт ' + fmtNum(b.cfg.compGate, 2) + ' · контроль прибыли ' + (b.cfg.manageWinners ? 'вкл' : 'выкл') +
        ' · каскадный тейк ' + (b.cfg.scaleOut ? 'вкл' : 'выкл') +
        ' · период ' + (st.builtAt || '').slice(0, 16).replace('T', ' ');
      $('gridChart').innerHTML = dailyChart(b.dailyDays, b.dailyPnl);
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
    $('btnGridStart').addEventListener('click', function () {
      var full = $('gridMode') && $('gridMode').value === 'full';
      var msg = full
        ? 'Запустить ПОЛНЫЙ перебор?\n\nЯдро 10 осей картезиански: 62 208 комбинаций + координатные раунды и уточнение ≈ 62 500 прогонов. Ориентир: 1,5–3 часа (с кэшем сигналов). Портфель симуляции 10 000 000 ₽, реплей нейросети. Прогресс и ETA — в карточке, есть отмена.'
        : 'Запустить перебор?\n\nБыстрый режим: ядро 5 осей (864 комбинации) + координатные раунды по остальным 42 осям ≈ 1 250 прогонов, единицы минут. Портфель 10 000 000 ₽, реплей нейросети.';
      if (!confirm(msg))
        return;
      startGrid();
    });
    $('btnGridCancel').addEventListener('click', function () {
      if (!confirm('Отменить идущий перебор?')) return;
      postJSON('/api/tune/grid/cancel').then(pollGrid).catch(function () {});
    });
    var applyGrid = function () {
      if (!confirm('Закрепить лучшие параметры как автонастроенные?\n\nБаза min-score/rvol обновится (только ужесточение против флагов), пер-тикерные пороги запишутся в таблицу политик; каждая корректировка — в журнале.'))
        return;
      postJSON('/api/tune/grid/apply').then(function (r) {
        $('gridApplyNote').textContent = (r && r.text) || 'Закреплено';
        loadState();
      }).catch(function (e) { alert('Не закреплено: ' + e.message); });
    };
    $('btnGridApply').addEventListener('click', applyGrid);
    $('btnGridApply2').addEventListener('click', applyGrid);

    // ── Слоёный оптимизатор (06.10.2026) ──
    var optTimer = null;
    function pollOpt() {
      fetch('/api/tune/opt/state').then(function (r) { return r.json(); })
        .then(function (st) { renderOpt(st); })
        .catch(function () {});
    }
    function optCard(label, val, cls) {
      return '<div class="col-auto"><div class="card"><div class="card-body py-2 px-3">' +
        '<div class="small theme-muted">' + label + '</div>' +
        '<div class="h5 mb-0 ' + (cls || '') + '">' + val + '</div></div></div></div>';
    }
    function renderOpt(st) {
      var running = !!st.running;
      $('btnOptCancel').style.display = running ? '' : 'none';
      $('btnOptStart').disabled = running;
      $('optProgressWrap').style.display = (running || st.phase) && st.phase && st.phase !== 'готово' && st.phase !== 'ошибка' ? '' : 'none';
      $('optPhase').textContent = st.phase || '—';
      if (st.phaseNote) $('optPhase').textContent += ' — ' + st.phaseNote;
      $('optEta').textContent = st.etaSec > 0 ? 'ETA ' + fmtEta(st.etaSec) : '';
      $('optBar').style.width = (st.pct || 0) + '%';
      $('optCounts').textContent = st.total ? ('наборов ' + st.done + '/' + st.total + ' · прогонов ' + (st.runs || 0) + (st.skipped ? ' (дублей пропущено ' + st.skipped + ')' : '')) : '—';
      var hasRes = st.verdict || st.best;
      $('optResult').style.display = hasRes ? '' : 'none';
      if (!hasRes) return;
      var v = $('optVerdict');
      v.textContent = st.verdict || '';
      v.className = st.verdict && st.verdict.indexOf('НЕТ ВАЛИДНОЙ') === 0 ? 'alert alert-danger py-2 small' : 'alert alert-success py-2 small';
      var b = st.best || {};
      $('optBestCards').innerHTML =
        optCard('Фитнес', fmtNum(b.fitness, 0)) +
        optCard('Expectancy, ₽/сделку', fmtNum(b.expect, 0), b.expect >= 0 ? 'text-success' : 'text-danger') +
        optCard('t-статистика', fmtNum(b.tStat, 2)) +
        optCard('Сделок', b.n || 0) +
        optCard('test сделок', b.nTest || 0) +
        optCard('DD, %', fmtNum((b.dd || 0) * 100, 1), 'text-danger') +
        optCard('PF', fmtNum(b.pf, 2)) +
        optCard('test P/L, ₽', fmtRub(b.testPnl || 0), (b.testPnl || 0) >= 0 ? 'text-success' : 'text-danger');
      $('optBestCfg').textContent = b.desc || '';
      $('btnOptApply').style.display = b.valid ? '' : 'none';
      var folds = st.folds || [];
      $('optFolds').innerHTML = folds.length ? folds.map(function (f, i) {
        return '<tr><td>' + (i + 1) + '</td><td>' + f.optStart + ' … ' + f.optEnd + '</td><td>' + f.valStart + ' … ' + f.valEnd + '</td></tr>';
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
      $('optTop').innerHTML = top.length ? top.map(function (r, i) {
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
    $('btnOptStart').addEventListener('click', function () {
      if (!confirm('Запустить слоёный оптимизатор?\n\nДиагностика сигналов → слои (входы → выходы → риск → адаптация, TPE/ГА) → walk-forward топ-K → профили акций. Прогон валиден только при ≥ N_MIN сделках, DD ≤ 5% и дневном лимите. Прогресс, ETA и отмена — в карточке.'))
        return;
      postJSON('/api/tune/opt', { days: parseInt($('optDays').value, 10) || 60, top: parseInt($('optTop').value, 10) || 12 })
        .then(function () { if (!optTimer) optTimer = setInterval(pollOpt, 2000); pollOpt(); })
        .catch(function (e) { alert('Не запущено: ' + e.message); });
    });
    $('btnOptCancel').addEventListener('click', function () {
      if (!confirm('Отменить идущий оптимизатор?')) return;
      postJSON('/api/tune/opt/cancel').then(pollOpt).catch(function () {});
    });
    $('btnOptApply').addEventListener('click', function () {
      if (!confirm('Закрепить конфигурацию оптимизатора как автонастроенную?\n\nБаза min-score/rvol — только ужесточение против флагов; остальное — рекомендациями к флагам запуска.'))
        return;
      postJSON('/api/tune/opt/apply').then(function (r) {
        $('optApplyNote').textContent = (r && r.text) || 'Закреплено';
        loadState();
      }).catch(function (e) { alert('Не закреплено: ' + e.message); });
    });
    pollOpt(); // последний отчёт (если был)
    pollGrid(); // последний отчёт (если был)
    loadState();
    setInterval(loadState, 30000); // автообновление раз в 30 с
  }

  document.addEventListener('DOMContentLoaded', init);
})();
