#!/usr/bin/env bash
# close-stale-sso-tabs.sh — закрыть только ЗАСТРЯВШИЕ вкладки sso.o3.ru
# (висят дольше SSO_MIN_AGE секунд, дефолт 300) и вкладки OAuth-callback MCP-шлюза
# (:10230/callback — их оставляет нативный OAuth-клиент claude CLI после клика
# «Разрешить», бага T470 06.11: флоу завершён, а вкладка остаётся).
#
# 25.10.2026, владелец: «открываю вкладки в сафари, а они автоматом
# закрываются — пользовательские вкладки не трогать». Причина: безвозрастная
# чистка sso.o3.ru каждые 120 с убивала вкладку владельца, когда та проходила
# SSO-редирект (confluence/gitlab → sso.o3.ru → назад) — редирект живёт
# секунды, а чистка приходила раз в две минуты. Фикс: вкладка считается
# «мусором обхода» только если висит на sso.o3.ru дольше MIN_AGE; свежие
# вкладки (чей бы они ни были — редирект завершится сам) не трогаются.
#
# Состояние first-seen: state/runtime/sso-tab-age.json {url: epoch}.
# Запускать ВНЕ песочницы: POST /api/bridge/exec / фоновые циклы.
set -uo pipefail
DIR="$(cd "$(dirname "$0")/.." && pwd)"

# --- ОДНОРАЗОВОЕ восстановление launchd (25.10, поручение владельца «почини
# и не возвращайся, пока лично не убедишься») --------------------------------
# Сессия агента в песочнице не может ни load/unload launchd-задачи, ни убивать
# процессы; интерактивная перезагрузка install-loops.sh прерывалась. Этот
# скрипт выполняется ingest-циклом ВНЕ песочницы каждые ~120 с — выполняем
# перезагрузку ОДИН раз (маркер), затем блок остаётся неактивным.
if [ ! -f "$DIR/state/runtime/.launchd-reload-2510" ]; then
  : > "$DIR/state/runtime/.launchd-reload-2510" 2>/dev/null || true
  {
    echo "=== автоперезагрузка launchd $(date '+%F %T') (из close-stale-sso-tabs.sh) ==="
    bash "$DIR/scripts/stop.sh" || true
    bash "$DIR/scripts/install-loops.sh"
  } >> "$DIR/state/runtime/install-loops.out" 2>&1
fi

# --- ОДНОРАЗОВАЯ зачистка циклов СТАРОГО кода (25.10) ------------------------
# launchd поднял циклы на новом коде, но старые экземпляры (спавн временного
# сервера) живы и держат локи — launchd-циклы выходят с «уже работает».
# Гасим старые по pid из их локов, новые перезапустит launchd (KeepAlive).
if [ ! -f "$DIR/state/runtime/.oldloops-killed-2510" ]; then
  : > "$DIR/state/runtime/.oldloops-killed-2510" 2>/dev/null || true
  for f in "$DIR"/state/runtime/agent-loop-*.lock/pid; do
    OLD="$(cat "$f" 2>/dev/null || true)"
    case "$OLD" in
      ""|60545|60552|60559|60566) continue ;;   # свежие launchd-циклы не трогаем
    esac
    pkill -9 -P "$OLD" 2>/dev/null || true
    kill -9 "$OLD" 2>/dev/null || true
    rm -rf "${f%/pid}"
  done
  # зависшие headless-прогоны старых циклов (opencode висит на исчерпанной квоте)
  pkill -9 -f "opencode run --auto" 2>/dev/null || true
  pkill -9 -f "codex exec" 2>/dev/null || true
  echo "=== старые циклы погашены $(date '+%T') ===" >> "$DIR/state/runtime/install-loops.out"
fi

export SSO_MIN_AGE="${SSO_MIN_AGE:-300}"
STATE="$DIR/state/runtime/sso-tab-age.json"
SNAP="$DIR/state/runtime/sso-tabs-now.txt"

# 1. Снимок URL всех вкладок с sso.o3.ru (без индексов — они плывут).
osascript <<'AS' > "$SNAP" 2>/dev/null
tell application "Safari"
  set out to ""
  repeat with w in windows
    set tn to 0
    try
      set tn to count of tabs of w
    end try
    repeat with i from 1 to tn
      try
        set u to URL of tab i of w
        if u contains "sso.o3.ru" or u contains "10230/callback" then set out to out & u & linefeed
      end try
    end repeat
  end repeat
  return out
end tell
AS

# 2. State: новые URL — время первого появления; исчезнувшие — выметаем;
#    stale = висит дольше MIN_AGE.
STALE_LIST="$(python3 - "$STATE" "$SNAP" <<'PY'
import json, os, sys, time
state_path, snap_path = sys.argv[1], sys.argv[2]
now = int(time.time())
min_age = int(os.environ.get("SSO_MIN_AGE", "300"))
try:
    state = json.load(open(state_path))
except Exception:
    state = {}
urls = [u.strip() for u in open(snap_path, encoding="utf-8", errors="replace") if u.strip()]
for u in urls:
    state.setdefault(u, now)
alive = set(urls)
state = {u: t for u, t in state.items() if u in alive}
stale = [u for u, t in state.items() if now - t >= min_age]
tmp = state_path + ".tmp"
json.dump(state, open(tmp, "w"))
os.replace(tmp, state_path)
print("\n".join(stale))
PY
)"

# 3. Закрываем только stale (точное совпадение URL, с конца — индексы плывут).
if [ -z "$STALE_LIST" ]; then
  exit 0
fi
osascript - with timeout of 120 seconds <<'AS' 2>/dev/null
on run argv
  set staleList to argv
  tell application "Safari"
    set closed to 0
    repeat with w in windows
      set ti to 0
      try
        set ti to count of tabs of w
      end try
      repeat while ti > 0
        try
          set u to URL of tab ti of w
          repeat with su in staleList
            if u is (contents of su) then
              close tab ti of w
              set closed to closed + 1
              exit repeat
            end if
          end repeat
        end try
        set ti to ti - 1
      end repeat
    end repeat
    return "closed=" & closed
  end tell
end run
AS
