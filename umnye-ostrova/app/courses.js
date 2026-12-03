/* Умные Острова — курсы и генераторы уроков (v2: расширение + динамика) */
'use strict';
const COURSES = [];

/* ================= helpers ================= */
/* v3: факты выбираются сидом R (у каждого урока свой) + ответы перемешиваются —
   раньше каждый урок юнита показывал одни и те же вопросы с ответом первой кнопкой */
function quizRounds(R, facts, cnt) {
  const picks = pickN(R, facts, Math.min(cnt, facts.length));
  return picks.map(f => {
    if (!Array.isArray(f.opts) || typeof f.a !== 'number' || !f.opts.length) return Object.assign({}, f);
    const correct = f.opts[f.a];
    const opts = shuffle(R, f.opts);
    const r = Object.assign({}, f, { opts, a: Math.max(0, opts.indexOf(correct)) });
    return r;
  });
}
function growCount(i, base, max) { return Math.min(max, base + Math.floor(i / 8)); }
/* весёлый перерыв: мини-игра в середине урока (динамика) */
function funBreak(R, i, seed) {
  const kinds = ['memory', 'count', 'pattern'];
  const k = kinds[(i + hashStr(seed)) % kinds.length];
  if (k === 'memory') return { tpl: 'memory', title: 'Перерыв: найди пары! 🃏', lessonTitle: 'Перерыв', pairs: 4, seed: 'fb' + seed + i };
  if (k === 'count') {
    const max = 10;
    const rounds = Array.from({ length: 3 }, () => ({ n: 1 + Math.floor(R() * max) }));
    return { tpl: 'count', title: 'Перерыв: посчитай! 🧮', lessonTitle: 'Перерыв', rounds, seed: 'fbc' + seed + i };
  }
  const pairs = [['🔴', '🔵'], ['🟡', '🟢'], ['⭐', '🌙'], ['🍎', '🍌'], ['🐠', '🐙']];
  const [a, b] = pick1(R, pairs);
  const next = R() < .5 ? a : b;
  const seq = [a, b, a, b, next === a ? a : b, '❓'];
  const opts = shuffle(R, [a, b, '🟣', '🟠']).map(e => ({ e }));
  return { tpl: 'quiz', title: 'Перерыв: продолжи ряд 🔁', lessonTitle: 'Перерыв', rounds: [{ q: 'Продолжи ряд: ' + seq.join(' '), opts, a: opts.findIndex(o => o.e === next), yes: 'Закономерность найдена!' }], weight: 1 };
}

/* ===== v8 (T605, уточнение владельца 08.11): сотни уникальных юнитов-тем
   на каждый курс, в юните 4–10 уроков; вау-архетипы — на ВСЕХ курсах ===== */
function unitSalt(s) { let h = 0; for (let k = 0; k < s.length; k++) h += s.charCodeAt(k) * (k + 7); return h >>> 0; }
function unitN(salt) { return 4 + salt % 7; }
function unitWord(t) {
  const stop = ['считаем', 'складываем', 'вычитаем', 'до', 'что', 'как', 'про', 'найди'];
  const w = t.toLowerCase().split(/[\s:·,–—-]+/).filter(Boolean).find(x => x.length >= 5 && stop.indexOf(x) < 0);
  const u = (w || 'тайна').toUpperCase().replace(/[^А-ЯЁ]/g, '');
  return (u.length >= 4 && u.length <= 12) ? u : 'ТАЙНА';
}
/* открывающие сцены-истории (подставляется тема юнита) */
const OPEN_STORY = [
  ['🧭', 'Экспедиция начинается! Тема дня: {T}.'],
  ['🗺️', 'Карта ведёт к тайне «{T}»!'],
  ['🚀', 'Внимание! Отправляемся в мир «{T}»!'],
  ['👀', 'Смотри внимательно: у «{T}» есть секреты!'],
  ['🎒', 'Собирай рюкзак — впереди «{T}»!'],
  ['🎩', 'Фокус дня: «{T}»!'],
  ['🐾', 'Следы ведут к «{T}»!'],
  ['💡', 'Учёные раскрыли тайну: «{T}»!'],
  ['🌊', 'Волны приключений принесли тему «{T}»!'],
  ['🔔', 'Звонок в школу чудес: тема «{T}»!'],
  ['🌠', 'Загадай желание — сегодня изучаем «{T}»!'],
  ['🦜', 'Клёпа принёс задание: «{T}»!']
];
/* эмодзи-банки курсов (эмодзи юнита детерминирован по названию) */
const COURSE_EMO = {
  en: ['🐣','🐘','🍎','🧸','🏠','🚗','🌦️','👪','👕','🎨','🔢','🖐️'],
  math: ['🧮','➕','➖','🔷','⚖️','🔁','🃏','🧠','🔢','⭐','🖐️','🔟'],
  code: ['🤖','🧭','🔧','🌀','📋','🧱','🔁','🏅','⚙️','💡','🚀','🧩'],
  art: ['🎨','🌈','🖌️','🔷','🧶','🌡️','🖍️','✂️','🖼️','💛','🔵','🌸'],
  music: ['🎵','🥁','🎺','🎹','🎼','🔊','🎧','🎻','🎸','🪈','🪘','🎤'],
  reading: ['📖','🔤','🧩','📚','🎭','🧚','✏️','📝','🖊️','🔉','🗣️','🌟'],
  body: ['🤸','🙋','🧘','🦘','💃','🤾','🏃','🕺','🧎','⛹️','🤾‍♀️','🤸‍♂️'],
  world: ['🌍','🏠','🌾','🌦️','🍂','🪐','🌻','🐙','🐦','🦔','🐝','🚀'],
  safety: ['🛡️','🚦','🧍','🏠','🧼','🐕','🌊','🕵️','🚸','⛑️','🚑','🧯'],
  emo: ['💗','😊','🙏','🤝','🧘','🦸','😍','😢','😤','😲','🥰','😇'],
  eco: ['♻️','🗑️','🌍','🐦','💧','🌱','🔋','🚯','📦','🥤','🌿','☀️'],
  phys: ['⚡','🔮','🧲','🌈','🔋','💡','🌩️','🧭','🪁','✨','🌠','🌪️'],
  chem: ['🧪','🌋','🫐','🕵️','🥤','⚗️','🧫','💥','🔬','🧴','🫧','🍯']
};
function pickEmoji(cid, t) { const bank = COURSE_EMO[cid] || ['⭐']; return bank[unitSalt(t) % bank.length]; }
/* вау-рамка: 9 архетипов структуры урока поверх базового контента курса */
function wowFrame(cid, topic, i, R, base) {
  const salt = unitSalt(topic.t);
  const kind = (i * 5 + salt) % 9;
  const T = topic.t;
  const story = (n, title) => {
    const picks = pickN(R, OPEN_STORY, n);
    return { tpl: 'cards', title: title, lessonTitle: T, items: picks.map(s => ({ e: s[0], t: s[1].replace('{T}', T), sub: '', main: '' })), weight: n };
  };
  const wordStep = (title) => {
    const W = unitWord(T);
    const letters = W.split('');
    const decoys = shuffle(R, 'АБВГДЕЖЗИКЛМНОПРСТУФХЦЧШЭЮЯ'.split('').filter(c => letters.indexOf(c) < 0)).slice(0, 3);
    return { tpl: 'word', title: title, lessonTitle: T, rounds: [{ word: W, parts: letters, decoys: decoys, e: topic.e, ru: W, say: W }], weight: letters.length };
  };
  const mem = (title, pairs) => ({ tpl: 'memory', title: title, lessonTitle: T, pairs: pairs || 6, seed: 'w' + salt + 'm' + i, weight: 5 });
  const brk = () => funBreak(R, i, topic.t);
  if (kind === 0) return [story(3, '🧭 Экспедиция: соберись в путь!'), ...base];
  if (kind === 1) return [story(4, '🕵️ Дело №' + (i + 1) + ': изучи улики!'), ...base, brk()];
  if (kind === 2) return [wordStep('🔬 Собери слово юнита'), ...base];
  if (kind === 3) return [wordStep('📖 Словарь: собери слово'), story(2, '💡 Узнай больше!'), ...base];
  if (kind === 4) return [mem('🧠 Разминка профессора'), ...base];
  if (kind === 5) return [story(2, '📺 На шоу дня: «' + T + '»!'), ...base, brk()];
  if (kind === 6) return [...base, brk(), story(2, '🗂️ Итоги дня: что запомнил?')];
  if (kind === 7) return [story(5, '🚀 Путешествие к теме «' + T + '»'), ...base];
  return [...base, mem('🏆 Испытание: пары мастером'), brk()];
}
/* юнит-тема: уникальное название + эмодзи + 4–10 уроков + вау-рамка */
function topicUnit(cid, tp, baseGen) {
  const salt = unitSalt(tp.t);
  const n = unitN(salt);
  return { t: tp.t, e: pickEmoji(cid, tp.t), n: n, gen: (u, i, R) => {
    const hard = i * 2 >= n;
    const base = baseGen(tp, i, R, hard) || [];
    return [sceneFor(cid, tp, i, R)].concat(wowFrame(cid, tp, i, R, base));
  } };
}

