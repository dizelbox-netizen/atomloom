# -*- coding: utf-8 -*-
"""draw_mouse — рисование упрощённой сцены мышью в Preview (панель разметки).

Предусловия: ~/Documents/canvas.png открыт в Preview, панель «Разметка»
включена, инструмент рисования — CheckBox в тулбаре (112,106) при окне
на главном дисплее. Запуск: .venv/bin/python draw_mouse.py (вне песочницы).
"""
import math
import subprocess
import time

import sg

OX, OY = 4, 122  # смещение холста на экране (окно Preview)


def line(x1, y1, x2, y2, steps=14):
    sg.drag(OX + x1, OY + y1, OX + x2, OY + y2, steps=steps)


def poly(pts, closed=True):
    p = list(pts) + ([pts[0]] if closed else [])
    for a, b in zip(p, p[1:]):
        line(a[0], a[1], b[0], b[1], steps=8)


def circle(cx, cy, r, segs=14):
    pts = [(cx + r * math.cos(2 * math.pi * i / segs),
            cy + r * math.sin(2 * math.pi * i / segs)) for i in range(segs)]
    poly(pts)


def main():
    subprocess.run(["open", "-a", "Preview"], check=True)
    time.sleep(1.0)
    sg.click(112, 106)  # инструмент рисования
    time.sleep(0.4)

    # дом: стены
    poly([(150, 560), (150, 380), (410, 380), (410, 560)])
    # крыша
    poly([(130, 385), (280, 250), (430, 385)], closed=False)
    # дверь
    poly([(255, 560), (255, 470), (305, 470), (305, 560)])
    # окно
    poly([(180, 410), (235, 410), (235, 455), (180, 455)])
    # дерево: ствол
    poly([(560, 570), (560, 430), (585, 430), (585, 570)])
    # крона
    circle(572, 360, 75)
    # солнце
    circle(760, 120, 45)
    for ang in (0, 45, 90, 135, 180, 225, 270, 315):
        a = math.radians(ang)
        line(760 + 55 * math.cos(a), 120 + 55 * math.sin(a),
             760 + 78 * math.cos(a), 120 + 78 * math.sin(a), steps=5)
    # облака: дуги
    for cx, cy in ((170, 120), (420, 180)):
        circle(cx, cy, 28, segs=10)
        circle(cx + 55, cy + 8, 34, segs=12)
        circle(cx - 55, cy + 8, 30, segs=10)
    print("drawn")
    sg.key("cmd+s")
    time.sleep(1.5)
    print("saved")


if __name__ == "__main__":
    main()
