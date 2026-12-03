/* Умные Острова — templates: интерактивные активности уроков */
'use strict';
const TEMPLATES = {};

/* нормализация варианта ответа: строка «🪺 В гнезде» → {t: ...} (фикс пустых кнопок) */
function normOpt(o) {
  if (typeof o === 'string') {
    const m = o.match(/^(\p{Extended_Pictographic}️?‍?\p{Extended_Pictographic}*)\s*(.*)$/u);
    return m && m[1] ? { e: m[1], t: m[2] } : { t: o };
  }
  return o;
}

/* ---------- 1. CARDS: карточки со звуком ---------- */
TEMPLATES.cards = function (stage, step, ctx) {
  const items = step.items; let idx = 0;
  function render() {
    stage.dataset.idx = idx;
    const it = items[idx];
    stage.innerHTML = `
      <div class="task-title">${step.title || 'Смотри и слушай 👂'}</div>
      <div class="big-emoji" id="card-big">${it.e}</div>
      <div class="card-cap">${it.t || ''}<small>${it.sub || ''}</small></div>
      <button class="hear-btn" id="card-hear">🔊 Послушать</button>
      <button class="next-btn solid" id="card-next">${idx === items.length - 1 ? 'Играть дальше ▶️' : 'Дальше ▶️'}</button>`;
    const speak = () => { if (it.say !== false) say(it.main || it.t, step.lang || 'ru'); };
    $('#card-big').onclick = $('#card-hear').onclick = () => { sndTap(); speak(); };
    $('#card-next').onclick = () => {
      sndTap(); ctx.onRound(true);
      idx++;
      if (idx < items.length) render(); else ctx.onDone();
    };
    speak();
  }
  render();
};

/* ---------- 2. QUIZ: универсальный вопрос с вариантами ---------- */
TEMPLATES.quiz = function (stage, step, ctx) {
  const rounds = step.rounds; let ri = 0, locked = false;
  function render() {
    stage.dataset.ri = ri;
    const r = rounds[ri]; locked = false;
    const ncls = r.opts.length <= 2 ? 'c2' : r.opts.length === 3 ? 'c3' : 'c4';
    stage.innerHTML = `
      <div class="task-title">${r.q}</div>
      ${r.sub ? `<div class="task-sub">${r.sub}</div>` : ''}
      <div class="feedback-banner" id="fb"></div>
      <div class="opt-grid ${ncls}" id="opts"></div>
      ${r.play ? `<button class="hear-btn" id="replay">🔊 Ещё раз</button>` : ''}`;
    const box = $('#opts');
    r.opts.forEach((raw, k) => {
      const o = normOpt(raw);
      const b = document.createElement('button');
      b.className = 'opt' + (r.opts.length > 3 ? ' small' : '');
      b.innerHTML = (o.e ? `<span class="o-emoji">${o.e}</span>` : '') + `<span>${o.t || ''}</span>`;
      if (!o.e && !o.t) b.classList.add('empty-opt');
      b.onclick = () => {
        if (locked) return;
        if (k === r.a) {
          locked = true;
          b.classList.add('right'); sndOk(); $('#fb').textContent = r.yes || 'Правильно! 🎉';
          sparkAt(b, 12);
          if (Math.random() < .3) confetti(26);
          ctx.onRound(true);
          setTimeout(() => { ri++; if (ri < rounds.length) render(); else ctx.onDone(); }, 750);
        } else {
          b.classList.add('wrong'); sndNo(); $('#fb').textContent = r.no || 'Ещё разок 🙂';
          if (ctx.onWrong) ctx.onWrong();
          setTimeout(() => b.classList.remove('wrong'), 450);
        }
      };
      box.appendChild(b);
    });
    if (r.play) {
      const playIt = () => { if (r.play.notes) playMelody(r.play.notes, r.play.tempo || 340); if (r.play.clap) claps(r.play.clap); };
      $('#replay').onclick = () => { sndTap(); playIt(); };
      playIt();
    }
    if (r.say) try { say(r.say, r.lang || 'ru'); } catch (e) {}
  }
  render();
};

/* ---------- 3. SORT: разложи по местам ---------- */
TEMPLATES.sort = function (stage, step, ctx) {
  const items = shuffle(mkRng('srt' + step.title + step.items.length), step.items);
  let ii = 0;
  function render() {
    stage.dataset.ii = ii;
    stage.dataset.bin = it.bin;
    const it = items[ii];
    stage.innerHTML = `
      <div class="task-title">${step.title}</div>
      <div class="task-sub">Куда это положить? Нажми на картинку, потом на место.</div>
      <div class="big-emoji" id="srt-item">${it.e}<div class="card-cap">${it.t || ''}</div></div>
      <div class="feedback-banner" id="fb"></div>
      <div class="bin-row" style="grid-template-columns:repeat(${Math.min(step.bins.length, 4)},1fr)">
        ${step.bins.map((b, k) => `<button class="bin" data-k="${k}"><span class="b-emoji">${b.e}</span>${b.t}</button>`).join('')}
      </div>`;
    $('#srt-item').onclick = () => { sndTap(); if (it.say) say(it.say, it.lang || 'ru'); };
    stage.querySelectorAll('.bin').forEach(b => {
      b.onclick = () => {
        if (+b.dataset.k === it.bin) {
          b.classList.add('right'); sndOk(); ctx.onRound(true);
          setTimeout(() => { ii++; if (ii < items.length) render(); else ctx.onDone(); }, 650);
        } else { b.classList.add('wrong'); sndNo(); if (ctx.onWrong) ctx.onWrong(); setTimeout(() => b.classList.remove('wrong'), 450); }
      };
    });
    if (it.say) try { say(it.say, it.lang || 'ru'); } catch (e) {}
  }
  render();
};

/* ---------- 4. COUNT: посчитай, сколько ---------- */
TEMPLATES.count = function (stage, step, ctx) {
  const rounds = step.rounds; let ri = 0;
  const THINGS = ['🍎', '⭐', '🐟', '🦋', '🍓', '🌼', '🎈', '🍪'];
  function render() {
    stage.dataset.ri = ri;
    const r = rounds[ri];
    const n = r.n;
    const thing = r.thing || THINGS[Math.floor(Math.random() * THINGS.length)];
    const emojis = Array.from({ length: n }, () => `<span>${thing}</span>`).join('');
    stage.innerHTML = `
      <div class="task-title">Сколько их? 🧮</div>
      <div class="count-q">${emojis}</div>
      <div class="feedback-banner" id="fb"></div>
      <div class="num-pad" id="pad"></div>`;
    const pad = $('#pad');
    const nums = shuffle(mkRng('cnt' + ri + n), Array.from({ length: Math.min(10, Math.max(6, n + 3)) }, (_, k) => k + 1)).slice(0, 6);
    if (!nums.includes(n)) nums[Math.floor(Math.random() * nums.length)] = n;
    shuffle(mkRng('cnt2' + ri), nums).forEach(num => {
      const b = document.createElement('button');
      b.className = 'num'; b.textContent = num;
      b.onclick = () => {
        if (num === n) {
          b.classList.add('right'); sndOk(); $('#fb').textContent = `Верно! ${thing === '⭐' ? 'Звёздочек' : 'Предметов'}: ${n}`;
          ctx.onRound(true);
          setTimeout(() => { ri++; if (ri < rounds.length) render(); else ctx.onDone(); }, 700);
        } else { b.classList.add('wrong'); sndNo(); if (ctx.onWrong) ctx.onWrong(); setTimeout(() => b.classList.remove('wrong'), 420); }
      };
      pad.appendChild(b);
    });
    // озвучка вопроса
    try { say('Сколько тут? Посчитай!', 'ru'); } catch (e) {}
  }
  const thing = pick1(mkRng('th' + (step.seed || '')), THINGS);
  render();
};

