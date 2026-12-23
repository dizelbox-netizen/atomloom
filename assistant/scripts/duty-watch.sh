#!/usr/bin/env bash
# Оперативный вотч дежурства OMS.
#
# Уточнение владельца 05.11 23:15 T438 («задержка ~3 мин — надо раз в 100
# быстрее»): тик 2 с, light sync — ОДИН вызов list_threads (~0.5-0.7 с,
# см. duty.mjs), полный поиск упоминаний (search_posts, rate limit) — раз в
# DUTY_FULL_EVERY тиков. WebSocket-подписка невозможна: анти-бот chatzone
# отклоняет не-браузерные WS-клиенты (проверено 05.11: curl 307 __rr=1,
# node handshake error 106 мс).
#
# При появлении НОВОГО активного треда:
#   1. duty.mjs prepare <id> — research собирает факты из админок В ТРЕД
#      (черновик НЕ пишется: уточнение владельца 05.11 22:51 T438 «зачем
#      тебе какая-то LLM, надо все решать силами запущенных ИИ-агентов»);
#   2. задача экземпляра навыка поднимается в очередь — черновик готовит
#      запущенный ИИ-агент и сам автоотправляет по настройкам скила.
#
# Требует доступ к Keychain → запускать ВНЕ песочницы (launchd/нохуп от
# владельца или мост /api/bridge/exec). Идемпотентен: лок по pid-файлу.
#
#   bash scripts/duty-watch.sh         # запуск в фоне (nohup)
#   bash scripts/duty-watch.sh stop    # остановить
#   bash scripts/duty-watch.sh once    # один проход (проверка)
set -euo pipefail
cd "$(dirname "$0")/.."

BASE="http://127.0.0.1:8700"
# Тик 2 с (уточнение владельца 05.11 23:15 T438 «задержка ~3 мин — надо раз
# в 100 быстрее»): light sync — 1 вызов list_threads (~0.5-0.7 с), нагрузка
# ~30% цикла; обнаружение нового сообщения ~2-4 с.
INTERVAL="${DUTY_WATCH_S:-2}"
export ASSISTANT_STATE_DIR="${ASSISTANT_STATE_DIR:-$PWD/state}"
export DUTY_RUNTIME="$ASSISTANT_STATE_DIR/runtime/duty"
export DUTY_SKILL="$ASSISTANT_STATE_DIR/skills/дежурство-oms-duty"
SKILL="$DUTY_SKILL"
LOG="$ASSISTANT_STATE_DIR/logs/duty-watch.log"
PIDFILE="$ASSISTANT_STATE_DIR/runtime/duty-watch.pid"
MODE="${1:-start}"

log() { printf '%s %s\n' "$(date -u +%H:%M:%S)" "$*" >> "$LOG"; }

if [ "$MODE" = "stop" ]; then
  if [ -f "$PIDFILE" ] && kill -0 "$(cat "$PIDFILE")" 2>/dev/null; then
    kill "$(cat "$PIDFILE")" 2>/dev/null || true
    rm -f "$PIDFILE"
    echo "duty-watch остановлен"
  else
    rm -f "$PIDFILE"
    echo "duty-watch не запущен"
  fi
  exit 0
fi

if [ -f "$PIDFILE" ] && kill -0 "$(cat "$PIDFILE")" 2>/dev/null; then
  echo "duty-watch уже запущен (pid $(cat "$PIDFILE"))"
  exit 0
fi

# Переносим только собственные отметки предыдущего запуска. Внешние
# сигналы Safari и согласованный разовый флаг полного сбора не копируем.
mkdir -p "$DUTY_RUNTIME" "$ASSISTANT_STATE_DIR/logs"
if [ "$ASSISTANT_STATE_DIR" = "$PWD/state" ] && [ ! -e "$DUTY_RUNTIME/.imported" ]; then
  for name in duty-watch-window.state duty-watch-tick.count duty-watch-prepare-fail.json duty-watch-prepared.json duty-learn.last; do
    old="/tmp/claude/$name"
    if [ -f "$old" ] && [ -O "$old" ] && [ ! -L "$old" ] && [ ! -e "$DUTY_RUNTIME/$name" ]; then
      cp -n "$old" "$DUTY_RUNTIME/$name"
    fi
  done
  touch "$DUTY_RUNTIME/.imported"
fi

# --- окно дежурства ---------------------------------------------------------
# Владелец 25.10: дежурство работает только в РЕАЛЬНОМ окне дежурства —
# state/skills/дежурство-oms-duty/duty-schedule.json (start = дата запуска,
# duration_min = длительность). Вне окна вотч НЕ читает чатзон: ни sync, ни
# prepare, ни уведомления/переоткрытие задачи. Пустой/кривой конфиг = дежурства нет.
duty_active() {
  local CFG="$SKILL/duty-schedule.json"
  [ -f "$CFG" ] || return 1
  node - "$CFG" <<'EOF'
const fs = require('fs');
try {
  const c = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'));
  if (!c.start) process.exit(1);
  const from = new Date(c.start).getTime();
  const to = from + (Number(c.duration_min) || 600) * 60000;
  const now = Date.now();
  process.exit(!Number.isNaN(from) && now >= from && now < to ? 0 : 1);
} catch { process.exit(1); }
EOF
}