/* ================= 1. ENGLISH ================= */
function enLesson(pack, i, R, per, off, hardMode) {
  const items = PACKS.en[pack];
  const start = ((off || 0) * 5 + i * 3) % items.length;
  const hard = hardMode || i >= 12; // вторая половина юнита — сложнее
  const cards = Array.from({ length: per }, (_, k) => {
    const w = items[(start + k) % items.length];
    return { e: w.e, t: w.en, sub: `${w.ru} ${w.tr ? w.tr : ''}`, main: w.en };
  });
  const steps = [];
  steps.push({ tpl: 'cards', title: 'Смотри и слушай 👂', lessonTitle: hard ? 'Английский: закрепляем' : 'Английский: новые слова', items: cards, weight: per });
  // уровень 1: EN → RU (картинки); уровень 2: RU → EN (текст)
  const rounds = Array.from({ length: 4 }, (_, k) => {
    const w = items[(start + k + 2) % items.length];
    if (!hard) {
      const dis = shuffle(R, items.filter(x => x !== w)).slice(0, 3);
      const opts = shuffle(R, [w, ...dis]);
      return { q: `Где «${w.en}»?`, sub: `(${w.ru})`, opts: opts.map(x => ({ e: x.e })), a: opts.indexOf(w), say: w.en, lang: 'en' };
    }
    const dis = shuffle(R, items.filter(x => x !== w)).slice(0, 3);
    const opts = shuffle(R, [w, ...dis]);
    return { q: `Как будет «${w.ru}»?`, opts: opts.map(x => ({ t: x.en })), a: opts.indexOf(w), yes: `${w.ru} — ${w.en}!`, say: w.en, lang: 'en' };
  });
  steps.push({ tpl: 'quiz', title: hard ? 'Игра: переведи! 🌉' : 'Игра: найди! 🕵️', rounds, weight: 4 });
  // уровень 3 (сложные уроки): собери слово из букв
  if (hard) {
    const w = items[(start + 1) % items.length];
    const letters = w.en.replace(/\s/g, '').toUpperCase().split('');
    const decoys = shuffle(R, 'abcdefghijklmnopqrstuvwxyz'.toUpperCase().split('').filter(x => !letters.includes(x))).slice(0, 2);
    steps.push({ tpl: 'word', title: `Собери слово: ${w.ru}`, lessonTitle: 'Читаем по-английски', rounds: [{ word: w.en, parts: letters, e: w.e, ru: w.ru, say: w.en, lang: 'en', decoys }], weight: letters.length });
  }
  return steps;
}
const enUnit = (name, emoji, pack) => ({ t: name, e: emoji, n: 24000, gen: (u, i, R) => enLesson(pack, i, R, 5) });
COURSES.push({
  id: 'en', name: 'Английский', emoji: '🐣', sub: 'слова, фразы, чтение',
  grad: ['#ffd3a5', '#fd9853'],
  units: TOPICS.en.map(tp => topicUnit('en', tp, (tp, i, R, hard) => enLesson(tp.pack, i, R, 5, unitSalt(tp.t), hard)))
});