/* ---------- 5. ROBOT: маршрут для робота ---------- */
TEMPLATES.robot = function (stage, step, ctx) {
  const mazes = step.mazes; let mi = 0;
  const DIRS = { up: [0, -1, '⬆️'], down: [0, 1, '⬇️'], left: [-1, 0, '⬅️'], right: [1, 0, '➡️'] };
  function render() {
    stage.dataset.mi = mi;
    const m = mazes[mi];
    const { w, h, walls, start, goal } = m;
    let cmds = [];
    let robot = { ...start };
    stage.innerHTML = `
      <div class="task-title">${step.title || 'Составь маршрут для робота 🤖'}</div>
      <div class="task-sub">Нажимай стрелки, чтобы задать путь до ⭐, потом «Пуск!»</div>
      <div class="robot-wrap">
        <div class="robot-grid" id="rgrid" style="grid-template-columns:repeat(${w},1fr)"></div>
        <div class="cmd-col">
          <div class="cmd-pad">
            <span></span><button class="cmd" data-d="up">⬆️</button><span></span>
            <button class="cmd" data-d="left">⬅️</button><button class="cmd" data-d="down">⬇️</button><button class="cmd" data-d="right">➡️</button>
          </div>
          <div class="cmd-list" id="clist"></div>
          <button class="big-btn green" id="rgo">Пуск! ▶️</button>
        </div>
      </div>
      <div class="feedback-banner" id="fb"></div>`;
    const grid = $('#rgrid');
    function cellFree(x, y) {
      if (x < 0 || y < 0 || x >= w || y >= h) return false;
      return !walls.some(wl => wl[0] === x && wl[1] === y);
    }
    function drawGrid() {
      grid.innerHTML = '';
      for (let y = 0; y < h; y++) for (let x = 0; x < w; x++) {
        const c = document.createElement('div');
        c.className = 'rcell';
        if (walls.some(wl => wl[0] === x && wl[1] === y)) c.classList.add('wall');
        if (goal.x === x && goal.y === y) { c.classList.add('goal'); c.textContent = '⭐'; }
        if (robot.x === x && robot.y === y) c.textContent = c.classList.contains('goal') ? '🤖' : '🤖';
        grid.appendChild(c);
      }
    }
    function drawCmds() {
      $('#clist').innerHTML = cmds.map(d => `<span title="убрать">${DIRS[d][2]}</span>`).join('');
      $$('#clist span').forEach((s, k) => { s.onclick = () => { sndTap(); cmds.splice(k, 1); drawCmds(); }; });
    }
    stage.querySelectorAll('.cmd').forEach(b => {
      b.onclick = () => { sndTap(); cmds.push(b.dataset.d); drawCmds(); };
    });
    $('#rgo').onclick = () => {
      if (!cmds.length) { $('#fb').textContent = 'Сначала выбери стрелки!'; return; }
      $('#rgo').disabled = true;
      let i = 0, ok = true;
      robot = { ...start };
      const step = () => {
        if (i >= cmds.length) {
          if (robot.x === goal.x && robot.y === goal.y) {
            sndOk(); $('#fb').textContent = 'Робот на месте! 🎉'; confetti(40);
            ctx.onRound(true);
            setTimeout(() => { mi++; if (mi < mazes.length) { $('#rgo').disabled = false; render(); } else ctx.onDone(); }, 800);
          } else {
            sndNo(); $('#fb').textContent = 'Робот не дошёл до ⭐ — попробуй ещё!';
            setTimeout(() => { robot = { ...start }; drawGrid(); $('#rgo').disabled = false; }, 600);
          }
          return;
        }
        const [dx, dy] = DIRS[cmds[i]];
        const nx2 = robot.x + dx, ny2 = robot.y + dy;
        if (!cellFree(nx2, ny2)) {
          sndNo(); ok = false;
          $('#fb').textContent = 'Ой, робот врезался! Убери лишнюю стрелку.';
          if (ctx.onWrong) ctx.onWrong();
          setTimeout(() => { robot = { ...start }; drawGrid(); $('#rgo').disabled = false; }, 700);
          return;
        }
        robot.x = nx2; robot.y = ny2; drawGrid(); beep(500 + i * 30, 0.06, 'triangle', 0.1);
        i++;
        setTimeout(step, 340);
      };
      step();
    };
    drawGrid(); drawCmds();
  }
  render();
};

/* ---------- 6. WORD: собери слово (буквы/слоги) ---------- */
TEMPLATES.word = function (stage, step, ctx) {
  const rounds = step.rounds; let ri = 0;
  function render() {
    stage.dataset.ri = ri;
    const r = rounds[ri];
    const parts = r.parts; // массив букв или слогов
    const decoys = r.decoys || [];
    const pool = shuffle(mkRng('w' + ri + r.word), [...parts, ...decoys]);
    let filled = [];
    stage.dataset.fp = 0;
    stage.innerHTML = `
      <div class="task-title">${step.title || 'Собери слово 🔤'}</div>
      <div class="big-emoji">${r.e || '🔤'}</div>
      <div class="card-cap">${r.ru || ''}</div>
      <div class="word-slots" id="slots"></div>
      <div class="letter-pool" id="pool"></div>
      <div class="feedback-banner" id="fb"></div>`;
    const slots = $('#slots'), poolEl = $('#pool');
    function drawSlots() {
      slots.innerHTML = '';
      parts.forEach((p, k) => {
        const s = document.createElement('div');
        s.className = 'slot' + (k < filled.length ? ' filled' : '');
        if (k < filled.length) s.textContent = filled[k];
        slots.appendChild(s);
      });
    }
    pool.forEach((p, k) => {
      const b = document.createElement('button');
      b.className = 'letter-tile'; b.textContent = p;
      b.onclick = () => {
        if (filled.length >= parts.length) return;
        if (p === parts[filled.length]) {
          filled.push(p); b.classList.add('used'); sndTap(); stage.dataset.fp = filled.length; drawSlots();
          if (filled.length === parts.length) {
            sndOk(); $('#fb').textContent = `Молодец! ${r.ru || r.word}!`; confetti(35);
            try { say(r.say || r.word, r.lang || 'ru'); } catch (e) {}
            ctx.onRound(true);
            setTimeout(() => { ri++; if (ri < rounds.length) render(); else ctx.onDone(); }, 950);
          }
        } else { b.classList.add('used'); sndNo(); if (ctx.onWrong) ctx.onWrong(); setTimeout(() => b.classList.remove('used'), 380); }
      };
      poolEl.appendChild(b);
    });
    drawSlots();
    if (r.say) try { say(r.say, r.lang || 'ru'); } catch (e) {}
  }
  render();
};

/* ---------- 7. RHYTHM: ритм — послушай и выложи ---------- */
TEMPLATES.rhythm = function (stage, step, ctx) {
  const rounds = step.rounds; let ri = 0;
  function render() {
    stage.dataset.ri = ri;
    const r = rounds[ri];
    const pat = r.pattern;
    stage.innerHTML = `
      <div class="task-title">${step.title || 'Послушай ритм и повтори 🥁'}</div>
      <div class="task-sub">Нажми 🔊, запомни, где были хлопки, и нажми на эти кружки</div>
      <div class="rhythm-pad" id="rpad"></div>
      <div class="feedback-banner" id="fb"></div>
      <div class="sim-btns" style="justify-content:center">
        <button class="hear-btn" id="rplay">🔊 Послушать</button>
        <button class="big-btn green" id="rcheck">Готово! ✅</button>
      </div>`;
    const pad = $('#rpad');
    const sel = new Array(pat.length).fill(false);
    pat.forEach((_, k) => {
      const b = document.createElement('button');
      b.className = 'beat'; b.textContent = '🖐️';
      b.onclick = () => { sndTap(); sel[k] = !sel[k]; b.classList.toggle('on', sel[k]); };
      pad.appendChild(b);
    });
    const playIt = () => {
      claps(pat, r.tempo || 380);
      const beats = pad.children;
      pat.forEach((v, k) => setTimeout(() => { beats[k].classList.add('cur'); setTimeout(() => beats[k].classList.remove('cur'), 200); }, k * (r.tempo || 380)));
    };
    $('#rplay').onclick = () => { sndTap(); playIt(); };
    $('#rcheck').onclick = () => {
      const okr = sel.every((s, k) => s === !!pat[k]);
      if (okr) { sndOk(); $('#fb').textContent = 'Точный ритм! 🥁🎉'; confetti(35); ctx.onRound(true); setTimeout(() => { ri++; if (ri < rounds.length) render(); else ctx.onDone(); }, 750); }
      else { sndNo(); $('#fb').textContent = 'Не совсем — послушай ещё разок 🙂'; if (ctx.onWrong) ctx.onWrong(); }
    };
    setTimeout(playIt, 350);
  }
  render();
};

