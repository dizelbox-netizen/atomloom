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

    // Статусы таблицы «Инструменты»: свежесть обогащения, версия таблицы политик.
    var enr = st.enriched;
    var eSt = $('toolStEnrich');
    if (eSt) eSt.textContent = (enr && enr.files) ? ('архив: ' + enr.files + ' дн., ' + enr.trades + ' сделок') : 'не запускалось';
    var rb = $('toolStRollback');
    if (rb) rb.textContent = 'текущая версия таблицы политик: v' + st.version + ', режим ' + (st.mode || '—');
    renderPolicies(st);
    renderStockTune(st);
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
    var tight = (p && (p.forbidden || p.minScoreSteps > 0 || p.rvolSteps > 0 || p.turnSteps > 0 || p.extraSteps > 0));
    var cls = tight ? 'table-warning' : '';
    var changed = p && p.lastChange ? p.lastChange.slice(0, 16).replace('T', ' ') : '—';
    var win = p && p.n ? Math.round(100 * (p.wins || 0) / p.n) + '%' : '—';
    var gates = gateDesc(p && p.Gates);
    return '<tr class="' + cls + '">' +
      '<td class="font-monospace small">' + esc(key) + '</td>' +
      '<td class="small">' + level + '</td>' +
      '<td>' + (p.minScoreSteps ? '+' + fmtNum(p.minScoreSteps * 0.05) : '<span class="theme-muted">0</span>') + '</td>' +
      '<td>' + (p.rvolSteps ? '+' + fmtNum(p.rvolSteps * 0.1) : '<span class="theme-muted">0</span>') + '</td>' +
      '<td>' + (p.turnSteps ? '×' + fmtNum(Math.pow(1.5, p.turnSteps)) : '<span class="theme-muted">×1</span>') + '</td>' +
      '<td class="small">' + (gates ? esc(gates) : '<span class="theme-muted">—</span>') + '</td>' +
      '<td>' + (p.forbidden ? '<span class="badge text-bg-danger">запрет</span>' : '<span class="theme-muted">—</span>') + '</td>' +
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
      body.innerHTML = '<tr><td colspan="10" class="text-center theme-muted py-3">политик нет — движок работает на флаговых дефолтах</td></tr>';
      return;
    }
    body.innerHTML = rows.join('');
  }

  // ── Индивидуальная настройка бумаг (stock-tune) ──
  function renderStockTune(st) {
    var body = $('stockTuneBody');
    if (!body) return;
    var list = st.stockTune || [];
    if (!list.length) {
      body.innerHTML = '<tr><td colspan="7" class="text-center theme-muted py-3">индивидуальных правил нет — все бумаги торгуются на общих порогах (пересчёт: <code>--stock-tune=30</code>)</td></tr>';
      return;
    }
    body.innerHTML = list.map(function (r) {
      var ms = r.minScoreSteps ? '+' + (r.minScoreSteps * 0.05).toFixed(2) : '—';
      var rv = r.rvolSteps ? '+' + (r.rvolSteps * 0.10).toFixed(2) : '—';
      var cg = r.compGateSteps ? '−' + (r.compGateSteps * 0.05).toFixed(2) : '—';
      var oos = (r.baseExp >= 0 ? '+' : '') + r.baseExp.toFixed(2) + '% → ' +
        (r.tunedExp >= 0 ? '+' : '') + r.tunedExp.toFixed(2) + '%';
      return '<tr><td><b>' + esc(r.ticker) + '</b></td><td>' + esc(r.character || '—') + '</td>' +
        '<td>' + ms + '</td><td>' + rv + '</td><td>' + cg + '</td>' +
        '<td class="' + (r.tunedExp > r.baseExp ? 'text-success' : '') + '">' + oos + '</td>' +
        '<td>' + (r.testN || '—') + '</td></tr>';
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
  // Всё важное дублируется в баннер #tuneFlash и прокручивается к нему:
  // маленькие подписи в заголовках карточек легко пропустить.
  function showNote(id, text, isErr) {
    var el = $(id);
    if (el) {
      el.textContent = text;
      el.style.color = isErr ? 'var(--bs-danger)' : '';
      if (el.id === 'toolOutput') {
        el.style.display = 'block';
        var det = el.closest('details');
        if (det) det.open = true;
      }
    }
    var flash = $('#tuneFlash');
    if (flash) {
      flash.textContent = text;
      flash.className = 'alert py-2 small mb-3 ' + (isErr ? 'alert-danger' : 'alert-success');
      flash.style.display = 'block';
      try { flash.scrollIntoView({ behavior: 'smooth', block: 'center' }); } catch (e) {}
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
        return r.json().catch(function () { return r.text().then(function (t) { throw new Error(t); }); });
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
      ['Стоп-вето (совет при стопе)', 'stopVetoComp', 2],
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
      // «Закреплять нечего» (лучший конфиг не сильнее базы, применимых ячеек нет):
      // кнопки скрыты, причина — рядом; вместо закрепления — готовая строка
      // флагов запуска с копированием (путь применения ослабляющей конфигурации).
      // После закрепления (appliedFor — маркер этого отчёта) кнопки тоже скрыты:
      // повторное закрепление бессмысленно и дублировало бы журнал ячеек.
      var canApply = !!st.best && !st.applyBlocked && !st.appliedFor;
      var showApply = (!running && canApply) ? '' : 'none';
      var ap1 = $('btnGridApply'); if (ap1) ap1.style.display = showApply;
      var ap2 = $('btnGridApply2'); if (ap2) ap2.style.display = showApply;
      var cf = $('btnCopyFlags');
      if (cf) {
        cf.style.display = (!running && st.best && st.applyBlocked && st.applyFlags) ? '' : 'none';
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
          stEl.className = 'alert alert-success py-2 small mb-2';
          stEl.innerHTML = '<span class="badge text-bg-success me-1">ПРИМЕНЕНА</span>' +
            'Найденная прибыльная комбинация закреплена ' + esc(st.appliedFor) + ' как база самонастройки и торгуется сейчас' +
            (vn ? ' · от флагов запуска отличается в ' + vn + ' параметр(ах)' : '');
        } else if (st.applyBlocked) {
          stEl.className = 'alert alert-danger py-2 small mb-2';
          stEl.innerHTML = '<span class="badge text-bg-danger me-1">НЕ ПРИМЕНЕНА</span>' + esc(st.applyBlocked);
        } else {
          stEl.className = 'alert alert-warning py-2 small mb-2';
          stEl.innerHTML = '<span class="badge text-bg-warning me-1">НЕ ПРИМЕНЕНА</span>' +
            'Прибыльная комбинация найдена, но не применена — закрепить можно кнопкой «Закрепить как автонастроенную»' +
            (vn ? ' · от текущей отличается в ' + vn + ' параметр(ах) (см. таблицу)' : '');
        }
        stEl.style.display = '';
      }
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
    confirmBtn($('btnGridStart'), function () { startGrid(); });
    confirmBtn($('btnNight'), function () { startGrid(); }); // дубль-кнопка «Подобрать сейчас» (инструменты)
    confirmBtn($('btnGridCancel'), function () {
      postJSON('/api/tune/grid/cancel').then(pollGrid).catch(function () {});
    });
    var applyGrid = function (btn) {
      postJSON('/api/tune/grid/apply').then(function (r) {
        var msg = (r && r.text) || 'Закреплено';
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
        ['P/L (NET)', fmtRub(rep.pnl) + ' ₽', rep.pnl >= 0 ? 'text-success' : 'text-danger'],
        ['Profit factor', fmtNum(rep.pf, 2), ''],
        ['Сделок', String(rep.trades || 0), ''],
        ['Win rate', fmtNum(rep.winPct || 0, 1) + '%', ''],
        ['Ожидание', fmtRub(rep.expect || 0) + ' ₽/сд', (rep.expect || 0) >= 0 ? 'text-success' : 'text-danger'],
        ['Просадка', fmtRub(-(rep.maxDD || 0)) + ' ₽', ''],
        ['Buy&Hold', fmtNum(rep.buyHold || 0, 1) + '%', '']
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
      $('checkChart').innerHTML = dailyChart(rep.dailyDays, rep.dailyPnl || []);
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
    var optLastError = '';
    function renderOpt(st) {
      var running = !!st.running;
      $('btnOptCancel').style.display = running ? '' : 'none';
      $('btnOptStart').disabled = running;
      $('optProgressWrap').style.display = (running || st.phase) && st.phase && st.phase !== 'готово' && st.phase !== 'ошибка' ? '' : 'none';
      $('optPhase').textContent = st.phase || '—';
      if (st.phaseNote) $('optPhase').textContent += ' — ' + st.phaseNote;
      // Ошибка запуска — на карточке и в баннере (раньше текст ошибки не
      // рендерился вообще: пользователь видел только «Фаза: ошибка»).
      if (st.error) {
        $('optPhase').textContent = 'Ошибка: ' + st.error;
        $('optPhase').style.color = 'var(--bs-danger)';
        if (optLastError !== st.error) {
          optLastError = st.error;
          showNote('#optApplyNote', st.error, true);
          showNote('#tuneFlash', 'Оптимизатор: ' + st.error, true);
        }
      } else {
        $('optPhase').style.color = '';
      }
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
      postJSON('/api/tune/opt', { days: parseInt($('optDays').value, 10) || 60, top: parseInt($('optTop').value, 10) || 12 })
        .then(function () { if (!optTimer) optTimer = setInterval(pollOpt, 2000); pollOpt(); })
        .catch(function (e) { showNote('#optApplyNote', 'Не запущено: ' + (e.message || 'ошибка'), true); });
    });
    confirmBtn($('btnOptCancel'), function () {
      postJSON('/api/tune/opt/cancel').then(pollOpt).catch(function () {});
    });
    confirmBtn($('btnOptApply'), function () {
      postJSON('/api/tune/opt/apply').then(function (r) {
        var msg = (r && r.text) || 'Закреплено';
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
