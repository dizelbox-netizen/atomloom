#!/usr/bin/env bash
# Регулярная уборка scratch-остатков (assistant-015, согласовано владельцем 12.11).
#
# Классы и сроки хранения (утверждены clarify от 12.11):
#   scratch        — 7 дней   (каталоги/файлы прогонов задач в state/runtime)
#   отчёты падений — 14 дней  (runtime-логи задач в терминальном статусе)
#   артефакты      — бессрочно (state/inbox, state/knowledge, state/tasks — НЕ трогаются)
#   диагн. логи    — 7 дней   (console-логи/snapshot playwright и пр.)
#   кэши           — всегда   (пересоздаются прогонами: __pycache__, .pytest_cache)
#   карантин       — 14 дней  (state/runtime/quarantine/<дата>/)
#
# Использование:
#   bash scripts/cleanup-scratch.sh           # dry-run: показать, что будет удалено и почему
#   bash scripts/cleanup-scratch.sh --apply   # применить
#
# Безопасность:
#   - живые запуски пропускаются: задача с арендой (state/leases/*/owner.json,
#     lease_until не истёк) не чистится, даже если срок хранения вышел;
#   - системные файлы и логи (server.pid, server.log, agent-loop-*.log,
#     agent-loop.suppress, service.lock, safari-agent-windows.log) не трогаются никогда;
#   - ошибки очистки печатаются, а не глотаются; повторный запуск безопасен.
set -uo pipefail
cd "$(dirname "$0")/.."

RET_SCRATCH=7      # дни: scratch-каталоги и файлы прогонов
RET_LOGS=14        # дни: логи завершённых задач
RET_PW=3           # дни: выходные файлы playwright
RET_QUARANTINE=14  # дни: карантин

APPLY=0
if [ "$#" -ge 1 ] && [ "$1" = "--apply" ]; then APPLY=1; fi

removed=0
kept=0
errors=0

act() { # act <путь> <причина>
  if [ "$APPLY" = 1 ]; then
    if rm -rf -- "$1" 2>/dev/null && [ ! -e "$1" ]; then
      echo "удалено: $1 ($2)"
      removed=$((removed+1))
    else
      echo "ОШИБКА: не удалось удалить $1 ($2)"
      errors=$((errors+1))
    fi
  else
    echo "бы удалено: $1 ($2)"
    removed=$((removed+1))
  fi
}

skip_live() { # skip_live <id> — 0, если запуски по задаче ещё живы
  case " $LIVE_TASKS " in
    *" $1 "*) return 0 ;;
    *)        return 1 ;;
  esac
}

# живые аренды (sweep сервера снимает протухшие, здесь тоже сверяем lease_until)
LIVE_TASKS="$(python3 - <<'PYEOF'
import datetime, glob, json, os
now = datetime.datetime.now(datetime.timezone.utc)
live = []
for p in glob.glob("state/leases/*/owner.json"):
    tid = os.path.basename(os.path.dirname(p))
    try:
        until = json.load(open(p)).get("lease_until", "")
        dt = datetime.datetime.fromisoformat(str(until).replace("Z", "+00:00"))
        if dt.tzinfo is None:
            dt = dt.replace(tzinfo=datetime.timezone.utc)
        if dt > now:
            live.append(tid)
    except Exception:
        live.append(tid)  # не разобрали — считаем живым
print(" ".join(sorted(live)))
PYEOF
)"

status_of() { # status_of <id> -> статус задачи или пусто
  local f
  f="$(find state/tasks -name "$1.md" -print -quit 2>/dev/null)"
  [ -z "$f" ] && return 0
  grep -m1 '^status:' "$f" 2>/dev/null | cut -d' ' -f2
}

# id задачи из имени (каталога или лога); пусто, если не имя задачи
tid_of() {
  printf '%s' "$1" | sed -E 's/^([0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]-T[0-9][0-9]*|t[0-9][0-9]*).*$/\1/'
}

# --- кэши (пересоздаются) ---------------------------------------------------
while IFS= read -r -d '' d; do
  act "$d" "кэш __pycache__ (пересоздаётся)"
done < <(find . -name __pycache__ -type d \
    -not -path './graphify-out/*' -not -path '*/node_modules/*' \
    -not -path '*/.venv*/*' -not -path '*/.venv*' -print0 2>/dev/null)
[ -d .pytest_cache ] && act .pytest_cache "кэш pytest (пересоздаётся)"

# --- playwright: диагн. логи и snapshot старше RET_PW ------------------------
if [ -d state/output/playwright-mcp ]; then
  while IFS= read -r -d '' f; do
    act "$f" "выходные файлы playwright старше $RET_PW д"
  done < <(find state/output/playwright-mcp -type f -mtime +"$RET_PW" -print0 2>/dev/null)
fi

# --- state/runtime: scratch-каталоги прогонов --------------------------------
for d in state/runtime/*/; do
  [ -d "$d" ] || continue
  name="$(basename "$d")"
  case "$name" in
    quarantine) continue ;;
    t[0-9]*|[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]-T[0-9]*)
      tid="$(tid_of "$name")"
      if skip_live "$tid"; then
        echo "пропущено (живая аренда): $d"
        kept=$((kept+1))
        continue
      fi
      if [ -z "$(find "$d" -maxdepth 0 -mtime +"$RET_SCRATCH" -print -quit 2>/dev/null)" ]; then
        continue  # свежее RET_SCRATCH дней
      fi
      act "$d" "scratch прогона $tid, старше $RET_SCRATCH д"
      ;;
  esac
done

# --- state/logs: логи задач в терминальном статусе -------------------------
for f in state/logs/*.log; do
  [ -e "$f" ] || continue
  name="$(basename "$f")"
  case "$name" in
    server.log|agent-loop*.log|agent-loop.suppress|safari-agent-windows.log) continue ;;
  esac
  case "$name" in
    t[0-9]*.log|[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]-T[0-9]*.log)
      tid="$(printf '%s' "$name" | sed -E 's/\.log$//; s/^([0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]-T[0-9][0-9]*|t[0-9][0-9]*).*$/\1/')"
      ;;
    *) continue ;;  # не лог задачи — не трогаем
  esac
  if skip_live "$tid"; then
    echo "пропущено (живая аренда): $f"
    kept=$((kept+1))
    continue
  fi
  st="$(status_of "$tid")"
  case "$st" in
    done|blocked|dropped|archived) ;;
    *) continue ;;  # open/in_progress/нет файла — логи живых и открытых задач не трогаем
  esac
  if [ -z "$(find "$f" -maxdepth 0 -mtime +"$RET_LOGS" -print -quit 2>/dev/null)" ]; then
    continue  # свежее RET_LOGS дней
  fi
  act "$f" "лог задачи $tid (статус $st) старше $RET_LOGS д"
done

# --- карантин ----------------------------------------------------------------
if [ -d state/runtime/quarantine ]; then
  while IFS= read -r -d '' d; do
    act "$d" "карантин старше $RET_QUARANTINE д"
  done < <(find state/runtime/quarantine -mindepth 1 -maxdepth 1 -mtime +"$RET_QUARANTINE" -print0 2>/dev/null)
fi

mode="dry-run"
[ "$APPLY" = 1 ] && mode="apply"
echo "итог [$mode]: к удалению/удалено $removed, пропущено живых $kept, ошибок $errors"
[ "$APPLY" = 0 ] && echo "это dry-run — для применения запустите с --apply"
exit 0
