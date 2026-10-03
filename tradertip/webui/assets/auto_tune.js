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
  function policyRow(key, p, level) {
    var tight = (p && (p.Forbidden || p.MinScoreSteps > 0 || p.RVOLSteps > 0 || p.TurnSteps > 0));
    var cls = tight ? 'table-warning' : '';
    var changed = p && p.LastChange ? p.LastChange.slice(0, 16).replace('T', ' ') : '—';
    var win = p && p.N ? Math.round(100 * (p.Wins || 0) / p.N) + '%' : '—';
    return '<tr class="' + cls + '">' +
      '<td class="font-monospace small">' + esc(key) + '</td>' +
      '<td class="small">' + level + '</td>' +
      '<td>' + (p.MinScoreSteps ? '+' + fmtNum(p.MinScoreSteps * 0.05) : '<span class="theme-muted">0</span>') + '</td>' +
      '<td>' + (p.RVOLSteps ? '+' + fmtNum(p.RVOLSteps * 0.1) : '<span class="theme-muted">0</span>') + '</td>' +
      '<td>' + (p.TurnSteps ? '×' + fmtNum(Math.pow(1.5, p.TurnSteps)) : '<span class="theme-muted">×1</span>') + '</td>' +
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
    $('btnNight').addEventListener('click', function () {
      runTool('/api/tune/night', 'Запустить ночной автоподбор сейчас?\n\nКандидат после walk-forward-гейта будет поставлен на 5-дневную канарейку (применится только если окажется лучше живого профиля).');
    });
    $('btnMeta').addEventListener('click', function () {
      runTool('/api/tune/meta', null);
    });
    $('btnRollback').addEventListener('click', function () {
      runTool('/api/tune/rollback', 'Откатить последний применённый пакет корректировок?\n\nПрофиль вернётся к состоянию до последнего изменения (запись появится в журнале).');
    });
    loadState();
    setInterval(loadState, 30000); // автообновление раз в 30 с
  }

  document.addEventListener('DOMContentLoaded', init);
})();