/* ================= 2. MATH ================= */
const M_THINGS = ['🍎', '⭐', '🐟', '🦋', '🍓', '🌼', '🎈', '🍪'];
function mathUnit(name, emoji, kind) {
  return { t: name, e: emoji, n: 24000, gen: (u, i, R) => mathLesson(kind, i, R) };
}
function mathLesson(kind, i, R, things) {
  const steps = [];
  const optN = growCount(i, 3, 4);
  if (kind === 'count5' || kind === 'count10') {
    const max = kind === 'count5' ? 5 : 10;
    const rounds = Array.from({ length: 5 }, () => ({ n: 1 + Math.floor(R() * max) }));
    steps.push({ tpl: 'count', title: 'Посчитай! 🧮', lessonTitle: `Счёт до ${max}`, rounds, seed: 'c' + i });
    steps.push(funBreak(R, i, 'cnt'));
  } else if (kind === 'compare') {
    const rounds = Array.from({ length: 5 }, () => {
      let a = 1 + Math.floor(R() * 9), b = 1 + Math.floor(R() * 9);
      while (b === a) b = 1 + Math.floor(R() * 9);
      const th = pick1(R, things || M_THINGS);
      const more = a > b ? 0 : 1;
      return { q: 'Где больше?', sub: `${th.repeat(a)}  или  ${th.repeat(b)}`, opts: [{ e: '⬅️', t: 'Слева' }, { e: '➡️', t: 'Справа' }], a: more, yes: `Слева ${a}, справа ${b}!` };
    });
    steps.push({ tpl: 'quiz', title: 'Больше или меньше? ⚖️', lessonTitle: 'Сравнение', rounds, seed: 'cmp' + i });
  } else if (kind === 'plus') {
    const rounds = Array.from({ length: 5 }, () => {
      const a = 1 + Math.floor(R() * 5), b = 1 + Math.floor(R() * (i < 8 ? 4 : 5));
      const th = pick1(R, things || M_THINGS);
      const ans = a + b;
      const opts = shuffle(R, [ans, ans + 1, Math.max(1, ans - 1), ans + 2]).map(x => ({ t: String(x) }));
      return { q: `${th.repeat(a)} + ${th.repeat(b)} = ?`, sub: `${a} + ${b} = ?`, opts, a: opts.findIndex(o => o.t === String(ans)), yes: `${a} + ${b} = ${ans}!` };
    });
    steps.push({ tpl: 'quiz', title: 'Сложение ➕', lessonTitle: 'Плюс', rounds, seed: 'pl' + i });
    steps.push(funBreak(R, i, 'pl'));
  } else if (kind === 'minus') {
    const rounds = Array.from({ length: 5 }, () => {
      const a = 3 + Math.floor(R() * 6), b = 1 + Math.floor(R() * (a - 1));
      const th = pick1(R, things || M_THINGS);
      const ans = a - b;
      const opts = shuffle(R, [ans, ans + 1, Math.max(0, ans - 1), ans + 2]).map(x => ({ t: String(x) }));
      return { q: `${a} − ${b} = ?`, sub: `Было ${th.repeat(a)}, унесли ${b}`, opts, a: opts.findIndex(o => o.t === String(ans)), yes: `${a} − ${b} = ${ans}!` };
    });
    steps.push({ tpl: 'quiz', title: 'Вычитание ➖', lessonTitle: 'Минус', rounds, seed: 'mn' + i });
    steps.push(funBreak(R, i, 'mn'));
  } else if (kind === 'shapes') {
    const rounds = quizRounds(R, PACKS.art.shapes, 4);
    steps.push({ tpl: 'quiz', title: 'Фигуры 🔷', lessonTitle: 'Фигуры', rounds, seed: 'sh' + i });
    steps.push(funBreak(R, i, 'sh'));
  } else if (kind === 'odd') {
    const groups = [['🍎', '🍌', '🍇', '🍓'], ['🐕', '🐈', '🐄', '🐖'], ['🚗', '🚌', '🚂', '🚲'], ['⚪', '🔴', '🔵', '🟡']];
    const rounds = Array.from({ length: 4 }, () => {
      const g = pick1(R, groups);
      const oddOne = pick1(R, ['⚽', '🌟', '🧸', '🌳', '🍰']);
      const opts = shuffle(R, [g[0], g[1], g[2], oddOne]);
      return { q: 'Что лишнее? 🕵️', opts: opts.map(e => ({ e })), a: opts.indexOf(oddOne), yes: 'Остальные — из одной семьи!' };
    });
    steps.push({ tpl: 'quiz', title: 'Что лишнее? 🤔', lessonTitle: 'Лишнее', rounds, seed: 'od' + i });
    steps.push(funBreak(R, i, 'od'));
  } else if (kind === 'pattern') {
    const pairs = [['🔴', '🔵'], ['🟡', '🟢'], ['⭐', '🌙'], ['🍎', '🍌'], ['🐠', '🐙']];
    const rounds = Array.from({ length: 4 }, () => {
      const [a, b] = pick1(R, pairs);
      const next = R() < .5 ? a : b;
      const seq = [a, b, a, b, next === a ? a : b, '❓'];
      const opts = shuffle(R, [a, b, '🟣', '🟠']).map(e => ({ e }));
      return { q: 'Продолжи ряд: ' + seq.join(' '), opts, a: opts.findIndex(o => o.e === next), yes: 'Закономерность найдена!' };
    });
    steps.push({ tpl: 'quiz', title: 'Продолжи ряд 🔁', lessonTitle: 'Закономерности', rounds, seed: 'pt' + i });
    steps.push(funBreak(R, i, 'pt'));
  } else if (kind === 'memory') {
    steps.push({ tpl: 'memory', title: 'Найди пары 🃏', lessonTitle: 'Память', pairs: i < 8 ? 4 : 6, seed: 'mm' + i });
    steps.push(funBreak(R, i, 'mm'));
  } else if (kind === 'logic') {
    const facts = [
      { q: 'Что идёт после ночи?', opts: ['🌅 Утро', '🌙 Ночь', '🍕 Обед', '🌠 Вечер'], a: 0, yes: 'После ночи наступает утро!' },
      { q: 'Какое время года после зимы?', opts: ['🌷 Весна', '☀️ Лето', '🍂 Осень', '❄️ Снова зима'], a: 0, yes: 'После зимы — весна!' },
      { q: 'Что тяжелее?', opts: ['🐘 Слон', '🐭 Мышка', '🪶 Пёрышко', '🦟 Комарик'], a: 0, yes: 'Слон самый тяжёлый!' },
      { q: 'Какая цифра больше?', opts: ['8️⃣ Восемь', '3️⃣ Три', '5️⃣ Пять', '2️⃣ Два'], a: 0, yes: 'Восемь больше всех!' },
      { q: 'Что растёт на грядке?', opts: ['🥕 Морковка', '🍬 Конфета', '🧸 Мишка', '⚽ Мячик'], a: 0, yes: 'Морковка растёт на грядке!' }
    ];
    const rounds = quizRounds(R, facts, 4);
    steps.push({ tpl: 'quiz', title: 'Логика 🧠', lessonTitle: 'Логика', rounds, seed: 'lg' + i });
    steps.push(funBreak(R, i, 'lg'));
  } else if (kind === 'order') {
    const rounds = Array.from({ length: 2 }, (_, k) => {
      const base = 5;
      const nums = shuffle(R, Array.from({ length: base }, (_, x) => x + 1 + (k ? 5 : 0)));
      return {
        q: `Расставь числа по порядку ${k ? 'от 6 до 10' : 'от 1 до 5'}`,
        sub: 'Нажимай числа от самого маленького',
        items: nums.slice().sort((a, b) => a - b).map(n => ({ e: '', t: String(n) })),
        yes: 'Числа по порядку! 🔢'
      };
    });
    steps.push({ tpl: 'order', title: 'Числа по порядку 🔢', lessonTitle: 'Порядок чисел', rounds, seed: 'on' + i });
    steps.push(funBreak(R, i, 'on'));
  }
  return steps;
}
COURSES.push({
  id: 'math', name: 'Математика и логика', emoji: '🧮', sub: 'счёт, сравнение, логика',
  grad: ['#a18cd1', '#6c5ce7'],
  units: TOPICS.math.map(tp => topicUnit('math', tp, (tp, i, R, hard) => mathLesson(tp.pack, i, R, tp.x)))
});