# --- один проход -----------------------------------------------------------
tick() {
  # Фоновый сбор базы знаний (уточнение владельца 12.11 T722 «конечно нужен
  # фоновый сбор, дежурю и запускаю скил раз в неделю, а список тредов растёт
  # постоянно»): learn идёт НЕЗАВИСИМО от окна дежурства — раз в LEARN_H
  # часов докачивает свежие треды и пересобирает qa-fts.db, когда бы тик ни
  # случился. Гейт окна ниже управляет только СЛЕЖЕНИЕМ за чатзоном
  # (sync/prepare/уведомления — правило владельца 25.10).
  learn_periodic
  learn_full_periodic

  # 0) Уточнения владельца в чате экземпляра дежурства → owner_refine (T3423,
  #    инцидент 08.12: уточнение по треду, написанное владельцем в чате
  #    задачи, не доходило до конвейера — owner_refine ставился только
  #    кнопкой «🤖 Переформулировать с уточнением» в карточке треда, и ответ
  #    не перерабатывался). Работает и ВНЕ окна дежурства: уточнение по
  #    готовому ответу может прийти когда угодно. Заметки агентов
  #    («[агент]», «[review]», «[rework]») игнорируются.
  node - "$SKILL" <<'EOF' >> "$LOG" 2>&1 || true
const fs = require('fs');
const { spawnSync } = require('child_process');
const skill = process.argv[2];
const BASE = 'http://127.0.0.1:8700';
const WM = `${skill}/.owner-notes-wm.json`;
const get = async (u) => {
  const response = await fetch(u);
  if (response.status === 404 && u.endsWith('/api/duty/instances')) return get(BASE + '/api/tasks?brief=1&changes=1');
  if (!response.ok) throw Error('HTTP ' + response.status);
  return response.json();
};
const norm = (s) => String(s || '').toLowerCase().replace(/[^a-zа-яё0-9]+/gi, ' ').trim();
(async () => {
  // Нужны только skill, id и updated. Уточнения читаются у одной
  // задачи ниже. Без If-None-Match доска возвращает полный список превью.
  const list = await get(`${BASE}/api/duty/instances`);
  const mine = (Array.isArray(list) ? list : [])
    .filter((x) => x.skill === 'дежурство-oms-duty')
    .sort((a, b) => String(b.updated || '').localeCompare(String(a.updated || '')));
  if (!mine.length) return;
  const tid = mine[0].id;
  const data = await get(`${BASE}/api/tasks/${tid}?notes_limit=30`);
  const notes = (data.notes || []).map((n) => {
    const m = /^(\S+):\s*([\s\S]*)$/.exec(String(n));
    return m ? { at: m[1], text: m[2] } : { at: '', text: String(n) };
  });
  let wm = {};
  try { wm = JSON.parse(fs.readFileSync(WM, 'utf8')); } catch {}
  if (wm.task !== tid) {
    // первая настройка вотча на этот экземпляр: история не обрабатывается
    wm = { task: tid, at: notes.length ? notes[notes.length - 1].at : '' };
  }
  const reg = JSON.parse(fs.readFileSync(`${skill}/threads.json`, 'utf8'));
  let wmAt = wm.at;
  let applied = 0;
  for (const n of notes) {
    if (!n.at || String(n.at) <= String(wm.at)) continue;
    if (n.text.startsWith('[')) { wmAt = n.at; continue; } // служебные/агентские
    // тред ищем по названию: владелец пишет «уточнение по треду: <название>»
    const nn = norm(n.text);
    const t = (reg.threads || []).find((th) => {
      const tn = norm(String(th.title || '').replace(/^\[тест\]\s*/i, ''));
      return tn.length >= 12 && nn.includes(tn) && /уточнен|по треду|переформулир/i.test(n.text);
    });
    if (t) {
      const i = n.text.indexOf(String(t.title).replace(/^\[ТЕСТ\]\s*/i, ''));
      let refineText = i >= 0 ? n.text.slice(i + String(t.title).replace(/^\[ТЕСТ\]\s*/i, '').length).trim() : n.text.trim();
      if (!refineText) refineText = n.text.trim();
      const r = spawnSync('node', [`${skill}/scripts/duty.mjs`, 'refine', t.id],
        { input: refineText, encoding: 'utf8', timeout: 90_000 });
      console.log(`owner-note ${n.at} → refine ${t.id}: exit=${r.status} ${(r.stderr || '').slice(0, 120)}`);
      applied += 1;
    }
    wmAt = n.at;
  }
  if (applied || String(wmAt) !== String(wm.at)) {
    fs.writeFileSync(WM, JSON.stringify({ task: tid, at: wmAt }));
  }
})().catch((e) => console.error(`owner-notes: ${e.message}`));
EOF

  # Окно дежурства: вне окна — ничего не делаем. Лог только на переходе
  # (иначе при интервале 30 с лог растёт на сотни строк в день).
  local WSTATE="$DUTY_RUNTIME/duty-watch-window.state"
  if duty_active; then
    [ "$(cat "$WSTATE" 2>/dev/null || echo off)" = "off" ] && log "окно дежурства ОТКРЫТО — слежу за чатзоном"
    echo on > "$WSTATE"
  else
    [ "$(cat "$WSTATE" 2>/dev/null || echo on)" = "on" ] && log "вне окна дежурства (окно из duty-schedule.json истекло) — чатзон НЕ читаю"
    echo off > "$WSTATE"
    notify_window_expired
    return 0
  fi

  # 1) sync: свежие треды → threads.json (ошибки токена — просто лог).
  #    Лёгкий sync КАЖДЫЙ тик (известные треды + личка, 1 вызов
  #    list_threads — новые сообщения видны за 2-4 с), полный поиск новых
  #    упоминаний (search_posts, ловит rate limit 429) — раз в
  #    DUTY_FULL_EVERY тиков, по умолчанию 30 (те же ~60 с: при тике 2 с
  #    прежние 5 тиков означали бы поиск каждые 10 с — в 4 раза чаще и
  #    упор в 429; уточнение владельца 05.11 T438 «отвечать быстрее
  #    человека», затем «раз в 100 быстрее»).
  tick_n=$(( $(cat "$DUTY_RUNTIME/duty-watch-tick.count" 2>/dev/null || echo 0) + 1 ))
  echo "$tick_n" > "$DUTY_RUNTIME/duty-watch-tick.count"
  sync_mode=""
  [ $(( tick_n % ${DUTY_FULL_EVERY:-30} )) -ne 1 ] && sync_mode="light"
  if ! node "$SKILL/scripts/duty.mjs" sync $sync_mode >> "$LOG" 2>&1; then
    log "tick: sync завершился ошибкой (возможно, протух токен chatzone — нужен reauth.mjs)"
    return 0
  fi

  # 2) треды для prepare: запрошенные владельцем (preparing) и активные,
  #    где ждут ответа (needs_reply), БЕЗ черновика. Все нерешённые теперь
  #    «active» (answered упразднён), поэтому без needs_reply черновики
  #    генерировались бы по каждому треду, где последнее слово за нами.
  node - "$SKILL" <<'EOF' >> "$LOG" 2>&1 || true
const fs = require('fs');
const skill = process.argv[2];
const reg = JSON.parse(fs.readFileSync(`${skill}/threads.json`, 'utf8'));
// настройка auto_dialog — из frontmatter skill.md (читается КАЖДЫЙ тик:
// галочку можно переключить в UI у запущенного скила без рестарта, T438)
let settings = {};
try {
  const line = fs.readFileSync(`${skill}/skill.md`, 'utf8').split('\n')
    .find((l) => l.startsWith('settings: '));
  if (line) settings = JSON.parse(line.slice('settings: '.length));
} catch {}
// авто-диалог: черновик готовится заново и по тредам, где он уже был,
// если после подготовки появилось новое сообщение (last_at > drafted_at)
const dialog = settings.auto_dialog === true;
// Черновик готовит агент после prepare. Повторный prepare использует
// свежие факты, а интервал попыток контролирует duty-watch-prepared.json.
// Факты одного
// prewarm (prepared_by=prewarm, T828) свежести НЕ означают: тред остаётся
// кандидатом prepare, пока research не запишет админ-факты (или не увидит,
// что новых сущностей нет).
const factsStale = (t) => !t.facts_at
  || String(t.last_at || '') > String(t.facts_at || '')
  || t.prepared_by === 'prewarm';
// Самолечение зависших «готовится» (уточнение владельца 19.11 T1188 «задача
// done, а тред вечно 🤖 готовит ответ»): prepare при живой задаче
// (in_progress) пропускает requeue, затем прогон выпускает done, не
// проверив pending-треды; facts_at после research свежее last_at — прежний
// фильтр выкидывал такой тред из очереди НАВСЕГДА. Тред в preparing без
// черновика (или с необработанным уточнением владельца) — кандидат всегда:
// пауза 10 мин (prepared.json) не даёт долбить research каждый тик, а
// requeue поднимет задачу, как только она не open/in_progress (после done
// упавшего прогона — за ≤10 мин).
const pendingAgent = (t) =>
  t.status === 'preparing' && (!t.draft || t.owner_refine);
const active = reg.threads.filter((t) =>
  pendingAgent(t) ||
  (t.status === 'active' && t.needs_reply !== false &&
    (!t.draft || t.owner_refine ||
      (dialog && String(t.last_at || '') > String(t.drafted_at || '') && factsStale(t)))));
// prewarm-кандидаты (T828): похожие кейсы/FAQ кладутся в facts ДО старта
// прогона агента. Свежесть — по prewarmed_at (свой маркер prewarm);
// facts_at не трогаем — он водяной знак research (F001, ревью T830)
const prewarmIds = active.filter((t) =>
  !t.prewarmed_at || String(t.last_at || '') > String(t.prewarmed_at || ''))
  .map((t) => t.id);
if (prewarmIds.length) fs.writeFileSync(process.env.DUTY_RUNTIME + '/duty-watch-prewarm.txt', prewarmIds.join('\n') + '\n');
else if (fs.existsSync(process.env.DUTY_RUNTIME + '/duty-watch-prewarm.txt')) fs.unlinkSync(process.env.DUTY_RUNTIME + '/duty-watch-prewarm.txt');
if (active.length) fs.writeFileSync(process.env.DUTY_RUNTIME + '/duty-watch-active.txt', active.map((t) => t.id).join('\n') + '\n');
else if (fs.existsSync(process.env.DUTY_RUNTIME + '/duty-watch-active.txt')) fs.unlinkSync(process.env.DUTY_RUNTIME + '/duty-watch-active.txt');
for (const t of active) console.log(`prepare-queue ${t.id} ${t.status} ${t.title.slice(0, 50)}`);
EOF

  # 2-бис) предпрогрев похожих кейсов (T828, уточнение владельца 13.11 16:21
  # «надо ускориться в поиске ответов»): similar (qa-fts.db) + faq.md — в
  # факты треда ещё ДО старта прогона агента. Фоном, тик не блокирует;
  # повторный вызов duty.mjs prewarm сам пропускает, если prewarmed_at
  # свежее last_at; facts_at prewarm не ставит — он водяной знак research
  # (упавший prepare остаётся в очереди и ретраится бэкоффом).
  if [ -f "$DUTY_RUNTIME/duty-watch-prewarm.txt" ]; then
    while IFS= read -r id || [ -n "$id" ]; do
      [ -n "$id" ] || continue
      node "$SKILL/scripts/duty.mjs" prewarm "$id" >> "$LOG" 2>&1 &
    done < "$DUTY_RUNTIME/duty-watch-prewarm.txt"
  fi

  # 3) prepare по одному (research фактов + тред → preparing + задача в
  #    очередь) + уведомление в чат экземпляра навыка. Неудачные prepare —
  #    с бэкоффом 2 мин (файл "$DUTY_RUNTIME/duty-watch-prepare-fail.json"):
  #    иначе падающий research (протух токен Safari) долбится каждый тик.
  if [ -f "$DUTY_RUNTIME/duty-watch-active.txt" ]; then
    # «|| [ -n "$id" ]» — последняя строка БЕЗ \n тоже читается (иначе терялся
    # последний id: join('\n') не ставит перевод в конце; баг: тред часами
    # висел в prepare-queue и никогда не готовился)
    while IFS= read -r id || [ -n "$id" ]; do
      [ -n "$id" ] || continue
      if node - "$id" <<'EOF' 2>/dev/null
const fs = require('fs');
const id = process.argv[2];
const F = process.env.DUTY_RUNTIME + '/duty-watch-prepare-fail.json';
const P = process.env.DUTY_RUNTIME + '/duty-watch-prepared.json';
let m = {}; try { m = JSON.parse(fs.readFileSync(F, 'utf8')); } catch {}
let p = {}; try { p = JSON.parse(fs.readFileSync(P, 'utf8')); } catch {}
const now = Date.now();
for (const k of Object.keys(m)) if (now - m[k] > 2 * 60_000) delete m[k];
for (const k of Object.keys(p)) if (now - p[k] > 10 * 60_000) delete p[k];
// подготовлен 10 минут назад и раньше — ждём агента, не долбим research
// (инцидент 05.11: тред без draft гонял prepare→research каждый тик —
// фабрика окон Safari, 100+ окон)
if (m[id] || p[id]) { console.log('skip'); process.exit(9); }
fs.writeFileSync(F, JSON.stringify(m));
fs.writeFileSync(P, JSON.stringify(p));
EOF
      then :; else continue; fi
      log "prepare: $id"
      if node "$SKILL/scripts/duty.mjs" prepare "$id" >> "$LOG" 2>&1; then
        node - "$id" <<'EOF' 2>/dev/null || true
const fs = require('fs');
const id = process.argv[2];
const F = process.env.DUTY_RUNTIME + '/duty-watch-prepare-fail.json';
const P = process.env.DUTY_RUNTIME + '/duty-watch-prepared.json';
let m = {}; try { m = JSON.parse(fs.readFileSync(F, 'utf8')); } catch {}
let p = {}; try { p = JSON.parse(fs.readFileSync(P, 'utf8')); } catch {}
delete m[id];
p[id] = Date.now(); // успех — пауза 10 мин до следующей подготовки
fs.writeFileSync(F, JSON.stringify(m));
fs.writeFileSync(P, JSON.stringify(p));
EOF
      else
        log "prepare: $id не удался (бэкофф 2 мин)"
        node - "$id" <<'EOF' 2>/dev/null || true
const fs = require('fs');
const id = process.argv[2];
const F = process.env.DUTY_RUNTIME + '/duty-watch-prepare-fail.json';
let m = {}; try { m = JSON.parse(fs.readFileSync(F, 'utf8')); } catch {}
m[id] = Date.now();
fs.writeFileSync(F, JSON.stringify(m));
EOF
      fi
    done < "$DUTY_RUNTIME/duty-watch-active.txt"
    rm -f "$DUTY_RUNTIME/duty-watch-active.txt"
  fi
  notify_attention
  janitor_safari
}

