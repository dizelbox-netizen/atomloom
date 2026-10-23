#!/usr/bin/env python3
"""Прямой тест YandexGPT с ключом из настроек. Ключ НЕ выводится."""
import json
import urllib.request

def main():
    with open("state/settings.json", encoding="utf-8") as f:
        s = json.load(f)
    y = s["llm"]["yandexgpt"]
    key = y["api_key"]
    payload = {
        "model": y["model"],
        "messages": [{"role": "user", "content": "Скажи одним словом: работает?"}],
        "max_tokens": 50,
    }
    req = urllib.request.Request(
        "https://llm.api.cloud.yandex.net/v1/chat/completions",
        data=json.dumps(payload).encode(),
        headers={
            "Content-Type": "application/json",
            "Authorization": "Api-Key " + key,
        },
    )
    try:
        with urllib.request.urlopen(req, timeout=60) as r:
            d = json.loads(r.read())
            print("OK status", r.status)
            print("choices:", len(d.get("choices", [])))
            if d.get("choices"):
                print("reply:", str(d["choices"][0]["message"]["content"])[:120])
    except urllib.error.HTTPError as e:
        body = e.read()[:800].decode(errors="replace")
        print("HTTP", e.code, body)
    except Exception as e:
        print("ERR", type(e).__name__, str(e)[:300])

if __name__ == "__main__":
    main()