/* ================= 3. WORLD ================= */
function factCourse(id, name, emoji, sub, grad, packs, names, emojis, seedPfx, overrides) {
  const mkGen = (k) => (u, i, R) => {
      if (overrides && overrides[k]) return overrides[k](i, R);
      const facts = PACKS[seedPfx][k];
      const steps = [];
      const shape = i % 3; // 0: квиз · 1: карточки-факты + квиз · 2: квиз + перерыв
      if (shape === 1) {
        const cards = pickN(R, facts, 3).map(f => ({ e: '💡', t: f.yes || f.q, sub: '', main: '' }));
        steps.push({ tpl: 'cards', title: 'Знаешь ли ты? 💡', lessonTitle: names[k], items: cards, weight: 3 });
      }
      steps.push({ tpl: 'quiz', title: names[k], lessonTitle: names[k], rounds: quizRounds(R, facts, shape === 2 ? 4 : 3), seed: seedPfx + k + i });
    if (shape === 2) steps.push(funBreak(R, i, seedPfx + k));
    return steps;
  };
  const units = (TOPICS[id] && TOPICS[id].length)
    ? TOPICS[id].map(tp => topicUnit(id, tp, (tp, i, R, hard) => mkGen(tp.pack)(null, i, R)))
    : packs.map(k => ({ t: names[k], e: emojis[k], n: 24000, gen: mkGen(k) }));
  return { id, name, emoji, sub, grad, units };
}
COURSES.push(factCourse('world', 'Окружающий мир', '🌍', 'животные, космос, природа', ['#43c9a3', '#0b8f7a'],
  ['homes', 'chains', 'weather', 'seasons', 'planets', 'plants', 'sea', 'birds', 'forest', 'insects'],
  { homes: 'Кто где живёт', chains: 'Кто что ест', weather: 'Погода', seasons: 'Времена года', planets: 'Космос', plants: 'Растения', sea: 'Моря', birds: 'Птички', forest: 'Лес', insects: 'Насекомые' },
  { homes: '🏠', chains: '🌾', weather: '🌦️', seasons: '🍂', planets: '🪐', plants: '🌻', sea: '🐙', birds: '🐦', forest: '🦔', insects: '🐝' },
  'world'));

/* ================= 4. CODE ================= */
function robotMaze(R, w, h, walls) {
  // monotone path start(0,0) -> goal(w-1,h-1)
  const moves = [];
  for (let k = 0; k < w - 1; k++) moves.push('r');
  for (let k = 0; k < h - 1; k++) moves.push('d');
  const seq = shuffle(R, moves);
  let x = 0, y = 0;
  const path = new Set(['0,0']);
  for (const m of seq) { if (m === 'r') x++; else y++; path.add(x + ',' + y); }
  const wallCells = [];
  const cells = [];
  for (let yy = 0; yy < h; yy++) for (let xx = 0; xx < w; xx++) if (!path.has(xx + ',' + yy)) cells.push([xx, yy]);
  const picked = shuffle(R, cells).slice(0, walls);
  return { w, h, walls: picked, start: { x: 0, y: 0 }, goal: { x: w - 1, y: h - 1 } };
}
const CODE_FACTS = [
  { q: 'Робот должен пойти вверх. Какая стрелка?', opts: [{ e: '⬆️', t: 'Вверх' }, { e: '⬇️', t: 'Вниз' }, { e: '⬅️', t: 'Налево' }], a: 0, yes: '⬆️ — это вверх!' },
  { q: 'Что такое алгоритм?', opts: [{ e: '📋', t: 'План шагов по порядку' }, { e: '🍰', t: 'Вкусный торт' }, { e: '🎵', t: 'Песенка' }], a: 0, yes: 'Алгоритм — план шагов!' },
  { q: 'Робот упёрся в стену. Что делать?', opts: [{ e: '🔄', t: 'Обойти стену' }, { e: '💥', t: 'Пробить стену' }, { e: '🛑', t: 'Навсегда остановиться' }], a: 0, yes: 'Стены обходят — так делает настоящий программист!' },
  { q: 'Повторить 3 раза — это...', opts: [{ e: '🔁', t: 'Повторение (цикл)' }, { e: '1️⃣', t: 'Один раз' }, { e: '🛑', t: 'Остановиться' }], a: 0, yes: 'Повторение — это цикл!' },
  { q: 'Что делает программа с командами?', opts: [{ e: '▶️', t: 'Выполняет по порядку' }, { e: '🎲', t: 'Делает как захочет' }, { e: '💤', t: 'Спит' }], a: 0, yes: 'Команды выполняются одна за другой!' },
  { q: 'Робот едет вправо 3 раза. Как записать коротко?', opts: [{ e: '🔁', t: 'Повтори «вправо» 3 раза' }, { e: '➡️', t: 'Вправо 4 раза' }, { e: '⬅️', t: 'Влево 3 раза' }], a: 0, yes: 'Цикл «повтори 3 раза» — короче и умнее!' }
];
function codeLesson(level, i, R) {
  const steps = [];
  const w = Math.min(5, 3 + Math.floor(i / 6) + (level > 0 ? 1 : 0));
  const h = Math.min(5, 3 + Math.floor(i / 8));
  const walls = Math.min(6, Math.floor(i / 5) + level);
  steps.push({ tpl: 'robot', title: 'Маршрут робота 🤖', lessonTitle: 'Робот: составь маршрут', mazes: [robotMaze(R, w, h, walls), robotMaze(R, w, h, walls)], weight: 2 });
  steps.push({ tpl: 'quiz', title: 'Азы алгоритмов 📋', rounds: quizRounds(R, CODE_FACTS, 3), weight: 3 });
  return steps;
}
function codeBuildLesson(i, R) {
  const steps = [];
  // сборка робота из 3-4 частей
  const order = shuffle(R, PACKS.code.parts).slice(0, 3 + (i % 2));
  steps.push({ tpl: 'robotbuild', title: 'Собери робота по деталям 🔧', lessonTitle: 'Собери робота', rounds: order, weight: order.length });
  // шаги алгоритма по порядку
  const st = PACKS.code.steps[(i + Math.floor(i / PACKS.code.steps.length)) % PACKS.code.steps.length];
  steps.push({ tpl: 'order', title: st.q, lessonTitle: 'Алгоритм по шагам', rounds: [{ q: st.q, items: st.items, yes: st.yes }], weight: st.items.length });
  return steps;
}
function codeBaseGen(kind, i, R) {
  if (kind === 'route') return codeLesson(0, i, R);
  if (kind === 'build') return codeBuildLesson(i, R);
  if (kind === 'maze') return codeLesson(1, i, R);
  if (kind === 'seq') {
    const st = PACKS.code.steps[(i * 2 + 1) % PACKS.code.steps.length];
    const st2 = PACKS.code.steps[(i * 2 + 2) % PACKS.code.steps.length];
    return [{ tpl: 'order', title: 'Алгоритмы вокруг нас 📋', lessonTitle: 'По порядку', rounds: [{ q: st.q, items: st.items, yes: st.yes }, { q: st2.q, items: st2.items, yes: st2.yes }], weight: 8 }];
  }
  if (kind === 'walls') return codeLesson(2, i, R);
  if (kind === 'cycles') {
    const steps = [{ tpl: 'quiz', title: 'Волшебство повторений 🔁', lessonTitle: 'Циклы', rounds: quizRounds(R, CODE_FACTS.filter(f => f.q.includes('Повтор') || f.q.includes('повтор')).concat(CODE_FACTS[0]), 3), weight: 3 }];
    const w = Math.min(5, 4 + Math.floor(i / 12)), h = Math.min(5, 3 + Math.floor(i / 8));
    steps.push({ tpl: 'robot', title: 'Робот и длинные дороги 🤖', lessonTitle: 'Длинный маршрут', mazes: [robotMaze(R, w, h, 2), robotMaze(R, w, h, 2)], weight: 2 });
    return steps;
  }
  if (kind === 'master') {
    const steps = codeBuildLesson(i, R);
    const w = Math.min(5, 4 + (i % 2)), h = Math.min(5, 4 + (i % 2));
    steps.push({ tpl: 'robot', title: 'Финальный маршрут! 🏆', lessonTitle: 'Мастер-испытание', mazes: [robotMaze(R, w, h, 4)], weight: 2 });
    return steps;
  }
  return codeLesson(0, i, R);
}
COURSES.push({
  id: 'code', name: 'Программирование', emoji: '🤖', sub: 'роботы, алгоритмы, циклы',
  grad: ['#74b9ff', '#0984e3'],
  units: TOPICS.code.map(tp => topicUnit('code', tp, (tp, i, R, hard) => codeBaseGen(tp.pack, i, R)))
});

