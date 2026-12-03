// Smoke-тест UI курса: главная → карта → урок → прохождение всех упражнений → localStorage → прогресс/тренажёр
import { chromium } from '/Users/edudorov/go/src/gitlab.ozon.ru/oms/go/ai/skills/itc-shard-disk/node_modules/playwright-core/index.mjs';
import { readFileSync } from 'node:fs';

const BASE = 'http://127.0.0.1:8090/index.html';
const week = JSON.parse(readFileSync(new URL('../data/lessons/week-01.json', import.meta.url), 'utf8'));
const lesson = week.lessons[0];
const errors = [];
const browser = await chromium.launch({
  executablePath: '/Users/edudorov/Library/Caches/ms-playwright/chromium_headless_shell-1223/chrome-headless-shell-mac-arm64/chrome-headless-shell',
});
const page = await browser.newPage();
page.on('pageerror', e => errors.push('pageerror: ' + e.message));
page.on('console', m => { if (m.type() === 'error') errors.push('console: ' + m.text()); });

// 1. Главная
await page.goto(BASE, { waitUntil: 'networkidle' });
await page.waitForSelector('.hero-stats', { timeout: 10000 });
console.log('OK главная, CTA:', (await page.textContent('a.btn.green')).trim().slice(0, 55));

// 2. Карта курса
await page.goto(BASE + '#/course', { waitUntil: 'networkidle' });
await page.waitForSelector('.week-card', { timeout: 10000 });
const cards = await page.locator('.week-card').count();
if (cards !== 24) throw new Error(`Ожидалось 24 недели, получено ${cards}`);
console.log('OK карта курса: 24 недели, закрытых:', await page.locator('.week-card.locked').count());

// 3. Урок 1/1
await page.goto(BASE + '#/lesson/1/0', { waitUntil: 'networkidle' });
await page.waitForSelector('.ex-block', { timeout: 10000 });
console.log(`OK урок «${lesson.title}»: ${lesson.exercises.length} упражнений`);

// 4. Пройти все упражнения по данным из JSON
for (let i = 0; i < lesson.exercises.length; i++) {
  const ex = lesson.exercises[i];
  await page.waitForSelector('.ex-block', { timeout: 5000 });
  if (ex.type === 'choice' || ex.type === 'listen') {
    await page.locator('.ex-block .opt', { hasText: ex.options[ex.answer] }).first().click();
  } else if (ex.type === 'gap' || ex.type === 'type') {
    const ans = Array.isArray(ex.answer) ? ex.answer[0] : ex.answer;
    await page.locator('.ex-block .gap-input').fill(ans);
    await page.locator('.ex-actions button:has-text("Проверить")').click();
  } else if (ex.type === 'order') {
    const words = ex.answer.toLowerCase().split(/\s+/);
    const used = new Map();
    for (const w of words) {
      const n = used.get(w) || 0;
      used.set(w, n + 1);
      const chips = page.locator('.ex-block .word-bank .word-chip', { hasText: w });
      await chips.nth(n).click();
    }
    await page.locator('.ex-actions button:has-text("Проверить")').click();
  } else if (ex.type === 'match') {
    for (const p of ex.pairs) {
      await page.locator('.match-col').first().locator('.match-item', { hasText: p.en }).click();
      await page.locator('.match-col').nth(1).locator(`.match-item[data-k="${p.en}"]`).click();
    }
  } else {
    throw new Error('Неизвестный тип упражнения: ' + ex.type);
  }
  await page.waitForSelector('.ex-feedback.ok, .ex-feedback.bad', { timeout: 5000 });
  const fb = (await page.getAttribute('.ex-feedback', 'class')).includes('ok') ? 'верно' : 'с ошибкой';
  console.log(`  упр. ${i + 1}/${lesson.exercises.length} [${ex.type}] — ${fb}`);
  await page.locator('#exercises-area button:has-text("Далее"), #exercises-area button:has-text("Завершить")').first().click();
}
await page.waitForSelector('.finish-card', { timeout: 5000 });
console.log('OK урок завершён:', (await page.textContent('.finish-card .score')).trim());

// 5. Прогресс в localStorage
const ls = await page.evaluate(() => {
  const s = JSON.parse(localStorage.getItem('ezf_progress_v1'));
  return { xp: s.xp, lessons: Object.keys(s.lessons), srs: Object.keys(s.srs).length, streak: s.streak.count };
});
console.log('OK localStorage:', JSON.stringify(ls));
if (!ls.lessons.includes('w01-l1')) throw new Error('Урок не сохранился');
if (ls.xp <= 0) throw new Error('XP не начислен');
if (ls.srs < 5) throw new Error('Слова не попали в SRS-тренажёр');

// 6. Сохранение позиции: после перезагрузки «Продолжить» ведёт на урок 1/2
await page.goto(BASE + '#/', { waitUntil: 'networkidle' });
await page.waitForSelector('a.btn.green', { timeout: 10000 });
const cta = await page.getAttribute('a.btn.green', 'href');
console.log('OK сохранение позиции, CTA после reload:', cta);
if (!cta.includes('#/lesson/1/1')) throw new Error('Позиция не сохранилась: ' + cta);

// 7. Страницы прогресса и тренажёра
await page.goto(BASE + '#/progress', { waitUntil: 'networkidle' });
await page.waitForSelector('.heat-cell', { timeout: 10000 });
console.log('OK прогресс: ячеек недель =', await page.locator('.heat-cell').count(), ', XP на панели:', (await page.textContent('#stat-xp')).trim());
await page.goto(BASE + '#/practice', { waitUntil: 'networkidle' });
await page.waitForSelector('.srs-card', { timeout: 10000 });
console.log('OK тренажёр SRS: слово показывается —', (await page.textContent('.srs-card')).trim().slice(0, 60).replace(/\s+/g, ' '));

// 8. Скриншот главной
await page.goto(BASE, { waitUntil: 'networkidle' });
await page.waitForSelector('.hero-stats');
await page.screenshot({ path: 'tests/home.png' });
console.log('OK скриншот tests/home.png');

if (errors.length) { console.log('ОШИБКИ JS:'); errors.forEach(e => console.log('  -', e)); process.exit(1); }
console.log('\nSMOKE-ТЕСТ ПРОЙДЕН ✓ — 0 ошибок JS, прогресс сохраняется, позиция восстанавливается');
await browser.close();
