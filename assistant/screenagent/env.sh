# -*- coding: utf-8 -*-
"""Дефолтное окружение screenagent: локальная VLM qwen2.5vl:7b через ollama.

Подключение: source env.sh перед запуском agent.py/vision.py/reflex.py.
Замеры на M4 Pro 24 ГБ (2026-10-23, модель загружена в RAM):
  полноэкранный кадр scale=0.3 → ответ ~5 с
  полноэкранный кадр scale=0.6 → ответ ~12.5 с
  регион 600x400 scale=0.6   → ответ ~5 с
Первый вызов после старта ollama — +6..15 с (загрузка весов в RAM).
Правило: для «что на экране» — scale 0.3; для координат — вырезать регион.
"""
export SCREENAGENT_VLM_URL=http://127.0.0.1:11434/v1/chat/completions
export SCREENAGENT_VLM_MODEL=qwen2.5vl:7b