/* ---------- 8. MELODY: сыграй мелодию по подсказке ---------- */
TEMPLATES.melody = function (stage, step, ctx) {
  const rounds = step.rounds; let ri = 0;
  stage.dataset.ri = ri; stage.dataset.pos = 0;
  const KEYS = ['C4', 'D4', 'E4', 'F4', 'G4', 'A4', 'B4', 'C5'];
  const RU = { C4: 'До', D4: 'Ре', E4: 'Ми', F4: 'Фа', G4: 'Соль', A4: 'Ля', B4: 'Си', C5: 'До↑' };
  function render() {
    const r = rounds[ri];
    const notes = r.notes;
    let pos = 0;
    stage.dataset.pos = 0;
    stage.innerHTML = `
      <div class="task-title">${step.title || 'Сыграй мелодию 🎹'}</div>
      <div class="task-sub">🎵 ${r.song} — нажми 🔊, потом повторяй: подсвечиваю следующую клавишу</div>
      <div class="keys" id="keys" data-nosnd="1"></div>
      <div class="feedback-banner" id="fb"></div>
      <div class="sim-btns" style="justify-content:center">
        <button class="hear-btn" id="mplay">🔊 Послушать</button>
        <button class="big-btn" id="mhint">💡 Подсказка</button>
      </div>`;
    const keys = $('#keys');
    const keyEls = {};
    KEYS.forEach(n => {
      const b = document.createElement('button');
      b.className = 'key'; b.textContent = RU[n];
      b.onclick = () => {
        playNote(n); b.classList.add('hit'); setTimeout(() => b.classList.remove('hit'), 220);
        if (n === notes[pos]) {
          pos++; stage.dataset.pos = pos; ctx.onRound(true);
          if (pos >= notes.length) {
            sndOk(); $('#fb').textContent = `Сыграл «${r.song}»! 🎉`; confetti(40);
            setTimeout(() => { ri++; stage.dataset.ri = ri; if (ri < rounds.length) render(); else ctx.onDone(); }, 800);
          } else highlight();
        } else if (r.strict !== true) { /* свободная игра — не ругаем */ }
        else { sndNo(); }
      };
      keyEls[n] = b; keys.appendChild(b);
    });
    function highlight() {
      Object.values(keyEls).forEach(k => k.classList.remove('hint'));
      if (notes[pos] && keyEls[notes[pos]]) keyEls[notes[pos]].classList.add('hint');
    }
    $('#mplay').onclick = () => { sndTap(); playMelody(notes, r.tempo || 360); };
    $('#mhint').onclick = () => { sndTap(); highlight(); playNote(notes[pos]); };
    highlight();
    setTimeout(() => playMelody(notes, r.tempo || 360), 400);
  }
  render();
};

/* ---------- 9. PAINT: раскраска по номерам ---------- */
TEMPLATES.paint = function (stage, step, ctx) {
  const arts = step.arts; let ai = 0;
  function render() {
    const art = arts[ai];
    const colors = art.colors; // [{c:'#..'}]
    let selColor = 0;
    const rows = art.grid.length, cols = art.grid[0].length;
    stage.innerHTML = `
      <div class="task-title">${step.title || 'Раскрась по номерам 🎨'}</div>
      <div class="task-sub">Выбери цвет внизу и закрась клетки с таким же номером</div>
      <div class="paint-grid" id="pgrid" style="grid-template-columns:repeat(${cols},1fr)"></div>
      <div class="palette" id="ppal"></div>
      <div class="feedback-banner" id="fb"></div>`;
    const grid = $('#pgrid'), pal = $('#ppal');
    let left = 0;
    stage.dataset.pn = -1;
    art.grid.forEach((row, y) => row.forEach((n, x) => {
      const c = document.createElement('div');
      c.className = 'pcell'; c.textContent = n > 0 ? n : '';
      c.dataset.n = n;
      if (n > 0) left++;
      c.onclick = () => {
        if (n <= 0 || c.classList.contains('filled')) return;
        if (selColor + 1 === n) {
          c.classList.add('filled'); c.style.background = colors[selColor].c; sndTap();
          ctx.onRound(true);
          left--; stage.dataset.pn = left;
          if (left === 0) { sndOk(); $('#fb').textContent = 'Картина готова! 🖼️✨'; confetti(45); setTimeout(() => { ai++; if (ai < arts.length) render(); else ctx.onDone(); }, 850); }
        } else { sndNo(); c.style.outline = '3px solid #e74c3c'; if (ctx.onWrong) ctx.onWrong(); setTimeout(() => c.style.outline = '', 350); }
      };
      grid.appendChild(c);
    }));
    colors.forEach((col, k) => {
      const s = document.createElement('button');
      s.className = 'swatch' + (k === 0 ? ' sel' : '');
      s.style.background = col.c;
      s.onclick = () => { sndTap(); selColor = k; $$('.swatch').forEach(x => x.classList.remove('sel')); s.classList.add('sel'); };
      pal.appendChild(s);
    });
  }
  render();
};

/* ---------- 10. MIX: смешай цвета ---------- */
TEMPLATES.mix = function (stage, step, ctx) {
  const rounds = step.rounds; let ri = 0;
  function render() {
    stage.dataset.ri = ri;
    const r = rounds[ri];
    stage.innerHTML = `
      <div class="task-title">${step.title || 'Смешай краски 🌈'}</div>
      <div class="mix-stage">${r.a} + ${r.b} = ❓</div>
      <div class="feedback-banner" id="fb"></div>
      <div class="opt-grid c${Math.min(4, r.opts.length)}" id="opts"></div>`;
    const box = $('#opts');
    r.opts.forEach((o, k) => {
      const b = document.createElement('button');
      b.className = 'opt';
      b.innerHTML = `<span class="o-emoji">${o.e}</span><span>${o.t}</span>`;
      b.onclick = () => {
        if (k === r.a) {
          b.classList.add('right'); sndOk();
          stage.querySelector('.mix-stage').innerHTML = `${r.a} + ${r.b} = ${o.e} <span style="font-size:.6em">${o.t}!</span>`;
          confetti(30); ctx.onRound(true);
          setTimeout(() => { ri++; stage.dataset.ri = ri; if (ri < rounds.length) render(); else ctx.onDone(); }, 900);
        } else { b.classList.add('wrong'); sndNo(); if (ctx.onWrong) ctx.onWrong(); setTimeout(() => b.classList.remove('wrong'), 420); }
      };
      box.appendChild(b);
    });
    try { say(r.say || `Смешаем ${r.aT} и ${r.bT}. Что получится?`, 'ru'); } catch (e) {}
  }
  render();
};

/* ---------- 11. MEMORY: найди пары ---------- */
TEMPLATES.memory = function (stage, step, ctx) {
  const PACKS = ['🍎','🚗','🐶','🌟','🐟','🎈','🦋','🍓'];
  const pairs = step.pairs || 6;
  const chosen = shuffle(mkRng('mem' + (step.seed || '')), PACKS).slice(0, pairs);
  let deck = shuffle(mkRng('memd' + (step.seed || '')), [...chosen, ...chosen]);
  let open = [], matched = 0, lock = false;
  stage.dataset.mm = 0;
  const cols = pairs <= 4 ? 3 : 4;
  stage.innerHTML = `
    <div class="task-title">${step.title || 'Найди пары 🃏'}</div>
    <div class="mem-grid" id="mgrid" style="grid-template-columns:repeat(${cols},1fr);max-width:${cols * 86}px"></div>`;
  const grid = $('#mgrid');
  deck.forEach((e, k) => {
    const c = document.createElement('button');
    c.className = 'mem-card'; c.textContent = '❓'; c.dataset.e = e;
    c.onclick = () => {
      if (lock || c.classList.contains('open') || c.classList.contains('matched')) return;
      sndTap(); c.classList.add('open'); c.textContent = e; open.push({ el: c, e });
      if (open.length === 2) {
        lock = true;
        if (open[0].e === open[1].e) {
          setTimeout(() => {
            open.forEach(o => o.el.classList.add('matched'));
            sndOk(); matched++; stage.dataset.mm = matched; ctx.onRound(true); open = []; lock = false;
            if (matched === pairs) { confetti(40); $('#fb2') && 0; setTimeout(() => ctx.onDone(), 500); }
          }, 350);
        } else {
          setTimeout(() => { open.forEach(o => { o.el.classList.remove('open'); o.el.textContent = '❓'; }); open = []; lock = false; sndNo(); if (ctx.onWrong) ctx.onWrong(); }, 750);
        }
      }
    };
    grid.appendChild(c);
  });
};