/* ================= 5. ART ================= */
const PAINT_ARTS = [
  { name: 'Яблочко', colors: [{ c: '#e74c3c' }, { c: '#2ecc71' }], grid: [[0,1,1,1,0],[1,1,1,1,1],[1,1,1,1,1],[1,1,1,1,1],[0,1,2,2,0]] },
  { name: 'Цветочек', colors: [{ c: '#f1c40f' }, { c: '#fd79a8' }, { c: '#2ecc71' }], grid: [[0,2,2,2,0],[2,2,1,2,2],[0,2,2,2,0],[0,0,3,0,0],[0,0,3,0,0]] },
  { name: 'Домик', colors: [{ c: '#e74c3c' }, { c: '#f9ca24' }, { c: '#8d6e63' }], grid: [[0,0,1,0,0],[0,1,1,1,0],[2,2,2,2,2],[2,3,3,2,2],[2,3,3,2,2]] },
  { name: 'Кораблик', colors: [{ c: '#3498db' }, { c: '#e74c3c' }, { c: '#8d6e63' }], grid: [[0,0,2,0,0],[0,0,2,2,0],[3,3,3,3,3],[1,1,1,1,1],[1,1,1,1,1]] },
  { name: 'Ракета', colors: [{ c: '#e74c3c' }, { c: '#ecf0f1' }, { c: '#f39c12' }, { c: '#3498db' }], grid: [[0,0,1,0,0],[0,1,1,1,0],[0,1,2,1,0],[0,1,1,1,0],[0,3,3,3,0]] },
  { name: 'Рыбка', colors: [{ c: '#e67e22' }, { c: '#3498db' }, { c: '#2ecc71' }], grid: [[0,0,0,1,0],[1,1,1,1,1],[1,1,1,1,2],[0,0,0,1,0],[0,0,0,0,0]] }
];
function artUnit(name, emoji, kind) {
  return { t: name, e: emoji, n: 24000, gen: (u, i, R) => artLesson(kind, i, R) };
}
function artLesson(kind, i, R) {
  const steps = [];
  if (kind === 'mix') {
    const rounds = PACKS.art.mixes.map(m => ({
      a: m.a, b: m.b, aT: m.aT, bT: m.bT,
      opts: m.opts.map(o => ({ e: o[0], t: o[1] })),
      a: m.opts.findIndex(o => o[0] === m.ans)
    }));
    steps.push({ tpl: 'mix', title: 'Смешай краски 🌈', lessonTitle: 'Смешивание цветов', rounds: rounds.slice(0, 3 + (i % 2)), seed: 'mx' + i });
    steps.push(funBreak(R, i, 'mx'));
  } else if (kind === 'warmcold') {
    const bins = [{ e: '🔥', t: 'Тёплое' }, { e: '🧊', t: 'Холодное' }];
    const items = shuffle(R, PACKS.art.warmCold).slice(0, 6).map(w => ({ e: w.e, t: w.t, bin: w.warm ? 0 : 1 }));
    steps.push({ tpl: 'sort', title: 'Тёплое или холодное? 🌡️', lessonTitle: 'Тёплые и холодные цвета', bins, items, seed: 'wc' + i });
  } else if (kind === 'shapes') {
    const rounds = quizRounds(R, PACKS.art.shapes, 4);
    steps.push({ tpl: 'quiz', title: 'Фигуры вокруг нас 🔷', lessonTitle: 'Фигуры', rounds, seed: 'as' + i });
    steps.push(funBreak(R, i, 'as'));
  } else if (kind === 'paint') {
    const art = PAINT_ARTS[i % PAINT_ARTS.length];
    steps.push({ tpl: 'paint', title: 'Раскрась по номерам 🎨', lessonTitle: `Раскраска: ${art.name}`, arts: [art], seed: 'pn' + i });
  } else if (kind === 'pattern') {
    // узоры: продолжи/собери композицию
    const rows = [['🔴', '🔵', '🟡'], ['⭐', '🌙', '⭐'], ['🍎', '🍐', '🍇'], ['🐟', '🐙', '🐠'], ['🌼', '🌻', '🌷'], ['🔺', '⬛', '⬤']];
    const rounds = Array.from({ length: 3 }, (_, k) => {
      const row = rows[(i * 3 + k) % rows.length];
      const next = row[(k + 1) % row.length];
      const opts = shuffle(R, [next, row[k], '🟣', '⚪']).map(e => ({ e }));
      return { q: `Продолжи узор: ${row.join(' ')} …?`, opts, a: opts.findIndex(o => o.e === next), yes: 'Узор продолжается!' };
    });
    steps.push({ tpl: 'quiz', title: 'Красивые узоры 🧶', lessonTitle: 'Узоры и композиция', rounds, seed: 'ap' + i });
    steps.push(funBreak(R, i, 'ap'));
  }
  return steps;
}
COURSES.push({
  id: 'art', name: 'Творчество', emoji: '🎨', sub: 'цвета, фигуры, узоры',
  grad: ['#f6a6ff', '#c86dd7'],
  units: TOPICS.art.map(tp => topicUnit('art', tp, (tp, i, R, hard) => artLesson(tp.pack, i, R)))
});

