# -*- coding: utf-8 -*-
"""e2e-проверка связки: Safari (alice.yandex.ru) + Калькулятор, сверка 456*34.

Запуск: .venv/bin/python e2e_alice_calc.py  (из screenagent/, вне песочницы —
нужны права «Запись экрана» и «Универсальный доступ»).
Печатает JSON-сводку этапов с таймингами.
"""
from __future__ import annotations

import json
import re
import subprocess
import time

import sg
import vision

SCALE = 0.5  # полный экран половинного размера: координаты VLM *2


def t():
    return time.time()


def shot_full():
    return sg.shot_bytes(scale=SCALE)


def vlm(jpeg, q, tries=2):
    last = ""
    for _ in range(tries):
        try:
            a = vision.ask(jpeg, q)
            if a:
                return a
        except Exception as e:  # noqa: BLE001
            last = str(e)
            time.sleep(1)
    raise RuntimeError(f"VLM не ответил: {last}")


def coords(answer: str, w: int, h: int):
    m = re.findall(r"(\d{2,5})[ ,;xх]{1,3}(\d{2,5})", answer)
    for x, y in m:
        x, y = int(x), int(y)
        if 0 <= x < w and 0 <= y < h:
            return int(x * (1 / SCALE)), int(y * (1 / SCALE))
    return None


def jpeg_size(jpeg: bytes):
    # quick: JPEG width/height parse via PIL-free — use sg to re-open
    import io
    from PIL import Image
    im = Image.open(__import__("io").BytesIO(jpeg))
    return im.size


def main():
    report = {"stages": []}

    def stage(name, t0, **kw):
        dt = time.time() - t0
        report["stages"].append({"stage": name, "sec": round(dt, 2), **kw})
        print(f"[{name}] {dt:.1f}s {kw}", flush=True)
        return dt

    # --- Фаза A: Safari + Алиса ---
    t0 = t()
    subprocess.run(["open", "-a", "Safari", "https://alice.yandex.ru"], check=True)
    time.sleep(8)
    stage("open_safari_alice", t0)

    t0 = t()
    jpeg = shot_full()
    w, h = jpeg_size(jpeg)
    ans = vlm(jpeg, "Найди поле ввода запроса (строка «Спроси Алису» или похожая). "
                    "Дай координаты центра поля в формате x,y. Только координаты.")
    xy = coords(ans, w, h)
    if not xy:
        raise RuntimeError(f"поле ввода не найдено: {ans}")
    stage("vlm_find_input", t0, coords=xy)

    t0 = t()
    sg.click(*xy)
    time.sleep(0.5)
    sg.type_text("сколько будет 456 умножить на 34", cps=40)
    sg.key("return")
    time.sleep(6)  # ответ Алисы
    stage("type_question_and_wait", t0)

    t0 = t()
    jpeg = shot_full()
    ans = vlm(jpeg, "Алиса ответила на вопрос 456 умножить на 34. "
                    "Какое ЧИСЛО в ответе? Напиши только число.")
    m = re.search(r"\d[\d\s.,]*", ans)
    alice_num = int(re.sub(r"[^\d]", "", m.group(0))) if m else None
    stage("vlm_read_alice_answer", t0, answer_raw=ans[:120], parsed=alice_num)

    # --- Фаза B: Калькулятор ---
    t0 = t()
    subprocess.run(["open", "-a", "Calculator"], check=True)
    time.sleep(2)
    stage("open_calculator", t0)

    t0 = t()
    sg.type_text("456*34=")
    time.sleep(1)
    stage("calc_type", t0)

    t0 = t()
    jpeg = shot_full()
    ans = vlm(jpeg, "На экране Калькулятор macOS. Какое число на дисплее? "
                    "Только число.")
    m = re.search(r"[\d\s.,]{3,}", ans)
    calc_num = int(re.sub(r"[^\d]", "", m.group(0))) if m else None
    stage("vlm_read_calculator", t0, answer_raw=ans[:120], parsed=calc_num)

    report["alice"] = alice_num
    report["calculator"] = calc_num
    report["match"] = (alice_num == calc_num == 15504)
    report["expected"] = 15504
    report["total_sec"] = round(sum(s["sec"] for s in report["stages"]), 1)
    print(json.dumps(report, ensure_ascii=False, indent=1))


if __name__ == "__main__":
    main()
