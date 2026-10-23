# -*- coding: utf-8 -*-
"""cli — ручное управление screenagent одной строкой.

Примеры:
  .venv/bin/python cli.py shot shot.png
  .venv/bin/python cli.py click 100 200
  .venv/bin/python cli.py dblclick 100 200
  .venv/bin/python cli.py rightclick 100 200
  .venv/bin/python cli.py key cmd+s
  .venv/bin/python cli.py type "Привет, мир"
  .venv/bin/python cli.py scroll 500 400 -5
  .venv/bin/python cli.py drag 100 100 400 300
  .venv/bin/python cli.py tree            # AX-дерево активного окна
  .venv/bin/python cli.py ask "что на экране?"
  .venv/bin/python cli.py task "открой калькулятор и посчитай 2+2"
  .venv/bin/python cli.py reflex rules.json
"""
from __future__ import annotations

import json
import sys

import axtree
import reflex
import sg

SC = 0.6


def main(argv: list[str]) -> None:
    if not argv:
        print(__doc__)
        return
    cmd, *rest = argv
    if cmd == "shot":
        path = rest[0] if rest else "shot.png"
        sg.shot().save(path)
        print(f"saved {path}")
    elif cmd == "click":
        sg.click(int(rest[0]), int(rest[1]))
    elif cmd == "dblclick":
        sg.click(int(rest[0]), int(rest[1]), clicks=2)
    elif cmd == "rightclick":
        sg.click(int(rest[0]), int(rest[1]), button="right")
    elif cmd == "drag":
        sg.drag(int(rest[0]), int(rest[1]), int(rest[2]), int(rest[3]))
    elif cmd == "scroll":
        sg.scroll(int(rest[0]), int(rest[1]), int(rest[2]))
    elif cmd == "key":
        sg.key(rest[0])
    elif cmd == "type":
        sg.type_text(rest[0])
    elif cmd == "tree":
        name, pid, *_ = sg.front_app()
        rows = axtree.tree(pid)
        print(f"# {name} (pid {pid}), {len(rows)} elements")
        print(axtree.compact(rows, limit=200))
    elif cmd == "ask":
        import vision
        jpeg = sg.shot_bytes(scale=SC)
        print(vision.ask(jpeg, rest[0]))
    elif cmd == "task":
        import agent
        region = (int(v) for v in rest[1].split(",")) if len(rest) > 1 else None
        print(agent.run_task(rest[0], tuple(region) if region else None))
    elif cmd == "reflex":
        rules = json.load(open(rest[0], encoding="utf-8"))
        max_s = float(rest[1]) if len(rest) > 1 else 60
        print(reflex.run(rules, max_s=max_s))
    elif cmd == "pos":
        print(sg.mouse_pos())
    else:
        print(f"unknown cmd {cmd}")
        sys.exit(2)


if __name__ == "__main__":
    main(sys.argv[1:])
