#!/usr/bin/env bash
# Перезапуск OmniRoute + сервера ассистента ВНЕ песочницы (запускать в терминале
# владельца, а не из песочницы агента: там закрыт egress/DNS, шлюз не может
# ходить к провайдерам).
#
# Что делает:
#  1) генерит/хранит стабильный OMNIROUTE_CLI_TOKEN (.omniroute/.cli-token) —
#     им разрешено управление шлюзом (узлы/провайдеры);
#  2) останавливает старые процессы на :8700 и :20128;
#  3) поднимает шлюз (DATA_DIR, nowatch) и сервер ассистента (scripts/start.sh);
#  4) регистрирует пользовательские узлы-провайдеры (openai/anthropic/openrouter/
#     deepseek/gemini/groq/ollama) с ключами из .env и state/settings.json.
# Секреты никуда не печатаются (в ps видны только аргументы add на мгновенье).
set -uo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
OMNI_DIR="$ROOT/.omniroute"
DATA_DIR="$OMNI_DIR/data"
TOKEN_FILE="$OMNI_DIR/.cli-token"
CLI_HOME="$OMNI_DIR/.cli-home"
ORBIN="$OMNI_DIR/node_modules/omniroute/bin/omniroute.mjs"

# --- 1/4 management-токен шлюза -------------------------------------------
CLI_TOKEN="$(cat "$TOKEN_FILE" 2>/dev/null || true)"
if [ -z "$CLI_TOKEN" ]; then
  CLI_TOKEN="orct_$(LC_ALL=C tr -dc 'a-zA-Z0-9' </dev/urandom | head -c 32)"
  umask 077
  printf '%s\n' "$CLI_TOKEN" > "$TOKEN_FILE"
  echo "сгенерирован management-токен шлюза → $TOKEN_FILE"
fi
export OMNIROUTE_CLI_TOKEN="$CLI_TOKEN"

# --- 2/4 остановить старые процессы на наших портах -----------------------
echo "== останавливаю процессы :8700 и :20128 =="
for port in 8700 20128; do
  for sig in "" "-9"; do
    pids="$(lsof -nP -ti tcp:$port 2>/dev/null || true)"
    [ -n "$pids" ] && kill $sig $pids 2>/dev/null || true
    [ -z "$pids" ] && break
    sleep 1
  done
done

# --- 3/4 старт: шлюз + сервер ---------------------------------------------
echo "== стартую OmniRoute (порт 20128) =="
mkdir -p "$DATA_DIR" "$CLI_HOME"
export DATA_DIR
export NODE_OPTIONS="--require $OMNI_DIR/nowatch.cjs"
nohup node "$ORBIN" serve --no-open --no-recovery > "$OMNI_DIR/omniroute.log" 2>&1 &
OMNI_PID=$!
echo "omniroute pid: $OMNI_PID"

for i in $(seq 1 30); do
  curl -sf -m 2 http://127.0.0.1:20128/api/health >/dev/null 2>&1 && { echo "шлюз жив (попытка $i)"; break; }
  sleep 1
done
curl -sf -m 2 http://127.0.0.1:20128/api/health >/dev/null 2>&1 || echo "! шлюз не поднялся — смотри $OMNI_DIR/omniroute.log"

echo "== стартую сервер ассистента =="
bash "$ROOT/scripts/start.sh" || true

# --- 4/4 регистрация пользовательских провайдеров --------------------------
# Ключи провайдеров: берутся из окружения/.env проекта и state/settings.json
# (панель «Подключения»). Секреты остаются в переменных/аргументах, не печатаем.
orcli() { HOME="$CLI_HOME" node "$ORBIN" "$@"; }

# env/.env проекта (не перезаписываем уже заданное)
set -a
[ -f "$ROOT/.env" ] && . "$ROOT/.env"
set +a

# известные ключи
: "${OPENAI_API_KEY:=}" "${ANTHROPIC_API_KEY:=}" "${OPENROUTER_API_KEY:=}"
: "${DEEPSEEK_API_KEY:=}" "${GEMINI_API_KEY:=}" "${GROQ_API_KEY:=}"

