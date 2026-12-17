#!/usr/bin/env bash
# Запуск python-ансамбля ИИ2 (trading_system) для tradertip.
# Использование:
#   ./run.sh                                  # все тикеры из ../ai_strategy_data/ai2/csv-complete
#   ./run.sh --tickers SBER,GAZP --quick      # быстрый прогон по двум тикерам
#   ./run.sh --synthetic --rows 5000          # проверка без реальных данных
# Скрипт сам ищет подходящий python (3.11+), создаёт .venv и ставит зависимости.
set -euo pipefail
cd "$(dirname "$0")"

PY=""
for cand in python3.13 python3.12 python3.11 python3; do
  if command -v "$cand" >/dev/null 2>&1; then
    v=$("$cand" -c 'import sys; print(f"{sys.version_info[0]}.{sys.version_info[1]}")')
    major=${v%%.*}; minor=${v##*.}
    if [ "$major" -eq 3 ] && [ "$minor" -ge 11 ]; then PY="$cand"; break; fi
  fi
done
if [ -z "$PY" ]; then
  echo "Нужен python 3.11+ (нашли только старые). Установите: brew install python@3.12" >&2
  exit 1
fi
echo "python: $PY ($($PY --version))"

if [ ! -x .venv/bin/python ]; then
  echo "создаю .venv и ставлю зависимости (pandas/numpy/scikit-learn; lightgbm/torch/matplotlib — опционально)…"
  "$PY" -m venv .venv
  ./.venv/bin/pip install --quiet --disable-pip-version-check -r requirements.txt \
    || ./.venv/bin/pip install --quiet pandas numpy scipy scikit-learn joblib
fi

exec ./.venv/bin/python main.py --dir ../ai_strategy_data/ai2/csv-complete "$@"
