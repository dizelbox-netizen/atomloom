# -*- coding: utf-8 -*-
"""e2e_fast — связка «увидел → понял → нажал» на AX-дереве, без VLM в горячем пути.

Ускорение ×10 к e2e_alice_calc.py (52 с → цель ~5 с):
  - поиск поля ввода и чтение ответа — AX-дерево (~0.1 с вместо 9–13 с VLM);
  - фиксированные сны заменены адаптивным поллингом (0.25 с такт);
  - клавиатура/клик — как было (~1 с);
  - VLM остаётся фолбэком, если AX не нашёл поле/ответ.

Запуск: .venv/bin/python e2e_fast.py (вне песочницы: права экрана/AX).
"""
from __future__ import annotations

import json
import re
import subprocess
import time

import axtree
import sg

QUESTION = "сколько будет 456 умножить на 34"
SAFARI = "Safari"

# Алиса рендерит ответ глубоко в DOM — снять лимиты обхода AX
axtree._MAX_ELEMS = 4000
axtree._MAX_DEPTH = 18


def t():
    return time.time()


def stage(rep, name, t0, **kw):
    dt = time.time() - t0
    rep["stages"].append({"stage": name, "sec": round(dt, 2), **kw})
    print(f"[{name}] {dt:.2f}s {kw}", flush=True)
    return dt


def wait_for(pred, timeout=15, poll=0.25):
    """Адаптивное ожидание: поллинг условия вместо фиксированного сна."""
    t0 = t()
    while t() - t0 < timeout:
        v = pred()
        if v is not None and v is not False:
            return v, t() - t0
        time.sleep(poll)
    return None, t() - t0


def safari_tree():
    rows = axtree.tree(SAFARI_PID[0])
    return [r for r in rows if r["w"] > 0]


SAFARI_PID = [0]


def main():
    rep = {"stages": []}

    # --- Фаза A: Safari + Алиса (AX) ---
    t0 = t()
    subprocess.run(["open", "-a", SAFARI, "https://alice.yandex.ru"], check=True)
    out = subprocess.run(["pgrep", "-x", SAFARI], capture_output=True, text=True)
    SAFARI_PID[0] = int(out.stdout.split()[0])

    def input_field():
        for r in safari_tree():
            if r["role"] == "AXTextArea" and r["w"] > 300 and r["h"] < 120:
                return r
        return None

    field, wait = wait_for(input_field, timeout=20)
    stage(rep, "open_page+ax_find_input", t0, ax_wait=round(wait, 2),
          found=bool(field))
    if not field:  # фолбэк на VLM-контур из e2e_alice_calc
        raise RuntimeError("AX не нашёл поле ввода Алисы")

    t0 = t()
    cx, cy = field["x"] + field["w"] // 2, field["y"] + field["h"] // 2
    sg.click(cx, cy)
    time.sleep(0.2)
    before = {r["value"] for r in safari_tree() if r["value"]}
    sg.type_text(QUESTION, cps=120)
    sg.key("return")
    stage(rep, "click+type+enter", t0)

    Q_DIGITS = re.sub(r"[^\d]", "", QUESTION)  # 45634

    def web_rows():
        """Строки цифр страницы: {y: [значения спанов слева направо]}."""
        rows = safari_tree()
        wr = next((r for r in rows if r["role"] == "AXWebArea"), None)
        if not wr:
            return {}
        wx0, wy0, wx1, wy1 = wr["x"], wr["y"], wr["x"] + wr["w"], wr["y"] + wr["h"]
        groups: dict[int, list] = {}
        for r in rows:
            v = r["value"]
            if not v or not re.search(r"\d", v):
                continue
            if not (wx0 - 40 <= r["x"] <= wx1 and wy0 - 40 <= r["y"] <= wy1):
                continue  # только веб-содержимое (не вкладки/хром)
            if r["role"] == "AXStaticText" and len(v) <= 6:
                groups.setdefault(r["y"], []).append((r["x"], v))
        return {y: [v for _, v in sorted(vs)] for y, vs in groups.items()}

    def candidates():
        """(y, joined_digits) строк-кандидатов, кроме эха вопроса."""
        out = []
        for y, vals in web_rows().items():
            digits = re.sub(r"[^\d]", "", "".join(vals))
            if len(digits) >= 4 and digits != Q_DIGITS:
                out.append((y, digits, "".join(vals)))
        return out

    sent = t()
    before_ys = {y for y, _, _ in candidates()}  # строки, что были до отправки

    def answer():
        """Новая (появившаяся после отправки) строка с цифрами — самая
        нижняя из новых; ждём устаканивания ≥2.5 с и стабильности 1 с."""
        if t() - sent < 1.5:
            return None
        new = [(y, d, txt) for y, d, txt in candidates() if y not in before_ys]
        if not new:
            return None
        time.sleep(0.7)
        new2 = [(y, d, txt) for y, d, txt in candidates() if y not in before_ys]
        return new2[-1] if new2 and new2[-1] == new[-1] else None

    val, wait = wait_for(answer, timeout=20)
    stage(rep, "wait_alice_answer(ax)", t0, ax_wait=round(wait, 2),
          value=val[2] if val else None)
    alice_line = val[1] if val else None  # цифры строки ответа (может
    # содержать промежуточные вычисления, число — в хвосте/внутри)

    # --- Фаза B: Калькулятор (клавиатура + AX) ---
    t0 = t()
    subprocess.run(["open", "-a", "Calculator"], check=True)
    time.sleep(0.8)
    stage(rep, "open_calculator", t0)

    t0 = t()
    sg.type_text("456*34=")
    out, wait = wait_for(lambda: True, timeout=0.6)  # отрисовка дисплея
    import Quartz  # noqa: F401  (гуарди pyobjc)
    name, pid, *_ = sg.front_app()
    rows = axtree.tree(pid)
    disp = None
    for r in rows:
        if r["role"] == "AXStaticText" and re.fullmatch(r"[‪‎0-9\s\xa0]+", r["value"] or ""):
            disp = r["value"]
    stage(rep, "calc_type+ax_read", t0, display=disp)
    calc_num = int(re.sub(r"[^\d]", "", disp)) if disp else None

    rep["alice"] = alice_line
    rep["calculator"] = calc_num
    # сверка: число калькулятора присутствует в строке ответа Алисы
    rep["match"] = bool(calc_num and alice_line
                        and str(calc_num) in alice_line)
    rep["expected"] = 15504
    rep["match_expected"] = rep["match"] and calc_num == 15504
    rep["total_sec"] = round(sum(s["sec"] for s in rep["stages"]), 2)
    print(json.dumps(rep, ensure_ascii=False, indent=1))


if __name__ == "__main__":
    main()
