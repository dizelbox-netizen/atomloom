#!/usr/bin/env bash
# Оперативный вотч дежурства OMS: каждые DUTY_WATCH_S секунд (30–60) проверяет
# чатзон на новые треды (@oms_duty / личка) и на новые сообщения в активных.
#
# При появлении НОВОГО активного треда:
#   1. duty.mjs prepare <id> — ИИ готовит черновик ответа (тред → waiting_owner);
#   2. короткое уведомление заметкой в чат активного экземпляра навыка
#      «дежурство-oms-duty» (задача ищется через /api/tasks).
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
INTERVAL="${DUTY_WATCH_S:-30}"
SKILL="state/skills/дежурство-oms-duty"
LOG="state/runtime/duty-watch.log"
PIDFILE="state/runtime/duty-watch.pid"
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
  # Окно дежурства: вне окна — ничего не делаем. Лог только на переходе
  # (иначе при интервале 30 с лог растёт на сотни строк в день).
  mkdir -p /tmp/claude
  local WSTATE=/tmp/claude/duty-watch-window.state
  if duty_active; then
    [ "$(cat "$WSTATE" 2>/dev/null || echo off)" = "off" ] && log "окно дежурства ОТКРЫТО — слежу за чатзоном"
    echo on > "$WSTATE"
  else
    [ "$(cat "$WSTATE" 2>/dev/null || echo on)" = "on" ] && log "вне окна дежурства (duty-schedule.json start=null) — чатзон НЕ читаю"
    echo off > "$WSTATE"
    return 0
  fi

  # 1) sync: свежие треды → threads.json (ошибки токена — просто лог)
  if ! node "$SKILL/scripts/duty.mjs" sync >> "$LOG" 2>&1; then
    log "tick: sync завершился ошибкой (возможно, протух токен chatzone — нужен reauth.mjs)"
    return 0
  fi

  # 2) треды для LLM-фолбэка: запрошенные владельцем (preparing) и активные,
  #    где ждут ответа (needs_reply), БЕЗ черновика. Все нерешённые теперь
  #    «active» (answered упразднён), поэтому без needs_reply черновики
  #    генерировались бы по каждому треду, где последнее слово за нами.
  node - "$SKILL" <<'EOF' >> "$LOG" 2>&1 || true
const fs = require('fs');
const skill = process.argv[2];
const reg = JSON.parse(fs.readFileSync(`${skill}/threads.json`, 'utf8'));
const active = reg.threads.filter((t) => (t.status === 'preparing' || (t.status === 'active' && t.needs_reply !== false)) && !t.draft);
if (active.length) fs.writeFileSync('/tmp/claude/duty-watch-active.txt', active.map((t) => t.id).join('\n') + '\n');
else if (fs.existsSync('/tmp/claude/duty-watch-active.txt')) fs.unlinkSync('/tmp/claude/duty-watch-active.txt');
for (const t of active) console.log(`prepare-queue ${t.id} ${t.status} ${t.title.slice(0, 50)}`);
EOF

  # 3) prepare по одному (черновик ИИ) + уведомление в чат экземпляра навыка.
  #    Неудачные prepare — с бэкоффом 10 мин (файл /tmp/claude/duty-watch-prepare-fail.json):
  #    иначе падающий LLM долбится каждые 30 с (жжёт вызовы провайдера).
  if [ -f /tmp/claude/duty-watch-active.txt ]; then
    # «|| [ -n "$id" ]» — последняя строка БЕЗ \n тоже читается (иначе терялся
    # последний id: join('\n') не ставит перевод в конце; баг: тред часами
    # висел в prepare-queue и никогда не готовился)
    while IFS= read -r id || [ -n "$id" ]; do
      [ -n "$id" ] || continue
      if node - "$id" <<'EOF' 2>/dev/null
const fs = require('fs');
const id = process.argv[2];
const F = '/tmp/claude/duty-watch-prepare-fail.json';
let m = {}; try { m = JSON.parse(fs.readFileSync(F, 'utf8')); } catch {}
const now = Date.now();
for (const k of Object.keys(m)) if (now - m[k] > 10 * 60_000) delete m[k];
if (m[id]) { console.log('skip'); process.exit(9); }
fs.writeFileSync(F, JSON.stringify(m));
EOF
      then :; else continue; fi
      log "prepare: $id"
      if node "$SKILL/scripts/duty.mjs" prepare "$id" >> "$LOG" 2>&1; then
        node - "$id" <<'EOF' 2>/dev/null || true
const fs = require('fs');
const id = process.argv[2];
const F = '/tmp/claude/duty-watch-prepare-fail.json';
let m = {}; try { m = JSON.parse(fs.readFileSync(F, 'utf8')); } catch {}
delete m[id];
fs.writeFileSync(F, JSON.stringify(m));
EOF
      else
        log "prepare: $id не удался (бэкофф 10 мин)"
        node - "$id" <<'EOF' 2>/dev/null || true
