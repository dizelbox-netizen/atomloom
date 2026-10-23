#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

if [[ -x .venv/bin/pytest ]]; then
  .venv/bin/pytest -q
else
  uv run pytest -q
fi

npm run build --prefix web

if .venv/bin/python -c 'import ruff' >/dev/null 2>&1 || command -v ruff >/dev/null 2>&1; then
  if command -v ruff >/dev/null 2>&1; then
    ruff check server tests
  else
    .venv/bin/ruff check server tests
  fi
else
  echo "ruff не установлен — пропускаю"
fi

if command -v mypy >/dev/null 2>&1; then
  mypy server
elif [[ -x .venv/bin/mypy ]]; then
  .venv/bin/mypy server
else
  echo "mypy не установлен — пропускаю"
fi
