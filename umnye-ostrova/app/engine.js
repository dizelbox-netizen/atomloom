/* Умные Острова — engine: state, audio, tts, fx, router, player */
'use strict';

const $ = s => document.querySelector(s);
const $$ = s => Array.from(document.querySelectorAll(s));

/* ---------- seeded rng ---------- */
function hashStr(s) { let h = 2166136261; for (let i = 0; i < s.length; i++) { h ^= s.charCodeAt(i); h = Math.imul(h, 16777619); } return h >>> 0; }
function mulberry32(a) { return function () { a |= 0; a = a + 0x6D2B79F5 | 0; let t = Math.imul(a ^ a >>> 15, 1 | a); t = t + Math.imul(t ^ t >>> 7, 61 | t) ^ t; return ((t ^ t >>> 14) >>> 0) / 4294967296; }; }
function mkRng(seedStr) { return mulberry32(hashStr(seedStr)); }
function shuffle(R, arr) { const a = arr.slice(); for (let i = a.length - 1; i > 0; i--) { const j = Math.floor(R() * (i + 1)); [a[i], a[j]] = [a[j], a[i]]; } return a; }
function pickN(R, arr, n) { return shuffle(R, arr).slice(0, n); }
function pick1(R, arr) { return arr[Math.floor(R() * arr.length)]; }
const cap = s => s.charAt(0).toUpperCase() + s.slice(1);

/* ---------- state ---------- */
const KEY = 'ostrova_';
const store = {
  get(k, d) { try { const v = localStorage.getItem(KEY + k); return v === null ? d : JSON.parse(v); } catch (e) { return d; } },
  set(k, v) { try { localStorage.setItem(KEY + k, JSON.stringify(v)); } catch (e) {} }
};
function getStars() { return store.get('stars', 0); }
function addStars(n) { store.set('stars', getStars() + n); refreshStars(); mascotRender(); }
function refreshStars() { $$('.stars-val').forEach(e => e.textContent = getStars()); }
function doneKey(c, u, i) { return c + ':' + u + ':' + i; }
function isDone(c, u, i) { return !!store.get('done', {})[doneKey(c, u, i)]; }
function markDone(c, u, i) { const d = store.get('done', {}); d[doneKey(c, u, i)] = 1; store.set('done', d); }
function doneCount(c) { const d = store.get('done', {}); let n = 0; const p = c + ':'; for (const k in d) if (k.startsWith(p)) n++; return n; }
function totalLessons() { let n = 0; for (const c of COURSES) for (const u of c.units) n += u.n; return n; }

/* streak + weekly activity */
function todayStr(d = new Date()) { return d.toISOString().slice(0, 10); }
function bumpActivity() {
  const t = todayStr();
  const days = store.get('days', {});
  days[t] = (days[t] || 0) + 1;
  store.set('days', days);
  // streak
  let streak = 0;
  const d = new Date();
  if (!days[todayStr(d)]) d.setDate(d.getDate() - 1);
  while (days[todayStr(d)]) { streak++; d.setDate(d.getDate() - 1); }
  store.set('streak', streak);
  refreshStreak();
}
function refreshStreak() { $('#streak-val').textContent = store.get('streak', 0); }
function last7() {
  const days = store.get('days', {}); const out = [];
  for (let i = 6; i >= 0; i--) { const d = new Date(); d.setDate(d.getDate() - i); const k = todayStr(d); out.push({ day: 'ВС ПН ВТ СР ЧТ ПТ СБ'.split(' ')[d.getDay()], n: days[k] || 0 }); }
  return out;
}

/* ---------- audio ---------- */
let AC = null;
function ac() { if (!AC) { try { AC = new (window.AudioContext || window.webkitAudioContext)(); } catch (e) { return null; } } if (AC && AC.state === 'suspended') AC.resume(); return AC; }
function soundOn() { return store.get('snd', true); }
function beep(freq, dur = 0.12, type = 'sine', vol = 0.16, when = 0) {
  if (!soundOn()) return; const c = ac(); if (!c) return;
  const o = c.createOscillator(), g = c.createGain();
  o.type = type; o.frequency.value = freq;
  g.gain.setValueAtTime(vol, c.currentTime + when);
  g.gain.exponentialRampToValueAtTime(0.001, c.currentTime + when + dur);
  o.connect(g); g.connect(c.destination);
  o.start(c.currentTime + when); o.stop(c.currentTime + when + dur + 0.02);
}
function sndTap() { tapTick(660, 0.07, 'triangle', 0.12); }
function sndOk() { beep(523, 0.1); beep(659, 0.1, 'sine', 0.16, 0.08); beep(784, 0.16, 'sine', 0.16, 0.16); }
function sndWow() { [392, 494, 587, 784, 988].forEach((f, i) => beep(f, 0.14, 'sine', 0.15, i * 0.07)); }
function sndFanfare() { [[523, 0], [659, .12], [784, .24], [1047, .38], [784, .54], [1047, .66]].forEach(([f, t]) => beep(f, .24, 'triangle', .15, t)); }
function sndNo() { beep(220, 0.16, 'sawtooth', 0.08); beep(180, 0.2, 'sawtooth', 0.08, 0.12); }
/* один тап — один звук: шаблоны и глобальный слушатель не дублируют */
let _lastTapT = 0;
function tapTick(freq, dur, type, vol) {
  const now = performance.now();
  if (now - _lastTapT < 90) return;
  _lastTapT = now;
  beep(freq, dur, type, vol);
}
/* AudioContext оживает на ЛЮБОМ касании (не только первом) — иначе клавиши молчат */
document.addEventListener('pointerdown', () => { const c = ac(); if (c && c.state === 'suspended') c.resume(); }, true);
/* КАЖДАЯ кнопка звучит: глобальный клик в capture-фазе; собственные sndTap в обработчиках
   дедуплицируются окном 90 мс. data-nosnd — у элементов со своим звуком (клавиши, биты). */
