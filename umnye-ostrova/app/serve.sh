#!/bin/bash
# Умные Острова — локальный сервер для PWA (установка и оффлайн)
# Запуск: bash serve.sh  →  сайт на http://127.0.0.1:8777
cd "$(dirname "$0")"
PORT="${1:-8777}"
echo "🏝️ Умные Острова: http://127.0.0.1:${PORT}/index.html"
python3 -m http.server "$PORT"