# ключи из state/settings.json (дополняют видимые в панели «Подключения»)
if [ -f "$ROOT/state/settings.json" ]; then
  set -a
  eval "$(SETTINGS_PATH="$ROOT/state/settings.json" python3 - <<'PY'
import json, os
d = json.load(open(os.environ["SETTINGS_PATH"], encoding="utf-8"))
alias = {"openai": "OPENAI_API_KEY", "anthropic": "ANTHROPIC_API_KEY"}
lines = []
for prov, cfg in (d.get("llm") or {}).items():
    if prov in ("omniroute", "yandex") or not cfg.get("api_key"):
        continue
    name = alias.get(prov, "CUSTOM_" + prov.upper() + "_API_KEY")
    lines.append(f'{name}="{cfg["api_key"]}"')
print("\n".join(lines))
PY
)"
  set +a
fi

add_node() { # name provider base_url key [header][;weight]
  local name="$1" prov="$2" base="$3" key="$4" header="${5:-Authorization=}" weight="${6:-50}"
  if [ -z "$key" ]; then
    echo "  $name: ключ не найден — пропуск"
    return 0
  fi
  if orcli nodes list --output json 2>/dev/null | grep -q "\"name\" *: *\"$name\""; then
    echo "  $name: уже зарегистрирован — пропуск"
    return 0
  fi
  local ah=()
  [ -n "$header" ] && ah=(--auth-header "$header$key")
  if orcli nodes add --provider "$prov" --base-url "$base" --name "$name" \
       --weight "$weight" "${ah[@]}" >/dev/null 2>&1; then
    echo "  + $name → $base"
  else
    echo "  ! не удалось добавить $name (лог клиента выше, сервер: $OMNI_DIR/omniroute.log)"
  fi
}

echo "== 4/4 регистрация провайдеров в OmniRoute =="
add_node openai        openai    https://api.openai.com/v1                        "$OPENAI_API_KEY"      "Authorization=Bearer "
add_node anthropic     anthropic https://api.anthropic.com/v1                     "$ANTHROPIC_API_KEY"   "x-api-key="
add_node openrouter    openrouter https://openrouter.ai/api/v1                    "$OPENROUTER_API_KEY"  "Authorization=Bearer "
add_node deepseek      openai    https://api.deepseek.com/v1                      "$DEEPSEEK_API_KEY"    "Authorization=Bearer "
add_node gemini        openai    https://generativelanguage.googleapis.com/v1beta/openai "$GEMINI_API_KEY" "Authorization=Bearer "
add_node groq          openai    https://api.groq.com/openai/v1                   "$GROQ_API_KEY"        "Authorization=Bearer "
# локальная Ollama — без ключа (узел добавляем всегда, вес ниже)
if ! orcli nodes list --output json 2>/dev/null | grep -q '"ollama"'; then
  orcli nodes add --provider ollama --base-url http://127.0.0.1:11434/v1 \
    --name ollama --weight 10 >/dev/null 2>&1 \
    && echo "  + ollama (локальная)" \
    || echo "  ! не удалось добавить ollama"
fi

echo
echo "== Итог =="
echo "OmniRoute: http://127.0.0.1:20128 (health: $(curl -s -m 3 http://127.0.0.1:20128/api/health || echo 'нет'))"
echo "Ассистент: http://127.0.0.1:8700 (health: $(curl -s -m 3 http://127.0.0.1:8700/api/health || echo 'нет'))"
NODES="$(orcli nodes list --output json 2>/dev/null || true)"
NODES_LIST="$(printf '%s' "$NODES" | python3 -c 'import sys
try:
    d = json.load(sys.stdin)
    d = d if isinstance(d, list) else (d.get("nodes") or d.get("items") or [])
    print(", ".join(str(n.get("name", "?")) for n in d) if d else "(нет)")
except Exception:
    print("список недоступен")' 2>/dev/null || echo 'список недоступен')"
echo "Узлы: $NODES_LIST"