document.addEventListener('click', e => {
  const el = e.target.closest('button,.letter-tile,.beat,.key,.mem-card,.pcell,.opt,.num,.slot');
  if (el && !el.closest('[data-nosnd]') && !el.dataset.nosnd) tapTick(660, 0.07, 'triangle', 0.12);
}, true);
function claps(pattern, tempo = 380) {
  if (!soundOn()) return; const c = ac(); if (!c) return;
  pattern.forEach((v, i) => { if (v) { const t = c.currentTime + i * tempo / 1000;
    const o = c.createOscillator(), g = c.createGain(); o.type = 'square'; o.frequency.value = 1900;
    g.gain.setValueAtTime(0.14, t); g.gain.exponentialRampToValueAtTime(0.001, t + 0.06);
    const o2 = c.createOscillator(), g2 = c.createGain(); o2.type = 'highpass'; o2.frequency.value = 1600;
    o.connect(g); o2.connect(g2); g.connect(c.destination); g2.connect(c.destination);
    o.start(t); o.stop(t + 0.07); } });
}
const NOTE_FREQ = { C4: 261.6, D4: 293.7, E4: 329.6, F4: 349.2, G4: 392, A4: 440, B4: 493.9, C5: 523.3, D5: 587.3, E5: 659.3 };
function playNote(n, dur = 0.35, when = 0) { const f = NOTE_FREQ[n]; if (f) beep(f, dur, 'sine', 0.2, when); }
function playMelody(notes, tempo = 340) { notes.forEach((n, i) => playNote(n, Math.min(tempo / 500, 0.6), i * tempo / 1000)); }

/* ---------- tts ---------- */
let VOICES = [];
function pickVoices() { try { VOICES = speechSynthesis.getVoices(); } catch (e) { VOICES = []; } }
if ('speechSynthesis' in window) { pickVoices(); speechSynthesis.onvoiceschanged = pickVoices; }
function say(text, lang = 'en', rate = null) {
  if (!soundOn() || !('speechSynthesis' in window)) return;
  try {
    speechSynthesis.cancel();
    const u = new SpeechSynthesisUtterance(text);
    const want = lang === 'en' ? 'en' : 'ru';
    let v = VOICES.find(v => v.lang.toLowerCase().startsWith(want));
    if (v) u.voice = v;
    u.lang = lang === 'en' ? 'en-US' : 'ru-RU';
    u.rate = rate !== null ? rate : (lang === 'en' ? 0.75 : 1);
    speechSynthesis.speak(u);
  } catch (e) {}
}

/* ---------- confetti ---------- */
const fx = $('#fx'), fxc = fx.getContext('2d');
let fxs = [];
function fxResize() { fx.width = innerWidth; fx.height = innerHeight; }
addEventListener('resize', fxResize); fxResize();
function confetti(n = 80) {
  const colors = ['#ff6b6b', '#ffd93b', '#6c5ce7', '#00cec9', '#2ecc71', '#fd79a8'];
  for (let i = 0; i < n; i++) fxs.push({ x: Math.random() * fx.width, y: -20 - Math.random() * fx.height * 0.4, vx: (Math.random() - .5) * 2.4, vy: 2 + Math.random() * 3.5, s: 5 + Math.random() * 7, c: colors[i % colors.length], rot: Math.random() * Math.PI, vr: (Math.random() - .5) * .25 });
}
function fxLoop() {
  fxc.clearRect(0, 0, fx.width, fx.height);
  fxs = fxs.filter(p => (p.life === undefined || p.life-- > 0) && p.y < fx.height + 60 && p.y > -160);
  for (const p of fxs) {
    p.x += p.vx; p.y += p.vy; if (p.grav) p.vy += p.grav;
    p.rot += p.vr;
    fxc.save(); fxc.translate(p.x, p.y); fxc.rotate(p.rot);
    if (p.kind === 'emoji') { fxc.font = `${p.s}px serif`; fxc.textAlign = 'center'; fxc.fillText(p.ch, 0, 0); }
    else if (p.kind === 'star') { fxc.fillStyle = p.c; starPath(fxc, p.s); }
    else if (p.kind === 'bubble') { fxc.fillStyle = 'rgba(255,255,255,.25)'; fxc.beginPath(); fxc.arc(0, 0, p.s, 0, Math.PI * 2); fxc.fill(); fxc.strokeStyle = p.c; fxc.lineWidth = 2; fxc.stroke(); }
    else if (p.kind === 'spark') { fxc.fillStyle = p.c; fxc.beginPath(); fxc.arc(0, 0, p.s * 0.4, 0, Math.PI * 2); fxc.fill(); }
    else { fxc.fillStyle = p.c; fxc.fillRect(-p.s / 2, -p.s / 2, p.s, p.s * 0.62); }
    fxc.restore();
  }
  requestAnimationFrame(fxLoop);
}
fxLoop();

