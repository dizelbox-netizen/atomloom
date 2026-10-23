#!/usr/bin/env python3
"""Тест разных моделей YandexGPT с ключом из настроек. Ключ не выводится."""
import json
import urllib.request

def call(key, model):
    payload = {
        "model": model,
        "messages": [{"role": "user", "content": "Hi, one word reply"}],
        "max_tokens": 30,
    }
    req = urllib.request.Request(
        "https://llm.api.cloud.yandex.net/v1/chat/completions",
        data=json.dumps(payload).encode(),
        headers={"Content-Type": "application/json", "Authorization": "Api-Key " + key},
    )
    try:
        with urllib.request.urlopen(req, timeout=60) as r:
            d = json.loads(r.read())
            msg = d.get("choices", [{}])[0].get("message", {}).get("content", "")[:80]
            return "OK " + msg
    except urllib.error.HTTPError as e:
        return "HTTP " + str(e.code) + " " + e.read()[:200].decode(errors="replace")
    except Exception as e:
        return "ERR " + str(e)[:160]

def main():
    with open("state/settings.json", encoding="utf-8") as f:
        key = json.load(f)["llm"]["yandexgpt"]["api_key"]
    folder = "b1g794o43g35100v0t23"
    models = [
        "gpt://%s/yandexgpt-5-pro" % folder,
        "gpt://%s/yandexgpt-5" % folder,
        "gpt://%s/yandexgpt-lite" % folder,
        "gpt://%s/yandexgpt-4" % folder,
        "gpt://%s/yandexgpt" % folder,
    ]
    for m in models:
        r = call(key, m)
        print(m.rsplit("/", 1)[-1], "=>", r)

if __name__ == "__main__":
    main()
