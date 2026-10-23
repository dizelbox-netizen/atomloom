#!/usr/bin/env python3
"""Пробник модели Яндекса (без утечек ключа): читает API-ключ из уточнения
задачи T013, зовёт OpenAI-совместимый chat/completions и печатает ответ БЕЗ
ключа.

usage:
  python scripts/yandex_probe.py <url> [model] [folder_id]
  python scripts/yandex_probe.py --models <url>
"""
import json
import re
import sys
import urllib.request
import urllib.error

TASK = "state/tasks/2026-10-17-T013.md"


def load_key() -> str:
    txt = open(TASK, encoding="utf-8").read()
    m = re.search(r"(AQVN[A-Za-z0-9_-]+)", txt)
    if not m:
        sys.exit("ключ не найден в задаче")
    return m.group(1)


def call(url: str, model: str, folder: str = "") -> None:
    key = load_key()
    body = {
        "model": model,
        "messages": [{"role": "user", "content": "скажи одно слово: ок"}],
        "max_tokens": 12,
    }
    headers = {"Content-Type": "application/json",
               "Authorization": f"Api-Key {key}"}
    if folder:
        headers["x-folder-id"] = folder
    req = urllib.request.Request(
        url, data=json.dumps(body).encode(), headers=headers, method="POST")
    try:
        with urllib.request.urlopen(req, timeout=45) as r:
            print(r.read().decode()[:400])
    except urllib.error.HTTPError as e:
        print(f"HTTP {e.code}: {e.read().decode()[:300]}")


def models(url: str) -> None:
    key = load_key()
    req = urllib.request.Request(url, headers={"Authorization": f"Api-Key {key}"})
    try:
        with urllib.request.urlopen(req, timeout=30) as r:
            print(r.read().decode()[:400])
    except urllib.error.HTTPError as e:
        print(f"HTTP {e.code}: {e.read().decode()[:300]}")


if __name__ == "__main__":
    if len(sys.argv) > 2 and sys.argv[1] == "--models":
        models(sys.argv[2])
    else:
        url = sys.argv[1] if len(sys.argv) > 1 else ""
        model = sys.argv[2] if len(sys.argv) > 2 else "yandexgpt/latest"
        folder = sys.argv[3] if len(sys.argv) > 3 else ""
        call(url, model, folder)