/* ================= 6. MUSIC ================= */
function musicUnit(name, emoji, kind) {
  return { t: name, e: emoji, n: 24000, gen: (u, i, R) => musicLesson(kind, i, R) };
}
function musicLesson(kind, i, R) {
  const steps = [];
  if (kind === 'rhythm') {
    const pats = [];
    for (let k = 0; k < 3; k++) pats.push(PACKS.music.rhythms[(i * 3 + k) % PACKS.music.rhythms.length]);
    steps.push({ tpl: 'rhythm', title: 'Послушай и повтори 🥁', lessonTitle: 'Ритмы', rounds: pats.map((p, k) => ({ pattern: p.pattern, tempo: 380 - k * 20 })), seed: 'rh' + i });
  } else if (kind === 'instruments') {
    const rounds = quizRounds(R, PACKS.music.instruments, 3);
    steps.push({ tpl: 'quiz', title: 'Угадай инструмент 🎺', lessonTitle: 'Инструменты', rounds, seed: 'in' + i });
    steps.push(funBreak(R, i, 'in'));
  } else if (kind === 'melody') {
    const songs = [PACKS.music.songs[i % PACKS.music.songs.length], PACKS.music.songs[(i + 1) % PACKS.music.songs.length]];
    steps.push({ tpl: 'melody', title: 'Сыграй мелодию 🎹', lessonTitle: 'Мелодии', rounds: songs.map(s => ({ song: s.song, notes: s.notes })), seed: 'me' + i });
  } else if (kind === 'pitch') {
    const rounds = [
      { q: 'Кто так поёт? НИЗКИМ голосом...', play: { notes: ['C4'] }, opts: [{ e: '🐻', t: 'Медведь' }, { e: '🐦', t: 'Птичка' }, { e: '🐝', t: 'Пчёлка' }], a: 0, yes: 'Медведь поёт низко!' },
      { q: 'Кто так поёт? ВЫСОКО...', play: { notes: ['C5'] }, opts: [{ e: '🐦', t: 'Птичка' }, { e: '🐻', t: 'Медведь' }, { e: '🐘', t: 'Слон' }], a: 0, yes: 'Птичка поёт высоко!' },
      { q: 'Медленно или быстро? Слушай!', play: { notes: ['C4', 'D4', 'E4'], tempo: 200 }, opts: [{ e: '🐇', t: 'Быстро' }, { e: '🐢', t: 'Медленно' }], a: 0, yes: 'Это быстрая песенка!' }
    ];
    steps.push({ tpl: 'quiz', title: 'Высоко и низко 🎵', lessonTitle: 'Высота звука', rounds: shuffle(R, rounds), seed: 'pi' + i });
    steps.push(funBreak(R, i, 'pi'));
  } else if (kind === 'dynamics') {
    const rounds = shuffle(R, PACKS.music.dynamics).slice(0, 3);
    steps.push({ tpl: 'quiz', title: 'Громко и тихо 🔊🤫', lessonTitle: 'Громкость', rounds, seed: 'dy' + i });
    steps.push(funBreak(R, i, 'dy'));
  } else if (kind === 'guesssong') {
    const s = PACKS.music.songs[i % PACKS.music.songs.length];
    const dis = shuffle(R, PACKS.music.songs.filter(x => x !== s)).slice(0, 2);
    const opts = shuffle(R, [s, ...dis]);
    steps.push({ tpl: 'quiz', title: 'Угадай песенку 🎧', lessonTitle: 'Слушаем и угадываем', rounds: [{ q: 'Что сейчас играло?', play: { notes: s.notes, tempo: s.tempo || 340 }, opts: opts.map(x => ({ t: x.song })), a: opts.indexOf(s), yes: `Это же «${s.song}»!` }], weight: 1 });
    steps.push({ tpl: 'melody', title: 'А теперь сыграй её! 🎹', lessonTitle: 'Сыграй сам', rounds: [{ song: s.song, notes: s.notes }], weight: s.notes.length });
  }
  return steps;
}
COURSES.push({
  id: 'music', name: 'Музыка и ритмика', emoji: '🎵', sub: 'ритмы, ноты, песенки',
  grad: ['#fdcb6e', '#e17055'],
  units: TOPICS.music.map(tp => topicUnit('music', tp, (tp, i, R, hard) => musicLesson(tp.pack, i, R)))
});

/* ================= 7. READING ================= */
function readUnit(name, emoji, kind) {
  return { t: name, e: emoji, n: 24000, gen: (u, i, R) => readLesson(kind, i, R) };
}
function readLesson(kind, i, R) {
  const steps = [];
  if (kind === 'letters') {
    const L = PACKS.read.letters;
    const target = L[(i * 5) % L.length];
    const dis = shuffle(R, L.filter(x => x !== target)).slice(0, 3);
    const opts = shuffle(R, [target, ...dis]);
    steps.push({ tpl: 'quiz', title: 'Найди букву 🔤', lessonTitle: `Буква ${target}`, rounds: [{ q: `Где буква «${target}»?`, opts: opts.map(x => ({ t: x })), a: opts.indexOf(target), yes: `Это буква ${target}!` }], weight: 1 });
    const w = PACKS.read.words[(i + 2) % PACKS.read.words.length];
    steps.push({ tpl: 'word', title: `Собери слово: ${w.ru}`, lessonTitle: `Слово «${w.ru}»`, rounds: [{ word: w.word, parts: w.word.toUpperCase().split(''), e: w.e, ru: w.ru, decoys: shuffle(R, L.filter(x => !w.word.toUpperCase().includes(x))).slice(0, 2) }], weight: w.word.length });
  } else if (kind === 'syllables') {
    const rounds = [];
    for (let k = 0; k < 2; k++) {
      const w = PACKS.read.sylWords[(i * 2 + k) % PACKS.read.sylWords.length];
      rounds.push({ word: w.word, parts: w.parts, e: w.e, ru: w.ru, say: w.parts.join('-') });
    }
    steps.push({ tpl: 'word', title: 'Сложи из слогов 🧩', lessonTitle: 'Слоги', rounds, seed: 'sy' + i });
  } else if (kind === 'words') {
    const rounds = [];
    for (let k = 0; k < 2; k++) {
      const w = PACKS.read.words[(i * 2 + k + 4) % PACKS.read.words.length];
      rounds.push({ word: w.word, parts: w.word.toUpperCase().split(''), e: w.e, ru: w.ru, decoys: shuffle(R, PACKS.read.letters.filter(x => !w.word.toUpperCase().includes(x))).slice(0, 2) });
    }
    steps.push({ tpl: 'word', title: 'Собери слово 🔤', lessonTitle: 'Читаем слова', rounds, seed: 'wd' + i });
    steps.push(funBreak(R, i, 'wd'));
  } else if (kind === 'rhymes') {
    const rounds = quizRounds(R, PACKS.read.rhymes, 3);
    steps.push({ tpl: 'quiz', title: 'Подбери рифму 🎭', lessonTitle: 'Рифмы', rounds, seed: 'rm' + i });
    steps.push(funBreak(R, i, 'rm'));
  } else if (kind === 'stories') {
    const st = PACKS.read.stories[i % PACKS.read.stories.length];
    steps.push({ tpl: 'order', title: `История: ${st.title} ${st.e}`, lessonTitle: `История: ${st.title}`, rounds: [{ q: `Что было сначала? Расставь события истории «${st.title}»`, sub: 'Нажимай события по порядку', items: st.steps, yes: 'История по порядку! 📖', say: 'Послушай историю и расставь по порядку' }], weight: st.steps.length });
    steps.push({ tpl: 'quiz', title: 'Вопросы по истории 🤔', lessonTitle: 'Понял ли ты?', rounds: [st.qa], weight: 1 });
  }
  return steps;
}
COURSES.push({
  id: 'reading', name: 'Чтение и речь', emoji: '📖', sub: 'буквы, слова, истории',
  grad: ['#55efc4', '#00b894'],
  units: TOPICS.reading.map(tp => topicUnit('reading', tp, (tp, i, R, hard) => readLesson(tp.pack, i, R)))
});

