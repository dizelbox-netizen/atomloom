// app.js — SPA: роутер, разделы, уроки
import { state, settings, persistSettings, completeLesson, markVisited, stats, resetProgress, exportProgress, importProgress, srsReview, srsDueList, addXp, currentLevel } from './store.js';
import { speak, listVoices, speechAvailable } from './speech.js';
import { renderExercise } from './exercises.js';

const app = document.getElementById('app');
const curriculumUrl = 'data/curriculum.json';
let curriculum = null;
let lessonsCache = {};

const esc = s => String(s ?? '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));

async function fetchJSON(url) {
  const r = await fetch(url);
  if (!r.ok) throw new Error(`${url}: HTTP ${r.status}`);
  return r.json();
}

async function ensureCurriculum() {
  if (!curriculum) curriculum = await fetchJSON(curriculumUrl);
  return curriculum;
}

async function loadWeek(n) {
  const key = 'w' + String(n).padStart(2, '0');
  if (!lessonsCache[key]) {
    lessonsCache[key] = await fetchJSON(`data/lessons/week-${String(n).padStart(2, '0')}.json`);
  }
  return lessonsCache[key];
}

// ---------- helpers ----------
function toast(msg) {
  const t = document.getElementById('toast');
  t.textContent = msg;
  t.classList.remove('hidden');
  clearTimeout(t._h);
  t._h = setTimeout(() => t.classList.add('hidden'), 2600);
}

function updateTopStats() {
  const s = stats();
  document.getElementById('stat-xp').innerHTML = `⚡ <b>${s.xp}</b> XP`;
  document.getElementById('stat-streak').innerHTML = `🔥 <b>${s.streak}</b>`;
  const weekDone = Object.keys(state.lessons).filter(id => id.startsWith('w')).length;
  document.getElementById('stat-level').innerHTML = `🎓 ${currentLevel(Math.floor(weekDone / 5))}`;
}

function applyTheme() {
  document.documentElement.dataset.theme = settings.theme;
}
applyTheme();

function speakOpts() {
  return { rate: settings.voiceRate, voiceName: settings.voiceName };
}
function say(text) {
  if (speechAvailable()) speak(text, speakOpts());
  else toast('Озвучка недоступна в этом браузере');
}

// ---------- Router ----------
const routes = [
  [/^#?\/?$/, viewHome],
  [/^#\/course$/, viewCourse],
  [/^#\/week\/(\d+)$/, viewWeek],
  [/^#\/lesson\/(\d+)\/(\d+)$/, viewLesson],
  [/^#\/practice$/, viewPractice],
  [/^#\/progress$/, viewProgress],
  [/^#\/settings$/, viewSettings],
];

async function router() {
  const hash = location.hash || '#/';
  document.querySelectorAll('.topnav a').forEach(a => {
    const target = a.getAttribute('href');
    a.classList.toggle('active', target === hash || (target === '#/course' && hash.startsWith('#/week')) || (target === '#/course' && hash.startsWith('#/lesson')));
  });
  for (const [re, fn] of routes) {
    const m = hash.match(re);
    if (m) {
      try {
        await fn(...m.slice(1));
      } catch (e) {
        app.innerHTML = `<div class="card"><h2>Ошибка загрузки</h2><p class="muted">${esc(e.message)}</p>
          <p class="small muted">Если ты открыл файл напрямую (file://), запусти локальный сервер: <code>python3 -m http.server 8090</code></p></div>`;
      }
      updateTopStats();
      window.scrollTo(0, 0);
      return;
    }
  }
  app.innerHTML = `<div class="card"><h2>Страница не найдена</h2><p><a href="#/">На главную</a></p></div>`;
}

// ---------- Views ----------
async function viewHome() {
  const c = await ensureCurriculum();
  const s = stats();
  const totalLessons = c.weeks.length * 5;
  const pct = Math.round(s.lessonsDone / totalLessons * 100);
  const nextLesson = findNextLesson();
  app.innerHTML = `
  <section class="hero card">
    <img src="assets/hero.svg" alt="Изучение английского: разговорник, наушники, XP" style="width:100%;max-width:420px;display:block;margin:0 auto 14px;border-radius:16px">
    <h1>Английский с нуля за ${c.meta.months} месяца</h1>
    <p>${esc(c.meta.description)}. Каждый урок: слова с произношением, грамматика в примерах, диалоги, интерактивные упражнения и мгновенная проверка.</p>
    <div class="hero-stats">
      <div class="stat-box"><div class="num">${s.lessonsDone}<span class="muted" style="font-size:15px">/${totalLessons}</span></div><div class="lbl">уроков пройдено</div></div>
      <div class="stat-box"><div class="num">${s.xp}</div><div class="lbl">XP опыта</div></div>
      <div class="stat-box"><div class="num">${s.streak}</div><div class="lbl">дней подряд 🔥</div></div>
      <div class="stat-box"><div class="num">${currentLevel(Math.floor(s.lessonsDone / 5))}</div><div class="lbl">твой уровень</div></div>
    </div>
    <div class="pbar" style="max-width:520px;margin:0 auto 24px"><div style="width:${pct}%"></div></div>
    <div style="display:flex;gap:12px;justify-content:center;flex-wrap:wrap">
      ${nextLesson
        ? `<a class="btn green" href="#/lesson/${nextLesson.week}/${nextLesson.idx}">${s.lessonsDone ? '▶ Продолжить' : '🚀 Начать курс'}: ${esc(nextLesson.title)}</a>`
        : `<a class="btn green" href="#/course">🏆 Курс пройден! Смотри карту курса</a>`}
      <a class="btn ghost" href="#/course">Карта курса</a>
    </div>
  </section>
  <section class="card">
    <h2>Как устроен курс</h2>
    <table class="grammar-table">
      <tr><th>Месяц</th><th>Недели</th><th>Уровень</th><th>Фокус</th></tr>
      ${[0, 1, 2, 3, 4, 5].map(m => {
        const wk = c.weeks.slice(m * 4, m * 4 + 4);
        return `<tr><td><b>${m + 1}</b></td><td>${wk[0].n}–${wk[3].n}</td><td>${wk[0].level} → ${wk[3].level}</td><td>${esc(wk.map(w => w.title).join(' · '))}</td></tr>`;
      }).join('')}
    </table>
  </section>
  <section class="card">
    <h2>Методика</h2>
    <div class="callout-info small">
      Курс собран на лучших практиках мировых школ: микроуроки по 15–25 минут (Duolingo), интервальное повторение слов (Anki/FSRS), уровни CEFR (Cambridge), принцип понятного ввода (Krashen), теневое проговаривание (shadowing) и извлечение из памяти (retrieval practice). Подробнее — в разделе «Прогресс» и в файле <code>docs/best-practices.md</code>.
    </div>
  </section>`;
}

function findNextLesson() {
  const order = [];
  for (let w = 1; w <= 24; w++) for (let i = 0; i < 5; i++) order.push([w, i]);
  for (const [w, i] of order) {
    const id = `w${String(w).padStart(2, '0')}-l${i + 1}`;
    if (!state.lessons[id]) return { week: w, idx: i, title: `Неделя ${w}, урок ${i + 1}` };
  }
  return null;
}

async function viewCourse() {
  const c = await ensureCurriculum();
  const doneIds = new Set(Object.keys(state.lessons));
  // неделя открыта, если предыдущая пройдена хотя бы на 3/5 уроков
  const weekUnlocked = n => {
    if (n === 1) return true;
    const prev = [1, 2, 3, 4].map(i => `w${String(n - 1).padStart(2, '0')}-l${i}`);
    return prev.filter(id => doneIds.has(id)).length >= 3;
  };
  app.innerHTML = `<h1 style="margin:4px 0 16px">Карта курса · 24 недели</h1>
    <p class="muted small" style="margin-top:-8px">Недели открываются последовательно: пройди минимум 3 урока из предыдущей недели.</p>
    <div class="week-grid">
    ${c.weeks.map(w => {
      const unlocked = weekUnlocked(w.n);
      const ids = [1, 2, 3, 4, 5].map(i => `w${String(w.n).padStart(2, '0')}-l${i}`);
      const done = ids.filter(id => doneIds.has(id)).length;
      return `<a class="week-card ${unlocked ? '' : 'locked'}" href="${unlocked ? `#/week/${w.n}` : '#'}" ${unlocked ? '' : 'onclick="return false"'}>
        <div class="week-head">
          <span class="badge">Неделя ${w.n}</span>
          <span class="badge level">${esc(w.level)}</span>
        </div>
        <div class="title">${esc(w.title)}</div>
        <div class="meta">${esc(w.theme)} · ${esc(w.grammar)}</div>
        <div class="pbar"><div style="width:${done * 20}%"></div></div>
        <div class="meta small">${unlocked ? (done === 5 ? '✅ Пройдена' : `${done}/5 уроков`) : '🔒 Закрыта'}</div>
      </a>`;
    }).join('')}
    </div>`;
}

async function viewWeek(n) {
  const c = await ensureCurriculum();
  const week = c.weeks.find(w => w.n === Number(n));
  if (!week) throw new Error(`Неделя ${n} не найдена`);
  const data = await loadWeek(n);
  const doneIds = new Set(Object.keys(state.lessons));
  app.innerHTML = `
    <p><a href="#/course">← Карта курса</a></p>
    <div class="card">
      <div style="display:flex;justify-content:space-between;align-items:baseline;gap:10px;flex-wrap:wrap">
        <h2 style="margin:0">Неделя ${week.n}: ${esc(week.title)}</h2>
        <span class="badge level">${esc(week.level)}</span>
      </div>
      <p class="muted" style="margin:8px 0 0">Цель: ${esc(data.goal || week.theme)}. Грамматика: ${esc(week.grammar)}.</p>
    </div>
    <div class="card">
      ${data.lessons.map((l, i) => {
        const id = l.id || `w${String(n).padStart(2, '0')}-l${i + 1}`;
        const done = doneIds.has(id);
        return `<div class="lesson-row" onclick="location.hash='#/lesson/${n}/${i}'">
          <div class="lesson-num ${done ? 'done' : ''}">${done ? '✓' : i + 1}</div>
          <div class="grow">
            <div style="font-weight:700">${esc(l.title)}</div>
            <div class="small muted">≈${l.duration_min || 20} мин · упражнений: ${l.exercises.length}${done ? ` · результат: ${state.lessons[id].score}%` : ''}</div>
          </div>
          <span class="muted">→</span>
        </div>`;
      }).join('')}
    </div>`;
}

async function viewLesson(weekN, lessonIdx) {
  const data = await loadWeek(weekN);
  const lesson = data.lessons[Number(lessonIdx)];
  if (!lesson) throw new Error('Урок не найден');
  const lessonId = lesson.id || `w${String(weekN).padStart(2, '0')}-l${Number(lessonIdx) + 1}`;
  markVisited(lessonId);

  const sectionsHTML = lesson.sections.map(sec => {
    switch (sec.type) {
      case 'intro': return `<div class="section-block reading">${esc(sec.text)}</div>`;
      case 'vocab': return `<div class="section-block"><h4>🔤 Слова</h4><div class="vocab-grid">
        ${sec.items.map(v => `<div class="vocab-item">
          <div><span class="en">${esc(v.en)}</span> <button class="speak-btn" data-say="${esc(v.en)}" title="Прослушать">🔊</button><span class="ipa">[${esc(v.ipa || '')}]</span></div>
          <div class="ru">${esc(v.ru)}</div>
          ${v.example ? `<div class="ex">«${esc(v.example)}»<button class="speak-btn" data-say="${esc(v.example)}">🔊</button><div class="small muted">${esc(v.example_ru || '')}</div></div>` : ''}
        </div>`).join('')}</div></div>`;
      case 'grammar': return `<div class="section-block"><h4>📐 Грамматика: ${esc(sec.title || '')}</h4>
        <div class="reading">${esc(sec.explanation || '')}</div>
        ${sec.table ? `<table class="grammar-table" style="margin-top:10px">
          ${sec.table.map((row, i) => `<tr>${row.map(cell => i === 0 ? `<th>${esc(cell)}</th>` : `<td>${esc(cell)}</td>`).join('')}</tr>`).join('')}
        </table>` : ''}</div>`;
      case 'dialog': return `<div class="section-block"><h4>💬 Диалог: ${esc(sec.title || '')}</h4>
        <button class="btn subtle sm" id="play-dialog">▶ Прослушать диалог</button>
        <div class="dialog">${sec.lines.map((l, i) => `<div class="line ${i % 2 ? 'right' : ''}">
          <div class="who">${esc(l.speaker)}</div>
          <div>${esc(l.en)} <button class="speak-btn" data-say="${esc(l.en)}">🔊</button></div>
          ${settings.showRu ? `<div class="ru">${esc(l.ru)}</div>` : ''}
        </div>`).join('')}</div></div>`;
      case 'reading': return `<div class="section-block"><h4>📖 Чтение: ${esc(sec.title || '')}</h4>
        <div class="reading">${esc(sec.text)}</div>
        ${sec.ru ? `<div class="small muted" style="margin-top:8px">${esc(sec.ru)}</div>` : ''}</div>`;
      case 'tip': return `<div class="section-block"><div class="tip-box">💡 ${esc(sec.text)}</div></div>`;
      default: return '';
    }
  }).join('');

  app.innerHTML = `
    <p><a href="#/week/${weekN}">← Неделя ${weekN}</a></p>
    <div class="card">
      <div style="display:flex;justify-content:space-between;align-items:baseline;flex-wrap:wrap;gap:8px">
        <h2 style="margin:0">${esc(lesson.title)}</h2>
        <span class="muted small">≈${lesson.duration_min || 20} мин</span>
      </div>
      <div id="lesson-content">${sectionsHTML}</div>
      <div id="exercises-area"></div>
    </div>`;

  // озвучка по кнопкам
  app.querySelectorAll('[data-say]').forEach(b => b.onclick = () => say(b.dataset.say));
  const pd = document.getElementById('play-dialog');
  if (pd) {
    const dlg = lesson.sections.find(s => s.type === 'dialog');
    pd.onclick = () => dlg && dlg.lines.forEach((l, i) => setTimeout(() => say(l.en), i * 3200));
  }

  // упражнения
  const area = document.getElementById('exercises-area');
  let exIdx = 0, correct = 0;
  const total = lesson.exercises.length;

  function nextExercise() {
    if (exIdx >= total) return finishLesson();
    area.innerHTML = `<div class="small muted" style="margin-bottom:6px">Упражнение ${exIdx + 1} из ${total}</div>`;
    const holder = document.createElement('div');
    area.appendChild(holder);
    const ex = lesson.exercises[exIdx];
    if (ex.type === 'listen' && !speechAvailable()) {
      holder.innerHTML = `<div class="tip-box">⚠ Озвучка недоступна — упражнение показано как текст: «${esc(ex.audio_text)}»</div>`;
    }
    renderExercise(ex, holder, {
      speak: t => say(t),
      showRu: settings.showRu,
      onDone: (ok) => {
        if (ok) correct++;
        const btn = document.createElement('button');
        btn.className = 'btn';
        btn.textContent = exIdx + 1 < total ? 'Далее →' : 'Завершить урок';
        btn.onclick = () => { exIdx++; nextExercise(); };
        area.appendChild(btn);
      },
    });
  }

  function finishLesson() {
    const score = Math.round(correct / total * 100);
    const xpEarned = 10 + correct * 2 + (score === 100 ? 10 : 0);
    const firstTime = !state.lessons[lessonId];
    completeLesson(lessonId, score, xpEarned);
    // слова урока — в SRS-тренажёр
    const vocabSec = lesson.sections.find(s => s.type === 'vocab');
    if (vocabSec) vocabSec.items.forEach(v => {
      if (!state.srs[v.en]) {
        state.srs[v.en] = { box: 0, due: new Date().toISOString().slice(0, 10), ru: v.ru };
      }
    });
    localStorage.setItem('ezf_progress_v1', JSON.stringify(state));

    // следующий урок
    let next = null;
    if (Number(lessonIdx) + 1 < data.lessons.length) next = [weekN, Number(lessonIdx) + 1];
    else if (Number(weekN) < 24) next = [Number(weekN) + 1, 0];

    app.querySelector('#lesson-content').insertAdjacentHTML('beforeend', `
      <div class="finish-card">
        <div class="big">${score === 100 ? '🏆' : score >= 70 ? '🎉' : '💪'}</div>
        <h2>Урок завершён!</h2>
        <div class="score">${correct}/${total} · ${score}%</div>
        <p class="muted">+${xpEarned} XP${firstTime ? '' : ' (повторение — опыт за новые баллы)'} · 🔥 стрик ${state.streak.count}</p>
        ${score < 70 ? '<p class="small muted">Совет: результат ниже 70% — пройди урок ещё раз, чтобы слова закрепились.</p>' : ''}
        <div style="display:flex;gap:10px;justify-content:center;flex-wrap:wrap;margin-top:14px">
          ${next ? `<a class="btn green" href="#/lesson/${next[0]}/${next[1]}">Следующий урок →</a>` : '<span class="badge level">Курс пройден полностью! 🏆</span>'}
          <a class="btn ghost" href="#/week/${weekN}">К списку уроков</a>
          <a class="btn subtle" href="#/practice">Тренажёр слов</a>
        </div>
      </div>`);
    app.querySelector('.finish-card').scrollIntoView({ behavior: 'smooth' });
    updateTopStats();
    toast(`+${xpEarned} XP`);
  }

  nextExercise();
}

async function viewPractice() {
  const due = srsDueList();
  const all = Object.keys(state.srs).length;
  if (!all) {
    app.innerHTML = `<div class="card"><h2>Тренажёр слов (интервальное повторение)</h2>
      <p class="muted">Сюда попадают слова из пройденных уроков. Пройди первый урок — и слова появятся здесь.</p>
      <a class="btn" href="#/course">К курсу</a></div>`;
    return;
  }
  app.innerHTML = `<h1 style="margin:4px 0 6px">Тренажёр слов</h1>
    <p class="muted small">Метод интервальных повторений (SRS): слово возвращается через 1, 2, 4, 8, 16, 32 дня. К повторению сегодня: <b>${due.length}</b> из ${all} слов.</p>
    <div class="card" id="srs-area"></div>`;
  renderSrsCard();
}

function renderSrsCard() {
  const area = document.getElementById('srs-area');
  const due = srsDueList();
  if (!due.length) {
    area.innerHTML = `<div class="srs-card"><div class="big">✅</div><div>Всё повторено на сегодня!</div>
      <p class="muted small">Возвращайся завтра — слова сами напомнят о себе.</p>
      <a class="btn ghost" href="#/course">Продолжить курс</a></div>`;
    return;
  }
  const [en, item] = due[Math.floor(Math.random() * due.length)];
  area.innerHTML = `<div class="srs-card">
      <div>${esc(en)} <button class="speak-btn" id="srs-say">🔊</button></div>
      <div class="ipa small muted">вспомни перевод, потом проверь</div>
      <button class="btn" id="srs-show">Показать перевод</button>
    </div>`;
  document.getElementById('srs-say').onclick = () => say(en);
  document.getElementById('srs-show').onclick = () => {
    area.innerHTML = `<div class="srs-card">
      <div>${esc(en)}</div>
      <div class="srs-answer">${esc(item.ru)}</div>
      <div class="small muted" style="font-weight:400">Ты вспомнил верно?</div>
      <div style="display:flex;gap:10px">
        <button class="btn" id="srs-yes">✓ Да</button>
        <button class="btn subtle" id="srs-no">✗ Нет</button>
      </div></div>`;
    document.getElementById('srs-say')?.remove();
    area.querySelector('.srs-card').insertAdjacentHTML('beforeend', '');
    document.getElementById('srs-yes').onclick = () => { srsReview(en, item.ru, true); addXp(1); renderSrsCard(); };
    document.getElementById('srs-no').onclick = () => { srsReview(en, item.ru, false); renderSrsCard(); };
  };
}

async function viewProgress() {
  const c = await ensureCurriculum();
  const s = stats();
  const totalLessons = c.weeks.length * 5;
  const weekProgress = c.weeks.map(w => {
    const ids = [1, 2, 3, 4, 5].map(i => `w${String(w.n).padStart(2, '0')}-l${i}`);
    const done = ids.filter(id => state.lessons[id]).length;
    return { n: w.n, done };
  });
  app.innerHTML = `
  <h1 style="margin:4px 0 16px">Мой прогресс</h1>
  <img src="assets/diploma.svg" alt="Диплом: 24 недели, A0 → B2+" style="width:180px;display:block;margin:0 auto 10px">
  <div class="hero-stats">
    <div class="stat-box"><div class="num">${s.lessonsDone}<span class="muted" style="font-size:14px">/${totalLessons}</span></div><div class="lbl">уроков</div></div>
    <div class="stat-box"><div class="num">${s.xp}</div><div class="lbl">XP</div></div>
    <div class="stat-box"><div class="num">${s.avgScore}%</div><div class="lbl">средний балл</div></div>
    <div class="stat-box"><div class="num">${s.streak}</div><div class="lbl">дней подряд</div></div>
    <div class="stat-box"><div class="num">${s.daysActive}</div><div class="lbl">дней занятий</div></div>
    <div class="stat-box"><div class="num">${s.srsSize}</div><div class="lbl">слов в тренажёре</div></div>
  </div>
  <div class="card">
    <h2>Недели</h2>
    <div class="weeks-heat">
      ${weekProgress.map(w => `<a href="#/week/${w.n}" class="heat-cell ${w.done === 5 ? 'done' : w.done > 0 ? 'part' : ''}" title="Неделя ${w.n}: ${w.done}/5">${w.n}</a>`).join('')}
    </div>
    <p class="small muted">Зелёная — неделя пройдена (5/5), синяя — в процессе.</p>
  </div>
  <div class="card">
    <h2>Дневная цель</h2>
    <p class="muted">Цель: ${settings.dailyGoal} урока(ов) в день. Сегодня пройдено: <b>${state.days[new Date().toISOString().slice(0, 10)] || 0}</b>.</p>
  </div>`;
}

async function viewSettings() {
  const voices = speechAvailable() ? listVoices() : [];
  app.innerHTML = `
  <h1 style="margin:4px 0 16px">Настройки</h1>
  <div class="card">
    <div class="field">
      <label>Скорость озвучки: <span id="rate-val">${settings.voiceRate}</span>×</label>
      <input type="range" id="set-rate" min="0.5" max="1.4" step="0.05" value="${settings.voiceRate}" style="width:100%">
    </div>
    <div class="field">
      <label>Голос (английский)</label>
      <select id="set-voice" style="width:100%">
        <option value="">Авто (лучший доступный)</option>
        ${voices.map(v => `<option value="${esc(v.name)}" ${v.name === settings.voiceName ? 'selected' : ''}>${esc(v.name)} (${esc(v.lang)})</option>`).join('')}
      </select>
      <p class="small muted">${speechAvailable() ? 'Найдено голосов: ' + voices.length : '⚠ Web Speech API недоступен в этом браузере'}</p>
      <button class="btn subtle sm" id="test-voice">🔊 Проверить голос</button>
    </div>
    <div class="field">
      <label><input type="checkbox" id="set-ru" ${settings.showRu ? 'checked' : ''}> Показывать перевод в диалогах</label>
    </div>
    <div class="field">
      <label>Тема</label>
      <select id="set-theme"><option value="light" ${settings.theme === 'light' ? 'selected' : ''}>Светлая</option><option value="dark" ${settings.theme === 'dark' ? 'selected' : ''}>Тёмная</option></select>
    </div>
    <div class="field">
      <label>Дневная цель (уроков в день)</label>
      <input type="number" id="set-goal" min="1" max="10" value="${settings.dailyGoal}" style="width:100px;padding:8px;border-radius:8px;border:1.5px solid var(--border);font-family:inherit">
    </div>
  </div>
  <div class="card">
    <h3>Прогресс</h3>
    <div style="display:flex;gap:10px;flex-wrap:wrap">
      <button class="btn subtle" id="export-btn">⬇ Экспортировать</button>
      <label class="btn subtle" style="cursor:pointer">⬆ Импортировать<input type="file" id="import-file" accept=".json" style="display:none"></label>
      <button class="btn ghost" id="reset-btn" style="border-color:var(--danger);color:var(--danger)">Сбросить прогресс</button>
    </div>
    <p class="small muted">Прогресс хранится только в этом браузере. Экспортируй его перед сменой устройства.</p>
  </div>`;

  document.getElementById('set-rate').oninput = e => {
    settings.voiceRate = Number(e.target.value);
    document.getElementById('rate-val').textContent = e.target.value;
    persistSettings();
  };
  document.getElementById('set-voice').onchange = e => { settings.voiceName = e.target.value; persistSettings(); };
  document.getElementById('test-voice').onclick = () => say('Hello! This is my English course. I am making great progress!');
  document.getElementById('set-ru').onchange = e => { settings.showRu = e.target.checked; persistSettings(); };
  document.getElementById('set-theme').onchange = e => { settings.theme = e.target.value; applyTheme(); persistSettings(); };
  document.getElementById('set-goal').onchange = e => { settings.dailyGoal = Math.max(1, Number(e.target.value) || 3); persistSettings(); };
  document.getElementById('export-btn').onclick = () => {
    const blob = new Blob([exportProgress()], { type: 'application/json' });
    const a = document.createElement('a');
    a.href = URL.createObjectURL(blob);
    a.download = 'english-course-progress.json';
    a.click();
  };
  document.getElementById('import-file').onchange = e => {
    const f = e.target.files[0];
    if (!f) return;
    const r = new FileReader();
    r.onload = () => {
      try { importProgress(r.result); toast('Прогресс импортирован'); router(); }
      catch (err) { toast('Ошибка импорта: ' + err.message); }
    };
    r.readAsText(f);
  };
  document.getElementById('reset-btn').onclick = () => {
    if (confirm('Точно сбросить весь прогресс? Это необратимо.')) {
      resetProgress();
      toast('Прогресс сброшен');
      router();
    }
  };
}

// ---------- boot ----------
window.addEventListener('hashchange', router);
router();