const fs = require('fs');
const id = process.argv[2];
const F = '/tmp/claude/duty-watch-prepare-fail.json';
let m = {}; try { m = JSON.parse(fs.readFileSync(F, 'utf8')); } catch {}
m[id] = Date.now();
fs.writeFileSync(F, JSON.stringify(m));
EOF
      fi
    done < /tmp/claude/duty-watch-active.txt
    rm -f /tmp/claude/duty-watch-active.txt
  fi
  notify_attention
  learn_periodic
  learn_full_periodic
}

# Накопление базы знаний (поручение владельца 22.10 «накопился опыт»):
# раз в LEARN_H часов докачиваем свежие треды oms-public (инкрементально,
# с дедупом) и пересобираем faq.md. Полная 3-летняя выгрузка — разово
# вручную: node learn-public.mjs harvest --years=3.
LEARN_H="${DUTY_LEARN_H:-6}"
learn_periodic() {
  local ST=/tmp/claude/duty-learn.last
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
      && log "learn: база знаний обновлена (oms-public + смежные паблики)"
  ) &
}

# Самовосстанавливающаяся ПОЛНАЯ выгрузка смежных каналов (3 года, поручение
# владельца 22.10): маркер /tmp/claude/duty-learn-full.active включает режим —
# вотч каждый тик проверяет, жив ли процесс; умер (например, всплеск 401) —
# перезапускает. Инкрементальный дедуп по root id позволяет продолжать с места.
# Маркер снимается по завершении (learn-adjacent build при пустом остатке).
learn_full_periodic() {
  [ -f /tmp/claude/duty-learn-full.active ] || return 0
  # гвард по ЖИВОМУ процессу (а не по возрасту лока): выгрузка идёт часами,
  # 30-минутный лок истекал раньше — плодились дубли-процессы (баг 22.10).
  # БЕЗ grep -q: при set -o pipefail «ps|grep -q» возвращает 141 (SIGPIPE от
  # ps при закрытии stdin грепом) — гвард всегда считал процесс мёртвым.
  if ps -eo command | grep '[l]earn-adjacent.mjs harvest --full' > /dev/null; then return 0; fi
  # защита от параллельных запусков: лок-файл младше 30 мин = уже работает.
  # Но если живого процесса НЕТ (выше) — лок протух, стираем и запускаем.
  local RUN=/tmp/claude/duty-learn-full.running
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

# Уведомление владельца: заметка в чат последнего экземпляра навыка
# «дежурство-oms-duty» (open/in_progress). Дедуп по id:last_at в стейт-файле —
# уведомляем один раз на новое сообщение, не спамим каждые 45 с.
notify_attention() {
  node - <<'EOF' >> "$LOG" 2>&1 || true
const http = require('http');
const fs = require('fs');
const STATE = '/tmp/claude/duty-watch-notified.json';
const loadState = () => { try { return JSON.parse(fs.readFileSync(STATE, 'utf8')); } catch { return {}; } };
function get(path) {
  return new Promise((res, rej) => {
    http.get(`http://127.0.0.1:8700${path}`, (r) => {
      let b = '';
      r.on('data', (c) => (b += c));
      r.on('end', () => { try { res(JSON.parse(b)); } catch (e) { rej(e); } });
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
  const reg = JSON.parse(fs.readFileSync('state/skills/дежурство-oms-duty/threads.json', 'utf8'));
  const fresh = reg.threads.filter((t) => t.status === 'active' || t.status === 'waiting_owner' || t.status === 'preparing');
  const state = loadState();
  const changed = fresh.filter((t) => state[t.id] !== t.last_at);
  if (!changed.length) return;
  const list = await get('/api/tasks');
  const tasks = Array.isArray(list) ? list : (list.tasks || list.items || []);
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
  const rows = changed.map((t) => `- ${t.status === 'active' ? '🔴 новый тред/сообщение' : '⏳ черновик готов'}: [${t.title}](${t.link}) · ${t.author} · ${t.draft ? 'ответ подготовлен — проверьте и отправьте' : 'готовим ответ'}`);
  // Полный свежий реестр (отсортирован по последнему обновлению) прикладываем
  // к каждому уведомлению: заметка в чате статична, без этого порядок в чате
  // «уезжает» (замечание владельца 21.10 15:56).
  const { execSync } = require('child_process');
  let registry = '';
  try {
    registry = execSync('node state/skills/дежурство-oms-duty/scripts/duty.mjs report', { encoding: 'utf8', timeout: 60000 });
  } catch (e) { console.log('report: ' + e.message); }
  const text = `## 🔔 Дежурство OMS — требует внимания\n\n${rows.join('\n')}\n\n---\n\n${registry}`;
  // registry_tag: заметка-реестр ЗАМЕНЯЕТ прежнюю, а не дублируется (владелец 22.10);
  // resume: задача навыка, если была done/blocked, переоткрывается этой же заметкой
  await post(`/api/tasks/${tid}/note`, { text, registry_tag: 'oms-duty-registry', resume: true });
  // помечаем «уведомлено» только после успешной публикации — иначе
  // потерянное уведомление не повторится никогда
  for (const t of changed) state[t.id] = t.last_at;
  fs.writeFileSync(STATE, JSON.stringify(state));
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