# Джанитор Safari (инцидент 06.11 T438 «снова куча окон»): safari-fetch2.sh
# закрывает своё окно через trap, но kill -9 (таймаут моста) trap обходит —
# окно агента остаётся висеть. fetch2 помнит id своего окна в WIDFILE:
# если лока нет (fetch2 не активен), а окно из WIDFILE живо — оно утекло,
# вотч его закрывает. Окна владельца (id не из WIDFILE) не трогаем.
# Плюс fetch2 при следующем запуске сам переиспользует это окно.
janitor_safari() {
  [ -d /tmp/duty-agent-safari.lock ] && return 0
  # слой 1: окно без вкладок — мусор агента (у владельца таких не бывает);
  # T4289: фоновый Safari молча игнорирует close (проба 22.12) — закрытие
  # только при активном Safari: activate -> close -> вернуть фокус
  osascript <<'AS' >/dev/null 2>&1 || true
set blanks to {}
tell application "Safari"
repeat with i from (count of windows) to 1 by -1
try
if (count of tabs of window i) = 0 then
-- фикс T4751 (23.12): пустое ВИДИМОЕ окно может быть окном владельца
-- (транзиент при перетаскивании вкладок) — закрываем только скрытые/
-- миниатюризированные; окна агентов создаются скрытыми.
set isHidden to false
try
set isHidden to (not (visible of window i)) or (miniaturized of window i)
end try
if isHidden then set blanks to blanks & {id of window i}
end if
end try
end repeat
end tell
if (count of blanks) > 0 then
set prevApp to ""
try
tell application "System Events" to set prevApp to name of first application process whose frontmost is true
end try
tell application "Safari"
activate
delay 0.3
repeat with wid in blanks
try
close (every window whose id is wid)
end try
end repeat
end tell
if prevApp is not "" and prevApp is not "Safari" then
try
tell application "System Events" to set frontmost of application process prevApp to true
end try
end if
end if
AS
  # слой 2: окно из WIDFILE (fetch2 не активен, а его окно живо = утечка);
  # T4289: та же причина — activate-рецепт вместо мёртвого фонового close
  local f=/tmp/duty-agent-safari-wid.txt
  [ -f "$f" ] || return 0
  local w; w=$(cat "$f" 2>/dev/null)
  [ -n "$w" ] || { rm -f "$f"; return 0; }
  local jres; jres=$(osascript - "$w" <<'AS' 2>/dev/null || true
on run argv
  set wid to (item 1 of argv) as integer
  set prevApp to ""
  try
    tell application "System Events" to set prevApp to name of first application process whose frontmost is true
  end try
  tell application "Safari"
    -- фикс T4751 (23.12): Safari переиспользует id окон — протухший id из
    -- WIDFILE может указывать на СВЕЖЕЕ окно владельца. Закрываем только
    -- скрытое/миниатюризированное окно (окна агентов создаются скрытыми).
    set isHidden to false
    try
      set isHidden to (not (visible of window id wid)) or (miniaturized of window id wid)
    end try
    if not isHidden then
      return "skip-visible"
    end if
    try
      close (every window whose id is wid)
    end try
    set stillThere to false
    try
      set x to window id wid
      set stillThere to true
    end try
    if stillThere then
      activate
      delay 0.2
      try
        close (every window whose id is wid)
      end try
    end if
  end tell
  if prevApp is not "" and prevApp is not "Safari" then
    try
      tell application "System Events" to set frontmost of application process prevApp to true
    end try
  end if
end run
AS
)
  rm -f "$f"
  if [[ "$jres" == *skip-visible* ]]; then
    log "janitor: окно id $w из WIDFILE ВИДИМО — не закрываю (возможно, окно владельца, Safari переиспользует id)"
  else
    log "janitor: закрыто утёкшее окно агента (window id $w)"
  fi
}