/* звёздочка для canvas-частиц */
function starPath(g, r) {
  g.beginPath();
  for (let i = 0; i < 10; i++) {
    const rr = i % 2 ? r * 0.45 : r;
    const a = Math.PI / 5 * i - Math.PI / 2;
    g[i ? 'lineTo' : 'moveTo'](Math.cos(a) * rr, Math.sin(a) * rr);
  }
  g.closePath(); g.fill();
}

function toast(msg) {
  const t = $('#toast'); t.textContent = msg; t.classList.add('show');
  clearTimeout(toast._t); toast._t = setTimeout(() => t.classList.remove('show'), 2600);
}

/* ----------wow: искры у элемента, тряска экрана ---------- */
function sparkAt(el, n = 10) {
  if (!el) return;
  const r = el.getBoundingClientRect();
  const cx = r.left + r.width / 2, cy = r.top + r.height / 2;
  const colors = ['#ffd93b', '#ff6b6b', '#6c5ce7', '#00cec9', '#ffffff'];
  for (let i = 0; i < n; i++) {
    const a = Math.random() * Math.PI * 2, sp = 2 + Math.random() * 4;
    fxs.push({ x: cx, y: cy, vx: Math.cos(a) * sp, vy: Math.sin(a) * sp - 2, s: 4 + Math.random() * 5, c: colors[i % colors.length], rot: Math.random() * Math.PI, vr: (Math.random() - .5) * .3, grav: .12 });
  }
}
function shakeScreen() { const app = $('#app'); if (!app) return; app.classList.remove('shake'); void app.offsetWidth; app.classList.add('shake'); }

/* ---------- ВАУ-СЛОЙ (v5): сюрприз в КАЖДОМ уроке ----------
   Правила безопасности (после баги «Дальше не работает»):
   1) вау-слой НИКОГДА не трогает #stage и кнопки — только canvas-частицы,
      свои DOM-элементы с pointer-events:none и классы на #app;
   2) вау-сцена детерминирована seed-ом урока (player.R): один и тот же
      урок показывает одну и ту же сцену — тесты стабильны;
   3) всё живёт ≤2.5 с и самоудаляется. ---------- */
