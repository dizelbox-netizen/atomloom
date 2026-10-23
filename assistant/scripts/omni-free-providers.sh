#!/usr/bin/env bash
# Подключение БЕСПЛАТНЫХ провайдеров в OmniRoute (запускать вне песочницы).
#
# Откуда ключ: OmniRoute требует API-ключ со scope «manage» для записи.
# Создай его в дашборде (Settings → API Keys → Generate, scope manage) и
# передай так:  OMNIROUTE_API_KEY=... bash scripts/omni-free-providers.sh
# либо запусти через поле ввода ассистента:  ! OMNIROUTE_API_KEY=... bash scripts/omni-free-providers.sh
#
# Бесплатные провайдеры, которые подключаются (категория noauth — без ключа)
# + локальные (Ollama/LM Studio — без денег, нужен лишь локальный рантайм).
set -euo pipefail
cd "$(dirname "$0")/.."
BASE_URL="${OMNIROUTE_BASE_URL:-http://127.0.0.1:20128}"
OMNI="node node_modules/omniroute/bin/omniroute.mjs"

if [ -z "${OMNIROUTE_API_KEY:-}" ]; then
  echo "✖ Нужен OMNIROUTE_API_KEY (scope manage). Создай в дашборде OmniRoute:"
  echo "  http://127.0.0.1:20128/dashboard → Settings → API Keys → Generate"
  echo "  Запуск: OMNIROUTE_API_KEY=... bash $0"
  exit 2
fi
export OMNIROUTE_API_KEY

# --- бесплатные без ключа (noauth) ---
NOAUTH=(
  aihorde            # AI Horde (распределённый бесплатный кластер)
  duckduckgo-web     # DuckDuckGo AI Chat (бесплатно)
  cloudflare-playground # Cloudflare AI Playground (бесплатно)
  veoaifree-web      # Veo AI Free (бесплатно)
  uncloseai          # UncloseAI (бесплатно)
  opencode           # OpenCode Free (бесплатно)
)
for p in "${NOAUTH[@]}"; do
  echo "── провайдер: $p"
  (cd .omniroute && $OMNI providers add "$p" --no-credential --yes \
      --base-url "$BASE_URL" 2>&1 | tail -1 || echo "  (не добавлен)")
done

# --- локальные (бесплатно, нужен локальный рантайм) ---
# Решение владельца (2026-10-17, задача T007): локальную Ollama как подключение
# НЕ использовать, пока нет полноценной мощной локальной модели. Поэтому
# локальные провайдеры подключаются только по явным флагам:
#   OMNIROUTE_OLLAMA=1   — подключить ollama-local
#   OMNIROUTE_LMSTUDIO=1 — подключить lm-studio (если сервер на :1234 слушает)
if [ -n "${OMNIROUTE_OLLAMA:-}" ] && command -v ollama >/dev/null 2>&1 \
    && curl -sf -m 2 http://127.0.0.1:11434/ >/dev/null 2>&1; then
  DEF="$(ollama list 2>/dev/null | awk 'NR==2{print $1}')"
  echo "── провайдер: ollama-local (модель по умолчанию: ${DEF:-auto})"
  (cd .omniroute && $OMNI providers add ollama-local --no-credential --yes \
      ${DEF:+--default-model "$DEF"} --base-url "$BASE_URL" 2>&1 | tail -1 || true)
fi
if [ -n "${OMNIROUTE_LMSTUDIO:-}" ] && curl -sf -m 2 http://127.0.0.1:1234/ 2>/dev/null >/dev/null; then
  echo "── провайдер: lm-studio"
  (cd .omniroute && $OMNI providers add lm-studio --no-credential --yes \
      --base-url "$BASE_URL" 2>&1 | tail -1 || true)
fi

echo
echo "Готово. Проверка:"
(cd .omniroute && $OMNI providers list --base-url "$BASE_URL" 2>&1 | tail -20)
