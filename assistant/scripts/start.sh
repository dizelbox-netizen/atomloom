#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p state/runtime
PIDFILE=state/runtime/server.pid
LOGFILE=state/runtime/server.log
SVCLOCK=state/runtime/service.lock

# уже запущен — ничего не делаем (идемпотентно). Живой pid при нерабочем
# health — это умирающий graceful shutdown или зависший экземпляр: ждём до
# 15 с исхода (health поднялся → «уже запущен»; pid умер → стартуем).
# (бага 04.11: старый сервер умирал 30+ с, и все рестарты в этом окне
# выходили с «уже запущен», не стартовав ничего — рестарт «с 5-6-го раза»)
if [ -f "$PIDFILE" ] && P="$(cat "$PIDFILE" 2>/dev/null)" && [ -n "$P" ] && kill -0 "$P" 2>/dev/null; then
  for _ in $(seq 1 15); do
    if curl -sf -m 2 http://127.0.0.1:8700/api/health >/dev/null 2>&1; then
      echo "сервис уже запущен (pid $P): http://127.0.0.1:8700"
      exit 0
    fi
    kill -0 "$P" 2>/dev/null || break
    sleep 1
  done
  if kill -0 "$P" 2>/dev/null && ! curl -sf -m 2 http://127.0.0.1:8700/api/health >/dev/null 2>&1; then
    echo "pid $P жив, но health не отвечает 15 с — считаю зависшим, перезапускаю"
    kill -9 "$P" 2>/dev/null || true
  fi
fi
# порт может держать процесс без pidfile (перезапуск чужим агентом) — тогда
# новый экземпляр не сможет привязаться: считаем сервис запущенным
if curl -sf -m 2 http://127.0.0.1:8700/api/health >/dev/null 2>&1; then
  echo "сервис уже отвечает на http://127.0.0.1:8700 (pidfile не совпадает) — перезапуск не нужен"
  exit 0
fi
rm -f "$PIDFILE"

# Мультиагентность: старт/стоп сервиса — под service.lock (атомарный mkdir),
# чтобы два ИИ-агента не перезапускали сервер одновременно. Протухший лок
# (старше 120 с) сносим.
acquire_svc_lock() {
  for _ in $(seq 1 120); do
    if mkdir "$SVCLOCK" 2>/dev/null; then echo $$ > "$SVCLOCK/owner"; return 0; fi
    if [ -n "$(find "$SVCLOCK" -maxdepth 0 -mmin +2 2>/dev/null)" ]; then
      rm -rf "$SVCLOCK"; continue
    fi
    sleep 0.5
  done
  return 1
}
release_svc_lock() { rm -rf "$SVCLOCK" 2>/dev/null || true; }
trap release_svc_lock EXIT

if ! acquire_svc_lock; then
  echo "✖ сервис уже стартует/останавливается другим агентом (service.lock) — повторите позже"
  exit 1
fi

# повторная проверка под локом: могли успеть запустить, пока ждали лока
if [ -f "$PIDFILE" ] && kill -0 "$(cat "$PIDFILE" 2>/dev/null)" 2>/dev/null; then
  echo "сервис уже запущен (pid $(cat "$PIDFILE")): http://127.0.0.1:8700"
  exit 0
fi

# Защита от «живого, но бесполезного» сервера: из песочницы ИИ-агента запись
# в $HOME запрещена (EPERM) — поднятый там сервер не сможет запускать
# headless-агентов (opencode/codex падают на первом же логе), а цикл будет
# сжигать attempts задач. Отказываемся с внятной подсказкой владельцу.
PROBE="$HOME/.local/share/opencode/log/.rw-probe-$$"
if ! { mkdir -p "${PROBE%/*}" 2>/dev/null && ( : > "$PROBE" ) 2>/dev/null; }; then
  echo "✖ запуск из песочницы агента (нет записи в \$HOME) — такой сервер не сможет исполнять задачи."
  echo "  Попросите владельца выполнить в поле ввода:  ! bash scripts/fix-net.sh"
  exit 1
fi
rm -f "$PROBE" 2>/dev/null || true

# Движок решает ТОЛЬКО подзадачи распараллеленных больших задач; очередь
# разбирают локальные агенты (claude/opencode/codex). Автопилот подзадач:
# ASSISTANT_AUTOPILOT_POLL_S (сек, 0 — выключить).
export ASSISTANT_EXECUTOR="${ASSISTANT_EXECUTOR:-engine}"
export ASSISTANT_AUTOPILOT_POLL_S="${ASSISTANT_AUTOPILOT_POLL_S:-5}"

# CLI-агенты из nvm (codex и др.) не видны супервизору, если сервер стартует
# вне интерактивного шелла (launchd/nohup): PATH без ~/.nvm/.../bin →
# shutil.which("codex") = None → цикл codex не спавнится (25.10). Добавляем
# все установленные версии nvm в PATH.
for _nvmbin in "$HOME"/.nvm/versions/node/*/bin; do
  [ -d "$_nvmbin" ] && PATH="$_nvmbin:$PATH"
done
export PATH

PY=.venv/bin/uvicorn
[ -x "$PY" ] || PY="uv run uvicorn"

# Уборка зомби-серверов до старта (T619): uvicorn на чужих портах остаётся
# после жёстко убитых E2E-прогонов, шарит state/ и пишет бэкапы параллельно.
# Идём под service.lock — параллельный start не убьёт чужой инстанс.
bash scripts/kill-stale-uvicorn.sh --kill || true

# Хост: по умолчанию loopback (T503/P0: 0.0.0.0 выставлял весь /api/* в
# локальную сеть без авторизации). Мобильная версия в LAN (T038) — явная
# переменная: ASSISTANT_HOST=0.0.0.0 bash scripts/start.sh (не-loopback
# клиенты к /api/* требуют токен, см. server/security.py).
ASSISTANT_HOST="${ASSISTANT_HOST:-127.0.0.1}"
# Токен моста для не-loopback клиентов: стабильный, генерируется один раз,
# живёт в state/bridge-token (QR мобильной версии передаёт его ?bt=...).
# (set -u: явный дефолт — иначе скрипт падает, если токен не в окружении,
# например при автостарте после ребута, баг 24.10)
ASSISTANT_BRIDGE_TOKEN="${ASSISTANT_BRIDGE_TOKEN:-}"
if [ -z "$ASSISTANT_BRIDGE_TOKEN" ]; then
  TOKEN_FILE="state/bridge-token"
  if [ -s "$TOKEN_FILE" ]; then
    ASSISTANT_BRIDGE_TOKEN="$(cat "$TOKEN_FILE")"
  else
    ASSISTANT_BRIDGE_TOKEN="$(python3 -c 'import secrets;print(secrets.token_urlsafe(24))')"
    mkdir -p state
    printf '%s\n' "$ASSISTANT_BRIDGE_TOKEN" > "$TOKEN_FILE"
    chmod 600 "$TOKEN_FILE" 2>/dev/null || true
  fi
  export ASSISTANT_BRIDGE_TOKEN
fi
nohup $PY server.main:app --host "$ASSISTANT_HOST" --port 8700 >> "$LOGFILE" 2>&1 &
echo $! > "$PIDFILE"
echo "сервис запущен: http://$ASSISTANT_HOST:8700 (pid $(cat "$PIDFILE"), лог $LOGFILE)"