const WOW_KINDS = ['volcano', 'parrot', 'starfall', 'fireworks', 'rainbow', 'bubbles', 'courseEmoji'];
const WOW_BANNERS = ['🌋 ИЗВЕРЖЕНИЕ!', '🎉 СЮРПРИЗ!', '✨ ВАУ-МОМЕНТ!', '🌟 Волшебство!', '🎈 Сюрпризик!', '💫 Внимание, чудо!'];
const WOW_WORDS = ['НЕВЕРОЯТНО!', 'СУПЕР!', 'ВОТ ЭТО ДА!', 'ТЫ ОГОНЬ!', 'ФАНТАСТИКА!'];
function fxStarShower(n = 22) {
  const ch = ['⭐', '✨', '🌟', '💫'];
  for (let i = 0; i < n; i++) fxs.push({ kind: 'emoji', ch: ch[i % ch.length], x: Math.random() * fx.width, y: -30 - Math.random() * fx.height * 0.25, vx: (Math.random() - .5) * 1.4, vy: 1.8 + Math.random() * 2.2, s: 14 + Math.random() * 16, rot: 0, vr: 0 });
}
function fxEmojiRain(ch, n = 16) {
  for (let i = 0; i < n; i++) fxs.push({ kind: 'emoji', ch, x: Math.random() * fx.width, y: -30 - Math.random() * fx.height * 0.3, vx: (Math.random() - .5) * 1.6, vy: 1.6 + Math.random() * 2.6, s: 12 + Math.random() * 18, rot: 0, vr: 0 });
}
function fxBubbles(n = 20) {
  const cols = ['rgba(255,255,255,.85)', '#a8e6ff', '#ffd6f5', '#d6ffe3'];
  for (let i = 0; i < n; i++) fxs.push({ kind: 'bubble', x: Math.random() * fx.width, y: fx.height + 20 + Math.random() * fx.height * 0.3, vx: (Math.random() - .5) * .8, vy: -(1.2 + Math.random() * 2), s: 4 + Math.random() * 12, c: cols[i % cols.length], rot: 0, vr: 0 });
}
function fxFirework(x, y) {
  const colors = ['#ff6b6b', '#ffd93b', '#6c5ce7', '#00cec9', '#2ecc71', '#fd79a8'];
  for (let i = 0; i < 34; i++) {
    const a = Math.PI * 2 * i / 34, sp = 2.5 + Math.random() * 3.5;
    fxs.push({ kind: 'spark', x, y, vx: Math.cos(a) * sp, vy: Math.sin(a) * sp, s: 5 + Math.random() * 5, c: colors[i % colors.length], rot: 0, vr: 0, grav: .05, life: 70 });
  }
}
function rainbowFlash() {
  const app = $('#app'); if (!app) return;
  app.classList.remove('rainbow'); void app.offsetWidth; app.classList.add('rainbow');
  setTimeout(() => app && app.classList.remove('rainbow'), 1400);
}
function wowBannerEl(text) {
  const b = document.createElement('div'); b.className = 'wow-banner'; b.textContent = text;
  document.body.appendChild(b); setTimeout(() => b.remove(), 1700);
}
function wowParrot() {
  const d = document.createElement('div'); d.className = 'wow-fly';
  d.innerHTML = `<span class="wf-emoji">🦜</span><span class="wf-bubble">Карр! Ты супер! 🎉</span>`;
  document.body.appendChild(d); setTimeout(() => d.remove(), 2600);
  fxEmojiRain('✨', 8);
}
function wowFireworks() {
  fxFirework(fx.width * .3, fx.height * .3);
  setTimeout(() => fxFirework(fx.width * .68, fx.height * .38), 260);
  setTimeout(() => fxFirework(fx.width * .5, fx.height * .22), 540);
}
function fxVolcano() {
  const cx = fx.width * .5, cy = fx.height * .72;
  const lavas = ['#ff4d2e', '#ff7a1a', '#ffb02e', '#e6392b', '#ff9d2e'];
  for (let i = 0; i < 60; i++) {
    const a = -Math.PI / 2 + (Math.random() - .5) * 1.5, sp = 5 + Math.random() * 8;
    fxs.push({ kind: 'spark', x: cx, y: cy, vx: Math.cos(a) * sp, vy: Math.sin(a) * sp, s: 6 + Math.random() * 10, c: lavas[i % lavas.length], rot: 0, vr: 0, grav: .16, life: 130 });
  }
  const smoke = ['💨', '🌋', '🪨', '🔥'];
  for (let i = 0; i < 14; i++) fxs.push({ kind: 'emoji', ch: smoke[i % smoke.length], x: cx + (Math.random() - .5) * fx.width * .3, y: cy, vx: (Math.random() - .5) * 2.2, vy: -(2 + Math.random() * 4), s: 14 + Math.random() * 20, rot: 0, vr: 0 });
  shakeScreen();
  const app = $('#app'); if (app) { app.classList.remove('erupt'); void app.offsetWidth; app.classList.add('erupt'); setTimeout(() => app && app.classList.remove('erupt'), 1500); }
  [80, 60, 110].forEach((f, i) => beep(f, .3, 'sawtooth', .18, i * .22));
  setTimeout(() => wowFireworks(), 700);
}
function wowScene(kind) {
  if (player.closed) return;
  wowBannerEl(pick1(Math.random, WOW_BANNERS));
  switch (kind) {
    case 'volcano': wowBannerEl('🌋 ИЗВЕРЖЕНИЕ!'); fxVolcano(); sndWow(); break;
    case 'parrot': wowParrot(); sndWow(); break;
    case 'starfall': fxStarShower(26); rainbowFlash(); sndWow(); break;
    case 'fireworks': wowFireworks(); sndWow(); break;
    case 'rainbow': rainbowFlash(); fxEmojiRain('🌈', 12); fxStarShower(10); sndWow(); break;
    case 'bubbles': fxBubbles(26); [523, 587, 659, 784].forEach((f, i) => beep(f, .1, 'sine', .12, i * .09)); break;
    case 'courseEmoji': { const c = COURSES.find(x => x.id === player.cid); fxEmojiRain((c && c.emoji) || '🎉', 16); sndWow(); break; }
  }
}
function wowIntro() {
  if (player.closed) return;
  const c = COURSES.find(x => x.id === player.cid);
  const st = player.steps[0];
  const d = document.createElement('div'); d.className = 'lesson-intro';
  d.innerHTML = `<div class="li-emoji">${c ? c.emoji : '⭐'}</div><div class="li-title">${st && st.lessonTitle || ''}</div><div class="li-sub">Урок ${player.i + 1}${c ? ' · ' + c.name : ''}</div>`;
  document.body.appendChild(d);
  fxBubbles(10);
  [523, 659, 784, 1047].forEach((f, i) => beep(f, .12, 'sine', .12, i * .08));
  setTimeout(() => d.classList.add('out'), 1200);
  setTimeout(() => d.remove(), 1650);
}
let _microT = 0;
function wowMicro() { /* микро-вау на каждый правильный ответ */
  const st = $('#stage'); if (!st) return;
  const now = performance.now();
  if (now - _microT < 300) return; _microT = now;
  const r = st.getBoundingClientRect();
  sparkAt({ getBoundingClientRect: () => ({ left: r.left + r.width * (.2 + Math.random() * .6), top: r.top + r.height * .22, width: 10, height: 10 }) }, 6);
  if (Math.random() < .22) fxBubbles(6);
}

