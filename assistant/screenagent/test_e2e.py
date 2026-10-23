# -*- coding: utf-8 -*-
"""E2E-тест: активировать Calculator, вычислить 78*3 кликами, проверить дисплей."""
import subprocess
import time

import axtree
import sg

subprocess.run(["osascript", "-e", 'tell application "Calculator" to activate'])
time.sleep(0.8)
pid = 823
rows = axtree.tree(pid)
btn = {r["name"]: (r["x"] + r["w"] // 2, r["y"] + r["h"] // 2)
       for r in rows if r["role"] == "AXButton"}
print("btn7:", btn.get("7"), "btnEq:", btn.get("Равно"))
for n in ("7", "8", "Умножить", "3", "Равно"):
    if n in btn:
        sg.click(*btn[n])
        time.sleep(0.25)
time.sleep(0.5)
rows2 = axtree.tree(pid)
txt = [r["value"] for r in rows2 if r["role"] == "AXStaticText"]
print("display:", txt)
