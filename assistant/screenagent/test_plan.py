# -*- coding: utf-8 -*-
"""Тест оркестратора: цель текстом → план по AX-дереву (без vision) → исполнение."""
import subprocess
import time

import axtree
import sg

subprocess.run(["osascript", "-e", 'tell application "Calculator" to activate'])
time.sleep(0.8)
rows = axtree.tree(823)
print("Уточняю состояние:", [r["value"] for r in rows if r["role"] == "AXStaticText"])
