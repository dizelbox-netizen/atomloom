#!/usr/bin/env python3
"""Определить, чей это API-ключ Yandex Cloud: обмен на IAM-токен работает только для ключей СА.
Вывод — БЕЗ ключа/токена, только диагностика."""
import json
import sys
import urllib.request

def load_key():
    p = "state/settings.json"
    with open(p, encoding="utf-8") as f:
        s = json.load(f)
    y = (s.get("llm") or {}).get("yandexgpt") or {}
    k = y.get("api_key") or y.get("key") or ""
    return k

def main():
    key = load_key()
    if not key:
        print("NO_KEY_FOUND")
        return
    # id ключа из задачи
    api_key_id = "ajef4s6dkf6lqhrjlam9"
    body = {"api_key": {"id": api_key_id, "secret": key}}
    req = urllib.request.Request(
        "https://iam.api.cloud.yandex.net/iam/v1/tokens",
        data=json.dumps(body).encode(),
        headers={"Content-Type": "application/json"},
    )
    try:
        with urllib.request.urlopen(req, timeout=30) as r:
            data = json.loads(r.read())
            print("OK_SA_KEY iamToken len:", len(data.get("iamToken","")),
                  "expiresAt:", data.get("expiresAt",""))
    except urllib.error.HTTPError as e:
        print("HTTP", e.code, e.read()[:500].decode(errors="replace"))
    except Exception as e:
        print("ERR", type(e).__name__, str(e)[:300])

if __name__ == "__main__":
    # ПРОБЕЛ БЕЗОПАСНОСТИ: в пути попадаем из cwd assistant/
    main()
