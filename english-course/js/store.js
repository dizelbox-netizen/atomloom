// store.js — прогресс, настройки, стрик, XP (localStorage)
const KEY = 'ezf_progress_v1';
const SETTINGS_KEY = 'ezf_settings_v1';

const DEFAULT_SETTINGS = {
  voiceRate: 0.95,
  voiceName: '',          // выбранное имя голоса (en), пусто = авто
  showRu: true,           // показывать перевод в диалогах
  theme: 'light',
  dailyGoal: 3,           // уроков в день
};

function loadJSON(key, fallback) {
  try {
    const raw = localStorage.getItem(key);
    if (!raw) return structuredClone(fallback);
    return { ...structuredClone(fallback), ...JSON.parse(raw) };
  } catch (e) {
    console.warn('store: повреждённые данные, сброс', key, e);
    return structuredClone(fallback);
  }
}

export const state = loadJSON(KEY, {
  lessons: {},        // { [lessonId]: { score: 0..100, ts, attempts } }
  xp: 0,
  streak: { last: '', count: 0 },
  days: {},           // { 'YYYY-MM-DD': lessonsDone }
  srs: {},            // { [en_word]: { box: 0..5, due: 'YYYY-MM-DD', ru } }
  lastLesson: null,   // последний открытый урок — «продолжить»
  startedAt: null,
});

export const settings = loadJSON(SETTINGS_KEY, DEFAULT_SETTINGS);

function persist() {
  localStorage.setItem(KEY, JSON.stringify(state));
}
export function persistSettings() {
  localStorage.setItem(SETTINGS_KEY, JSON.stringify(settings));
}

const today = () => new Date().toISOString().slice(0, 10);

export function touchStreak() {
  const t = today();
  if (state.streak.last === t) return;
  const yest = new Date(Date.now() - 864e5).toISOString().slice(0, 10);
  state.streak.count = state.streak.last === yest ? state.streak.count + 1 : 1;
  state.streak.last = t;
  persist();
}

export function completeLesson(lessonId, score, xpEarned) {
  const prev = state.lessons[lessonId];
  const best = prev ? Math.max(prev.score, score) : score;
  const gained = prev ? Math.max(0, xpEarned - (prev.xpEarned || 0)) : xpEarned;
  state.lessons[lessonId] = { score: best, ts: Date.now(), attempts: (prev?.attempts || 0) + 1, xpEarned };
  if (!prev || !prev.xpEarned) state.xp += xpEarned;
  else if (gained > 0) state.xp += gained;
  const t = today();
  state.days[t] = (state.days[t] || 0) + 1;
  state.lastLesson = lessonId;
  if (!state.startedAt) state.startedAt = Date.now();
  touchStreak();
  persist();
}

export function markVisited(lessonId) {
  state.lastLesson = lessonId;
  persist();
}

// SRS: 6 боксов, интервалы 1,2,4,8,16,32 дня
const SRS_INTERVALS = [1, 2, 4, 8, 16, 32];
export function srsReview(en, ru, correct) {
  const t = today();
  const cur = state.srs[en] || { box: 0, due: t, ru };
  if (correct) cur.box = Math.min(5, cur.box + 1);
  else cur.box = 0;
  cur.ru = ru;
  cur.due = new Date(Date.now() + SRS_INTERVALS[cur.box] * 864e5).toISOString().slice(0, 10);
  state.srs[en] = cur;
  persist();
}
export function srsDueList() {
  const t = today();
  return Object.entries(state.srs).filter(([, v]) => v.due <= t);
}

export function addXp(n) {
  state.xp += n;
  persist();
}

export function resetProgress() {
  localStorage.removeItem(KEY);
  Object.assign(state, loadJSON(KEY, {
    lessons: {}, xp: 0, streak: { last: '', count: 0 }, days: {}, srs: {}, lastLesson: null, startedAt: null,
  }));
}

export function exportProgress() {
  return JSON.stringify({ exported: new Date().toISOString(), progress: state, settings }, null, 2);
}
export function importProgress(text) {
  const data = JSON.parse(text);
  if (!data.progress) throw new Error('нет поля progress');
  localStorage.setItem(KEY, JSON.stringify(data.progress));
  if (data.settings) { Object.assign(settings, data.settings); persistSettings(); }
  Object.assign(state, loadJSON(KEY, state));
}

// Статистика
export function stats() {
  const lessons = Object.values(state.lessons);
  const done = lessons.length;
  const avg = done ? Math.round(lessons.reduce((s, l) => s + l.score, 0) / done) : 0;
  return {
    lessonsDone: done,
    avgScore: avg,
    xp: state.xp,
    streak: state.streak.count,
    daysActive: Object.keys(state.days).length,
    srsSize: Object.keys(state.srs).length,
    srsDue: srsDueList().length,
    lastLesson: state.lastLesson,
  };
}

export const LEVELS = ['A0', 'A1', 'A2', 'B1', 'B2', 'B2+'];
export function currentLevel(weekDone) {
  if (weekDone >= 21) return 'B2+';
  if (weekDone >= 17) return 'B2';
  if (weekDone >= 13) return 'B1';
  if (weekDone >= 9) return 'A2';
  if (weekDone >= 5) return 'A1';
  return 'A0';
}
