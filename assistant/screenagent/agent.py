# -*- coding: utf-8 -*-
"""agent — оркестратор: цель → план (AX-дерево + зрение) → шаги → проверка.

Принцип экономии времени:
  1. Сначала AX-дерево (текст, мс) — оно бесплатное по сравнению с картинкой.
  2. Зрение (VLM) зовётся только когда AX-дерева мало (canvas-приложения
     вроде AutoCAD): один вопрос по кадру, ответ — план/координаты.
  3. Каждый шаг — действие + детерминированная проверка (дерево/дифф), без LLM.
"""
from __future__ import annotations

import json
import os
import re

import axtree
import sg
import vision

PLAN_SYS = (
    "Ты — мозг агента-оператора GUI. Тебе дают цель, UI-дерево и кадр экрана. "
    "Верни JSON-массив шагов, БЕЗ пояснений. Форматы шагов: "
    '{"click_el": "подстрока названия кнопки из дерева"} | {"click": [x,y]} | '
    '{"dblclick": [x,y]} | {"rightclick": [x,y]} | {"type": "текст"} | '
    '{"key": "cmd+s"} | {"scroll": [x,y,-5]} | {"wait": 0.5} | '
    '{"expect_change": [x,y,w,h]} | {"done": "итог"}. '
    "ПРЕДПОЧИТАЙ click_el по UI-дереву — это надёжнее координат. "
    "Координаты (если без выбора) — в пикселях КАДРА (он уменьшен, масштаб "
    "указан в сообщении). Максимум 12 шагов.")


def plan(question: str, use_vision: bool = True, region=None) -> tuple[list, str]:
    """Получить план шагов: AX-дерево + кадр → LLM."""
    scale = 0.6
    jpeg = sg.shot_bytes(region=region, scale=scale)
    name, pid, *_ = sg.front_app()
    rows = axtree.tree(pid)
    ctx = [f"Цель: {question}",
           f"Активное окно: {name} (pid {pid})",
           f"Кадр: {int(1/scale)}x уменьшен; координаты шагов давай В ПИКСЕЛЯХ УМЕНЬШЕННОГО КАДРА.",
           "UI-дерево (role \"name\" = value (центр, экранные координаты)):"]
    ctx.append(axtree.compact(rows) or "(пусто)")
    import requests
    b64 = __import__("base64").b64encode(jpeg).decode()
    url = os.environ.get("SCREENAGENT_VLM_URL", "")
    model = os.environ.get("SCREENAGENT_VLM_MODEL", "")
    provider = os.environ.get("SCREENAGENT_VLM_PROVIDER", "")
    if url and model:
        r = requests.post(url, timeout=60, headers={
            "Authorization": "Bearer " + os.environ.get("SCREENAGENT_VLM_KEY", "")},
            json={"model": model, "max_tokens": 900,
                  "messages": [{"role": "system", "content": PLAN_SYS},
                               {"role": "user", "content": [
                                   {"type": "text", "text": "\n".join(ctx)},
                                   {"type": "image_url", "image_url": {
                                       "url": f"data:image/jpeg;base64,{b64}"}}]}]})
        text = r.json()["choices"][0]["message"]["content"]
    else:
        r = requests.post("http://127.0.0.1:8700/api/bridge/llm", timeout=120, json={
            "provider": provider or None,
            "model": os.environ.get("SCREENAGENT_TEXT_MODEL") or None,
            "messages": [{"role": "user", "content": "\n".join(ctx)}],
            "system": PLAN_SYS + " (картинки в этом провайдере нет — план по UI-дереву)"})
        r.raise_for_status()
        text = r.json().get("text") or ""
    m = re.search(r"\[.*\]", text, re.S)
    steps = json.loads(m.group(0)) if m else []
    return steps, text


SC = 0.6  # должен совпадать со scale в plan()


def to_screen(pt, region=None):
    """Пиксели уменьшенного кадра → экранные координаты."""
    x, y = pt
    ox, oy = region[:2] if region else (0, 0)
    return int(ox + x / SC), int(oy + y / SC)


def execute(steps: list, region=None, verify_region=None) -> list[str]:
    """Исполнить план с проверкой каждого значимого шага."""
    done = []
    for s in steps:
        if "click_el" in s:
            import axtree as _ax
            _, pid, *_ = sg.front_app()
            rows = _ax.tree(pid)
            needle = s["click_el"].lower().replace("\xa0", " ")
            hit = next((r for r in rows if r["role"].endswith(("Button", "MenuItem", "CheckBox", "Link"))
                        and needle in (r["name"] or "").lower().replace("\xa0", " ")), None)
            if hit is None:
                done.append(f"MISS click_el {s['click_el']}")
                continue
            sg.click(hit["x"] + hit["w"] // 2, hit["y"] + hit["h"] // 2)
            done.append(f"click_el:{s['click_el']}")
            continue
        if "click" in s:
            sg.click(*to_screen(s["click"], region))
        elif "dblclick" in s:
            sg.click(*to_screen(s["dblclick"], region), clicks=2)
        elif "rightclick" in s:
            sg.click(*to_screen(s["rightclick"], region), button="right")
        elif "type" in s:
            sg.type_text(s["type"])
        elif "key" in s:
            sg.key(s["key"])
        elif "scroll" in s:
            x, y, n = s["scroll"]
            sg.scroll(*to_screen((x, y), region), n)
        elif "wait" in s:
            import time
            time.sleep(float(s["wait"]))
        elif "expect_change" in s:
            r = to_screen(s["expect_change"][:2], region) + \
                (int(s["expect_change"][2] / SC), int(s["expect_change"][3] / SC))
            base = sg.gray_small(sg.shot(tuple(r)))
            import time
            time.sleep(0.6)
            d = sg.diff_region(base, tuple(r))
            done.append(f"verify diff={d:.1f}")
            continue
        elif "done" in s:
            done.append(f"DONE: {s['done']}")
            return done
        label = next(iter(s.keys()))
        done.append(label)
    return done


def run_task(goal: str, region=None) -> str:
    steps, raw = plan(goal, region=region)
    log = execute(steps, region)
    return "\n".join(log) + "\n---\n" + raw[:1500]
