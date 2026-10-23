#!/usr/bin/env bash
# Подключение БЕСПЛАТНЫХ провайдеров OmniRoute, требующих АУТЕНТИФИКАЦИЮ
# (категория «Уровень бесплатного пользования» / Free tier, API-ключ).
#
# Ключи бесплатные, но выдаются после регистрации на сайтах провайдеров —
# это может сделать только владелец (регистрация+подтверждение). Ассистент
# автономно их получить не может, поэтому задача ожидает ключей.
#
# Как подключить провайдера с ключом:
#   1) Управляющий ключ OmniRoute (нужен CLI для записи): дашборд
#      http://127.0.0.1:20128/dashboard → Settings → API Keys → Generate
#      (scope manage), скопируй.
#   2) Получи бесплатные ключи провайдеров (см. ниже «Где взять бесплатные ключи»).
#   3) Запусти (в терминале или через поле ввода ассистента с «!»):
#      OMNIROUTE_API_KEY=главный_ключ \
#        OMNI_GROQ_KEY=ключ_грок OMNI_CEREBRAS_KEY=ключ_церебрас \
#        bash scripts/omni-free-auth-providers.sh
# Либо без скрипта — через дашборд: Провайдер → <имя> → «Добавить соединение»
# → вставить бесплатный ключ (поле «API-ключ»), «Проверить», сохранить.
#
# Где взять бесплатные ключи (Free tier):
#   groq       console.groq.com               — llama-3.3-70b-versatile и др.
#   cerebras   cloud.cerebras.ai              — Llama-3.3-70B / 3.1-8B
#   gemini     aistudio.google.com/apikey     — gemini-2.5-flash (free tier)
#   cohere     dashboard.cohere.com           — trial (command-r+)
#   deepinfra  deepinfra.com                  — trial-кредиты, open-модели
#   fireworks  fireworks.ai                   — лимитировано бесплатно
#   mistral    console.mistral.ai             — free tier (mistral-small/large)
#   openrouter openrouter.ai                  — стартовый кредит $1
#   huggingface huggingface.co/settings/tokens — dedicated endpoints / trial
#   sambanova  cloud.sambanova.ai             — free tier llama
#   nvidia     build.nvidia.com               — бесплатные кредиты NIM
#
# Полный список категории free (151 шт) — в дашборде:
#   http://127.0.0.1:20128/dashboard/providers?cat=free
set -euo pipefail
cd "$(dirname "$0")/.."
BASE_URL="${OMNIROUTE_BASE_URL:-http://127.0.0.1:20128}"
OMNI="node node_modules/omniroute/bin/omniroute.mjs"

# Управляющий ключ OmniRoute (scope manage) CLI передаёт серверу для записи.
# Если переменная пуста, но в ~/.omniroute/.env есть рабочий ключ — CLI сам
# его подхватит. Иначе создай в дашборде: Settings → API Keys → Generate.
if [ -n "${OMNIROUTE_API_KEY:-}" ]; then
  export OMNIROUTE_API_KEY
fi
if [ -z "${OMNIROUTE_API_KEY:-}" ]; then
  echo "ℹ OMNIROUTE_API_KEY не задан: CLI попробует ключ из ~/.omniroute/.env."
  echo "  Если команды ниже вернут «Invalid management token» — создай ключ в"
  echo "  дашборде (Settings → API Keys → Generate, scope manage) и передай его."
fi

# Определяем ключ провайдера по имени переменной (OMNI_<SLUG>_KEY)
slug_env() { # slug → имя переменной с ключом
  echo "OMNI_$(echo "$1" | tr '[:lower:]-' '[:upper:]_')_KEY"
}

# Кандидаты: бесплатные провайдеры с аутентификацией (категория free).
# Ожидаем ключи: OMNI_GROQ_KEY, OMNI_CEREBRAS_KEY, OMNI_GEMINI_KEY, ...
FALLBACK_SLUGS=()
while IFS= read -r s; do FALLBACK_SLUGS+=("$s"); done <<'EOS'
groq
cerebras
gemini
cohere
deepinfra
fireworks
mistral
openrouter
huggingface
sambanova
nvidia
hyperbolic
friendliai
arcee-ai
ai21
baichuan
baseten
deepseek
doubao
helyxai
ofoxai
ollama-cloud
EOS

added=0
# 1) явные ключи из переменных окружения
for slug in "${FALLBACK_SLUGS[@]}"; do
  var="$(slug_env "$slug")"
  key="${!var:-}"
  if [ -n "$key" ]; then
    echo "── ${slug}: добавляю соединение"
    (cd .omniroute && $OMNI providers add "$slug" --name "$slug" \
        --credential "$key" --base-url "$BASE_URL" 2>&1 | tail -1 || echo "  (не добавился)")
    added=$((added + 1))
  fi
done
# 2) произвольный набор из файла ключей, если владелец положит такой файл:
#    format: <slug> <key> (по строке), файл НЕ проверяется в .env-правилах
#    (например scripts/omni-keys.private — добавить в .gitignore)
if [ -n "${OMNI_KEYS_FILE:-}" ] && [ -f "$OMNI_KEYS_FILE" ]; then
  while read -r slug key; do
    [ -z "$slug" ] && continue
    echo "── ${slug}: добавляю соединение (из $OMNI_KEYS_FILE)"
    (cd .omniroute && $OMNI providers add "$slug" --name "$slug" \
        --credential "$key" --base-url "$BASE_URL" 2>&1 | tail -1 || echo "  (не добавился)")
    added=$((added + 1))
  done < "$OMNI_KEYS_FILE"
fi

echo
if [ "$added" -eq 0 ]; then
  echo "ℹ Ключей не передано. Задай переменные (или OMNI_KEYS_FILE=...):"
  echo "  OMNI_GROQ_KEY=... OMNI_CEREBRAS_KEY=... bash scripts/omni-free-auth-providers.sh"
  echo "Либо добавляй ключи вручную через дашборд (инструкция в начале файла)."
else
  echo "Готово: добавлено соединений — $added. Проверка:"
  (cd .omniroute && $OMNI providers list --base-url "$BASE_URL" 2>&1 | tail -20)
fi
