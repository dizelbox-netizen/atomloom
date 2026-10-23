# -*- coding: utf-8 -*-
"""axtree — чтение UI-дерева активного приложения через Accessibility API.

ГЛАВНЫЙ источник состояния агента: точные координаты кнопок/полей и их
названия текстом — без картинки и без LLM. Обход через pyobjc AXUIElement
(нативный, без Apple Events): ~5–50 мс на окно.

CLI:  .venv/bin/python axtree.py [--json]
"""
from __future__ import annotations

import json
from typing import Optional

import ApplicationServices as AS
import Quartz

_MAX_DEPTH = 10
_MAX_ELEMS = 400
_STDLIB = ["missing value"]


def _attr(el, name: str):
    rc, v = AS.AXUIElementCopyAttributeValue(el, name, None)
    return v if rc == 0 and v is not None else None


def _pt(val):
    """AXValue (CGPoint/CGSize) -> (x, y)."""
    if val is None:
        return None
    try:
        ok, pt = AS.AXValueGetValue(val, AS.kAXValueCGPointType, None)
        if ok and pt is not None:
            return int(pt.x), int(pt.y)
    except Exception:
        pass
    try:
        ok, sz = AS.AXValueGetValue(val, AS.kAXValueCGSizeType, None)
        if ok and sz is not None:
            return int(sz.width), int(sz.height)
    except Exception:
        pass
    return None


def _walk(el, depth, rows, counter):
    if depth > _MAX_DEPTH or counter[0] > _MAX_ELEMS:
        return
    role = _attr(el, "AXRole") or ""
    name = _attr(el, "AXTitle")
    if name is None:
        name = _attr(el, "AXDescription")
    val = _attr(el, "AXValue")
    pos = _pt(_attr(el, "AXPosition") or 0)
    size = _pt(_attr(el, "AXSize") or 0)
    rows.append({
        "depth": depth, "role": str(role),
        "name": str(name) if name not in (None, "") else "",
        "value": (str(val)[:200] if val not in (None, "") else ""),
        "x": pos[0] if pos else 0, "y": pos[1] if pos else 0,
        "w": size[0] if size else 0, "h": size[1] if size else 0,
    })
    counter[0] += 1
    kids = _attr(el, "AXChildren") or []
    for k in kids:
        _walk(k, depth + 1, rows, counter)


def tree(pid: int) -> list[dict]:
    """Дерево UI процесса. {depth, role, name, value, x, y, w, h}."""
    app = AS.AXUIElementCreateApplication(pid)
    rows: list[dict] = []
    counter = [0]
    windows = _attr(app, "AXWindows") or []
    if not windows:
        # fallback: главный элемент
        _walk(app, 0, rows, counter)
    for w in windows:
        _walk(w, 0, rows, counter)
    return rows


def interactive(rows: list[dict]) -> list[dict]:
    """Только интерактивные элементы: кнопки, поля, чекбоксы, меню, ссылки."""
    keep = {"AXButton", "AXCheckBox", "AXRadioButton", "AXPopUpButton",
            "AXMenuButton", "AXTextField", "AXTextArea", "AXSlider",
            "AXMenuItem", "AXLink", "AXComboBox", "AXStaticText"}
    return [r for r in rows if r["role"] in keep and r["w"] > 0]


def compact(rows: list[dict], limit: int = 150) -> str:
    """Компактный текст для промпта: role name = value (центр)."""
    lines = []
    for r in interactive(rows)[:limit]:
        cx, cy = r["x"] + r["w"] // 2, r["y"] + r["h"] // 2
        nm = (r["name"] or "")[:40]
        vl = (r["value"] or "")[:40]
        role = r["role"][2:] if r["role"].startswith("AX") else r["role"]
        lines.append(f'{role} "{nm}"' + (f' = "{vl}"' if vl else "") + f" ({cx},{cy})")
    return "\n".join(lines)


def element_at(rows: list[dict], x: int, y: int) -> Optional[dict]:
    """Самый глубокий интерактивный элемент, содержащий точку."""
    best = None
    for r in rows:
        if r["w"] <= 0:
            continue
        if r["x"] <= x <= r["x"] + r["w"] and r["y"] <= y <= r["y"] + r["h"]:
            if best is None or r["depth"] >= best["depth"]:
                best = r
    return best


def actions(rows: list[dict], el: dict) -> list[str]:
    """Доступные AX-действия элемента (напр. AXPress)."""
    del rows
    return el.get("_actions", [])


if __name__ == "__main__":
    import sys
    import time

    import sg
    name, pid, *_ = sg.front_app()
    t0 = time.time()
    rows = tree(pid)
    dt = (time.time() - t0) * 1000
    print(f"# {name} (pid {pid}), элементов: {len(rows)}, {dt:.0f} мс")
    print(compact(rows))
    if "--json" in sys.argv:
        print(json.dumps(rows, ensure_ascii=False))