/* ---------- 12. MOVE: тело и движение ---------- */
TEMPLATES.move = function (stage, step, ctx) {
  const rounds = step.rounds; let ri = 0;
  function render() {
    stage.dataset.ri = ri;
    const r = rounds[ri]; 
    if (r.mode === 'pose') {
      stage.innerHTML = `
        <div class="task-title">${step.title || 'Повтори позу 🧘'}</div>
        <div class="pose-card">
          <div class="pose-emoji">${r.e}</div>
          <div class="card-cap" style="color:#17324d">${r.q}</div>
          <div class="pose-timer" id="ptimer"></div>
        </div>
        <button class="next-btn solid" id="pose-ok" style="background:#fff;color:#17324d">Подержал(а)! ✅</button>`;
      let t = r.sec || 3;
      const tm = $('#ptimer');
      const iv = setInterval(() => {
        t--; if (tm) tm.textContent = t > 0 ? t + '…' : '💪';
        if (t <= 0) { clearInterval(iv); sndOk(); confetti(25); ctx.onRound(true); setTimeout(() => { ri++; if (ri < rounds.length) render(); else ctx.onDone(); }, 650); }
      }, 1000);
      $('#pose-ok').onclick = () => { sndTap(); };
    } else if (r.mode === 'side') {
      stage.innerHTML = `
        <div class="task-title">${r.q}</div>
        <div class="big-emoji" style="font-size:clamp(70px,20vw,110px)">${r.e}</div>
        <div class="feedback-banner" id="fb"></div>
        <div class="side-btns">
          <button class="opt" data-s="${r.leftIs}">${r.leftE || '⬅️'}</button>
          <button class="opt" data-s="${!r.leftIs}">${r.rightE || '➡️'}</button>
        </div>`;
      let done = false;
      stage.querySelectorAll('.side-btns .opt').forEach(b => {
        b.onclick = () => {
          if (done) return;
          if (b.dataset.s === 'true') {
            done = true; b.classList.add('right'); sndOk(); confetti(25); ctx.onRound(true);
            setTimeout(() => { ri++; if (ri < rounds.length) render(); else ctx.onDone(); }, 700);
          } else { b.classList.add('wrong'); sndNo(); if (ctx.onWrong) ctx.onWrong(); setTimeout(() => b.classList.remove('wrong'), 420); }
        };
      });
    } else if (r.mode === 'taps') {
      stage.innerHTML = `
        <div class="task-title">${r.q}</div>
        <div class="big-emoji" id="tap-big" style="cursor:pointer">${r.e}</div>
        <div class="feedback-banner" id="fb">${r.need} нажатий: 0</div>`;
      let n = 0;
      stage.dataset.tp = 0;
      $('#tap-big').onclick = () => {
        n++; stage.dataset.tp = n; beep(500 + n * 60, 0.06, 'triangle', 0.12);
        $('#fb').textContent = `${r.need} нажатий: ${n}`;
        if (n >= r.need) { sndOk(); confetti(30); ctx.onRound(true); setTimeout(() => { ri++; if (ri < rounds.length) render(); else ctx.onDone(); }, 650); }
      };
    }
  }
  render();
};