/* ---------- компаньон Клёпа (подход T248: друг растёт вместе с ребёнком) ---------- */
const MASCOT_STAGES = [
  { at: 0, e: '🥚', name: 'Яйцо-сюрприз', line: 'Потрогай меня — я скоро вылуплюсь!' },
  { at: 8, e: '🐣', name: 'Птенчик', line: 'Пи-пи! Я вылупился! Играем вместе?' },
  { at: 30, e: '🦜', name: 'Попугай Клёпа', line: 'Карр! Я Клёпа — буду учиться с тобой!' },
  { at: 100, e: '🦜', hat: '🎩', name: 'Капитан Клёпа', line: 'Карр! Теперь я капитан. Полный вперёд!' }
];
function mascotStage() { const s = getStars(); let st = MASCOT_STAGES[0]; for (const x of MASCOT_STAGES) if (s >= x.at) st = x; return st; }
let mascotStageIdx = -1, mascotBubbleT = null, mascotSaidAt = 0;
const MASCOT_CHEER = ['Вот это да! 🎉', 'Ты справляешься!', 'Супер! Так держать!', 'Ура! Продолжай!', 'Ты молодец!', 'Вот это точность!'];
const MASCOT_OOPS = ['Ничего страшного, попробуй ещё! 🙂', 'Ошибки — это путь к успеху!', 'Ещё разок — и получится!'];
const MASCOT_IDLE = ['Выбери остров — полетели! 🏝️', 'Я с тобой, не скучно!', 'Хочешь собирать звёзды? ⭐', 'Каждый урок — новый сюрприз!'];
function mascotEl() { return $('#mascot'); }
function mascotRender() {
  const m = mascotEl(); if (!m) return;
  const st = mascotStage();
  m.className = 'mascot m-' + st.e.codePointAt(0).toString(16);
  m.innerHTML = `<div class="mascot-body"><span class="mascot-emoji">${st.e}</span>${st.hat ? `<span class="mascot-hat">${st.hat}</span>` : ''}<span class="mascot-eye"></span></div><div class="mascot-bubble" id="mascot-bubble"></div>`;
  const idx = MASCOT_STAGES.indexOf(st);
  if (mascotStageIdx !== -1 && idx > mascotStageIdx) {
    confetti(70); sndWow();
    toast(`${st.name}! ${st.line}`);
    try { say('Ура! Я вырос! Теперь я — ' + st.name, 'ru'); } catch (e) {}
  }
  mascotStageIdx = idx;
}
function mascotSay(text, speak = false, hold = 3200) {
  const m = mascotEl(); if (!m) return;
  const b = m.querySelector('.mascot-bubble'); if (!b) return;
  b.textContent = text; m.classList.add('talking');
  clearTimeout(mascotBubbleT);
  mascotBubbleT = setTimeout(() => m.classList.remove('talking'), hold);
  const now = Date.now();
  if (speak && soundOn() && now - mascotSaidAt > 6000) { mascotSaidAt = now; try { say(text.replace(/[🎉🙂⭐🏝️🔥]/g, ''), 'ru', 1.05); } catch (e) {} }
}
function mascotIdle() {
  const st = mascotStage();
  mascotSay(st.line, false);
}
function mascotReact(ok, big = false) {
  const m = mascotEl(); if (!m) return;
  m.classList.remove('cheer', 'oops'); void m.offsetWidth;
  m.classList.add(ok ? 'cheer' : 'oops');
  setTimeout(() => m && m.classList.remove('cheer', 'oops'), 900);
  if (ok) {
    if (big) { mascotSay(pick1(Math.random, MASCOT_CHEER) || MASCOT_CHEER[Math.floor(Math.random() * MASCOT_CHEER.length)], Math.random() < .5); }
    else if (Math.random() < .35) mascotSay(MASCOT_CHEER[Math.floor(Math.random() * MASCOT_CHEER.length)], false);
  } else if (Math.random() < .6) mascotSay(MASCOT_OOPS[Math.floor(Math.random() * MASCOT_OOPS.length)], false);
}
function mascotDance() {
  const m = mascotEl(); if (!m) return;
  m.classList.add('dance'); setTimeout(() => m && m.classList.remove('dance'), 2400);
}

/* ---------- router ---------- */
function show(id) {
  $$('.screen').forEach(s => s.classList.remove('active'));
  $('#scr-' + id).classList.add('active');
  if (id === 'home') { renderHome(); refreshStars(); refreshStreak(); }
}
function gradCss(g) { return `linear-gradient(160deg, ${g[0]}, ${g[1]})`; }

/* ---------- home ---------- */
function renderHome() {
  const grid = $('#course-grid');
  grid.innerHTML = '';
  for (const c of COURSES) {
    const total = c.units.reduce((s, u) => s + u.n, 0);
    const done = doneCount(c.id);
    const b = document.createElement('button');
    b.className = 'course-card';
    b.style.background = gradCss(c.grad);
    b.innerHTML = `<span class="cc-emoji">${c.emoji}</span>
      <span class="cc-name">${c.name}</span>
      <span class="cc-sub">${c.sub}</span>
      <span class="cc-bar"><i style="width:${total ? Math.round(done / total * 100) : 0}%"></i></span>
      ${done >= total && total > 0 ? '<span class="cc-done-badge">🏅</span>' : ''}`;
    b.onclick = () => { sndTap(); openCourse(c.id); };
    grid.appendChild(b);
  }
}