# Накопление базы знаний (поручение владельца 22.10 «накопился опыт»):
# раз в LEARN_H часов докачиваем свежие треды oms-public (инкрементально,
# с дедупом) и пересобираем faq.md. Полная 3-летняя выгрузка — разово
# вручную: node learn-public.mjs harvest --years=3.
LEARN_H="${DUTY_LEARN_H:-6}"
learn_periodic() {
  local ST="$DUTY_RUNTIME/duty-learn.last"
  local now; now=$(date +%s)
  local last=0; [ -f "$ST" ] && last=$(cat "$ST" 2>/dev/null || echo 0)
  [ $(( now - last )) -lt $(( LEARN_H * 3600 )) ] && return 0
  echo "$now" > "$ST"
  (
    cd "$(pwd)"
    node "$SKILL/scripts/learn-public.mjs" harvest --years=0.03 >> "$LOG" 2>&1 \
      && node "$SKILL/scripts/learn-public.mjs" build >> "$LOG" 2>&1
    node "$SKILL/scripts/learn-adjacent.mjs" harvest >> "$LOG" 2>&1 \
      && node "$SKILL/scripts/learn-adjacent.mjs" build >> "$LOG" 2>&1 \
      && python3 "$SKILL/scripts/qa-fts.py" build >> "$LOG" 2>&1 \
      && log "learn: база знаний обновлена (oms-public + смежные паблики + FTS-индекс qa-fts)"
  ) &
}