/* ================= 8. SAFETY ================= */
COURSES.push(factCourse('safety', 'Безопасность', '🛡️', 'важные правила', ['#fab1a0', '#d63031'],
  ['street', 'lost', 'home', 'hygiene', 'animals', 'water', 'strangers'],
  { street: 'На дороге', lost: 'Если потерялся', home: 'Дома', hygiene: 'Гигиена', animals: 'С животными', water: 'Вода', strangers: 'Незнакомцы' },
  { street: '🚦', lost: '🧍', home: '🏠', hygiene: '🧼', animals: '🐕', water: '🌊', strangers: '🕵️' },
  'safety'));

/* ================= 9. EMOTIONS ================= */
COURSES.push(factCourse('emo', 'Эмоции и общение', '💗', 'чувства и дружба', ['#ff9ff3', '#f368e0'],
  ['recognize', 'polite', 'share', 'calm', 'hero'],
  { recognize: 'Узнай эмоцию', polite: 'Вежливые слова', share: 'Дружба и помощь', calm: 'Как успокоиться', hero: 'Что сделает герой?' },
  { recognize: '😊', polite: '🙏', share: '🤝', calm: '🧘', hero: '🦸' },
  'emo'));

/* ================= 10. BODY ================= */
function bodyUnit(name, emoji, kind) {
  return { t: name, e: emoji, n: 24000, gen: (u, i, R) => bodyLesson(kind, i, R) };
}
function bodyLesson(kind, i, R) {
  const steps = [];
  if (kind === 'sides') {
    const r = PACKS.body.sides[(i * 3) % PACKS.body.sides.length];
    const r2 = PACKS.body.sides[(i * 3 + 1) % PACKS.body.sides.length];
    steps.push({ tpl: 'move', title: 'Лево и право 🙋', lessonTitle: 'Лево-право', rounds: [r, r2], weight: 2 });
  } else if (kind === 'poses') {
    const p = PACKS.body.poses[i % PACKS.body.poses.length];
    const p2 = PACKS.body.poses[(i + 2) % PACKS.body.poses.length];
    steps.push({ tpl: 'move', title: 'Повтори позу 🧘', lessonTitle: 'Позы и баланс', rounds: [p, p2], weight: 2 });
  } else if (kind === 'jumps') {
    const j = PACKS.body.jumps[i % PACKS.body.jumps.length];
    steps.push({ tpl: 'move', title: 'Двигайся! 🏃', lessonTitle: 'Прыжки и хлопки', rounds: [j], weight: 1 });
    steps.push({ tpl: 'quiz', title: 'Зачем зарядка?', rounds: quizRounds(R, [{ q: 'Зачем делать зарядку?', opts: ['💪 Чтобы быть сильным и бодрым', '📺 Чтобы мультики были интереснее', '😴 Чтобы спать весь день', '🍰 Чтобы было вкусно'], a: 0, yes: 'Зарядка даёт силу и настроение!' }], 1), weight: 1 });
  } else if (kind === 'dance') {
    const moves = shuffle(R, PACKS.body.dance).slice(0, 3);
    steps.push({ tpl: 'move', title: 'Танец-зарядка 💃', lessonTitle: 'Танец-зарядка', rounds: moves, weight: moves.length });
    steps.push({ tpl: 'order', title: 'Повтори порядок танца 🕺', lessonTitle: 'Танец по шагам', rounds: [{ q: 'Как шли движения в танце?', items: moves.map(m => ({ e: m.e, t: m.q.replace('Танец: ', '') })), yes: 'Танец запомнил(а) — мозг и мышцы в команде!' }], weight: 3 });
  }
  return steps;
}
COURSES.push({
  id: 'body', name: 'Тело и движение', emoji: '🤸', sub: 'лево-право, позы, танец',
  grad: ['#a29bfe', '#6c5ce7'],
  units: TOPICS.body.map(tp => topicUnit('body', tp, (tp, i, R, hard) => bodyLesson(tp.pack, i, R)))
});

/* ================= 11. ECO ================= */
COURSES.push(factCourse('eco', 'Экология', '♻️', 'забота о природе', ['#7bed9f', '#2ed573'],
  ['waste', 'habits', 'birds', 'water'],
  { waste: 'Сортируем мусор', habits: 'Полезные привычки', birds: 'Помоги птицам', water: 'Береги воду' },
  { waste: '🗑️', habits: '🌍', birds: '🐦', water: '💧' },
  'eco',
  { waste: (i, R) => {
    const items = shuffle(R, PACKS.eco.waste).slice(0, 6).map(w => ({ e: w.e, t: w.t, bin: w.bin }));
    return [{ tpl: 'sort', title: 'Сортируй мусор ♻️', lessonTitle: 'Раздельный сбор', bins: PACKS.eco.bins, items, seed: 'ec' + i }];
  } }));

/* ================= 12. PHYSICS (4 раздела, v3: разнообразие уроков) ================= */
/* v7 (T605, уточнение владельца 08.11): у каждого урока — СВОЯ структура-сцена,
   а не «одна схема с кучей вопросов». 9 архетипов уроков с уникальным открытием
   и сюжетом; архетип выбирается детерминированно по номеру урока и теме
   (соседние уроки никогда не совпадают по структуре), содержимое — по сиду. */