/* ---------- course page ---------- */
let curCourse = null;
function openCourse(id) {
  curCourse = COURSES.find(c => c.id === id);
  const c = curCourse;
  $('#course-title').textContent = `${c.emoji} ${c.name}`;
  $('#course-top').style.background = gradCss(c.grad);
  const body = $('#course-body');
  body.innerHTML = '';
  // next lesson banner
  const nx = findNext(c.id);
  if (nx) {
    const nb = document.createElement('button');
    nb.className = 'next-banner';
    nb.style.background = gradCss(c.grad);
    nb.textContent = `▶️ Продолжить: урок ${nx.i + 1} — ${nx.unit.t}`;
    nb.onclick = () => { sndTap(); startLesson(c.id, nx.u, nx.i); };
    body.appendChild(nb);
  }
  c.units.forEach((u, ui) => {
    const el = document.createElement('div');
    el.className = 'unit';
    const doneU = Array.from({ length: u.n }, (_, i) => isDone(c.id, ui, i)).filter(Boolean).length;
    el.innerHTML = `<div class="unit-head">
        <span class="u-emoji">${u.e}</span><span>${u.t}</span>
        <span class="u-sub">${doneU}/${u.n} ⭐</span><span class="u-arrow">▶</span>
      </div><div class="unit-lessons"></div>`;
    el.querySelector('.unit-head').onclick = () => {
      sndTap();
      const wasOpen = el.classList.contains('open');
      $$('.unit').forEach(x => x.classList.remove('open'));
      if (!wasOpen) { el.classList.add('open'); renderUnitLessons(c, ui, u, el.querySelector('.unit-lessons')); }
    };
    body.appendChild(el);
  });
  show('course');
}
function renderUnitLessons(c, ui, u, box) {
  box.innerHTML = '';
  const PAGE = 100, pages = Math.max(1, Math.ceil(u.n / PAGE));
  let page = 0;
  const pager = document.createElement('div');
  pager.className = 'unit-pager';
  const grid = document.createElement('div');
  grid.style.display = 'grid';
  grid.style.gridTemplateColumns = 'repeat(auto-fill, minmax(64px, 1fr))';
  grid.style.gap = '8px';
  box.appendChild(pager); box.appendChild(grid);
  function render() {
    grid.innerHTML = '';
    const start = page * PAGE, end = Math.min(u.n, start + PAGE);
    for (let i = start; i < end; i++) {
      const chip = document.createElement('button');
      chip.className = 'lesson-chip' + (isDone(c.id, ui, i) ? ' done' : '');
      chip.innerHTML = `${i + 1}<small>${u.lname ? u.lname(i) : 'урок'}</small>`;
      chip.onclick = () => { sndTap(); startLesson(c.id, ui, i); };
      grid.appendChild(chip);
    }
    pager.innerHTML = '';
    if (pages > 1) {
      const prev = document.createElement('button');
      prev.className = 'pager-btn'; prev.textContent = '⬅️';
      prev.disabled = page === 0;
      prev.onclick = () => { sndTap(); page = Math.max(0, page - 1); render(); };
      const lbl = document.createElement('span');
      lbl.className = 'pager-lbl';
      lbl.textContent = `Стр. ${page + 1} из ${pages} · уроки ${start + 1}–${end} из ${u.n.toLocaleString('ru-RU')}`;
      const next = document.createElement('button');
      next.className = 'pager-btn'; next.textContent = '➡️';
      next.disabled = page >= pages - 1;
      next.onclick = () => { sndTap(); page = Math.min(pages - 1, page + 1); render(); };
      pager.append(prev, lbl, next);
    }
  }
  render();
}
function findNext(cid) {
  const c = COURSES.find(x => x.id === cid);
  for (let ui = 0; ui < c.units.length; ui++)
    for (let i = 0; i < c.units[ui].n; i++)
      if (!isDone(cid, ui, i)) return { u: ui, i, unit: c.units[ui] };
  return null;
}

