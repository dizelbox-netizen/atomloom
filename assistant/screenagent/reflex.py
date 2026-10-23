# -*- coding: utf-8 -*-
"""reflex — реактивный контур: условие → действие на частоте кадров, БЕЗ LLM.

Именно он даёт «реакцию быстрее человека»: цикл 5–15 Гц по захвату региона,
решение детерминированное (порог диффа / цвет пикселя / шаблон), действие —
мгновенное. LLM в этом цикле нет, поэтому нет и секунды раздумий.

Формат правил (JSON):
  {"watch": [x,y,w,h],              # регион наблюдения
   "type": "change"|"color"|"template",
   "color": [r,g,b], "tol": 12,     # для type=color: пиксель цвета → действие
   "template": "icon.png",          # для type=template: файл шаблона
   "thresh": 0.82,
   "invert": false,                 # сработать, когда условие НЕ выполнено
   "settle_ms": 150,                # сколько держится условие до действия
   "action": {"type": "click", "at": "hit"|[x,y], "button": "left"},
   "then": "stop"|"continue", "cooldown_ms": 500}
"""
from __future__ import annotations

import time

import numpy as np
from PIL import Image

import sg


def _center(r):
    return (r[0] + r[2] // 2, r[1] + r[3] // 2)


def run(rules: list[dict], max_s: float = 60.0, log=print) -> dict:
    """Крутит рефлекс-цикл до срабатывания stop-правила или таймаута."""
    t_end = time.time() + max_s
    baselines = {}
    armed = {i: None for i in range(len(rules))}
    fired = {"hits": 0, "actions": 0, "stopped_by": None}
    cooldown = {}
    frame_budget = 1.0 / 12  # целевой период кадра ~80 мс

    while time.time() < t_end:
        t0 = time.time()
        for i, rule in enumerate(rules):
            reg = rule["watch"]
            now = time.time()
            if now < cooldown.get(i, 0):
                continue
            hit = False
            if rule["type"] == "change":
                base = baselines.setdefault(i, sg.gray_small(sg.shot(reg)))
                cur = sg.gray_small(sg.shot(reg))
                delta = float(np.abs(cur - base).mean())
                if delta > rule.get("thresh", 6.0):
                    hit = True
                    baselines[i] = cur  # спайк = одно событие, не повторяем
                else:
                    baselines[i] = 0.7 * base + 0.3 * cur  # медленный дрейф не триггерит
            elif rule["type"] == "color":
                im = sg.shot(reg)
                px = np.asarray(im)[rule.get("dy", 0), rule.get("dx", 0), :3]
                hit = bool((np.abs(px.astype(int) - np.array(rule["color"])) <=
                            rule.get("tol", 12)).all())
            elif rule["type"] == "template":
                im = sg.shot(reg)
                tpl = Image.open(rule["template"])
                pos = sg.find_template(im, tpl, rule.get("thresh", 0.82))
                hit = pos is not None
                rule["_hit_pos"] = pos
            if rule.get("invert"):
                hit = not hit
            # «выдержка»: условие должно держаться settle_ms непрерывно
            if hit:
                if armed[i] is None:
                    armed[i] = now
                elif now - armed[i] < rule.get("settle_ms", 0) / 1000:
                    hit = False
            else:
                armed[i] = None
            if hit:
                fired["hits"] += 1
                act = rule["action"]
                at = act.get("at")
                if at == "hit":
                    pos = rule.get("_hit_pos") or _center(reg)
                else:
                    pos = tuple(at)
                if act["type"] == "click":
                    sg.click(pos[0], pos[1], act.get("button", "left"))
                elif act["type"] == "key":
                    sg.key(act["combo"])
                elif act["type"] == "type":
                    sg.type_text(act["text"])
                fired["actions"] += 1
                log(f"[reflex] rule#{i} {rule['type']} → {act['type']} @ {pos}")
                cooldown[i] = now + rule.get("cooldown_ms", 500) / 1000
                if rule.get("then") == "stop":
                    fired["stopped_by"] = i
                    return fired
        dt = time.time() - t0
        if dt < frame_budget:
            time.sleep(frame_budget - dt)
    return fired
