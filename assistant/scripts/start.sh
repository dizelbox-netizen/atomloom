#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p state/runtime state/logs
source scripts/server-process.sh
PIDFILE=state/runtime/server.pid
LOGFILE=state/logs/server.log
SVCLOCK=state/runtime/service.lock

# KeepAlive запускает uvicorn сам. До первого ответа health он уже
# строит индекс и читает каналы. Второй start.sh в это время не должен
# запускать ещё один набор сборщиков или убивать прогревающийся сервер.
SERVICE_TARGET="gui/$(id -u)/o3.assistant.server"
if command -v launchctl >/dev/null && launchctl print "$SERVICE_TARGET" >/dev/null 2>&1; then
  if curl -sf -m 3 "http://127.0.0.1:8700/api/health?live=1" >/dev/null 2>&1; then
    echo "сервис уже отвечает на http://127.0.0.1:8700"
    exit 0
  fi
  # Без -k: уже работающий экземпляр останется на месте.
  launchctl kickstart "$SERVICE_TARGET"
  echo "сервис запускается через launchd: http://127.0.0.1:8700"
  exit 0
fi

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
release_svc_lock() {
  if [ "$(cat "$SVCLOCK/owner" 2>/dev/null)" = "$$" ]; then
    rm -f "$SVCLOCK/owner"
    rmdir "$SVCLOCK" 2>/dev/null || true
  fi
}

if ! acquire_svc_lock; then
  echo "✖ сервис уже стартует/останавливается другим агентом (service.lock) — повторите позже"
  exit 1
fi
trap release_svc_lock EXIT

# Проверка и удаление протухшего pidfile должны происходить под одним
# замком. На холодном старте uvicorn ещё не принимает соединения.
P="$(cat "$PIDFILE" 2>/dev/null || true)"
if assistant_process "$P" || curl -sf -m 3 "http://127.0.0.1:8700/api/health?live=1" >/dev/null 2>&1; then
  echo "Сервис уже запущен или готовится к работе на http://127.0.0.1:8700"
  exit 0
fi
rm -f "$PIDFILE"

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
# (T3424) Двойной спавн в деплой-окнах (3 из 3 батчей 08.12): старый
# uvicorn умирает 30+ с (graceful shutdown) и ещё держит порт — новый
# падал с «address already in use». Ждём освобождения порта до 30 с.
for _ in $(seq 1 60); do
  lsof -nP -tiTCP:8700 -sTCP:LISTEN >/dev/null 2>&1 || break
  sleep 0.5
done

if [ -n "$(assistant_listener)" ]; then
  echo "Порт 8700 занят. Второй экземпляр не запущен"
  exit 1
fi
nohup $PY server.main:app --host "$ASSISTANT_HOST" --port 8700 >> "$LOGFILE" 2>&1 &
echo $! > "$PIDFILE"
echo "сервис запущен: http://$ASSISTANT_HOST:8700 (pid $(cat "$PIDFILE"), лог $LOGFILE)"