/* ---------- 13. SIM: вау-симуляции (порт из прототипа) ---------- */
let simToken = 0;
TEMPLATES.sim = function (stage, step, ctx) {
  simToken++;
  const my = simToken;
  const which = step.which;
  let simDone = false;
  const simFinish = () => { if (!simDone) { simDone = true; ctx.onRound(true); ctx.onDone(); } };
  const st = (html) => { if (simToken === my) stage.innerHTML = html; };
  function loop(draw) {
    (function f() { if (simToken !== my || player.closed) return; draw(); requestAnimationFrame(f); })();
  }
  const pos = (canvas, W, H) => e => {
    const r = canvas.getBoundingClientRect();
    const p = e.touches ? e.touches[0] : e;
    return { x: (p.clientX - r.left) * (W / r.width), y: (p.clientY - r.top) * (H / r.height) };
  };
  const fact = (id, text) => `<div class="fact-box" id="${id}" style="display:none">${text}</div>`;
  const tog = (id) => { const f = $('#' + id); if (f) f.style.display = f.style.display === 'block' ? 'none' : 'block'; sndTap(); };

  if (which === 'ph1') {
    const P = { touch: null, power: false, t: 0, played: false };
    st(`
      <div class="task-title">Проводи пальцем по шару! ⚡</div>
      <canvas id="cv" class="sim" width="640" height="430"></canvas>
      <div class="sim-btns" style="justify-content:center">
        <button class="big-btn purple" id="b1">Больше молний! 💥</button>
        <button class="big-btn" id="b2">💡 Почему так?</button>
        <button class="big-btn green" id="b3">Посмотрел(а)! ✅</button>
      </div>
      ${fact('fct', '⚡ Внутри шара — <b>плазма</b>: газ из заряженных частичек. Электрод в центре «толкает» их, а твоя рука — удобный выход наружу, поэтому все молнии летят именно к пальцу!')}`);
    const cv = $('#cv'), g = cv.getContext('2d');
    stage.dataset.sim = 0;
    const bump = () => { stage.dataset.sim = +(stage.dataset.sim || 0) + 1; };
    const onMove = e => { e.preventDefault(); P.touch = pos(cv, 640, 430)(e); };
    cv.addEventListener('pointermove', onMove);
    cv.addEventListener('pointerdown', onMove);
    cv.addEventListener('pointerleave', () => P.touch = null);
    cv.addEventListener('pointerup', () => P.touch = null);
    $('#b1').onclick = () => { bump(); P.power = true; sndWow(); $('#b1').textContent = 'МАКСИМУМ! 🌟'; setTimeout(() => { P.power = false; const b = $('#b1'); if (b) b.textContent = 'Больше молний! 💥'; }, 4000); };
    $('#b2').onclick = () => tog('fct');
    $('#b3').onclick = () => { sndTap(); simFinish(); };
    loop(() => {
      const ctx = g, W = 640, H = 430, cx = W / 2, cy = H / 2 + 6, R = 172;
      P.t += .016;
      ctx.fillStyle = '#141a3d'; ctx.fillRect(0, 0, W, H);
      ctx.fillStyle = '#0e1230'; ctx.beginPath(); ctx.ellipse(cx, H - 26, 210, 26, 0, 0, 7); ctx.fill();
      const gr = ctx.createRadialGradient(cx - 50, cy - 60, 20, cx, cy, R);
      gr.addColorStop(0, 'rgba(150,170,255,.28)'); gr.addColorStop(.75, 'rgba(60,70,160,.16)'); gr.addColorStop(1, 'rgba(20,25,70,.4)');
      ctx.beginPath(); ctx.arc(cx, cy, R, 0, 7); ctx.fillStyle = gr; ctx.fill();
      let tx, ty;
      if (P.touch) { tx = P.touch.x; ty = P.touch.y; }
      else { tx = cx + Math.sin(P.t * 1.3) * R * .62 + Math.sin(P.t * .61) * 24; ty = cy + Math.cos(P.t * 1.7) * R * .58; }
      const n = P.power ? 11 : 5;
      for (let b = 0; b < n; b++) {
        const ang = b * (Math.PI * 2 / n) + P.t * .5;
        const ex = tx + Math.cos(ang) * (10 + Math.random() * 26), ey = ty + Math.sin(ang) * (10 + Math.random() * 26);
        const segs = 14, hue = 265 + Math.random() * 70;
        ctx.beginPath(); ctx.moveTo(cx, cy);
        for (let s = 1; s <= segs; s++) {
          const t = s / segs;
          const px = cx + (ex - cx) * t + (s < segs ? (Math.random() - .5) * 44 * (1 - t * .4) : 0);
          const py = cy + (ey - cy) * t + (s < segs ? (Math.random() - .5) * 44 * (1 - t * .4) : 0);
          ctx.lineTo(px, py);
        }
        ctx.strokeStyle = `hsla(${hue},100%,72%,.9)`;
        ctx.lineWidth = 1.6 + Math.random() * 1.4;
        ctx.shadowColor = `hsla(${hue},100%,65%,.95)`; ctx.shadowBlur = 14;
        ctx.stroke(); ctx.shadowBlur = 0;
      }
      ctx.beginPath(); ctx.arc(tx, ty, 16, 0, 7); ctx.fillStyle = 'rgba(200,150,255,.5)'; ctx.fill();
      ctx.beginPath(); ctx.arc(cx, cy, 20, 0, 7);
      const eg = ctx.createRadialGradient(cx, cy, 2, cx, cy, 20);
      eg.addColorStop(0, '#fff'); eg.addColorStop(1, '#ff7b3d');
      ctx.fillStyle = eg; ctx.shadowColor = '#ffb03d'; ctx.shadowBlur = 24; ctx.fill(); ctx.shadowBlur = 0;
      ctx.fillStyle = '#23294f'; ctx.beginPath(); ctx.ellipse(cx, cy + R - 8, 64, 18, 0, 0, 7); ctx.fill();
      ctx.beginPath(); ctx.ellipse(cx - 58, cy - 84, 46, 26, -.6, 0, 7); ctx.fillStyle = 'rgba(255,255,255,.16)'; ctx.fill();
    });
  }

  else if (which === 'ph2') {
    const P = { mx: 320, my: 215, tx: 320, ty: 215, dragging: false, filings: [] };
    for (let i = 0; i < 620; i++) P.filings.push({ x: 24 + Math.random() * 592, y: 24 + Math.random() * 382, a: Math.random() * Math.PI, len: 7 + Math.random() * 5 });
    st(`
      <div class="task-title">Возьми магнит и води им! 🧲</div>
      <canvas id="cv" class="sim" width="640" height="430"></canvas>
      <div class="sim-btns" style="justify-content:center">
        <button class="big-btn" id="b2">💡 Почему так?</button>
        <button class="big-btn green" id="b3">Всё понятно! ✅</button>
      </div>
      ${fact('fct', '🧲 Магнитное поле — невидимые линии между полюсами N и S. Каждая опилка поворачивается вдоль своей линии, поэтому вместе они рисуют узор поля — как стрелочки-компасы!')}`);
    const cv = $('#cv'), g = cv.getContext('2d');
    cv.addEventListener('pointerdown', e => { const p = pos(cv, 640, 430)(e); P.dragging = true; P.tx = p.x; P.ty = p.y; try { cv.setPointerCapture(e.pointerId); } catch (x) {} });
    cv.addEventListener('pointermove', e => { if (!P.dragging) return; e.preventDefault(); const p = pos(cv, 640, 430)(e); P.tx = p.x; P.ty = p.y; });
    cv.addEventListener('pointerup', () => P.dragging = false);
    $('#b2').onclick = () => tog('fct');
    $('#b3').onclick = () => { sndTap(); simFinish(); };
    loop(() => {
      const ctx = g, W = 640, H = 430;
      P.mx += (P.tx - P.mx) * .22; P.my += (P.ty - P.my) * .22;
      const L = 74, half = L / 2;
      const nx = P.mx, ny = P.my - half - 6, sx = P.mx, sy = P.my + half + 6;
      ctx.fillStyle = '#101636'; ctx.fillRect(0, 0, W, H);
      for (const f of P.filings) {
        const d1x = f.x - nx, d1y = f.y - ny, r1 = Math.max(18, Math.hypot(d1x, d1y));
        const d2x = f.x - sx, d2y = f.y - sy, r2 = Math.max(18, Math.hypot(d2x, d2y));
        const fxv = d1x / (r1 * r1) - d2x / (r2 * r2), fyv = d1y / (r1 * r1) - d2y / (r2 * r2);
        const target = Math.atan2(fyv, fxv);
        let da = target - f.a;
        while (da > Math.PI / 2) da -= Math.PI;
        while (da < -Math.PI / 2) da += Math.PI;
        f.a += da * .18;
        const dx = Math.cos(f.a) * f.len / 2, dy = Math.sin(f.a) * f.len / 2;
        ctx.strokeStyle = Math.min(r1, r2) < 150 ? 'rgba(190,205,255,.95)' : 'rgba(150,165,210,.55)';
        ctx.lineWidth = 1.6;
        ctx.beginPath(); ctx.moveTo(f.x - dx, f.y - dy); ctx.lineTo(f.x + dx, f.y + dy); ctx.stroke();
      }
      ctx.save(); ctx.translate(P.mx, P.my);
      const r = 16, rr = (x, y, w, h) => { ctx.beginPath(); ctx.moveTo(x + r, y); ctx.arcTo(x + w, y, x + w, y + h, r); ctx.arcTo(x + w, y + h, x, y + h, r); ctx.arcTo(x, y + h, x, y, r); ctx.arcTo(x, y, x + w, y, r); ctx.closePath(); };
      rr(-26, -L / 2, 52, L); ctx.clip();
      ctx.fillStyle = '#ff5a4e'; ctx.fillRect(-26, -L / 2, 52, L / 2);
      ctx.fillStyle = '#4a7dff'; ctx.fillRect(-26, 0, 52, L / 2);
      ctx.restore();
      ctx.fillStyle = '#fff'; ctx.font = '900 22px sans-serif'; ctx.textAlign = 'center';
      ctx.fillText('N', P.mx, P.my - L / 2 + 30);
      ctx.fillText('S', P.mx, P.my + L / 2 - 12);
    });
  }

  else if (which === 'ch1') {
    const P = { soda: false, vinegar: false, erupting: 0, particles: [], steam: [], shake: 0 };
    st(`
      <div class="task-title">Сначала сода, потом уксус — что будет? 🌋</div>
      <canvas id="cv" class="sim" width="640" height="430"></canvas>
      <div class="sim-btns" style="justify-content:center">
        <button class="big-btn" id="b0">Насыпать соду 🥄</button>
        <button class="big-btn purple" id="b1">Налить уксус 🧴</button>
        <button class="big-btn" id="b2">💡 Почему так?</button>
        <button class="big-btn green" id="b3" style="display:none">Проверь себя! ✅</button>
      </div>
      ${fact('fct', '🌋 Сода и уксус при встрече рождают <b>углекислый газ</b>. Пузырьков всё больше — и пена убегает из жерла, как лава!')}`);
    const cv = $('#cv'), g = cv.getContext('2d');
    const bump = () => { stage.dataset.sim = +(stage.dataset.sim || 0) + 1; };
    $('#b0').onclick = () => {
      if (P.erupting || P.soda) return;
      bump();
      P.soda = true; sndTap(); say('Сода! Сыпь-сыпь', 'ru'); $('#b0').style.display = 'none';
    };
    $('#b1').onclick = () => {
      if (P.erupting || P.vinegar) return;
      if (!P.soda) { say('Сначала насыпь соду!', 'ru'); sndNo(); return; }
      bump();
      P.vinegar = true; sndTap(); say('Уксус... Приготовься!', 'ru'); $('#b1').style.display = 'none';
      setTimeout(() => { P.erupting = 1; sndWow(); $('#b3').style.display = ''; bump(); }, 900);
    };
    $('#b2').onclick = () => tog('fct');
    $('#b3').onclick = () => { sndTap(); simFinish(); };
    loop(() => {
      const ctx = g, W = 640, H = 430, cx = W / 2, baseY = H - 40;
      ctx.fillStyle = '#0d3b4c'; ctx.fillRect(0, 0, W, H);
      ctx.save();
      if (P.erupting) { P.shake = Math.max(0, P.shake - .02); ctx.translate((Math.random() - .5) * 6 * P.shake, (Math.random() - .5) * 4 * P.shake); }
      ctx.fillStyle = '#14535e'; ctx.fillRect(0, baseY, W, H - baseY);
      ctx.beginPath(); ctx.moveTo(cx - 150, baseY); ctx.lineTo(cx - 44, 130); ctx.lineTo(cx + 44, 130); ctx.lineTo(cx + 150, baseY); ctx.closePath();
      const vg = ctx.createLinearGradient(0, 130, 0, baseY);
      vg.addColorStop(0, '#8a5a3b'); vg.addColorStop(1, '#6b4226');
      ctx.fillStyle = vg; ctx.fill();
      ctx.beginPath(); ctx.ellipse(cx, 132, 44, 13, 0, 0, 7);
      ctx.fillStyle = P.erupting ? '#ff7b3d' : (P.vinegar ? '#c9a2ff' : (P.soda ? '#f2f2f2' : '#3c2a1e'));
      ctx.fill();
      if (P.soda && !P.erupting) {
        ctx.fillStyle = '#fff';
        for (let i = 0; i < 26; i++) { const a = Math.random() * 7, rr = Math.random() * 34; ctx.beginPath(); ctx.arc(cx + Math.cos(a) * rr * .9, 130 + Math.sin(a) * 5, 2.4, 0, 7); ctx.fill(); }
      }
      if (P.erupting) {
        P.shake = Math.min(1, P.shake + .01);
        if (P.particles.length < 240) {
          for (let i = 0; i < 7; i++) {
            const side = Math.random() < .5 ? -1 : 1;
            P.particles.push({ x: cx + (Math.random() - .5) * 56, y: 126 + Math.random() * 10, vx: side * (1 + Math.random() * 3.4), vy: -5 - Math.random() * 5.5, r: 5 + Math.random() * 9, kind: Math.random() < .6 ? 'foam' : 'lava', life: 240 });
          }
          if (Math.random() < .4) P.steam.push({ x: cx + (Math.random() - .5) * 60, y: 120, r: 10 + Math.random() * 14, vy: -1 - Math.random() * 1.6, a: .55 });
        }
      }
      P.particles = P.particles.filter(p => p.life-- > 0 && p.y < baseY + 10);
      for (const p of P.particles) {
        p.x += p.vx; p.y += p.vy;
        if (p.y > 150) { p.vy += .12; p.vx *= .985; }
        ctx.beginPath(); ctx.arc(p.x, p.y, p.r, 0, 7);
        ctx.fillStyle = p.kind === 'foam' ? `rgba(255,240,250,${Math.min(1, p.life / 120)})` : `rgba(255,${90 + Math.random() * 60},40,${Math.min(1, p.life / 120)})`;
        ctx.fill();
      }
      P.steam = P.steam.filter(s => s.a > .02);
      for (const s of P.steam) {
        s.y += s.vy; s.r += .5; s.a -= .008;
        ctx.beginPath(); ctx.arc(s.x, s.y, s.r, 0, 7);
        ctx.fillStyle = `rgba(230,240,255,${s.a})`; ctx.fill();
      }
      ctx.restore();
      if (P.erupting) { ctx.fillStyle = '#fff'; ctx.font = '900 20px sans-serif'; ctx.textAlign = 'center'; ctx.fillText('ИЗВЕРЖЕНИЕ! 🌋', cx, 44); }
    });
  }

  else if (which === 'ch2') {
    const CUPS = [
      { id: 'lemon', e: '🍋', name: 'Лимон', result: '#ff5d8f', label: 'КИСЛОТА!', say: 'Лимон — кислота! Сок стал розовым' },
      { id: 'water', e: '💧', name: 'Вода', result: '#8d6bd8', label: 'НЕЙТРАЛЬНО', say: 'Вода — ничего не поменялось' },
      { id: 'soap', e: '🧼', name: 'Мыло', result: '#2fbf9b', label: 'ЩЁЛОЧЬ!', say: 'Мыло — щёлочь! Сок стал зелёным' },
    ];
    const tapped = {};
    st(`
      <div class="task-title">В кружках — фиолетовый сок капусты. Нажимай! 🫐</div>
      <div style="display:flex;gap:10px;justify-content:center;flex-wrap:wrap" id="cups">
        ${CUPS.map(c => `
          <button class="opt" style="width:150px;flex-direction:column" data-id="${c.id}">
            <span class="o-emoji">${c.e}</span>
            <span class="liq" style="width:58px;height:66px;border-radius:12px 12px 20px 20px;background:#8d6bd8;border:3px solid rgba(0,0,0,.15);transition:background 1.2s"></span>
            <span>${c.name}</span>
          </button>`).join('')}
      </div>
      <div class="feedback-banner" id="fb">Нажми на лимон 🍋</div>
      <div class="sim-btns" style="justify-content:center">
        <button class="big-btn" id="b2">💡 Почему так?</button>
        <button class="big-btn green" id="b3" style="display:none">Проверь себя! ✅</button>
      </div>
      ${fact('fct', '🫐 Сок красной капусты — <b>волшебный детектив</b>: рядом с кислотой он розовый, со щёлочью — зелёный. Так химики узнают, кислое вещество или нет!')}`);
    stage.dataset.sim = 0;
    const bump = () => { stage.dataset.sim = +(stage.dataset.sim || 0) + 1; };
    $('#cups').querySelectorAll('.opt').forEach(b => {
      b.onclick = () => {
        const id = b.dataset.id;
        if (tapped[id]) return;
        const c = CUPS.find(x => x.id === id);
        bump();
        tapped[id] = true;
        b.querySelector('.liq').style.background = c.result;
        sndWow(); confetti(25); say(c.say, 'ru');
        $('#fb').innerHTML = `${c.e} ${c.name}: <b>${c.label}</b>`;
        if (Object.keys(tapped).length === CUPS.length) {
          $('#fb').innerHTML = 'Капустный сок — волшебный детектив кислот! 🕵️';
          $('#b3').style.display = '';
        }
      };
    });
    $('#b2').onclick = () => tog('fct');
    $('#b3').onclick = () => { sndTap(); simFinish(); };
  }

  else if (which === 'ph3') { // статическое электричество
    const P = { charge: 0, px: 320, py: 120, down: false, lastX: 0, bits: [], crackle: 0 };
    for (let i = 0; i < 26; i++) P.bits.push({ x: 40 + Math.random() * 560, y: 300 + Math.random() * 90, vx: 0, vy: 0, stuck: false, e: Math.random() < .5 ? '📄' : '🧻' });
    st(`
      <div class="task-title">Потри палочку о волосы — зарядись! 🎈</div>
      <canvas id="cv" class="sim" width="640" height="430"></canvas>
      <div class="sim-btns" style="justify-content:center">
        <button class="big-btn" id="b2">💡 Почему так?</button>
        <button class="big-btn green" id="b3">Всё понятно! ✅</button>
      </div>
      ${fact('fct', '⚡ Когда тёршь предметы друг о друга, на них скапливаются <b>заряды</b>. Заряженная палочка притягивает бумажки, а твои волосы встают дыбом — они тянутся друг к другу!')}`);
    const cv = $('#cv'), g = cv.getContext('2d');
    const onDown = e => { const p = pos(cv, 640, 430)(e); P.down = true; P.px = p.x; P.py = p.y; P.lastX = p.x; try { cv.setPointerCapture(e.pointerId); } catch (x) {} };
    const onMove = e => { if (!P.down) return; e.preventDefault(); const p = pos(cv, 640, 430)(e); P.charge = Math.min(1, P.charge + Math.abs(p.x - P.lastX) / 500); P.lastX = p.x; P.px = p.x; P.py = p.y; if (Math.random() < .4) beep(1400 + Math.random() * 900, 0.03, 'square', 0.05); };
    const onUp = () => P.down = false;
    cv.addEventListener('pointerdown', onDown); cv.addEventListener('pointermove', onMove); cv.addEventListener('pointerup', onUp);
    $('#b2').onclick = () => tog('fct');
    $('#b3').onclick = () => { sndTap(); simFinish(); };
    stage.dataset.sim = 0;
    const bump = () => { stage.dataset.sim = +(stage.dataset.sim || 0) + 1; };
    cv.addEventListener('pointermove', bump);
    loop(() => {
      const ctx2 = g, W = 640, H = 430;
      ctx2.fillStyle = '#191b3a'; ctx2.fillRect(0, 0, W, H);
      // палочка (следует за пальцем)
      const stickX = P.px, stickY = P.py;
      ctx2.save(); ctx2.translate(stickX, stickY); ctx2.rotate(-.5);
      ctx2.fillStyle = '#e8a34c'; ctx2.fillRect(-70, -7, 140, 14);
      ctx2.fillStyle = '#c9862f'; ctx2.fillRect(-70, 3, 140, 4);
      if (P.charge > .15) {
        for (let s = 0; s < P.charge * 8; s++) {
          const a = Math.random() * Math.PI * 2, rr = 60 + Math.random() * 50;
          ctx2.strokeStyle = `hsla(${250 + Math.random() * 60},100%,75%,${.5 * P.charge})`;
          ctx2.beginPath(); ctx2.moveTo(0, 0);
          ctx2.lineTo(Math.cos(a) * rr, Math.sin(a) * rr); ctx2.stroke();
        }
      }
      ctx2.restore();
      // бумажки тянутся к заряженной палочке
      for (const b of P.bits) {
        const d = Math.hypot(b.x - stickX, b.y - stickY);
        if (P.charge > .3 && d < 320) {
          const f = P.charge * 2.2 / Math.max(40, d);
          b.vx += (stickX - b.x) / d * f; b.vy += (stickY - b.y) / d * f - .18;
        }
        b.vx *= .96; b.vy = b.vy * .96 + .05;
        b.x += b.vx; b.y += b.vy;
        if (b.y > H - 14) { b.y = H - 14; b.vy = 0; b.vx *= .8; }
        if (b.x < 12) b.x = 12; if (b.x > W - 12) b.x = W - 12;
        ctx2.save(); ctx2.translate(b.x, b.y); ctx2.rotate(b.vx * .4);
        ctx2.font = '20px sans-serif'; ctx2.textAlign = 'center'; ctx2.fillText(b.e, 0, 6);
        ctx2.restore();
      }
      // волосы на подставке
      ctx2.fillStyle = '#3a3f6e'; ctx2.fillRect(0, H - 12, W, 12);
      ctx2.fillStyle = '#fff'; ctx2.font = '600 15px sans-serif'; ctx2.textAlign = 'left';
      ctx2.fillText('Заряд: ' + '⚡'.repeat(Math.round(P.charge * 6) || (P.charge > 0 ? 1 : 0)), 16, 30);
    });
  }

  else if (which === 'ph4') { // свет и радуга
    const P = { ang: 0, bright: 1, t: 0 };
    const COLORS = ['#ff0000', '#ff8800', '#ffee00', '#00c814', '#0064ff', '#3c00ff', '#8b00ff'];
    st(`
      <div class="task-title">Пусти белый свет через призму! 🌈</div>
      <canvas id="cv" class="sim" width="640" height="430"></canvas>
      <div class="sim-btns" style="justify-content:center">
        <button class="big-btn purple" id="b1">Ярче! ✨</button>
        <button class="big-btn" id="b2">💡 Почему так?</button>
        <button class="big-btn green" id="b3">Красота! ✅</button>
      </div>
      ${fact('fct', '🌈 Белый свет — это <b>смесь всех цветов</b>. Призма преломляет каждый цвет под своим углом: чуть-чуть по-разному — и свет раскладывается в радугу из 7 цветов!')}`);
    const cv = $('#cv'), g = cv.getContext('2d');
    stage.dataset.sim = 0;
    const bump = () => { stage.dataset.sim = +(stage.dataset.sim || 0) + 1; };
    cv.addEventListener('pointerdown', e => { bump(); const p = pos(cv, 640, 430)(e); P.ang = (p.x / 640 - .5) * 1.2; });
    cv.addEventListener('pointermove', e => { if (e.buttons || e.pressure > 0) { bump(); const p = pos(cv, 640, 430)(e); P.ang = (p.x / 640 - .5) * 1.2; } });
    $('#b1').onclick = () => { bump(); P.bright = Math.min(2, P.bright + .35); sndWow(); };
    $('#b2').onclick = () => tog('fct');
    $('#b3').onclick = () => { sndTap(); simFinish(); };
    loop(() => {
      const ctx2 = g, W = 640, H = 430, cx = W / 2, cy = H / 2;
      P.t += .016;
      ctx2.fillStyle = '#101228'; ctx2.fillRect(0, 0, W, H);
      // белый луч
      ctx2.strokeStyle = `rgba(255,255,255,${.85 * Math.min(1, P.bright)})`;
      ctx2.lineWidth = 10 + 6 * Math.sin(P.t * 2);
      ctx2.shadowColor = '#fff'; ctx2.shadowBlur = 18;
      ctx2.beginPath(); ctx2.moveTo(0, cy); ctx2.lineTo(cx - 60, cy); ctx2.stroke();
      // призма
      ctx2.shadowBlur = 0;
      ctx2.save(); ctx2.translate(cx, cy); ctx2.rotate(P.ang * .3);
      ctx2.beginPath(); ctx2.moveTo(0, -66); ctx2.lineTo(56, 46); ctx2.lineTo(-56, 46); ctx2.closePath();
      const pg = ctx2.createLinearGradient(0, -66, 0, 46);
      pg.addColorStop(0, 'rgba(220,235,255,.95)'); pg.addColorStop(1, 'rgba(150,180,255,.55)');
      ctx2.fillStyle = pg; ctx2.fill();
      ctx2.strokeStyle = 'rgba(255,255,255,.8)'; ctx2.lineWidth = 2; ctx2.stroke();
      ctx2.restore();
      // веер цветов
      const spread = .62;
      COLORS.forEach((c, k) => {
        const a = P.ang * .5 + (k / (COLORS.length - 1) - .5) * spread;
        ctx2.strokeStyle = c; ctx2.globalAlpha = .85 * Math.min(1, P.bright);
        ctx2.lineWidth = 9; ctx2.shadowColor = c; ctx2.shadowBlur = 14;
        ctx2.beginPath(); ctx2.moveTo(cx + 18, cy + 6);
        ctx2.quadraticCurveTo(cx + 180, cy + a * 160, cx + 320, cy + a * 300);
        ctx2.stroke();
      });
      ctx2.shadowBlur = 0;
      ctx2.fillStyle = 'rgba(255,255,255,.85)'; ctx2.font = '700 14px sans-serif'; ctx2.textAlign = 'center';
      ctx2.fillText('белый свет', cx - 130, cy - 24);
      ctx2.fillText('7 цветов!', cx + 230, cy + P.ang * 300 + 40);
    });
  }

  else if (which === 'ch3') { // невидимые чернила
    const P = { stage: 0, reveal: 0 };
    st(`
      <div class="task-title">Тайное письмо: чернила-невидимки! 🕵️</div>
      <canvas id="cv" class="sim" width="640" height="430"></canvas>
      <div class="sim-btns" style="justify-content:center">
        <button class="big-btn" id="b0">✍️ Написать лимонным соком</button>
        <button class="big-btn purple" id="b1" style="display:none">🔥 Нагреть бумагу</button>
        <button class="big-btn" id="b2">💡 Почему так?</button>
        <button class="big-btn green" id="b3" style="display:none">Прочитал(а)! ✅</button>
      </div>
      ${fact('fct', '🍋 Лимонный сок — <b>невидимые чернила</b>: он почти прозрачный. При нагревании он темнеет раньше бумаги — и тайные буквы появляются! Так писали шпионы давних времён.')}`);
    const cv = $('#cv'), g = cv.getContext('2d');
    stage.dataset.sim = 0;
    const bump = () => { stage.dataset.sim = +(stage.dataset.sim || 0) + 1; };
    const MSG = 'ПРИВЕТ!';
    $('#b0').onclick = () => {
      if (P.stage !== 0) return; bump();
      P.stage = 1; sndTap(); say('Пишу лимонным соком...', 'ru');
      $('#b0').style.display = 'none'; $('#b1').style.display = '';
    };
    $('#b1').onclick = () => {
      if (P.stage !== 1) return; bump();
      P.stage = 2; sndWow(); say('Смотри, что проявляется!', 'ru');
      $('#b1').style.display = 'none'; $('#b3').style.display = '';
      const iv = setInterval(() => { P.reveal = Math.min(1, P.reveal + .02); if (P.reveal >= 1) clearInterval(iv); }, 30);
    };
    $('#b2').onclick = () => tog('fct');
    $('#b3').onclick = () => { sndTap(); simFinish(); };
    loop(() => {
      const ctx2 = g, W = 640, H = 430;
      ctx2.fillStyle = P.stage === 2 ? `rgb(${247 - P.reveal * 30},${240 - P.reveal * 40},${225 - P.reveal * 50})` : '#f7f0e1';
      ctx2.fillRect(0, 0, W, H);
      // невидимая надпись
      ctx2.save();
      ctx2.font = '900 92px sans-serif'; ctx2.textAlign = 'center'; ctx2.textBaseline = 'middle';
      if (P.stage === 2 && P.reveal > 0) {
        ctx2.fillStyle = `rgba(140,86,32,${P.reveal * .9})`;
        ctx2.shadowColor = 'rgba(140,86,32,.6)'; ctx2.shadowBlur = P.reveal * 16;
        ctx2.fillText(MSG, W / 2, H / 2 - 10);
      } else if (P.stage === 1) {
        ctx2.fillStyle = 'rgba(255,255,240,.35)';
        ctx2.fillText(MSG, W / 2, H / 2 - 10);
      }
      ctx2.restore();
      // утюг при нагреве
      if (P.stage === 2) {
        const hx = W / 2 - 200 + P.reveal * 400;
        ctx2.font = '56px sans-serif'; ctx2.textAlign = 'center';
        ctx2.fillText('🔺', hx, H - 60);
        ctx2.font = '30px sans-serif';
        for (let s = 0; s < 3; s++) { ctx2.fillStyle = `rgba(255,${120 + Math.random() * 100},60,${.5 - s * .12})`; ctx2.beginPath(); ctx2.arc(hx + (Math.random() - .5) * 30, H - 110 - s * 24, 5 + s * 3, 0, 7); ctx2.fill(); }
      }
      if (P.stage < 2) {
        ctx2.fillStyle = '#8b7d64'; ctx2.font = '600 18px sans-serif'; ctx2.textAlign = 'center';
        ctx2.fillText(P.stage === 0 ? 'Бумага пустая... или нет?' : 'Теперь нагрей!', W / 2, H - 40);
      }
    });
  }

  else if (which === 'ch4') { // слоёный напиток (плотность)
    const LIQ = [
      { id: 'honey', e: '🍯', name: 'Мёд', color: '#e8a33d', dens: 3, say: 'Мёд самый тяжёлый — упал на дно!' },
      { id: 'water', e: '💧', name: 'Вода', color: '#4aa3e8', dens: 2, say: 'Вода посередине!' },
      { id: 'oil', e: '🫗', name: 'Масло', color: '#f2d16b', dens: 1, say: 'Масло лёгкое — всплыло наверх!' },
    ];
    const P = { added: {}, settle: 0 };
    st(`
      <div class="task-title">Налей три жидкости — что будет? 🧴</div>
      <canvas id="cv" class="sim" width="640" height="430"></canvas>
      <div style="display:flex;gap:10px;justify-content:center;flex-wrap:wrap" id="pour">
        ${LIQ.map(l => `<button class="opt" data-id="${l.id}" style="width:130px;flex-direction:column"><span class="o-emoji">${l.e}</span><span>${l.name}</span></button>`).join('')}
      </div>
      <div class="feedback-banner" id="fb">Нажимай жидкости по очереди — они сами разложатся!</div>
      <div class="sim-btns" style="justify-content:center">
        <button class="big-btn" id="b2">💡 Почему так?</button>
        <button class="big-btn green" id="b3" style="display:none">Красиво! ✅</button>
      </div>
      ${fact('fct', '🥤 У жидкостей разная <b>плотность</b>. Мёд — тяжёлый, вода — средняя, масло — лёгкое. Тяжёлое опускается вниз, лёгкое всплывает — получаются слои, как в коктейле!')}`);
    const cv = $('#cv'), g = cv.getContext('2d');
    stage.dataset.sim = 0;
    const bump = () => { stage.dataset.sim = +(stage.dataset.sim || 0) + 1; };
    $('#pour').querySelectorAll('.opt').forEach(b => {
      b.onclick = () => {
        const id = b.dataset.id;
        if (P.added[id]) return;
        const l = LIQ.find(x => x.id === id);
        P.added[id] = { y: -40, ...l }; bump();
        sndTap(); try { say(l.say, 'ru'); } catch (e) {}
        const n = Object.keys(P.added).length;
        if (n === LIQ.length) { $('#b3').style.display = ''; $('#fb').innerHTML = 'Три слоя — как напиток космонавта! 🚀'; confetti(40); sndWow(); }
        else $('#fb').innerHTML = `${l.e} ${l.name} налито! Осталось ${LIQ.length - n}`;
      };
    });
    $('#b2').onclick = () => tog('fct');
    $('#b3').onclick = () => { sndTap(); simFinish(); };
    loop(() => {
      const ctx2 = g, W = 640, H = 430, bx = W / 2, bw = 170, top = 70, bh = 300;
      ctx2.fillStyle = '#151a38'; ctx2.fillRect(0, 0, W, H);
      ctx2.fillStyle = '#232a52'; ctx2.fillRect(bx - bw / 2 - 10, top - 10, bw + 20, bh + 20);
      // целевые позиции по плотности (снизу тяжёлые)
      const placed = Object.values(P.added).sort((a, b) => b.dens - a.dens);
      const layerH = bh / 3;
      placed.forEach((l, k) => {
        const targetY = top + bh - (k + 1) * layerH;
        l.y += (targetY - l.y) * .08;
        ctx2.fillStyle = l.color;
        ctx2.globalAlpha = .92;
        ctx2.fillRect(bx - bw / 2, l.y, bw, Math.min(layerH + 2, top + bh - l.y));
        ctx2.globalAlpha = 1;
        ctx2.font = '30px sans-serif'; ctx2.textAlign = 'center';
        ctx2.fillText(l.e, bx - bw / 2 + 28, l.y + layerH / 2 + 10);
        ctx2.fillStyle = 'rgba(255,255,255,.9)'; ctx2.font = '600 14px sans-serif';
        ctx2.fillText(l.name, bx + 14, l.y + layerH / 2 + 6);
      });
      ctx2.strokeStyle = 'rgba(255,255,255,.35)'; ctx2.lineWidth = 5;
      ctx2.strokeRect(bx - bw / 2, top, bw, bh);
      if (!Object.keys(P.added).length) {
        ctx2.fillStyle = 'rgba(255,255,255,.7)'; ctx2.font = '600 16px sans-serif'; ctx2.textAlign = 'center';
        ctx2.fillText('Пустой стакан — налей что-нибудь!', bx, top + bh / 2);
      }
    });
  }
};

