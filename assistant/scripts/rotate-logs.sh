#!/usr/bin/env bash
# Ротация логов state/logs (поручение 23.10: 44 МБ без ротации за неделю).
#   bash scripts/rotate-logs.sh            # применить
#   bash scripts/rotate-logs.sh dry        # только показать, что будет сделано
# Вызывается сервером раз в сутки; вручную можно запускать в любое время.
set -euo pipefail
cd "$(dirname "$0")/.."

MODE="${1:-apply}"
STATE="${ASSISTANT_STATE_DIR:-state}"
RT="$STATE/logs"
ARCH="$RT/archive"
KEEP_DAYS="${ROTATE_LOG_DAYS:-14}"
MAX_LOG_BYTES="${ROTATE_LOG_MAX_BYTES:-5242880}"   # 5 МБ на лог цикла
LOOPS_TAIL="${ROTATE_LOOPS_TAIL:-20000}"           # хвост loops.jsonl (строк)

moved=0; truncated=0
dry() { [ "$MODE" = "dry" ]; }

mkdir -p "$ARCH"

# 1) логи задач старше KEEP_DAYS → archive/<месяц>/
while IFS= read -r f; do
  day="$(basename "$f" | grep -oE '^[0-9]{4}-[0-9]{2}-[0-9]{2}' || true)"
  [ -z "$day" ] && continue
  age_days=$(( ( $(date +%s) - $(date -jf '%Y-%m-%d' "$day" +%s 2>/dev/null || echo 0) ) / 86400 ))
  [ "$age_days" -lt "$KEEP_DAYS" ] && continue
  month="${day%.*}"; month="${day:0:7}"
  if dry; then echo "→ архив: $f (в архиву $ARCH/$month/)"; else
    mkdir -p "$ARCH/$month"
    mv "$f" "$ARCH/$month/"
  fi
  moved=$(( moved + 1 ))
done < <(find "$RT" -maxdepth 1 -name "20[0-9][0-9]-*.log" -o -maxdepth 1 -name "t*-*.log" -o -maxdepth 1 -name "tts-*.txt" | grep -vE 'agent-loop|loops\.jsonl|server\.log' || true)

# 2) agent-loop-*.log, включая журнал probe-сбоев: больше лимита — оставляем хвост
for f in "$RT"/agent-loop-*.log; do
  [ -f "$f" ] || continue
  size="$(stat -f %z "$f" 2>/dev/null || echo 0)"
  [ "$size" -le "$MAX_LOG_BYTES" ] && continue
  if dry; then echo "→ обрезка: $f ($size байт → хвост)"; else
    tail -c 524288 "$f" > "$f.tmp" && mv "$f.tmp" "$f"
  fi
  truncated=$(( truncated + 1 ))
done

# 3) loops.jsonl — хвост LINES (наблюдаемость компактна, история в git не нужна)
LJ="$RT/loops.jsonl"
if [ -f "$LJ" ]; then
  lines="$(wc -l < "$LJ" | tr -d ' ')"
  if [ "$lines" -gt "$LOOPS_TAIL" ]; then
    if dry; then echo "→ хвост: $LJ ($lines → $LOOPS_TAIL строк)"; else
      tail -n "$LOOPS_TAIL" "$LJ" > "$LJ.tmp" && mv "$LJ.tmp" "$LJ"
    fi
    truncated=$(( truncated + 1 ))
  fi
fi

# 4) серые артефакты задач в runtime старше KEEP_DAYS (json/txt/md/png-мусор)
find "$STATE/runtime" -maxdepth 1 -type f \( -name "*.json" -o -name "*.png" -o -name "*.err" \) \
  -mtime +"$KEEP_DAYS" | while IFS= read -r f; do
  case "$(basename "$f")" in
    server.pid|service.lock|*.heartbeat|*.auth-until|*.last|suppress) continue ;;
  esac
  if dry; then echo "→ удаление: $f"; else rm -f "$f"; fi
done

if dry; then
  echo "dry-run: перемещено бы $moved логов, обрезано бы $truncated файлов"
else
  echo "ротация: перемещено $moved логов, обрезано $truncated файлов"
fi
