# -*- coding: utf-8 -*-
"""Тест reflex: следим за дисплеем Calculator; через 1 с печатаем «9+»
с клавиатуры — рефлекс должен заметить изменение и кликнуть «Очистить все»."""
import subprocess
import threading
import time

import axtree
import reflex
import sg

subprocess.run(["osascript", "-e", 'tell application "Calculator" to activate'])
time.sleep(0.8)
pid = 823
rows = axtree.tree(pid)
btn = {r["name"]: (r["x"] + r["w"] // 2, r["y"] + r["h"] // 2)
       for r in rows if r["role"] == "AXButton"}
disp = next(r for r in rows if r["role"] == "AXStaticText" and r["value"])
reg = (disp["x"] - 20, disp["y"] - 20, 260, 80)
clear = btn.get("Очистить все") or next(
    (v for k, v in btn.items() if "Очистить" in k), None)
print("watch region:", reg, "clear:", clear)

rules = [{
    "watch": reg, "type": "change", "thresh": 4.0, "settle_ms": 100,
    "action": {"type": "click", "at": list(clear)},
    "then": "stop",
}]

def typer():
    time.sleep(1.0)
    sg.type_text("9+")

threading.Thread(target=typer, daemon=True).start()
t0 = time.time()
fired = reflex.run(rules, max_s=6.0)
print(f"fired in {time.time()-t0:.2f}s:", fired)
time.sleep(0.5)
rows2 = axtree.tree(pid)
print("display after:", [r["value"] for r in rows2 if r["role"] == "AXStaticText"])