/* ---------- lesson player ---------- */
const player = { steps: [], si: 0, weights: [], doneW: 0, cid: null, u: 0, i: 0, closed: false };
function buildDots(weights) {
  const box = $('#lesson-dots'); box.innerHTML = '';
  weights.forEach((w, k) => { const d = document.createElement('span'); d.className = 'dot'; d.dataset.k = k; box.appendChild(d); });
  updateDots();
}
function updateDots() {
  const dots = $$('#lesson-dots .dot');
  let acc = 0;
  const curK = (() => { for (let k = 0; k < player.weights.length; k++) { acc += player.weights[k]; if (acc > player.doneW) return k; } return dots.length - 1; })();
  let a2 = 0;
  dots.forEach((d, k) => { a2 += player.weights[k]; d.className = 'dot' + (a2 <= player.doneW ? ' ok' : '') + (k === curK ? ' cur' : ''); });
}
function progressTick() { player.doneW++; updateDots(); }
function startLesson(cid, u, i) {
  const c = COURSES.find(x => x.id === cid);
  const unit = c.units[u];
  const R = mkRng(`${cid}|${u}|${i}|${unit.t}`);
  let steps;
  try { steps = unit.gen(u, i, R, unit); } catch (e) { steps = [{ tpl: 'quiz', title: 'Ошибка', rounds: [] }]; }
  if (!steps || !steps.length) steps = [];
  player.steps = steps; player.si = 0; player.doneW = 0; player.cid = cid; player.u = u; player.i = i; player.closed = false;
  player.weights = steps.map(s => s.weight || s.rounds && s.rounds.length || 1);
  /* вау-слой: одна сцена в детерминированном шаге урока (не первый и не последний) */
  player.wowStep = steps.length >= 3 ? 1 + Math.floor(R() * (steps.length - 2)) : -1;
  player.wowKind = pick1(R, WOW_KINDS);
  $('#lesson-title').textContent = `Урок ${i + 1}: ${steps[0] && steps[0].lessonTitle || unit.t}`;
  $('#scr-lesson').style.setProperty('--grad', gradCss(c.grad));
  $('#scr-lesson').style.background = gradCss(c.grad);
  buildDots(player.weights);
  show('lesson');
  runStep();
}
function runStep() {
  if (player.closed) return;
  if (player.si >= player.steps.length) { finishLesson(); return; }
  const step = player.steps[player.si];
  const stage = $('#stage');
  stage.innerHTML = '';
  const tplFn = TEMPLATES[step.tpl];
  if (!tplFn) { player.si++; runStep(); return; }
  const ctx = {
    course: COURSES.find(x => x.id === player.cid),
    onRound(ok) { if (ok) { progressTick(); wowMicro(); } },
    onWrong() { mascotReact(false); },
    onDone() { mascotReact(true, true); player.si++; setTimeout(runStep, 60); }
  };
  try { tplFn(stage, step, ctx); }
  catch (e) { stage.innerHTML = `<div class="task-title">🙈 Ой, ошибка урока</div>`; ctx.onDone(); }
  /* вау-слой: заставка в начале урока, сюрприз в середине */
  if (player.si === 0) wowIntro();
  else if (player.si === player.wowStep) setTimeout(() => wowScene(player.wowKind), 1000);
}
function quitLesson() {
  player.closed = true; try { speechSynthesis.cancel(); } catch (e) {}
  show('course');
}
function finishLesson() {
  if (player.closed) return;
  player.closed = true;
  markDone(player.cid, player.u, player.i);
  addStars(1); bumpActivity();
  const c = COURSES.find(x => x.id === player.cid);
  const unit = c.units[player.u];
  const total = c.units.reduce((s, x) => s + x.n, 0);
  const doneAll = doneCount(c.id) >= total;
  $('#reward-emoji').textContent = doneAll ? '🏅' : ['🌟', '🎉', '🏆', '🚀', '🦄'][player.i % 5];
  $('#reward-title').textContent = 'Урок пройден!';
  $('#reward-stars').innerHTML = '⭐'.repeat(Math.min(3, 1 + (player.i % 3)));
  $('#reward-msg').textContent = doneAll ? `Курс «${c.name}» пройден полностью! Ты чемпион! 🏅`
    : `+1 звезда · ${c.emoji} ${unit.t}`;
  /* вау-награда: большое слово + салют + звездопад + радуга */
  const rc = $('.reward-card');
  if (rc) {
    const oldW = $('#reward-wow'); if (oldW) oldW.remove();
    const rw = document.createElement('div'); rw.id = 'reward-wow';
    rw.textContent = pick1(Math.random, WOW_WORDS);
    rc.insertBefore(rw, rc.firstChild);
  }
  confetti(150); fxStarShower(18); wowFireworks(); rainbowFlash(); sndFanfare(); mascotDance();
  show('reward');
  try { say('Молодец! Урок пройден!', 'ru'); } catch (e) {}
}
function nextAfterReward() {
  const nx = findNext(player.cid);
  if (nx) startLesson(player.cid, nx.u, nx.i);
  else show('course');
}

/* ---------- parent gate ---------- */
let gateCb = null, gateVal = '';
function openGate(cb) {
  gateCb = cb; gateVal = '';
  const R = Math.random;
  const a = 2 + Math.floor(R() * 7), b = 2 + Math.floor(R() * 7);
  gateAns = a * b;
  $('#gate-q').textContent = `${a} × ${b} = ?`;
  $('#gate-msg').textContent = '';
  const pad = $('#gate-pad'); pad.innerHTML = '';
  [1, 2, 3, 4, 5, 6, 7, 8, 9, 0, '⌫', 'OK'].forEach(k => {
    const b2 = document.createElement('button'); b2.textContent = k;
    b2.onclick = () => gatePress(k); pad.appendChild(b2);
  });
  show('gate');
}
let gateAns = 12;
function gatePress(k) {
  sndTap();
  if (k === '⌫') gateVal = gateVal.slice(0, -1);
  else if (k === 'OK') {
    if (+gateVal === gateAns) { closeGate(); if (gateCb) gateCb(); return; }
    $('#gate-msg').textContent = 'Неверно — попробуй ещё'; gateVal = ''; return;
  } else if (gateVal.length < 3) gateVal += k;
  $('#gate-msg').textContent = gateVal ? `Ответ: ${gateVal}` : '';
}
function closeGate() { show('home'); }
function openParent() {
  sndTap();
  openGate(() => { renderParent(); show('parent'); });
}

