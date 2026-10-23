#!/usr/bin/env bash
# Уборка вкладок браузера после задач (поручение владельца 23.10: «все
# открытые вкладки, после того как они уже не нужны, автоматом закрывались,
# и чем раньше, тем лучше»).
#
#   bash scripts/browser-tabs-clean.sh          # закрыть ВСЕ вкладки playwright-браузера
#   bash scripts/browser-tabs-clean.sh keep 0   # оставить вкладку 0, остальные закрыть
#   bash scripts/browser-tabs-clean.sh list     # просто показать вкладки
#
# Работает через мост сервера (/api/bridge/mcp → playwright), поэтому доступен
# любому агенту очереди и из песочницы. Вызывать: сразу после извлечения данных
# со страницы, перед release задачи и при выходе из интерактивной сессии.
set -uo pipefail
cd "$(dirname "$0")/.."
BASE="${ASSISTANT_BASE:-http://127.0.0.1:8700}"

mcp_tabs() {
  curl -sf -m 30 -X POST "$BASE/api/bridge/mcp" -H 'Content-Type: application/json' \
    -d '{"server":"playwright","tool":"browser_tabs","arguments":'"$1"'}' 2>/dev/null
}

# индексы вкладок из ответа list (формат: "### Result\n- 0: (current) [](url)")
tab_indices() {
  printf '%s' "$1" | python3 -c "
import json,sys,re
raw=sys.stdin.read()
try:
    text=json.loads(raw).get('raw',{}).get('content',[{}])[0].get('text','') or raw
except Exception:
    text=raw
idx=[int(m) for m in re.findall(r'^\s*-\s*(\d+)\s*:', text, re.M)]
print(' '.join(str(i) for i in sorted(set(idx))))" 2>/dev/null
}

TABS="$(mcp_tabs '{"action":"list"}')" || { echo "браузер недоступен (не запущен — чистить нечего)"; exit 0; }
ALL="$(tab_indices "$TABS")"
[ -z "$ALL" ] && { echo "вкладок нет — чистить нечего"; exit 0; }

case "${1:-close}" in
  list)
    printf '%s' "$TABS" | python3 -c "
import json,sys
try: print(json.loads(sys.stdin.read()).get('raw',{}).get('content',[{}])[0].get('text',''))
except Exception: print('нет ответа')"
    ;;
  keep)
    KEEP="${2:-0}"
    CLOSED=0
    # закрываем с хвоста, чтобы close не сдвигал оставшиеся индексы
    for i in $(printf '%s' "$ALL" | tr ' ' '\n' | sort -rn); do
      [ "$i" = "$KEEP" ] && continue
      mcp_tabs "{\"action\":\"close\",\"index\":$i}" >/dev/null 2>&1 && CLOSED=$((CLOSED+1))
    done
    echo "закрыто вкладок: $CLOSED (оставлена $KEEP)"
    ;;
  close|*)
    CLOSED=0
    for i in $(printf '%s' "$ALL" | tr ' ' '\n' | sort -rn); do
      mcp_tabs "{\"action\":\"close\",\"index\":$i}" >/dev/null 2>&1 && CLOSED=$((CLOSED+1))
    done
    echo "закрыто вкладок: $CLOSED"
    ;;
esac