/* ---------- 14. ORDER: расставь по порядку (алгоритмы, истории, числа) ---------- */
TEMPLATES.order = function (stage, step, ctx) {
  const rounds = step.rounds; let ri = 0;
  function render() {
    stage.dataset.ri = ri;
    const r = rounds[ri];
    const items = r.items; // правильный порядок
    const shuffled = shuffle(mkRng('ord' + (step.seed || '') + ri + r.q), items);
    let placed = 0;
    stage.innerHTML = `
      <div class="task-title">${step.title || 'Что за чем? 🔢'}</div>
      <div class="task-sub">${r.sub || 'Нажимай шаги по порядку'}</div>
      <div class="order-slots" id="oslots"></div>
      <div class="order-pool" id="opool"></div>
      <div class="feedback-banner" id="fb"></div>`;
    const slotsEl = $('#oslots'), poolEl = $('#opool');
    function drawSlots() {
      slotsEl.innerHTML = '';
      items.forEach((it, k) => {
        const s = document.createElement('div');
        s.className = 'order-slot' + (k < placed ? ' filled' : '');
        if (k < placed) s.textContent = items[k].e + ' ' + items[k].t;
        slotsEl.appendChild(s);
      });
    }
    shuffled.forEach(it => {
      const b = document.createElement('button');
      b.className = 'order-tile';
      b.innerHTML = `<span class="o-emoji">${it.e}</span><span>${it.t}</span>`;
      b.onclick = () => {
        if (it === items[placed]) {
          placed++; b.classList.add('used'); beep(500 + placed * 80, 0.09, 'triangle', 0.14);
          drawSlots();
          if (placed === items.length) {
            sndOk(); $('#fb').textContent = r.yes || 'По порядку! 🎉'; confetti(35);
            ctx.onRound(true);
            setTimeout(() => { ri++; if (ri < rounds.length) render(); else ctx.onDone(); }, 900);
          }
        } else {
          b.classList.add('wrong'); sndNo(); if (ctx.onWrong) ctx.onWrong();
          $('#fb').textContent = r.hint || 'Не с этого начинается — подумай!';
          setTimeout(() => b.classList.remove('wrong'), 450);
        }
      };
      poolEl.appendChild(b);
    });
    drawSlots();
    if (r.say) try { say(r.say, 'ru'); } catch (e) {}
  }
  render();
};