const SCI_TERM = { ph1: 'ПЛАЗМА', ph2: 'МАГНИТ', ph3: 'ЗАРЯД', ph4: 'РАДУГА', ch1: 'ВУЛКАН', ch2: 'КИСЛОТА', ch3: 'ЧЕРНИЛА', ch4: 'СЛОЙ' };
const SCI_PROTOCOL = {
  ph1: [['🖐️', 'Поднеси руку к шару'], ['⚡', 'Поймай молнию пальцем'], ['💥', 'Нажми «Больше молний»'], ['💡', 'Узнай секрет плазмы']],
  ph2: [['🧲', 'Возьми магнит'], ['📎', 'Поднеси к предметам'], ['✅', 'Отбери железное'], ['🧭', 'Проверь два полюса']],
  ph3: [['💇', 'Потри расчёску о волосы'], ['📄', 'Поднеси к бумажкам'], ['⚡', 'Смотри, как они липнут'], ['🧠', 'Объясни зарядом']],
  ph4: [['☀️', 'Пусти луч света'], ['🔷', 'Возьми призму'], ['🌈', 'Разложи свет на цвета'], ['7️⃣', 'Посчитай цвета радуги']],
  ch1: [['🥄', 'Насыпь соду в вулкан'], ['🧴', 'Капни жидкость для мытья'], ['🧪', 'Влей уксус'], ['🌋', 'Смотри извержение!']],
  ch2: [['🥤', 'Налей сок в стакан'], ['🫐', 'Добавь капустный сок'], ['🎨', 'Смотри на цвет'], ['🌸', 'Кислый — станет розовым!']],
  ch3: [['🥛', 'Напиши молоком на бумаге'], ['💨', 'Дай высохнуть'], ['🔥', 'Прогрей бумагу'], ['🕵️', 'Прояви тайную надпись']],
  ch4: [['🥤', 'Возьми высокий стакан'], ['🍯', 'Налей мёд на дно'], ['🧃', 'Осторожно добавь сок'], ['👀', 'Смотри: слои не смешиваются!']]
};
function wowUnit(packName, topicKey, which, title, emoji, sortData) {
  const pack = PACKS[packName];
  const salt = unitSalt(title);
  return { t: title, e: emoji, n: unitN(salt), gen: (u, i, R) => {
    const facts = pack.topics[topicKey];
    const sd = sortData ? pack[sortData] : null;
    const term = SCI_TERM[topicKey] || unitWord(title);
    const kind = (i * 5 + salt) % 9;
    const steps = [];
    const cards = (n) => pickN(R, facts, n).map(f => ({ e: emoji, t: f.yes || f.q, sub: '', main: '' }));
    const quiz = (n, t, seedPfx) => ({ tpl: 'quiz', title: t || 'Проверь себя! 🧠', lessonTitle: title, rounds: quizRounds(R, facts, n), seed: (seedPfx || topicKey) + 'q' + kind + i });
    if (kind === 0) { /* Экспедиция: сначала живая симуляция, потом факты */
      steps.push({ tpl: 'sim', which, weight: 2, lessonTitle: title + ' · экспедиция' });
      steps.push({ tpl: 'cards', title: '🧭 Что ты увидел?', lessonTitle: title + ' · экспедиция', items: cards(4), weight: 3 });
      steps.push(quiz(3, '🧭 Возвращение из экспедиции'));
    } else if (kind === 1) { /* Детектив: симуляция, улики, потом сортировка, потом вывод */
      steps.push({ tpl: 'sim', which, weight: 2, lessonTitle: title + ' · детектив' });
      steps.push({ tpl: 'cards', title: '🕵️ Дело №' + (i + 1) + ': изучи улики', lessonTitle: title + ' · детектив', items: cards(4), weight: 3 });
      if (sd) steps.push({ tpl: 'sort', title: '🗂️ Разложи улики по местам', bins: sd.bins, items: shuffle(R, sd.items).slice(0, 6), seed: topicKey + 'd' + i, weight: 3 });
      else steps.push(funBreak(R, i, topicKey));
      steps.push(quiz(3, '🕵️ Вердикт детектива'));
    } else if (kind === 2) { /* Лаборатория: протокол опыта по шагам, потом симуляция */
      const proto = (SCI_PROTOCOL[topicKey] || []).map(p => ({ e: p[0], t: p[1] }));
      steps.push({ tpl: 'order', title: '🔬 Проведи опыт по шагам', lessonTitle: title + ' · лаборатория', rounds: [{ q: 'Протокол опыта', items: proto, yes: 'Опыт по протоколу — как настоящий учёный! 🎉' }], seed: topicKey + 'o' + i, weight: proto.length });
      steps.push({ tpl: 'sim', which, weight: 2 });
      steps.push(quiz(3, '🔬 Отчёт лаборатории'));
    } else if (kind === 3) { /* Словарь учёного: симуляция, потом научное слово */
      steps.push({ tpl: 'sim', which, weight: 2, lessonTitle: title + ' · словарь' });
      const letters = term.split('');
      const decoys = shuffle(R, 'АБВДЕКМНОПРСТУ'.split('').filter(c => !letters.includes(c))).slice(0, 3);
      steps.push({ tpl: 'word', title: '📖 Собери научное слово', lessonTitle: title + ' · словарь учёного', rounds: [{ word: term, parts: letters, decoys, e: emoji, ru: term, say: term }], weight: letters.length });
      steps.push({ tpl: 'cards', title: '💡 Учёные это знают', items: cards(3), weight: 2 });
      steps.push(quiz(3, '📖 Проверка словаря'));
    } else if (kind === 4) { /* Тренировка профессора: симуляция + память + наблюдения */
      steps.push({ tpl: 'sim', which, weight: 2, lessonTitle: title + ' · тренировка' });
      steps.push({ tpl: 'memory', title: '🧠 Разминка профессора', lessonTitle: title + ' · тренировка', pairs: 6, seed: topicKey + 'm' + i, weight: 5 });
      steps.push({ tpl: 'cards', title: '🔬 Наблюдения дня', items: cards(3), weight: 2 });
      steps.push(quiz(3, '🧠 Итог тренировки'));
    } else if (kind === 5) { /* Научное шоу: симуляция-вступление + викторина + супер-раунд */
      steps.push({ tpl: 'sim', which, weight: 2, lessonTitle: title + ' · шоу' });
      steps.push({ tpl: 'quiz', title: '📺 Научное шоу: раунд 1', lessonTitle: title + ' · шоу', rounds: quizRounds(R, facts, 4), seed: topicKey + 'sh1' + i, weight: 4 });
      steps.push(funBreak(R, i, topicKey));
      steps.push({ tpl: 'quiz', title: '🌟 Супер-раунд!', rounds: quizRounds(R, facts, 2), seed: topicKey + 'sh2' + i, weight: 2 });
    } else if (kind === 6) { /* Сортировочная лаборатория */
      if (sd) { steps.push({ tpl: 'sort', title: sd.bins[0].t === 'Притянется' ? '🧲 Магнитная почта: разложи!' : '🌋 Кислотный детектив: определи!', lessonTitle: title + ' · сортировка', bins: sd.bins, items: shuffle(R, sd.items).slice(0, 6), seed: topicKey + 's' + i, weight: 3 }); steps.push({ tpl: 'sim', which, weight: 2 }); }
      else steps.push({ tpl: 'sim', which, weight: 2, lessonTitle: title + ' · сортировка' });
      steps.push({ tpl: 'cards', title: '🗂️ Почему так получилось?', items: cards(3), weight: 2 });
      steps.push(quiz(3, '🗂️ Финал сортировки'));
    } else if (kind === 7) { /* Путешествие: история, потом симуляция */
      steps.push({ tpl: 'cards', title: '🚀 Путешествие к загадке «' + title + '»', lessonTitle: title + ' · путешествие', items: cards(5), weight: 4 });
      steps.push({ tpl: 'sim', which, weight: 2 });
      steps.push(quiz(3, '🎫 Возвращение домой'));
    } else { /* Испытание мастера: симуляция, сложная викторина, отдых */
      steps.push({ tpl: 'sim', which, weight: 2, lessonTitle: title + ' · испытание' });
      steps.push({ tpl: 'quiz', title: '🏆 Испытание мастера', rounds: quizRounds(R, facts, 4), seed: topicKey + 'b' + i, weight: 4 });
      steps.push(funBreak(R, i, topicKey));
    }
    return steps;
  } };
}
COURSES.push({
  id: 'phys', name: 'Физика: вау!', emoji: '⚡', sub: 'опыты и симуляции',
  grad: ['#4b5fd6', '#2b3a99'],
  units: TOPICS.phys.map(tp => wowUnit('phys', tp.pack, tp.pack, tp.t, pickEmoji('phys', tp.t), tp.x || null))
});

/* ================= 13. CHEMISTRY (4 раздела, v3: разнообразие уроков) ================= */
COURSES.push({
  id: 'chem', name: 'Химия: вау!', emoji: '🧪', sub: 'опыты и реакции',
  grad: ['#2a9d8f', '#1d7a8c'],
  units: TOPICS.chem.map(tp => wowUnit('chem', tp.pack, tp.pack, tp.t, pickEmoji('chem', tp.t), tp.x || null))
});
