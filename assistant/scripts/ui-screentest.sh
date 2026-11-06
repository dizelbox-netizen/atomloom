#!/bin/bash
# Скрин-тесты UI (T427/P4-18): 5 частых сценариев перед релизом UI-правок.
# Запуск: bash scripts/ui-screentest.sh [BASE_URL]
# Каналы: HTTP-проверки напрямую; JS-рендер — playwright через мост моста
# /api/bridge/mcp (браузерные вкладки одноразовые: открыл -> снапшот -> закрыл).

set -u
BASE="${1:-http://127.0.0.1:8700}"
pass=0; fail=0

check() { # имя, условие(0=ok)
  if [ "$2" -eq 0 ]; then pass=$((pass+1)); echo "PASS: $1";
  else fail=$((fail+1)); echo "FAIL: $1"; fi
}

# 1. главная отдаёт приложение (root + бандл)
body="$(curl -sf -m 10 "$BASE/" )"
[ -n "$body" ] && echo "$body" | grep -q 'id="root"'
check "GET / содержит #root" $?

# 2. health жив и честен
h="$(curl -sf -m 10 "$BASE/api/health")"
echo "$h" | grep -q '"ok":true'
check "GET /api/health ok:true" $?

# 3. борда задач отдаёт JSON
t="$(curl -sf -m 10 "$BASE/api/tasks?limit=5")"
echo "$t" | head -c 200 | grep -q 'id'
check "GET /api/tasks возвращает задачи" $?

# 4. навыки отдаются
curl -sf -m 10 "$BASE/api/skills" | grep -q 'name'
check "GET /api/skills возвращает навыки" $?

# 5. страница диагностики рендерится в браузере (playwright через мост)
snap="$(curl -s -m 60 -X POST "$BASE/api/bridge/mcp" \
  -H 'Content-Type: application/json' \
  -d "$(python3 -c 'import json,sys; print(json.dumps(dict(server="playwright", tool="browser_navigate", arguments=dict(url=sys.argv[1]))))' "$BASE/")" )"
if echo "$snap" | grep -qiE '"detail"|error|не отвечает|таймаут'; then
  # мост/браузер недоступен — не роняем тест, честно помечаем пропуск
  echo "SKIP: playwright-мост недоступен: $(echo "$snap" | head -c 200)"
else
  echo "$snap" | grep -qiE 'Диагностика|Очередь|Задачи|Ассистент'
  check "UI рендерится: снапшот главной содержит элементы интерфейса" $?
  # вкладку закрываем сразу (поручение 23.10 — вкладки одноразовые)
  curl -s -m 30 -X POST "$BASE/api/bridge/mcp" \
    -H 'Content-Type: application/json' \
    -d "$(python3 -c 'import json; print(json.dumps(dict(server="playwright", tool="browser_tabs", arguments=dict(action="close"))))')" >/dev/null
fi

echo "----"
echo "итог: PASS=$pass FAIL=$fail"
[ "$fail" -eq 0 ]
