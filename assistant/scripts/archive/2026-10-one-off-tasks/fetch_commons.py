#!/usr/bin/env python3
"""Собрать список фото Страстной (Пушкинской) площади с Wikimedia Commons.

Вызывается извне песочницы (через /api/bridge/exec):
  curl -s -X POST http://127.0.0.1:8700/api/bridge/exec \
    -H 'Content-Type: application/json' \
    -d '{"cmd":"python3 assistant/scripts/fetch_commons.py","timeout":60}'
"""
import json
import subprocess
import sys
import urllib.parse

QUERIES = [
    "Pushkinskaya square Moscow",
    "Pushkin monument Tverskaya",
    "Strastnoy Boulevard",
]
WIDTH = 1280


def api(q: str, limit: int = 30) -> list:
    params = {
        "action": "query",
        "generator": "search",
        "gsrsearch": q,
        "gsrnamespace": "6",  # File:
        "gsrlimit": str(limit),
        "prop": "imageinfo",
        "iiprop": "url|extmetadata",
        "iiurlwidth": str(WIDTH),
        "format": "json",
    }
    url = "https://commons.wikimedia.org/w/api.php?" + urllib.parse.urlencode(params)
    out = subprocess.run(["curl", "-s", url], capture_output=True, text=True, timeout=60)
    try:
        d = json.loads(out.stdout)
    except json.JSONDecodeError:
        return []
    rows = []
    for p in d.get("query", {}).get("pages", {}).values():
        info = p.get("imageinfo") or []
        if not info:
            continue
        i = info[0]
        thumb = i.get("thumburl") or i.get("url")
        if not thumb:
            continue
        desc = (i.get("extmetadata") or {}).get("ImageDescription", {}).get("value", "")
        rows.append({
            "title": p.get("title", ""),
            "thumb": thumb,
            "full": i.get("url", ""),
            "page": i.get("descriptionurl", ""),
            "desc": desc[:200],
        })
    return rows


def main() -> None:
    seen = set()
    items = []
    for q in QUERIES:
        for it in api(q):
            t = it["title"].replace("File:", "")
            if t in seen:
                continue
            seen.add(t)
            items.append(it)
    # постараемся отобрать только про Страстную/Пушкинскую площадь
    good = []
    for it in items:
        tl = it["title"].lower() + " " + it["desc"].lower()
        if any(k in tl for k in ["pushkin", "pушкин", "страстн", "страстн", "tversk"]):
            good.append(it)
    if not good:
        good = items
    good = good[:40]
    print(json.dumps(good, ensure_ascii=False, indent=1))


if __name__ == "__main__":
    main()
