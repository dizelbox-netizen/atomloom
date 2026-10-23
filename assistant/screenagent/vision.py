# -*- coding: utf-8 -*-
"""vision — вопрос к vision-модели по кадру экрана.

Провайдер выбирается первыми живым из:
  1. $SCREENAGENT_VLM_URL (OpenAI-совместимый /v1/chat/completions, напр.
     OmniRoute :20128 или ollama :11434/v1) + $SCREENAGENT_VLM_MODEL
  2. мост ассистента /api/bridge/llm (провайдер $SCREENAGENT_VLM_PROVIDER)

Кадр передаётся base64-JPEG. Вопрос — текстом. Ответ — текстом.
"""
from __future__ import annotations

import base64
import json
import os
import time

import requests

BASE = "http://127.0.0.1:8700"
SYS = ("Ты — глаза агента-оператора GUI. Отвечай КРАТКО и ТОЛЬКО по сути "
       "вопроса. Если просят координаты — давай 'x,y' в пикселях кадра.")


def _openai_compatible(jpeg: bytes, question: str) -> str | None:
    url = os.environ.get("SCREENAGENT_VLM_URL", "")
    model = os.environ.get("SCREENAGENT_VLM_MODEL", "")
    if not url or not model:
        return None
    b64 = base64.b64encode(jpeg).decode()
    r = requests.post(url, timeout=30, headers={
        "Authorization": "Bearer " + os.environ.get("SCREENAGENT_VLM_KEY", "")},
        json={"model": model, "max_tokens": 300, "messages": [
            {"role": "system", "content": SYS},
            {"role": "user", "content": [
                {"type": "text", "text": question},
                {"type": "image_url", "image_url": {"url": f"data:image/jpeg;base64,{b64}"}},
            ]}]})
    r.raise_for_status()
    return r.json()["choices"][0]["message"]["content"]


def _bridge_llm(jpeg: bytes, question: str) -> str | None:
    b64 = base64.b64encode(jpeg).decode()
    msg = {"role": "user", "content": [
        {"type": "text", "text": question},
        {"type": "image_url", "image_url": {"url": f"data:image/jpeg;base64,{b64}"}},
    ]}
    try:
        r = requests.post(f"{BASE}/api/bridge/llm", timeout=60, json={
            "messages": [msg], "provider": os.environ.get("SCREENAGENT_VLM_PROVIDER")})
        if r.status_code != 200:
            return None
        return r.json().get("text")
    except Exception:
        return None


def ask(jpeg: bytes, question: str) -> str:
    """Задать вопрос по кадру (jpeg-байты). Возвращает текст ответа."""
    for fn in (_openai_compatible, _bridge_llm):
        try:
            t0 = time.time()
            ans = fn(jpeg, question)
            if ans:
                print(f"[vision {fn.__name__} {time.time()-t0:.1f}s] {ans[:400]}")
                return ans
        except Exception as e:
            print(f"[vision {fn.__name__} fail] {e}")
    raise RuntimeError("нет доступного vision-провайдера "
                       "(задай SCREENAGENT_VLM_URL/MODEL или проверь bridge/llm)")


if __name__ == "__main__":
    import sys
    import sg
    jpeg = sg.shot_bytes(scale=0.6)
    print(ask(jpeg, sys.argv[1] if len(sys.argv) > 1 else "Что на экране? Кратко."))