/* ---------- 15. ROBOTBUILD: собери робота (части по назначению) ---------- */
TEMPLATES.robotbuild = function (stage, step, ctx) {
  const rounds = step.rounds; let ri = 0, built = 0;
  stage.dataset.built = 0;
  function render() {
    stage.dataset.ri = ri;
    const r = rounds[ri];
    stage.innerHTML = `
      <div class="task-title">${step.title || 'Собери робота 🤖'}</div>
      <div class="task-sub">${r.q}</div>
      <div class="robot-build" id="rbuild">
        ${rounds.map((p, k) => `
          <div class="rb-slot ${k < ri ? 'filled' : ''}" data-k="${k}">
            <span class="rb-emoji">${k < ri ? p.part.e : '❔'}</span>
            <small>${p.part.label}</small>
          </div>`).join('')}
      </div>
      <div class="feedback-banner" id="fb"></div>
      <div class="opt-grid ${r.opts.length <= 2 ? 'c2' : r.opts.length === 3 ? 'c3' : 'c4'}" id="opts"></div>`;
    const box = $('#opts');
    r.opts.forEach((raw, k) => {
      const o = normOpt(raw);
      const b = document.createElement('button');
      b.className = 'opt';
      b.innerHTML = `<span class="o-emoji" style="font-size:34px">${o.e}</span><span>${o.t || ''}</span>`;
      b.onclick = () => {
        if (k === r.a) {
          b.classList.add('right'); sndOk(); sparkAt(b, 12);
          $('#fb').textContent = r.yes || `Есть! ${o.t || ''} на месте!`;
          stage.dataset.built = ri + 1;
          ctx.onRound(true);
          setTimeout(() => {
            ri++;
            if (ri < rounds.length) render();
            else {
              stage.querySelector('#rbuild').classList.add('alive');
              $('#fb').textContent = '🤖 Робот собран и оживает...';
              sndWow(); confetti(60); setTimeout(() => ctx.onDone(), 1300);
            }
          }, 800);
        } else {
          b.classList.add('wrong'); sndNo(); if (ctx.onWrong) ctx.onWrong();
          $('#fb').textContent = r.no || 'Эта деталь не сюда!';
          setTimeout(() => b.classList.remove('wrong'), 450);
        }
      };
      box.appendChild(b);
    });
  }
  render();
};

/* debug/test hook */
window.__X = { COURSES, TEMPLATES, player, store, getStars, isDone, openCourse, startLesson, gatePress, openGate, show, mkRng, nextAfterReward, quitLesson, PACKS, mascotStage, mascotSay, addStars, markDone, normOpt };