# Самовосстанавливающаяся ПОЛНАЯ выгрузка смежных каналов (3 года, поручение
# владельца 22.10): маркер "$DUTY_RUNTIME/duty-learn-full.active" включает режим —
# вотч каждый тик проверяет, жив ли процесс; умер (например, всплеск 401) —
# перезапускает. Инкрементальный дедуп по root id позволяет продолжать с места.
# Маркер снимается по завершении (learn-adjacent build при пустом остатке).
learn_full_periodic() {
  [ -f "$DUTY_RUNTIME/duty-learn-full.active" ] ||
    { [ "$ASSISTANT_STATE_DIR" = "$PWD/state" ] && [ -f /tmp/claude/duty-learn-full.active ]; } || return 0
  # гвард по ЖИВОМУ процессу (а не по возрасту лока): выгрузка идёт часами,
  # 30-минутный лок истекал раньше — плодились дубли-процессы (баг 22.10).
  # БЕЗ grep -q: при set -o pipefail «ps|grep -q» возвращает 141 (SIGPIPE от
  # ps при закрытии stdin грепом) — гвард всегда считал процесс мёртвым.
  if ps -eo command | grep '[l]earn-adjacent.mjs harvest --full' > /dev/null; then return 0; fi
  # защита от параллельных запусков: лок-файл младше 30 мин = уже работает.
  # Но если живого процесса НЕТ (выше) — лок протух, стираем и запускаем.
  local RUN="$DUTY_RUNTIME/duty-learn-full.running"
  local now; now=$(date +%s)
  if [ -f "$RUN" ]; then
    local started; started=$(cat "$RUN" 2>/dev/null || echo 0)
    if [ $(( now - started )) -lt 1800 ]; then
      ps -eo command | grep '[l]earn-adjacent.mjs harvest --full' > /dev/null || rm -f "$RUN"
      [ -f "$RUN" ] && return 0
    fi
  fi
  echo "$now" > "$RUN"
  log "learn-full: возобновляю полную выгрузку смежных каналов"
  (
    cd "$(pwd)"
    node "$SKILL/scripts/learn-adjacent.mjs" harvest --full --pages=99999 >> "$LOG" 2>&1 \
      && node "$SKILL/scripts/learn-adjacent.mjs" build >> "$LOG" 2>&1
    rm -f "$RUN"
    log "learn-full: проход завершён (маркер активен — проверю на следующем тике)"
  ) &
}

