# -*- coding: utf-8 -*-
"""E2E оркестратора: цель → план (текстовый LLM по AX-дереву) → исполнение."""
import os
import subprocess
import time

os.environ.setdefault("SCREENAGENT_VLM_PROVIDER", "yandex")
os.environ.setdefault("SCREENAGENT_TEXT_MODEL", "GigaChat-2-Pro")

import axtree
import agent
import sg

subprocess.run(["osascript", "-e", 'tell application "Calculator" to activate'])
time.sleep(0.8)
pid = int(subprocess.run(["pgrep", "-x", "Calculator"],
                         capture_output=True, text=True).stdout.split()[0])
steps, raw = agent.plan("вычисли 12 умножить на 5 и нажми равно")
print("steps:", steps)
print(agent.execute(steps))
time.sleep(0.5)
rows = axtree.tree(pid)
print("display:", [r["value"] for r in rows if r["role"] == "AXStaticText"])
