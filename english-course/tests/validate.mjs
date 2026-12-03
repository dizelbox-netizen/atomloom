// Валидация контента курса: node tests/validate.mjs
import { readFileSync, readdirSync } from 'node:fs';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const lessonsDir = join(root, 'data', 'lessons');
let errors = 0;
const fail = (msg) => { console.error('  ✗ ' + msg); errors++; };

const curriculum = JSON.parse(readFileSync(join(root, 'data', 'curriculum.json'), 'utf8'));
if (curriculum.weeks.length !== 24) fail(`curriculum: недель ${curriculum.weeks.length}, ожидалось 24`);

const files = readdirSync(lessonsDir).filter(f => f.match(/^week-\d+\.json$/)).sort();
if (files.length !== 24) fail(`файлов уроков ${files.length}, ожидалось 24`);

const EX_TYPES = new Set(['choice', 'gap', 'type', 'order', 'match', 'listen']);
const SEC_TYPES = new Set(['intro', 'vocab', 'grammar', 'dialog', 'reading', 'tip']);
let totalLessons = 0, totalEx = 0;

for (const f of files) {
  const n = Number(f.match(/\d+/)[0]);
  const data = JSON.parse(readFileSync(join(lessonsDir, f), 'utf8'));
  const cw = curriculum.weeks.find(w => w.n === n);
  console.log(`week-${String(n).padStart(2, '0')}:`);

  if (data.week !== n) fail(`week=${data.week} ≠ имя файла ${n}`);
  if (data.title !== cw.title) fail(`title не совпадает с curriculum: "${data.title}" vs "${cw.title}"`);
  if (!Array.isArray(data.lessons) || data.lessons.length !== 5) fail(`уроков ${data.lessons?.length}, ожидалось 5`);

  data.lessons.forEach((l, li) => {
    totalLessons++;
    const tag = `  урок ${li + 1} (${l.id})`;
    if (!l.id || l.id !== `w${String(n).padStart(2, '0')}-l${li + 1}`) fail(`${tag}: id=${l.id}`);
    if (!l.title) fail(`${tag}: нет title`);
    if (!Array.isArray(l.exercises) || l.exercises.length < 8 || l.exercises.length > 12)
      fail(`${tag}: упражнений ${l.exercises?.length}, нужно 8–12`);
    totalEx += l.exercises?.length || 0;
    const types = new Set();
    (l.exercises || []).forEach((ex, ei) => {
      if (!EX_TYPES.has(ex.type)) return fail(`${tag}: упражнение ${ei}: неизвестный тип ${ex.type}`);
      types.add(ex.type);
      switch (ex.type) {
        case 'choice':
        case 'listen':
          if (!Array.isArray(ex.options) || ex.options.length < 2) fail(`${tag}: ${ei} ${ex.type}: options`);
          if (typeof ex.answer !== 'number' || ex.answer >= ex.options.length) fail(`${tag}: ${ei} ${ex.type}: answer-индекс`);
          if (ex.type === 'listen' && !ex.audio_text) fail(`${tag}: ${ei} listen: нет audio_text`);
          break;
        case 'gap':
          if (!ex.prompt.includes('___')) fail(`${tag}: ${ei} gap: нет ___ в prompt`);
          if (!ex.answer || (Array.isArray(ex.answer) && !ex.answer.length)) fail(`${tag}: ${ei} gap: answer`);
          break;
        case 'type':
          if (!ex.prompt || !ex.answer) fail(`${tag}: ${ei} type: prompt/answer`);
          break;
        case 'order':
          if (!Array.isArray(ex.words) || ex.words.length < 3) fail(`${tag}: ${ei} order: words`);
          if (!ex.answer) fail(`${tag}: ${ei} order: answer`);
          break;
        case 'match':
          if (!Array.isArray(ex.pairs) || ex.pairs.length < 3) fail(`${tag}: ${ei} match: pairs`);
          break;
      }
    });
    if (types.size < 4) fail(`${tag}: типов упражнений ${types.size}, нужно ≥4`);
    (l.sections || []).forEach((s, si) => {
      if (!SEC_TYPES.has(s.type)) fail(`${tag}: секция ${si}: неизвестный тип ${s.type}`);
      if (s.type === 'vocab') {
        (s.items || []).forEach(v => {
          if (!v.en || !v.ru || !v.ipa) fail(`${tag}: vocab "${v.en}": нет en/ru/ipa`);
        });
        if ((s.items || []).length < 5) fail(`${tag}: vocab слов ${s.items?.length}, нужно ≥5`);
      }
      if (s.type === 'dialog' && (!s.lines || s.lines.length < 4)) fail(`${tag}: dialog реплик < 4`);
    });
    if (!l.sections?.some(s => s.type === 'vocab') && li < 4) fail(`${tag}: в основном уроке нет vocab`);
    if (!l.sections?.some(s => s.type === 'grammar') && li < 4) fail(`${tag}: в основном уроке нет grammar`);
  });
}

console.log(`\nИтого: ${totalLessons} уроков, ${totalEx} упражнений, файлов: ${files.length}`);
if (errors) { console.error(`ОШИБОК: ${errors}`); process.exit(1); }
console.log('ВСЕ ПРОВЕРКИ ПРОЙДЕНЫ ✓');