# Автоотправку (auto_send_first/auto_dialog) выполняет сам ИИ-агент после
# подготовки черновика (duty.mjs send) — уточнение владельца 05.11 22:51 T438:
# все решения — только силами запущенных ИИ-агентов, LLM-звено и автоотправка
# вотча удалены (были функцией auto_send_maybe).

# Уведомление при ИСТЕЧЕНИИ окна дежурства (T438, уточнение владельца 23:49
# «Снова не подхватились новые сообщения»): раньше вотч на переходе в
# «вне окна» просто замолкал, и владелец узнавал о пропуске только по
# потерянным сообщениям. Теперь публикуем заметку в чат экземпляра навыка.
# Дедуп по КОНЦУ окна (end): пока окно не сдвинуто — одно уведомление;
# новое продление с новым истечением — новое уведомление. Ошибка сети —
# повтор на следующем тике (стейт пишем только после успешного поста).
notify_window_expired() {
  node - <<'WEOF' >> "$LOG" 2>&1 || true
const http = require('http');
const fs = require('fs');
const SKILL = process.env.DUTY_SKILL;
// Персистентный стейт (T561): /tmp/claude чистится — после чистки
// уведомление переопубликовалось и resume:true вернуло done-задачу
// (eval-экземпляр) в очередь. Храним рядом с duty-schedule.json.
const STATE = `${SKILL}/window-notified.json`;
function get(path) {
  return new Promise((res, rej) => {
    http.get(`http://127.0.0.1:8700${path}`, (r) => {
      let b = '';
      r.on('data', (c) => (b += c));
      r.on('end', () => {
        if (r.statusCode === 404 && path === '/api/duty/instances') return res(get('/api/tasks?brief=1&changes=1'));
        if (r.statusCode !== 200) return rej(Error('HTTP ' + r.statusCode));
        try { res(JSON.parse(b)); } catch (e) { rej(e); }
      });
    }).on('error', rej);
  });
}
function post(path, body) {
  return new Promise((res, rej) => {
    const data = JSON.stringify(body);
    const r = http.request(`http://127.0.0.1:8700${path}`, { method: 'POST',
      headers: { 'Content-Type': 'application/json', 'Content-Length': Buffer.byteLength(data) } },
      (resp) => { let b = ''; resp.on('data', (c) => (b += c)); resp.on('end', () => res(b)); });
    r.on('error', rej);
    r.end(data);
  });
}
(async () => {
  const c = JSON.parse(fs.readFileSync(`${SKILL}/duty-schedule.json`, 'utf8'));
  if (!c.start) return; // окно не задано = дежурства нет, уведомлять не о чем
  const endMs = new Date(c.start).getTime() + (Number(c.duration_min) || 600) * 60000;
  if (Number.isNaN(endMs)) return;
  const end = new Date(endMs).toISOString();
  let st = {}; try { st = JSON.parse(fs.readFileSync(STATE, 'utf8')); } catch {}
  if (st.end === end) return; // уже уведомили об этом истечении
  const list = await get('/api/duty/instances');
  if (!Array.isArray(list)) throw Error('Некорректный список дежурств');
  const tasks = Array.isArray(list) ? list : (list.tasks || list.items || []);
  const mine = tasks.filter((t) => t.skill === 'дежурство-oms-duty'
    && ['open', 'in_progress'].includes(t.status));
  let tid = mine.length ? mine[0].id : null;
  if (!tid) {
    const all = tasks.filter((t) => t.skill === 'дежурство-oms-duty' && t.status !== 'dropped');
    const last = all.sort((a, b) => String(b.created || '').localeCompare(String(a.created || '')))[0];
    if (!last) return;
    tid = last.id;
  }
  const endMsk = new Date(endMs).toLocaleString('ru-RU', { timeZone: 'Europe/Moscow' });
  const text = `## ⏰ Окно дежурства истекло (${endMsk} МСК)\n\nВотч переведён в режим «вне окна дежурства» и **перестал читать чатзон** — новые упоминания и сообщения тредов больше не подхватываются (инцидент T438 23:49: владелец узнал о пропуске по пропавшим сообщениям).\n\nЧтобы продолжить слежение, продли окно: скажи «продли дежурство на N часов» или поправь \`duty-schedule.json\` (start/duration_min).`;
  await post(`/api/tasks/${tid}/note`, { text, resume: true });
  fs.writeFileSync(STATE, JSON.stringify({ end }));
  console.log(`notify-window: уведомление об истечении окна опубликовано в чат ${tid} (end=${end})`);
})().catch((e) => console.log('notify-window: ' + e.message));
WEOF
}

