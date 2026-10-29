#!/usr/bin/env python3
"""Проверить, что ключ YandexGPT видит каталог через IAM (общая авторизация). Ключ не выводится."""
import json
import urllib.request

def main():
    with open("state/settings.json", encoding="utf-8") as f:
        key = json.load(f)["llm"]["yandexgpt"]["api_key"]
    folder = "b1g794o43g35100v0t23"

    # 1. Чтение каталога (нужна роль viewer+ на каталог)
    r1 = urllib.request.Request(
        "https://api.cloud.yandex.net/resource-manager/v1/folders/" + folder,
        headers={"Authorization": "Api-Key " + key},
    )
    try:
        with urllib.request.urlopen(r1, timeout=30) as r:
            print("FOLDER_READ_OK", r.status, r.read()[:100].decode(errors="replace"))
    except urllib.error.HTTPError as e:
        print("FOLDER_READ_HTTP", e.code, e.read()[:220].decode(errors="replace"))

    # 2. Список СА каталога
    r2 = urllib.request.Request(
        "https://api.cloud.yandex.net/iam/v1/serviceAccounts?folderId=" + folder,
        headers={"Authorization": "Api-Key " + key},
    )
    try:
        with urllib.request.urlopen(r2, timeout=30) as r:
            d = json.loads(r.read())
            print("SA_LIST_OK", r.status, "count=", len(d.get("serviceAccounts", [])))
            for sa in d.get("serviceAccounts", []):
                print("  SA:", sa.get("id"), sa.get("name"))
    except urllib.error.HTTPError as e:
        print("SA_LIST_HTTP", e.code, e.read()[:220].decode(errors="replace"))

if __name__ == "__main__":
    main()