/* ---------- parent zone ---------- */
function renderParent() {
  const body = $('#parent-body');
  const total = totalLessons(); const done = store.get('done', {}); const doneN = Object.keys(done).length;
  const week = last7(); const maxW = Math.max(1, ...week.map(w => w.n));
  const per = COURSES.map(c => {
    const t = c.units.reduce((s, u) => s + u.n, 0);
    return { name: c.name, emoji: c.emoji, done: doneCount(c.id), total: t };
  });
  const ios = /iPad|iPhone|iPod/.test(navigator.userAgent) && !window.MSStream;
  body.innerHTML = `
  <div class="stat-card">
    <h4>📊 Общий прогресс</h4>
    <div class="stat-row"><span>Уроков пройдено</span><b>${doneN} из ${total}</b></div>
    <div class="stat-row"><span>Звёзд собрано</span><b>⭐ ${getStars()}</b></div>
    <div class="stat-row"><span>Дней подряд</span><b>🔥 ${store.get('streak', 0)}</b></div>
    <div class="week-bars">${week.map(w => `<div class="wb" style="height:${Math.max(4, w.n / maxW * 100)}%" title="${w.day}: ${w.n}"><small>${w.day}</small></div>`).join('')}</div>
    <p class="parent-note">Столбцы — уроки по дням за последние 7 дней. Цель: 2–4 урока в день по 5–10 минут.</p>
  </div>
  <div class="stat-card">
    <h4>📚 По курсам</h4>
    ${per.map(p => `<div class="stat-row"><span>${p.emoji} ${p.name}</span><b>${p.done}/${p.total}</b></div>`).join('')}
  </div>
  <div class="stat-card">
    <h4>📲 Установка на телефон/планшет</h4>
    ${ios
      ? `<p class="parent-note">На iPad/iPhone: открой страницу в Safari → кнопка «Поделиться» → «На экран "Домой"». Появится иконка приложения.</p>`
      : `<button class="big-btn primary" id="btn-install2" hidden>📲 Установить приложение</button>
         <p class="parent-note">Кнопка появляется, если браузер поддерживает установку PWA (Chrome, Edge, Samsung Internet). На iPad/iPhone: Safari → «Поделиться» → «На экран "Домой"».</p>`}
    <p class="parent-note">Сайт работает оффлайн: после первого открытия интернет не нужен. Обновления подхватятся сами при подключении.</p>
  </div>
  <div class="stat-card">
    <h4>⚙️ Настройки</h4>
    <div class="stat-row"><span>Звуки и озвучка</span><button class="ghost-btn" id="btn-snd">${soundOn() ? 'Включены ✅' : 'Выключены 🔇'}</button></div>
    <button class="danger-btn" id="btn-reset" style="width:100%;margin-top:10px">Сбросить весь прогресс</button>
    <p class="parent-note">Совет: занимайтесь вместе с ребёнком 10–15 минут, хвалите за попытки — короткие регулярные сессии работают лучше длинных.</p>
  </div>`;
  const bs = $('#btn-snd');
  bs.onclick = () => { store.set('snd', !soundOn()); renderParent(); };
  $('#btn-reset').onclick = () => {
    openGate(() => { localStorage.clear(); refreshStars(); refreshStreak(); renderHome(); toast('Прогресс сброшен'); });
  };
  setupInstallBtns();
}

/* ---------- PWA install ---------- */
let deferredPrompt = null;
addEventListener('beforeinstallprompt', e => { e.preventDefault(); deferredPrompt = e; setupInstallBtns(); });
function setupInstallBtns() {
  ['btn-install', 'btn-install2'].forEach(id => {
    const b = document.getElementById(id);
    if (!b) return;
    if (deferredPrompt) {
      b.hidden = false;
      b.onclick = async () => { sndTap(); b.hidden = true; deferredPrompt.prompt(); await deferredPrompt.userChoice; deferredPrompt = null; };
    }
  });
}
addEventListener('appinstalled', () => { toast('Приложение установлено 🎉'); });

/* ---------- boot ---------- */
function boot() {
  if ('serviceWorker' in navigator) {
    addEventListener('load', () => { try { navigator.serviceWorker.register('sw.js'); } catch (e) {} });
  }
  addEventListener('pointerdown', function once() { ac(); removeEventListener('pointerdown', once); }, { once: true });
  refreshStars(); refreshStreak(); renderHome(); mascotRender();
  if (!store.get('mascot-greeted', false)) {
    store.set('mascot-greeted', true);
    setTimeout(() => mascotSay('Привет! Я Клёпа — полетели на острова? 🏝️', true), 900);
  } else setTimeout(mascotIdle, 700);
  const go = new URLSearchParams(location.search).get('go');
  try {
    if (go === 'parent') { renderParent(); show('parent'); }
    else if (go && go.startsWith('course:')) { openCourse(go.slice(7)); }
    else if (go && go.startsWith('lesson:')) { const p = go.split(':'); startLesson(p[1], +p[2] || 0, +p[3] || 0); }
  } catch (e) { document.title = 'GO-ERR: ' + e.message; }
}