# Уведомление владельца: заметка в чат последнего экземпляра навыка
# «дежурство-oms-duty» (open/in_progress). Дедуп по id:last_at в стейт-файле —
# уведомляем один раз на новое сообщение, не спамим каждые 45 с.
notify_attention() {
  node - <<'EOF' >> "$LOG" 2>&1 || true
const http = require('http');
const fs = require('fs');
function get(path) {
  return new Promise((res, rej) => {
    http.get(`http://127.0.0.1:8700${path}`, (r) => {
      let b = '';
      r.on('data', (c) => (b += c));
      r.on('end', () => {
        if (r.statusCode === 404 && path === '/api/duty/instances') return res(get('/api/tasks?brief=1&changes=1'));
        if (r.statusCode !== 200) return rej(Error('HTTP ' + r.statusCode));
        try { res(JSON.parse(b)); } catch (e) { rej(e); }
      });
    }).on('error', rej);
  });
}
function post(path, body) {
  return new Promise((res, rej) => {
    const data = JSON.stringify(body);
    const r = http.request(`http://127.0.0.1:8700${path}`, { method: 'POST',
      headers: { 'Content-Type': 'application/json', 'Content-Length': Buffer.byteLength(data) } },
      (resp) => { let b = ''; resp.on('data', (c) => (b += c)); resp.on('end', () => {
        if (resp.statusCode >= 200 && resp.statusCode < 300) res(b);
        else rej(new Error('HTTP ' + resp.statusCode + ' при записи заметки'));
      }); });
    r.on('error', rej);
    r.end(data);
  });
}
(async () => {
  const reg = JSON.parse(fs.readFileSync(process.env.DUTY_SKILL + '/threads.json', 'utf8'));
  const { changes, ready } = require('./scripts/duty-notifications.cjs');
  // Время первого события ограничено началом последнего дежурства.
  const tasksAll = await get('/api/duty/instances');
  if (!Array.isArray(tasksAll)) throw Error('Некорректный список дежурств');
  const tasks0 = Array.isArray(tasksAll) ? tasksAll : (tasksAll.tasks || tasksAll.items || []);
  const insts = tasks0.filter((t) => t.skill === 'дежурство-oms-duty' && t.status !== 'dropped')
    .sort((a, b) => String(b.created || '').localeCompare(String(a.created || '')));
  const instanceStart = insts[0] ? String(insts[0].created || '') : null;
  const changed = changes(reg.threads, instanceStart);
  if (!changed.length) return;
  // Компактное событие прогона (уточнение владельца 05.11 23:26 T438 «ответить
  // на целевой вопрос максимально быстро»): агент начинает прогон с этого
  // маленького файла, а не с чтения многотомного журнала задачи.
  try {
    fs.writeFileSync(process.env.ASSISTANT_STATE_DIR + '/runtime/duty-events-latest.json', JSON.stringify({
      updated: new Date().toISOString(),
      changed: changed.map((t) => ({
        id: t.id, title: t.title, link: t.link, author: t.author,
        status: t.status, last_at: t.last_at, needs_reply: t.needs_reply,
        draft_len: (t.draft || '').length,
        last_messages: (t.messages || []).slice(-5).map((m) => ({
          author: m.author, at: m.at, text: String(m.text || '').slice(0, 500),
        })),
      })),
    }, null, 1));
  } catch (e) { console.log('events: ' + e.message); }
  const tasks = tasks0;
  const mine = tasks.filter((t) => t.skill === 'дежурство-oms-duty'
    && ['open', 'in_progress'].includes(t.status));
  let tid = mine.length ? mine[0].id : null;
  if (!tid) {
    // Владелец 22.10: вотч ПЕРЕОТКРЫВАЕТ самую последнюю созданную задачу
    // навыка (порядок created), а не плодит новые экземпляры. Новая — только
    // если задач навыка вообще нет. Состояние помечаем ПОСЛЕ публикации.
    const all = tasks.filter((t) => t.skill === 'дежурство-oms-duty' && t.status !== 'dropped');
    const last = all.sort((a, b) => String(b.created || '').localeCompare(String(a.created || '')))[0];
    if (last) {
      tid = last.id;
      console.log(`notify: активного экземпляра нет — переоткрываю последний ${tid} (статус ${last.status})`);
    } else {
      try {
        const created = JSON.parse(await post('/api/skills/дежурство-oms-duty/run', {}));
        tid = created.id;
        console.log(`notify: создан первый экземпляр навыка ${tid}`);
      } catch (e) {
        console.log('notify: не удалось создать экземпляр навыка — попробую в следующий тик: ' + e.message);
        return;
      }
    }
  }
  const rows = changed.map((t) => {
    let tag = '⏳ черновик готов';
    if (t.status === 'review') tag = '🔍 на ревью: ответ ждёт проверки вторым агентом — возьми ревью этим прогоном';
    else if (ready(t)) tag = '📨 готов к отправке (ревью ok): нужен клик владельца «Отправить»';
    else if (t.status === 'preparing') tag = '🤖 готовится ответ (уточнение владельца 22.12 T4272)';
    else if (t.status === 'active') tag = '🔴 новый тред/сообщение';
    return '- ' + tag + ': [' + t.title + '](' + t.link + ') · ' + t.author + ' · ' + (t.status === 'preparing' ? 'готовится ответ' : (t.draft ? 'ответ подготовлен' : 'готовим ответ'));
  });
  // Полный свежий реестр (отсортирован по последнему обновлению) прикладываем
  // к каждому уведомлению: заметка в чате статична, без этого порядок в чате
  // «уезжает» (замечание владельца 21.10 15:56).
  const { execFileSync } = require('child_process');
  let registry = '';
  try {
    registry = execFileSync(process.execPath, [process.env.DUTY_SKILL + '/scripts/duty.mjs', 'report'], { encoding: 'utf8', timeout: 60000 });
  } catch (e) { console.log('report: ' + e.message); }
  const text = `## 🔔 Дежурство OMS — требует внимания\n\n🆕 изменения только в ${changed.length} тред(ах) ниже — работай ТОЛЬКО по ним (правило точечной работы): остальные активные треды реестра без изменений не пересчитывай, страницы и черновики не трогай.\n\n${rows.join('\n')}\n\n---\n\n${registry}`;
  // registry_tag: заметка-реестр ЗАМЕНЯЕТ прежнюю, а не дублируется (владелец 22.10);
  // Готовый ответ требует только решения владельца. Служебная заметка
  // о нём не должна заново запускать агента и сбрасывать счётчик попыток.
  const ownerOnly = changed.every(ready);
  await post(`/api/tasks/${tid}/note`, { text, registry_tag: 'oms-duty-registry',
    resume: !ownerOnly, ...(ownerOnly ? { actor: 'agent' } : {}) });
  // помечаем «уведомлено» только после успешной публикации — иначе
  // потерянное уведомление не повторится никогда. Watermark пишется в
  // сам реестр (duty.mjs notified) — переживёт рестарт вотчера.
  try {
    execFileSync(process.execPath, [process.env.DUTY_SKILL + '/scripts/duty.mjs', 'notified',
      ...changed.map((t) => t.id + '@' + t.event_at)], { encoding: 'utf8', timeout: 30000 });
  } catch (e) { console.log('notified: ' + e.message); }
  console.log(`notify: уведомление опубликовано в чат ${tid} (${changed.length} тредов)`);
})().catch((e) => console.log('notify: ' + e.message));
EOF
}

# --- режимы запуска --------------------------------------------------------
if [ "$MODE" = "once" ]; then
  tick
  echo "один проход выполнен (лог: $LOG)"
  exit 0
fi

echo $$ > "$PIDFILE"
log "duty-watch запущен (pid $$, интервал ${INTERVAL}s)"
while true; do
  tick || log "tick: неожиданная ошибка (продолжаю)"
  sleep "$INTERVAL"
done
